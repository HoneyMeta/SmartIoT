package sys

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

// JobFunc runs one kind of job and returns a short result text.
type JobFunc func(ctx context.Context, j *model.Job) (string, error)

// Jobs runs the scheduled work.
type Jobs struct {
	s      *Service
	mu     sync.Mutex
	cron   *cron.Cron
	loaded string // what the clock was set by
	kinds  map[string]JobFunc
	every  []periodic
	here   []periodic
	leader atomic.Bool
	reload chan struct{}
	wg     sync.WaitGroup
}

// Wait returns when the work has stopped after the context of Start ended, or after d.
func (j *Jobs) Wait(d time.Duration) {
	done := make(chan struct{})
	go func() { j.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		slog.Warn("scheduled work did not stop in time")
	}
}

type periodic struct {
	name string
	d    time.Duration
	f    func(ctx context.Context) error
}

const lease = 30 * time.Second

var CronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

func newJobs(s *Service) *Jobs {
	j := &Jobs{s: s, kinds: map[string]JobFunc{}, reload: make(chan struct{}, 1)}
	j.Kind("clean", s.clean)
	j.Kind("http", s.callHTTP)
	return j
}

// Kind registers the code behind a job kind.
func (j *Jobs) Kind(name string, f JobFunc) { j.kinds[name] = f }

// Every runs f on the leader node at a fixed interval. Register before Start.
func (j *Jobs) Every(name string, d time.Duration, f func(ctx context.Context) error) {
	j.every = append(j.every, periodic{name, d, f})
}

// Leader reports whether this node runs the scheduled work.
func (j *Jobs) Leader() bool { return j.leader.Load() }

func (j *Jobs) Reload() {
	select {
	case j.reload <- struct{}{}:
	default:
	}
}

func (j *Jobs) check(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		return nil
	}
	x := row.(*model.Job)
	if _, err := CronParser.Parse(x.Cron); err != nil {
		return web.Bad("执行时间的写法不对：%s", x.Cron)
	}
	return nil
}

// Start keeps the lease and runs the work until ctx ends.
func (j *Jobs) Start(ctx context.Context) {
	j.loop(ctx, j.here)
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		var stop context.CancelFunc
		t := time.NewTicker(lease / 3)
		defer t.Stop()
		for {
			ok := j.acquire()
			if ok && stop == nil {
				var run context.Context
				run, stop = context.WithCancel(ctx)
				j.leader.Store(true)
				j.start(run)
			} else if !ok && stop != nil {
				slog.Warn("another node took over the scheduled work")
				stop()
				stop = nil
			}
			select {
			case <-ctx.Done():
				if stop != nil {
					stop()
					j.s.App.DB.Where("name = ? AND node = ?", "jobs", j.s.App.Conf.Node).Delete(&model.Lease{})
				}
				return
			case <-t.C:
			}
		}
	}()
}

func (j *Jobs) acquire() bool {
	node, now := j.s.App.Conf.Node, time.Now()
	set := map[string]any{"node": node, "expire_at": now.Add(lease)}
	renew := func() bool {
		r := j.s.App.DB.Model(&model.Lease{}).Where("name = ? AND (node = ? OR expire_at < ?)", "jobs", node, now).Updates(set)
		if r.Error != nil {
			slog.Error("lease not renewed", "err", r.Error)
		}
		return r.Error == nil && r.RowsAffected > 0
	}
	if renew() {
		return true
	}
	r := j.s.App.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Lease{Name: "jobs", Node: node, ExpireAt: now.Add(lease)})
	return r.Error == nil && (r.RowsAffected > 0 || renew())
}

func (j *Jobs) loop(ctx context.Context, l []periodic) {
	for _, p := range l {
		j.wg.Add(1)
		go func() {
			defer j.wg.Done()
			t := time.NewTicker(p.d)
			defer t.Stop()
			for {
				if err := safely(func() error { return p.f(ctx) }); err != nil && ctx.Err() == nil {
					slog.Error("periodic work failed", "name", p.name, "err", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
}

func (j *Jobs) start(ctx context.Context) {
	j.loop(ctx, j.every)
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		j.load(ctx)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				j.mu.Lock()
				c := j.cron
				j.cron = nil
				j.mu.Unlock()
				if c != nil {
					<-c.Stop().Done()
				}
				return
			case <-j.reload:
				j.load(ctx)
			case <-t.C:
				j.load(ctx)
			}
		}
	}()
}

func safely(f func() error) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("panic: %v", x)
		}
	}()
	return f()
}

func (j *Jobs) load(ctx context.Context) {
	var l []model.Job
	if err := j.s.App.DB.Where("enabled = ?", true).Order("id").Find(&l).Error; err != nil {
		slog.Error("jobs not loaded", "err", err)
		return
	}
	// Starting the clock anew just when a job is due would lose that run, so it only happens after a change.
	now := ""
	for _, x := range l {
		now += fmt.Sprintf("%d %s %d\n", x.ID, x.Cron, x.UpdatedAt.UnixNano())
	}
	if j.mu.Lock(); j.cron != nil && j.loaded == now {
		j.mu.Unlock()
		return
	}
	j.loaded = now
	j.mu.Unlock()
	c := cron.New(cron.WithParser(CronParser), cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger)))
	for i := range l {
		x := l[i]
		if _, err := c.AddFunc(x.Cron, func() { j.Run(ctx, &x) }); err != nil {
			slog.Error("job skipped", "job", x.Name, "err", err)
		}
	}
	j.mu.Lock()
	if j.cron != nil {
		j.cron.Stop()
	}
	j.cron = c
	c.Start()
	j.mu.Unlock()
}

// Run executes a job now and records the result.
func (j *Jobs) Run(ctx context.Context, x *model.Job) error {
	f := j.kinds[x.Kind]
	msg, err := "", errors.New("没有这种任务："+x.Kind)
	if f != nil {
		err = safely(func() (e error) { msg, e = f(ctx, x); return })
	}
	if err != nil {
		msg = err.Error()
		slog.Error("job failed", "job", x.Name, "err", err)
	}
	if e := j.s.App.DB.Model(x).UpdateColumns(map[string]any{"last_at": time.Now(), "last_ok": err == nil, "last_msg": web.Cut(msg, 480)}).Error; e != nil {
		slog.Error("job result not saved", "job", x.Name, "err", e)
	}
	return err
}

func (j *Jobs) runNow(c *web.Ctx) (any, error) {
	v, err := j.s.CRUD.Load(c, "job", c.ID(), true)
	if err != nil {
		return nil, err
	}
	x := v.(*model.Job)
	if err := j.Run(context.WithoutCancel(c.Context()), x); err != nil {
		return nil, web.Bad("执行失败：%s", err.Error())
	}
	return map[string]string{"message": c.T(x.LastMsg)}, c.Log(nil, "action", "job", x.ID, "立即执行任务 "+x.Name, nil)
}

func (s *Service) days(key, def string) int {
	n := 0
	_, _ = fmt.Sscan(s.Setting(web.PlatformTenant, key, def), &n)
	return n
}

// CleanMore lets other packages add their own tables to the clean-up job.
var CleanMore []func(s *Service) (string, int64, error)

func (s *Service) clean(ctx context.Context, _ *model.Job) (string, error) {
	now, db := time.Now(), s.App.DB.WithContext(ctx)
	total := int64(0)
	drop := func(m any, col string, days int) error {
		if days <= 0 {
			return nil
		}
		r := db.Where(col+" < ?", now.AddDate(0, 0, -days)).Delete(m)
		total += r.RowsAffected
		return r.Error
	}
	logs := s.days("keep_log", "180")
	if err := errors.Join(
		drop(&model.Session{}, "expire_at", 1), drop(&model.OpLog{}, "created_at", logs), drop(&model.Message{}, "created_at", logs),
		drop(&model.DeviceEvent{}, "created_at", logs), drop(&model.Command{}, "created_at", logs), drop(&model.SceneLog{}, "created_at", logs),
		drop(&model.NotifyLog{}, "created_at", logs), drop(&model.RawLog{}, "created_at", s.days("keep_raw", "7")),
	); err != nil {
		return "", err
	}
	if n := s.days("keep_bin", "30"); n > 0 {
		gone, err := s.CRUD.ExpireRecycled(ctx, now.AddDate(0, 0, -n))
		if err != nil {
			return "", err
		}
		total += gone
	}
	for _, f := range CleanMore {
		_, n, err := f(s)
		if err != nil {
			return "", err
		}
		total += n
	}
	return fmt.Sprintf("清理了 %d 条", total), nil
}

func (s *Service) callHTTP(ctx context.Context, j *model.Job) (string, error) {
	var p struct {
		URL, Method, Body string
		Headers           map[string]string
	}
	if err := j.Params.To(&p); err != nil || p.URL == "" {
		return "", errors.New("参数里要有 url")
	}
	if p.Method == "" {
		p.Method = http.MethodGet
	}
	r, err := http.NewRequestWithContext(ctx, p.Method, p.URL, bytes.NewBufferString(p.Body))
	if err != nil {
		return "", err
	}
	if json.Valid([]byte(p.Body)) {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range p.Headers {
		r.Header.Set(k, v)
	}
	res, err := web.Outbound(j.TenantID).Do(r)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	if res.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d %s", res.StatusCode, b)
	}
	return fmt.Sprintf("HTTP %d %s", res.StatusCode, b), nil
}
