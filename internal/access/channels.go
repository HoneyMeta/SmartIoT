package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"smartiot/internal/core"
	"smartiot/internal/model"
	"smartiot/internal/poll"
	"smartiot/internal/safe"
	"smartiot/internal/secret"
	"smartiot/internal/web"
)

// ChanConf are the parameters of a channel. Every kind uses its part.
type ChanConf struct {
	// raw TCP / UDP and DTU listeners
	Frame    FrameConf    `json:"frame"`
	Register RegisterConf `json:"register"`
	Beat     BeatConf     `json:"beat"`
	Idle     int          `json:"idle"` // seconds without data until the connection counts as dead
	MaxConns int          `json:"maxConns"`
	Device   string       `json:"device"` // fixed device code: the connection always belongs to this device
	Queries  []Query      `json:"queries"`

	// field buses
	poll.Conf
}

// Channels runs the configured channels.
type Channels struct {
	g     *Gate
	mu    sync.Mutex
	run   map[int64]*runner
	poke  chan struct{}
	ctx   context.Context
	gen   atomic.Int64 // counts changes of devices, products and points
	owner sync.Map     // device id → *poll.Bus
	wg    sync.WaitGroup
}

type runner struct {
	cs     *Channels
	m      model.Channel
	conf   ChanConf
	stamp  string
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	state  string
	err    string
	conns  func() int
	saved  string
	bus    atomic.Pointer[poll.Bus]
}

func newChannels(g *Gate) *Channels {
	return &Channels{g: g, run: map[int64]*runner{}, poke: make(chan struct{}, 1)}
}

// Changed makes the platform look at the channels, devices and points again.
func (cs *Channels) Changed() { cs.g.Core.Bus.Publish("channels", nil) }

func (cs *Channels) wake() {
	cs.gen.Add(1)
	select {
	case cs.poke <- struct{}{}:
	default:
	}
}

func (cs *Channels) start(ctx context.Context) error {
	cs.ctx = ctx
	cs.g.Core.Bus.Subscribe("channels", func(string, []byte) { cs.wake() })
	cs.g.Core.Bus.Subscribe("cache", func(string, []byte) { cs.wake() })
	cs.wg.Add(1)
	go func() {
		defer cs.wg.Done()
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			cs.sync()
			select {
			case <-ctx.Done():
				return
			case <-cs.poke:
				time.Sleep(200 * time.Millisecond) // a batch of changes causes one pass
			case <-t.C:
			}
			cs.save()
		}
	}()
	return nil
}

func (cs *Channels) stop() {
	cs.wg.Wait()
	cs.mu.Lock()
	l := make([]*runner, 0, len(cs.run))
	for _, r := range cs.run {
		l = append(l, r)
	}
	cs.mu.Unlock()
	for _, r := range l {
		r.cancel()
	}
	for _, r := range l {
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
		}
	}
}

// sync starts, restarts and stops channels according to the database.
func (cs *Channels) sync() {
	var l []model.Channel
	if err := cs.g.App.DB.Where("enabled = ?", true).Find(&l).Error; err != nil {
		slog.Error("channels not read", "err", err)
		return
	}
	want := map[int64]model.Channel{}
	for _, m := range l {
		want[m.ID] = m
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for id, r := range cs.run {
		if m, ok := want[id]; !ok || stamp(m) != r.stamp {
			r.cancel()
			select {
			case <-r.done:
			case <-time.After(5 * time.Second):
			}
			delete(cs.run, id)
			if !ok {
				cs.g.App.DB.Model(&model.Channel{}).Where("id = ?", id).UpdateColumns(map[string]any{"state": "stopped", "error": "", "conns": 0})
			}
		}
	}
	for id, m := range want {
		if cs.run[id] == nil && cs.ctx.Err() == nil {
			cs.run[id] = cs.launch(m)
		}
	}
}

func stamp(m model.Channel) string {
	return fmt.Sprintf("%s|%s|%d|%s", m.Kind, m.Addr, m.ProductID, m.Config)
}

func (cs *Channels) launch(m model.Channel) *runner {
	ctx, cancel := context.WithCancel(cs.ctx)
	r := &runner{cs: cs, m: m, stamp: stamp(m), cancel: cancel, done: make(chan struct{}), state: "running", conns: func() int { return 0 }}
	go func() {
		defer close(r.done)
		wait := time.Second
		for ctx.Err() == nil {
			err := func() (err error) {
				defer safe.Error(&err, "channel", "channel", m.Name)
				return r.serve(ctx)
			}()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				r.fault(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
		}
	}()
	return r
}

func (r *runner) set(state, err string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != err && err != "" {
		slog.Warn("channel fault", "channel", r.m.Name, "err", err)
	}
	r.state, r.err = state, web.Cut(err, 480)
}

func (r *runner) setConnections(count func() int) { r.mu.Lock(); r.conns = count; r.mu.Unlock() }

func (r *runner) running()        { r.set("running", "") }
func (r *runner) fault(err error) { r.set("error", err.Error()) }

// save writes the state of the channels when it has changed.
func (cs *Channels) save() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for id, r := range cs.run {
		r.mu.Lock()
		set := map[string]any{"state": r.state, "error": r.err, "conns": r.conns()}
		r.mu.Unlock()
		if k := fmt.Sprint(set); k != r.saved {
			if cs.g.App.DB.Model(&model.Channel{}).Where("id = ?", id).UpdateColumns(set).Error == nil {
				r.saved = k
			}
		}
	}
}

func (r *runner) serve(ctx context.Context) error {
	r.conf = ChanConf{}
	if err := json.Unmarshal(or(secret.DecJSON(r.m.Config)), &r.conf); err != nil {
		return fmt.Errorf("通道参数格式不对：%w", err)
	}
	g := r.cs.g
	switch r.m.Kind {
	case "tcp_server", "udp_server", "tcp_client", "modbus_dtu", "modbus_tcp_server":
		s, err := newStream(g, r)
		if err != nil {
			return err
		}
		r.setConnections(func() int { return int(s.conn.Load()) })
		switch r.m.Kind {
		case "udp_server":
			return s.udp(ctx)
		case "tcp_client":
			return s.dial(ctx)
		}
		return s.listen(ctx)
	}
	return r.poll(ctx)
}

func or(b []byte) []byte {
	if len(b) == 0 {
		return []byte("{}")
	}
	return b
}

// ───────────── polled devices ─────────────

func (r *runner) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	return web.Dial(ctx, r.m.TenantID, network, addr)
}

// open connects a driver for the channel.
func (r *runner) open(ctx context.Context) (poll.Driver, error) {
	return poll.Open(ctx, r.m.Kind, r.m.Addr, r.conf.Conf, r.dial)
}

func (r *runner) poll(ctx context.Context) error {
	devices := func() ([]*core.Device, error) { return r.cs.devices("channel_id = ? AND enabled = ?", r.m.ID, true) }
	for ctx.Err() == nil {
		l, err := devices()
		if err != nil {
			return err
		}
		units, sig, err := r.cs.units(l, nil)
		if err != nil {
			return err
		}
		run, stop := context.WithCancel(ctx)
		n := len(units)
		r.setConnections(func() int { return n })
		ended := make(chan struct{})
		if n > 0 {
			b := r.cs.bus(units)
			b.Open = r.open
			b.State = func(err error) {
				if err != nil {
					r.fault(err)
				} else {
					r.running()
				}
			}
			for _, u := range units {
				r.cs.owner.Store(u.ID, b)
			}
			r.bus.Store(b)
			go func() { b.Run(run); close(ended) }()
		} else {
			r.set("running", "还没有设备选用这个通道，或设备没有采集点")
			close(ended)
		}
		r.cs.wait(run, nil, func() string {
			l, err := devices()
			if err != nil {
				return sig
			}
			_, x, _ := r.cs.units(l, nil)
			return x
		}, sig, 0)
		r.bus.Store(nil)
		stop()
		<-ended
		for _, u := range units {
			r.cs.owner.Delete(u.ID)
		}
	}
	return nil
}

// wait returns true when the set of devices or points has changed, false when the connection or ctx has ended.
func (cs *Channels) wait(ctx context.Context, line *poll.Line, sig func() string, was string, idle time.Duration) bool {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var done <-chan struct{}
	if line != nil {
		done = line.Done()
	}
	seen := cs.gen.Load()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-done:
			return false
		case <-t.C:
			if g := cs.gen.Load(); g != seen {
				seen = g
				if s := sig(); s != "" && s != was {
					return true
				}
			}
		}
	}
}

func (cs *Channels) devices(where string, args ...any) ([]*core.Device, error) {
	var ids []int64
	if err := cs.g.App.DB.Model(&model.Device{}).Where(where, args...).Order("id").Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	var out []*core.Device
	for _, id := range ids {
		if d, err := cs.g.Core.ByID(id); err == nil {
			out = append(out, d)
		}
	}
	return out, nil
}

// behind lists a DTU and its sub-devices.
func (cs *Channels) behind(gw *core.Device) ([]*core.Device, error) {
	l, err := cs.devices("gateway_id = ? AND enabled = ?", gw.ID, true)
	return append([]*core.Device{gw}, l...), err
}

// units builds the poll plan of the devices. The signature changes when the plan does.
func (cs *Channels) units(l []*core.Device, err error) ([]*poll.Unit, string, error) {
	if err != nil {
		return nil, "", err
	}
	var out []*poll.Unit
	for _, d := range l {
		var pts []model.PollPoint
		if err := cs.g.App.DB.Where("enabled = ? AND (device_id = ? OR (product_id = ? AND device_id = 0))", true, d.ID, d.P().ID).Order("id").Find(&pts).Error; err != nil {
			return nil, "", err
		}
		// A point of the device replaces the one of the product with the same name.
		own := map[string]bool{}
		for _, p := range pts {
			if p.DeviceID > 0 {
				own[p.Ident] = true
			}
		}
		u := &poll.Unit{ID: d.ID, Addr: d.SubAddr}
		for _, p := range pts {
			if p.DeviceID == 0 && own[p.Ident] {
				continue
			}
			u.Points = append(u.Points, point(&p))
		}
		if len(u.Points) > 0 {
			out = append(out, u)
		}
	}
	b, err := json.Marshal(out)
	return out, string(b), err
}

func point(p *model.PollPoint) *poll.Point {
	return &poll.Point{Ident: p.Ident, Addr: p.Addr, Type: p.DataType, Order: p.ByteOrder, Slave: p.Slave, Bit: p.Bit, Len: p.Len,
		Scale: p.Scale, Offset: p.Offset, Period: time.Duration(max(p.PeriodS, 1)) * time.Second, Write: p.Writable, OnChange: p.OnChange, Deadband: p.Deadband}
}

func (cs *Channels) bus(units []*poll.Unit) *poll.Bus {
	return &poll.Bus{Units: units,
		Emit: func(u *poll.Unit, props map[string]any) {
			if d, err := cs.g.Core.ByID(u.ID); err == nil {
				if d.TraceUntil() > 0 {
					b, _ := json.Marshal(props)
					cs.g.Core.Trace(d, "up", "poll", u.Addr, b, nil, nil)
				}
				if len(props) == 0 {
					cs.g.beat(d)
				} else {
					cs.g.Core.Submit(&core.Uplink{Dev: d, Kind: core.UpProps, Props: props})
				}
			}
		},
		Alive: func(u *poll.Unit, ok bool, err error) {
			d, e := cs.g.Core.ByID(u.ID)
			if e != nil {
				return
			}
			if !ok {
				why := "设备没有回复"
				if err != nil {
					why = err.Error()
				}
				cs.g.Core.Gone(d, web.Cut(why, 200))
			} else if err != nil {
				slog.Warn("some points cannot be read", "device", d.Code, "err", err)
			}
		}}
}

// send delivers commands to polled devices.
func (cs *Channels) send(ctx context.Context, d *core.Device, dl *core.Downlink) (bool, error) {
	v, ok := cs.owner.Load(d.ID)
	if !ok {
		return false, nil
	}
	if x, ok := v.(*poll.Bus); ok {
		err := writePoints(ctx, x, dl)
		if d.TraceUntil() > 0 {
			b, _ := json.Marshal(dl.Params)
			cs.g.Core.Trace(d, "down", "poll", dl.Ident, b, nil, err)
		}
		return true, err
	}
	return false, nil
}

// Test reads one point once, for the check button of the point table.
func (cs *Channels) Test(ctx context.Context, ch model.Channel, unit string, p model.PollPoint) (any, error) {
	var v any
	if err := cs.with(ctx, ch, func(d poll.Driver) (err error) { v, err = poll.Sample(ctx, d, unit, point(&p)); return err }); err != nil {
		return nil, err
	}
	return v, nil
}

// with calls f with a driver for the channel: the one in use when the channel runs, since every serial port allows one connection only.
func (cs *Channels) with(ctx context.Context, ch model.Channel, f func(poll.Driver) error) error {
	cs.mu.Lock()
	run := cs.run[ch.ID]
	cs.mu.Unlock()
	var err error
	if run != nil && run.stamp == stamp(ch) && run.bus.Load() != nil {
		err = run.bus.Load().Do(ctx, f)
	} else {
		r := &runner{cs: cs, m: ch}
		if err := json.Unmarshal(or(secret.DecJSON(ch.Config)), &r.conf); err != nil {
			return err
		}
		d, e := r.open(ctx)
		if e != nil {
			return web.Bad("通道连不上：%s", e.Error())
		}
		defer d.Close()
		err = f(d)
	}
	if err != nil {
		return web.Bad("读取失败：%s", err.Error())
	}
	return nil
}

// device finds a device of the tenant of the channel, or creates it when the default product allows that.
func (r *runner) device(code string) (*core.Device, error) {
	if !core.ValidCode(code) {
		return nil, core.ErrUnknownDevice
	}
	d, err := r.cs.g.Core.ByCode(code)
	if err == nil {
		if d.TenantID != r.m.TenantID || !d.Enabled() {
			return nil, core.ErrUnknownDevice
		}
		return d, nil
	}
	if !errors.Is(err, core.ErrUnknownDevice) || r.m.ProductID == 0 {
		return nil, err
	}
	p, err := r.cs.g.Core.Product(r.m.ProductID)
	if err != nil {
		return nil, err
	}
	if !p.AutoCreate {
		return nil, core.ErrUnknownDevice
	}
	return r.cs.g.Core.CreateDevice(p, r.m.TenantID, code, "", 0, "")
}
