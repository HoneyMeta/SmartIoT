package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

// Request describes a command before it is checked.
type Request struct {
	Device   int64
	Kind     string // property | service | raw
	Ident    string
	Params   map[string]any // property: {id: value, …}; service: its input
	Source   string
	Username string
	TimeoutS int
	// Queue keeps a command for an offline device and sends it when the device is back.
	Queue bool
	Ref   string // number of the command in the system that asked for it
}

// SendFunc delivers a command without a live session: polled channels, gateways, external brokers.
// It returns false when it is not responsible for the device.
type SendFunc func(ctx context.Context, d *Device, cmd *Downlink) (handled bool, err error)

type commands struct {
	c       *Core
	senders []SendFunc
	seq     atomic.Uint32
	mu      sync.Mutex
	wait    map[string]chan *model.Command
	busy    sync.Map // ids being sent right now
}

var ErrOffline = errors.New("设备不在线")

func (m *commands) init(c *Core) { m.c, m.wait = c, map[string]chan *model.Command{} }

// AddSender registers a delivery path that does not use a device session.
func (c *Core) AddSender(f SendFunc) { c.cmds.senders = append(c.cmds.senders, f) }

func (m *commands) number() string {
	n := m.seq.Add(1) % 100000
	return time.Now().Format("060102150405.000")[:12] + fmt.Sprintf("%03d%05d", time.Now().Nanosecond()/1e6, n) + web.NewToken(2)
}

// Check validates a request against the thing model and fills in converted parameters.
func (c *Core) Check(d *Device, r *Request) error {
	t := d.P().TSL
	switch r.Kind {
	case "property":
		if len(r.Params) == 0 {
			return web.Bad("没有要设置的属性")
		}
		out := map[string]any{}
		for k, v := range r.Params {
			p := t.Prop(k)
			if p == nil {
				return web.Bad("物模型里没有属性 %s", k)
			}
			if !p.Write {
				return web.Bad("%s是只读的", p.Name)
			}
			x, err := p.Coerce(v, true)
			if err != nil {
				return err
			}
			out[k] = x
		}
		r.Params = out
		if len(out) == 1 {
			for k := range out {
				r.Ident = k
			}
		}
	case "service":
		s := t.Service(r.Ident)
		if s == nil {
			return web.Bad("物模型里没有功能 %s", r.Ident)
		}
		out, err := Args(s.Input, r.Params)
		if err != nil {
			return err
		}
		r.Params = out
	case "raw":
		if s, _ := r.Params["data"].(string); s == "" {
			return web.Bad("请填写%s", "原始报文")
		}
	default:
		return web.Bad("指令类型不对")
	}
	return nil
}

// Command checks, records and sends a command. It returns as soon as the command is on its way.
func (c *Core) Command(ctx context.Context, r Request) (*model.Command, error) {
	d, err := c.ByID(r.Device)
	if err != nil {
		return nil, err
	}
	if !d.Enabled() {
		return nil, web.Bad("设备已禁用")
	}
	if err := c.Check(d, &r); err != nil {
		return nil, err
	}
	if r.TimeoutS <= 0 {
		r.TimeoutS = d.SettingInt("timeout", 15)
	}
	now := time.Now()
	m := &model.Command{TenantID: d.TenantID, DeptID: d.DeptID, No: c.cmds.number(), DeviceID: d.ID, Kind: r.Kind, Ident: r.Ident, Params: model.ToJSON(r.Params),
		Status: "pending", Source: r.Source, Username: r.Username, TimeoutS: r.TimeoutS, Ref: web.Cut(r.Ref, 60), CreatedAt: now}
	if err := c.DB.Create(m).Error; err != nil {
		return nil, err
	}
	if r.Kind == "property" {
		d.mu.Lock()
		for k, v := range r.Params {
			d.desired[k] = Value{v, now.UnixMilli()}
		}
		d.dirty = true
		d.mu.Unlock()
	}
	c.stats.down.Add(1)
	c.cmds.deliver(d, m, r.Params, r.Queue || d.Pulls() || r.Kind == "property" && d.SettingStr("queue", "") == "true")
	return m, nil
}

// Pulls reports whether the device fetches its commands itself because nothing can be pushed to it.
func (d *Device) Pulls() bool { return d.P().Transport == "http" }

// Take hands out the commands that wait for a device and marks them as sent.
func (c *Core) Take(d *Device, limit int) ([]*Downlink, error) {
	var l []model.Command
	if err := c.DB.Where("device_id = ? AND status = ?", d.ID, "pending").Order("id").Limit(limit).Find(&l).Error; err != nil {
		return nil, err
	}
	var out []*Downlink
	for i := range l {
		dl := &Downlink{No: l[i].No, Dev: d, Kind: l[i].Kind, Ident: l[i].Ident, Params: map[string]any{}, At: l[i].CreatedAt}
		if l[i].Params.To(&dl.Params) != nil {
			continue
		}
		if c.cmds.sent(&l[i], dl, nil) {
			out = append(out, dl)
		}
	}
	return out, nil
}

// CommandWait sends a command and waits for the answer of the device, at most until its timeout.
func (c *Core) CommandWait(ctx context.Context, r Request) (*model.Command, error) {
	ch := make(chan *model.Command, 1)
	m, err := c.Command(ctx, r)
	if err != nil {
		return nil, err
	}
	c.cmds.mu.Lock()
	c.cmds.wait[m.No] = ch
	c.cmds.mu.Unlock()
	defer func() {
		c.cmds.mu.Lock()
		delete(c.cmds.wait, m.No)
		c.cmds.mu.Unlock()
	}()
	// The answer may have arrived before the channel was registered: look at the record as well.
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	end := time.After(time.Duration(m.TimeoutS+2) * time.Second)
	for {
		var x model.Command
		if err := c.DB.WithContext(ctx).First(&x, m.ID).Error; err != nil {
			return m, err
		}
		if x.Status != "pending" && x.Status != "sent" {
			return &x, nil
		}
		select {
		case x := <-ch:
			return x, nil
		case <-t.C:
		case <-end:
			if x.Status == "sent" {
				if err := c.expire(&x, time.Now()); err != nil {
					return &x, err
				}
				err := c.DB.First(&x, m.ID).Error
				return &x, err
			}
			return &x, nil
		case <-ctx.Done():
			return &x, ctx.Err()
		}
	}
}

// deliver sends through the live session or a sender.
func (m *commands) deliver(d *Device, x *model.Command, params map[string]any, queue bool) {
	if _, busy := m.busy.LoadOrStore(x.ID, true); busy {
		return // a device that just came back must not get the same command twice
	}
	go func() {
		defer m.busy.Delete(x.ID)
		ctx, cancel := context.WithTimeout(m.c.ctx, time.Duration(max(x.TimeoutS, 5))*time.Second)
		defer cancel()
		dl := &Downlink{No: x.No, Dev: d, Kind: x.Kind, Ident: x.Ident, Params: params, At: time.Now()}
		handled, err := m.send(ctx, d, dl)
		if !handled {
			err = ErrOffline
			if queue {
				// Stays pending; resync sends it when the device is back.
				return
			}
		}
		m.sent(x, dl, err)
	}()
}

func (m *commands) send(ctx context.Context, d *Device, dl *Downlink) (bool, error) {
	if s := d.SessionOf(); s != nil {
		return true, s.Send(ctx, dl)
	}
	for _, f := range m.senders {
		if ok, err := f(ctx, d, dl); ok {
			return true, err
		}
	}
	return false, nil
}

// sent records the result of a delivery. It returns false when somebody else has already handled the command.
func (m *commands) sent(x *model.Command, dl *Downlink, err error) bool {
	now := time.Now()
	set := map[string]any{"tries": x.Tries + 1, "sent_at": now}
	switch {
	case err != nil:
		set["status"], set["error"], set["done_at"] = "failed", web.Cut(err.Error(), 480), now
	case dl.Done:
		set["status"], set["done_at"], set["result"] = "ok", now, model.ToJSON(dl.Result)
	default:
		set["status"] = "sent"
	}
	// The answer can be faster than this write, so never overwrite a finished command.
	r := m.c.DB.Model(&model.Command{}).Where("id = ? AND status IN ?", x.ID, []string{"pending"}).Updates(set)
	if r.Error != nil {
		slog.Error("command state not saved", "no", x.No, "err", r.Error)
		return false
	}
	if r.RowsAffected > 0 && set["status"] != "sent" {
		m.finished(x.ID)
	}
	if err == nil && dl.Done && dl.Kind == "property" {
		// The transport confirmed the write itself, so the new values are what the device has now.
		m.c.Submit(&Uplink{Dev: dl.Dev, Kind: UpProps, Props: dl.Params})
	}
	return r.RowsAffected > 0
}

// reply closes the command that a device answered.
func (m *commands) reply(up *Uplink) {
	var x model.Command
	q := m.c.DB.Where("no = ? AND tenant_id = ?", up.No, up.Dev.TenantID)
	if up.No == "" {
		// Private protocols often answer without a number: take the oldest open command.
		q = m.c.DB.Where("device_id = ? AND status = ?", up.Dev.ID, "sent").Order("id")
	}
	if err := q.Limit(1).Find(&x).Error; err != nil || x.ID == 0 {
		return
	}
	if x.DeviceID != up.Dev.ID {
		// A gateway may answer for its sub-devices without naming them.
		if d, err := m.c.ByID(x.DeviceID); err != nil || d.GatewayID != up.Dev.ID {
			return
		}
	}
	st := "ok"
	if !up.OK {
		st = "failed"
	}
	// A late answer still counts, so a timed-out command may turn into a finished one.
	r := m.c.DB.Model(&model.Command{}).Where("id = ? AND status IN ?", x.ID, []string{"pending", "sent", "timeout"}).
		Updates(map[string]any{"status": st, "result": model.ToJSON(up.Data), "error": web.Cut(up.Err, 480), "done_at": time.Now()})
	if r.Error != nil {
		slog.Error("command reply not saved", "device", up.Dev.Code, "err", r.Error)
		return
	}
	if r.RowsAffected > 0 {
		m.finished(x.ID)
	}
}

func (m *commands) finished(id int64) {
	var x model.Command
	if err := m.c.DB.First(&x, id).Error; err != nil {
		return
	}
	m.mu.Lock()
	ch := m.wait[x.No]
	m.mu.Unlock()
	if ch != nil {
		select {
		case ch <- &x:
		default:
		}
	}
	m.c.Hub.Push(x.TenantID, "command", x.DeviceID, x)
	for _, f := range m.c.notices {
		f("command", &x)
	}
}

// Expire marks commands that got no answer. The leader runs it every few seconds.
func (c *Core) Expire(ctx context.Context) error {
	var l []model.Command
	now := time.Now()
	if err := c.DB.WithContext(ctx).Where("status = ? AND sent_at < ?", "sent", now.Add(-5*time.Second)).Order("id").Limit(500).Find(&l).Error; err != nil {
		return err
	}
	for _, x := range l {
		if x.SentAt == nil || now.Sub(*x.SentAt) < time.Duration(x.TimeoutS)*time.Second {
			continue
		}
		if err := c.expire(&x, now); err != nil {
			return err
		}
	}
	// Queued commands wait at most 7 days.
	return c.DB.Model(&model.Command{}).Where("status = ? AND created_at < ?", "pending", now.AddDate(0, 0, -7)).
		Updates(map[string]any{"status": "timeout", "error": "设备一直没有上线", "done_at": now}).Error
}

func (c *Core) expire(x *model.Command, now time.Time) error {
	r := c.DB.Model(&model.Command{}).Where("id = ? AND status = ?", x.ID, "sent").Updates(map[string]any{"status": "timeout", "error": "设备没有回复", "done_at": now})
	if r.Error == nil && r.RowsAffected > 0 {
		c.cmds.finished(x.ID)
	}
	return r.Error
}

// resync sends what was queued while the device was offline.
func (c *Core) resync(d *Device) {
	select {
	case <-time.After(1500 * time.Millisecond): // let the device finish its subscriptions first
	case <-c.ctx.Done():
		return
	}
	var l []model.Command
	if err := c.DB.Where("device_id = ? AND status = ?", d.ID, "pending").Order("id").Limit(100).Find(&l).Error; err != nil {
		slog.Error("queued commands not read", "device", d.Code, "err", err)
		return
	}
	for i := range l {
		params := map[string]any{}
		if err := l[i].Params.To(&params); err != nil {
			continue
		}
		c.cmds.deliver(d, &l[i], params, true)
	}
}

// A driver may also report the same values as device properties or metadata.
// The asynchronous uplink cleaner mutates maps and slices, including nested ones.
func replyValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return replyMap(x)
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = replyValue(item)
		}
		return out
	}
	return v
}
func replyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = replyValue(v)
	}
	return out
}

// Reply submits the answer of a device to a command.
func (c *Core) Reply(d *Device, no string, ok bool, data map[string]any, msg string) {
	c.Submit(&Uplink{Dev: d, Kind: UpReply, No: no, OK: ok, Data: replyMap(data), Err: msg})
}
