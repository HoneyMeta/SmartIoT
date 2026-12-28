package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/access"
	"smartiot/internal/core"
	"smartiot/internal/crud"
	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/notify"
	"smartiot/internal/sys"
	"smartiot/internal/web"
)

type ruleSet struct {
	byID      map[int64]*alertRule
	byProduct map[int64][]*alertRule
}

type programSet struct {
	byID     map[int64]*program
	byTenant map[int64][]*program
}

type Service struct {
	App    *web.App
	Core   *core.Core
	CRUD   *crud.Registry
	Sys    *sys.Service
	Notify *notify.Service
	Gate   *access.Gate

	rules    atomic.Pointer[ruleSet]
	programs atomic.Pointer[programSet]
	armed    sync.Map // key → *armed
	work     []chan func()
	ctx      context.Context
	loadMu   sync.Mutex
	tick     time.Time
	saved    sync.WaitGroup // the last counters are written
}

// Wait returns when everything is written after the context of Start has ended.
func (s *Service) Wait() { s.saved.Wait() }

const group = "告警和通知"

func New(c *core.Core, reg *crud.Registry, s *sys.Service, n *notify.Service, g *access.Gate) *Service {
	x := &Service{App: c.App, Core: c, CRUD: reg, Sys: s, Notify: n, Gate: g, ctx: context.Background()}
	for range 16 {
		x.work = append(x.work, make(chan func(), 4096))
	}
	x.entities()
	c.OnUplink(func(up *core.Uplink, changed map[string]any) {
		x.alerts(up, changed)
		x.scenes(up, changed)
	})
	s.Jobs.Every("alert watch", 20*time.Second, x.WatchAlerts)
	s.Jobs.Every("timed scenes", time.Second, x.timed)
	s.Jobs.Kind("scene", x.job)
	return x
}

// Start loads the rules and runs the workers until ctx ends.
func (s *Service) Start(ctx context.Context) error {
	s.ctx = ctx
	if err := s.load(); err != nil {
		return err
	}
	var l []model.Alert
	if err := s.App.DB.Select("id, rule_id, device_id").Where("status IN ? AND rule_id > 0", openStates).Find(&l).Error; err != nil {
		return err
	}
	for _, x := range l {
		if r := s.rules.Load().byID[x.RuleID]; r != nil && r.trig.Type != "event" {
			s.apply(sharedState{Rule: x.RuleID, Dev: x.DeviceID, Alert: x.ID})
		}
	}
	for _, ch := range s.work {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case f := <-ch:
					func() {
						defer func() {
							if x := recover(); x != nil {
								slog.Error("alert processing failed", "panic", fmt.Sprint(x))
							}
						}()
						f()
					}()
				}
			}
		}()
	}
	s.saved.Add(1)
	go func() {
		defer s.saved.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				s.flushRuns(s.programs.Load())
				return
			case <-t.C:
				s.flushRuns(s.programs.Load())
			}
		}
	}()
	return nil
}

// later runs database work of a device in order, away from the pipeline.
func (s *Service) later(dev int64, f func()) {
	select {
	case s.work[uint64(dev)%uint64(len(s.work))] <- f:
	default:
		slog.Error("alert queue is full, an alert was dropped", "device", dev)
	}
}

func (s *Service) load() error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	var al []model.AlertRule
	if err := s.App.DB.Where("enabled = ?", true).Order("id").Find(&al).Error; err != nil {
		return err
	}
	rs := &ruleSet{map[int64]*alertRule{}, map[int64][]*alertRule{}}
	for _, m := range al {
		r, err := compileRule(m)
		if err != nil {
			slog.Error("alert rule cannot run", "rule", m.Name, "err", err)
			continue
		}
		rs.byID[m.ID] = r
		rs.byProduct[m.ProductID] = append(rs.byProduct[m.ProductID], r)
	}
	var sl []model.Scene
	if err := s.App.DB.Where("enabled = ?", true).Order("id").Find(&sl).Error; err != nil {
		return err
	}
	old := s.programs.Load()
	ps := &programSet{map[int64]*program{}, map[int64][]*program{}}
	for _, m := range sl {
		var p *program
		// Unchanged scenes keep their program and with it the state of their nodes.
		if old != nil && old.byID[m.ID] != nil && old.byID[m.ID].scene.UpdatedAt.Equal(m.UpdatedAt) {
			p = old.byID[m.ID]
		} else {
			var err error
			if p, err = compileScene(s, m); err != nil {
				slog.Error("scene cannot run", "scene", m.Name, "err", err)
				continue
			}
		}
		ps.byID[m.ID] = p
		ps.byTenant[m.TenantID] = append(ps.byTenant[m.TenantID], p)
	}
	s.rules.Store(rs)
	s.programs.Store(ps)
	s.flushRuns(old) // the counters of scenes that have changed or are gone
	s.Core.ForgetGroups()
	// Forget the state of rules that are gone or have changed; an alert that is still open stays open until someone closes it.
	s.armed.Range(func(k, v any) bool {
		if rs.byID[k.(key).rule] == nil {
			a := v.(*armed)
			a.mu.Lock()
			if a.timer != nil {
				a.timer.Stop()
			}
			a.done = true
			a.mu.Unlock()
			s.armed.Delete(k)
		}
		return true
	})
	return nil
}

func (s *Service) flushRuns(set *programSet) {
	if set == nil {
		return
	}
	for id, p := range set.byID {
		if n := p.runs.Swap(0); n > 0 {
			err := s.App.DB.Model(&model.Scene{}).Where("id = ?", id).UpdateColumns(map[string]any{"runs": gorm.Expr("runs + ?", n), "last_at": time.Now()}).Error
			if err != nil {
				p.runs.Add(n)
				slog.Error("scene counters not saved", "err", err)
				return
			}
		}
	}
}

// timed starts scenes with a timer. It runs every second.
func (s *Service) timed(context.Context) error {
	now := time.Now()
	last := s.tick
	s.tick = now
	if last.IsZero() || now.Sub(last) > 2*time.Minute { // just started, or the clock was set
		return nil
	}
	set := s.programs.Load()
	if set == nil {
		return nil
	}
	for _, p := range set.byID {
		for _, t := range p.triggers {
			if t.Type != "timer" {
				continue
			}
			c, err := sys.CronParser.Parse(t.Cron)
			if err != nil || c.Next(last).After(now) {
				continue
			}
			s.launch(p, t.id, nil, Msg{"kind": "timer", "at": now.UnixMilli()}, "定时："+t.Cron, 0)
		}
	}
	return nil
}

func (s *Service) job(ctx context.Context, j *model.Job) (string, error) {
	var in struct {
		Scene int64 `json:"scene"`
	}
	if err := j.Params.To(&in); err != nil || in.Scene == 0 {
		return "", errors.New("任务参数里没有选场景")
	}
	if !s.RunScene(j.TenantID, in.Scene, nil, Msg{"kind": "timer", "at": time.Now().UnixMilli()}, "定时任务："+j.Name) {
		return "", errors.New("场景不存在、没有启用，或在静默时间内")
	}
	return "场景已开始执行", nil
}

// ───────────── tables and API ─────────────

func (s *Service) entities() {
	reload := func(old, row any) {
		if err := s.load(); err != nil {
			slog.Error("rules not loaded", "err", err)
		}
	}
	s.CRUD.Add(&crud.Entity{Name: "alert_rule", Label: "告警规则", Group: group, Model: &model.AlertRule{}, NoDept: true, Ops: "rcud", Commit: reload,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				return nil
			}
			r, err := compileRule(*row.(*model.AlertRule))
			if err != nil {
				return err
			}
			return s.checkRecipients(c, tx, r)
		}})
	s.CRUD.Add(&crud.Entity{Name: "alert", Label: "告警记录", Group: group, Model: &model.Alert{}, Ops: "rx",
		Filter: func(c *web.Ctx, q *gorm.DB) *gorm.DB {
			q = c.User.NarrowLog(q)
			if c.Q("active") == "1" {
				q = q.Where("status IN ?", []string{"open", "doing", "recovered"})
			}
			return q
		}})
	s.CRUD.Add(&crud.Entity{Name: "scene", Label: "场景联动", Group: group, Model: &model.Scene{}, NoDept: true, Ops: "rcud", Commit: reload,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				return nil // execution history follows the scene until permanent deletion
			}
			if x := row.(*model.Scene); x.Enabled { // a draft may be saved unfinished as long as it is off
				_, err := compileScene(s, *x)
				return err
			}
			return nil
		}})
	s.CRUD.Add(&crud.Entity{Name: "scene_log", Label: "场景记录", Group: group, Model: &model.SceneLog{}, NoDept: true, Ops: "rx"})
	s.App.Perm(group, "alert:handle", "处理告警")
	s.App.Perm(group, "scene:run", "手动执行场景")
	s.App.Handle("POST /api/alert/handle", "alert:handle", s.handleAlert)
	s.App.Handle("GET /api/alert/stats", "alert:read", s.alertStats)
	s.App.Handle("POST /api/scene/{id}/run", "scene:run", s.runNow)
	s.App.Handle("POST /api/scene/timer-preview", "scene:create|scene:update", s.timerPreview)
	s.App.Handle("POST /api/scene/try", "scene:create|scene:update", s.try)
}

func (s *Service) runNow(c *web.Ctx) (any, error) {
	v, err := s.CRUD.Load(c, "scene", c.ID(), false)
	if err != nil {
		return nil, err
	}
	x := v.(*model.Scene)
	if !x.Enabled {
		return nil, web.Bad("场景没有启用")
	}
	if !s.RunScene(x.TenantID, x.ID, nil, Msg{"kind": "manual", "user": c.User.Username, "at": time.Now().UnixMilli()}, "手动执行："+c.User.Name) {
		return nil, web.Err(409, "场景在静默时间内，稍后再试")
	}
	s.flushRuns(s.programs.Load()) // the person who pressed the button looks at the time of the last run
	return nil, c.Log(nil, "action", "scene", x.ID, "执行场景 "+x.Name, nil)
}

// try runs an unsaved scene with a made-up message. Nothing is sent, controlled or created.
func (s *Service) try(c *web.Ctx) (any, error) {
	var in struct {
		Scene  model.Scene    `json:"scene"`
		Device int64          `json:"device"`
		Msg    map[string]any `json:"msg"`
		From   string         `json:"from"` // trigger node, default the first
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Scene.TenantID = c.User.TenantID
	p, err := compileScene(s, in.Scene)
	if err != nil {
		return nil, err
	}
	m := Msg{"kind": "props", "at": time.Now().UnixMilli()}
	var d *core.Device
	if in.Device > 0 {
		if d, err = s.Core.ByID(in.Device); err != nil || !s.Core.CanSee(c.User, d) {
			return nil, web.ErrNotFound
		}
		m["device"] = d.Vars()
		props := map[string]any{}
		for k, v := range d.Reported() {
			props[k] = v.V
		}
		m["props"] = props
	}
	for k, v := range in.Msg {
		if k == "props" && m["props"] != nil {
			if x, ok := v.(map[string]any); ok {
				for a, b := range x {
					m.sub("props")[a] = b
				}
				continue
			}
		}
		m[k] = v
	}
	from := p.triggers[0]
	for _, t := range p.triggers {
		if t.id == in.From {
			from = t
		}
	}
	out := map[string]any{"start": true}
	if from.Type == "device" && len(from.Conds.Items) > 0 {
		e := &env{c: s.Core, tenant: c.User.TenantID, dev: d, msg: m, changed: m.sub("props"), now: time.Now()}
		hit, _, text := from.Conds.eval(e)
		out["start"], out["text"] = hit, c.T(text)
		if !hit {
			out["steps"], out["ok"] = []Step{}, true
			return out, nil
		}
	}
	steps, ok := s.execute(p, from.id, d, m, 0, true)
	if steps == nil {
		steps = []Step{}
	}
	out["steps"], out["ok"] = json.RawMessage(i18n.JSON(c.Lang, model.ToJSON(steps))), ok
	b, _ := json.Marshal(m)
	out["msg"] = json.RawMessage(b)
	return out, nil
}
