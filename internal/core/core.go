// Package core is the device runtime. Every protocol turns what it receives into an Uplink; the pipeline here checks it against the
// thing model, updates the shadow, stores the history and hands it to rules, alerts and web pages.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/codec"
	"smartiot/internal/model"
	"smartiot/internal/tsdb"
	"smartiot/internal/web"
)

// Message kinds of an Uplink.
const (
	UpProps  = "props"
	UpEvent  = "event"
	UpReply  = "reply"
	UpInfo   = "info"
	UpBeat   = "beat"    // heartbeat: only proves that the device is alive
	UpOnline = "online"  // produced by the core itself, never submitted
	UpGone   = "offline" // likewise
)

// Uplink is one decoded message from a device.
type Uplink struct {
	sessionEpoch uint64         // local connection generation when the driver queued the message
	Dev          *Device        `json:"-"`
	Kind         string         `json:"kind"`
	Props        map[string]any `json:"props,omitempty"`
	Event        string         `json:"event,omitempty"`
	Data         map[string]any `json:"data,omitempty"`
	No           string         `json:"no,omitempty"` // command number of a reply
	OK           bool           `json:"ok,omitempty"`
	Err          string         `json:"err,omitempty"`
	At           time.Time      `json:"at"`
	Old          bool           `json:"old,omitempty"` // buffered data sent later: history only, no shadow, no rules
}

// Product is the cached, parsed form of a product.
type Product struct {
	model.Product
	TSL    *TSL
	Conf   map[string]any
	Script *codec.Script
	Filter *codec.Script // changes or drops decoded messages before anything else sees them
	// ScriptErr explains why the active script cannot run.
	ScriptErr error
	formulas  []*formula
}

// Device is the runtime state of one device. Mu guards the shadow and the session.
type Device struct {
	ID        int64
	TenantID  int64
	DeptID    int64
	Code      string
	GatewayID int64
	SubAddr   string
	ChannelID int64
	Conf      map[string]any

	product atomic.Pointer[Product] // replaced as a whole when the product is edited

	mu           sync.Mutex
	name         string
	enabled      bool
	state        string
	reported     map[string]Value
	desired      map[string]Value
	lastSeen     time.Time
	dirty        bool // shadow or lastSeen not yet saved
	session      Session
	sessionEpoch atomic.Uint64
	persistState sync.Mutex // order state writes without holding the shadow lock during SQL
	secret       string
	rawUntil     atomic.Int64 // message log is on until then (unix seconds)
	createdB     string
	firmware     string
	lng, lat     float64
	node         string // the node that serves the device
}

// Value is one shadow entry.
type Value struct {
	V any   `json:"v"`
	T int64 `json:"t"` // unix milliseconds
}

// Session is the live connection of a device.
type Session interface {
	// Send encodes and delivers a command. It returns once the bytes are handed to the network.
	Send(ctx context.Context, cmd *Downlink) error
	Close(reason string)
	Remote() string
}

// Downlink is a command on its way to a device.
type Downlink struct {
	No     string         `json:"no"`
	Dev    *Device        `json:"-"`
	Kind   string         `json:"kind"` // property | service | raw | ota
	Ident  string         `json:"ident"`
	Params map[string]any `json:"params"`
	At     time.Time      `json:"at"`
	// Done is set by transports that know the result right away (Modbus write …).
	Done   bool           `json:"-"`
	Result map[string]any `json:"-"`
}

// P is the product of the device.
func (d *Device) P() *Product { return d.product.Load() }

func (d *Device) Name() string { d.mu.Lock(); defer d.mu.Unlock(); return d.name }
func (d *Device) State() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

// Seen is the time of the last sign of life.
func (d *Device) Seen() time.Time { d.mu.Lock(); defer d.mu.Unlock(); return d.lastSeen }
func (d *Device) Enabled() bool   { d.mu.Lock(); defer d.mu.Unlock(); return d.enabled }
func (d *Device) Secret() string  { d.mu.Lock(); defer d.mu.Unlock(); return d.secret }

func (d *Device) Firmware() string { d.mu.Lock(); defer d.mu.Unlock(); return d.firmware }

// Base carries tenant, department and creator, which data scopes and files use.
func (d *Device) Base() *model.Base {
	return &model.Base{ID: d.ID, TenantID: d.TenantID, DeptID: d.DeptID, CreatedBy: d.createdB}
}

// Reported returns a copy of the current values.
func (d *Device) Reported() map[string]Value {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.reported)
}

func (d *Device) Desired() map[string]Value {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.desired)
}

// Get returns one current value.
func (d *Device) Get(id string) (any, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	v, ok := d.reported[id]
	return v.V, ok
}

// Setting reads an access parameter: the device's own value first, then the product's.
func (d *Device) Setting(k string) any {
	if v, ok := d.Conf[k]; ok && v != nil && v != "" {
		return v
	}
	return d.P().Conf[k]
}

func (d *Device) SettingStr(k, def string) string {
	if v := d.Setting(k); v != nil && v != "" {
		return scalar(v)
	}
	return def
}

func (d *Device) SettingInt(k string, def int) int {
	if f, ok := Num(d.Setting(k)); ok {
		return int(f)
	}
	return def
}

// Core owns the caches and the pipeline.
type Core struct {
	App  *web.App
	DB   *gorm.DB
	TS   tsdb.Store
	Bus  Bus
	Node string
	Hub  *Hub

	devMu    sync.RWMutex
	devs     map[int64]*Device
	codes    map[string]int64
	subs     map[int64]map[string]int64 // gateway id → sub address → device id
	prodMu   sync.RWMutex
	products map[int64]*Product
	keys     map[string]int64
	groups   sync.Map // group id → groupCache

	hooks   []func(up *Uplink, changed map[string]any)
	notices []func(kind string, v any)
	in      []chan *Uplink
	ts      *tsWriter
	cmds    commands

	stats   struct{ up, down, errs atomic.Int64 }
	started time.Time
	ctx     context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
}

var (
	ErrUnknownDevice = errors.New("unknown device")
	ErrDisabled      = errors.New("device is disabled")
)

const shards = 32

func New(app *web.App, ts tsdb.Store, bus Bus) *Core {
	c := &Core{App: app, DB: app.DB, TS: ts, Bus: bus, Node: app.Conf.Node, devs: map[int64]*Device{}, codes: map[string]int64{},
		subs: map[int64]map[string]int64{}, products: map[int64]*Product{}, keys: map[string]int64{}, started: time.Now()}
	c.ctx, c.stop = context.WithCancel(context.Background())
	c.Hub = newHub(c)
	c.ts = newTSWriter(c)
	c.cmds.init(c)
	return c
}

// OnUplink adds a consumer that runs after the shadow has been updated. changed holds the properties whose value is new.
// Consumers run on the pipeline goroutine of the device, in order; slow work belongs on their own goroutine.
func (c *Core) OnUplink(f func(up *Uplink, changed map[string]any)) { c.hooks = append(c.hooks, f) }

// AlertChanged tells the pages that an alert was raised, has recovered or was handled.
func (c *Core) AlertChanged(x model.Alert) {
	c.Hub.Push(x.TenantID, "alert", x.DeviceID, x)
	for _, f := range c.notices {
		f("alert", &x)
	}
}

// Start runs the pipeline.
func (c *Core) Start() error {
	if err := c.DB.Model(&model.Device{}).Where("state = ?", "online").Updates(map[string]any{"state": "offline", "state_at": time.Now()}).Error; err != nil {
		return err
	}
	c.in = make([]chan *Uplink, shards)
	for i := range c.in {
		ch := make(chan *Uplink, 2048)
		c.in[i] = ch
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			for up := range ch {
				c.process(up)
			}
		}()
	}
	c.wg.Add(3)
	go c.flushLoop()
	go c.offlineLoop()
	go c.ts.run()
	c.Bus.Subscribe("push.>", c.Hub.fromBus)
	c.Bus.Subscribe("trace", c.traceMsg)
	return nil
}

// Stop drains the pipeline and saves what is still in memory.
func (c *Core) Stop() {
	c.stop()
	for _, ch := range c.in {
		close(ch)
	}
	c.wg.Wait()
	c.flushShadows()
	c.ts.flush()
}

func (c *Core) Stats() map[string]any {
	c.devMu.RLock()
	defer c.devMu.RUnlock()
	online := 0
	for _, d := range c.devs {
		if d.State() == "online" {
			online++
		}
	}
	pending, capacity, hottest := 0, 0, 0
	for _, q := range c.in {
		pending += len(q)
		capacity += cap(q)
		if cap(q) > 0 {
			hottest = max(hottest, 100*len(q)/cap(q))
		}
	}
	return map[string]any{"incoming": pending, "capacity": capacity, "hotPct": hottest, "tsCapacity": tsMax, "up": c.stats.up.Load(), "down": c.stats.down.Load(), "errors": c.stats.errs.Load(), "cached": len(c.devs), "online": online,
		"tsQueue": c.ts.pending()}
}

// Submit queues an uplink. Messages of one device keep their order.
func (c *Core) Submit(up *Uplink) {
	up.sessionEpoch = up.Dev.sessionEpoch.Load()
	if up.At.IsZero() {
		up.At = time.Now()
	}
	c.stats.up.Add(1)
	defer func() {
		// The channels close while the server stops; a message that arrives in that moment is dropped.
		if recover() != nil {
			c.stats.errs.Add(1)
		}
	}()
	c.in[uint64(up.Dev.ID)%shards] <- up
}

func (c *Core) process(up *Uplink) {
	defer func() {
		if x := recover(); x != nil {
			c.stats.errs.Add(1)
			slog.Error("message processing failed", "device", up.Dev.Code, "panic", fmt.Sprint(x))
		}
	}()
	d := up.Dev
	if !d.Enabled() {
		return
	}
	up.tidy()
	if up.Event = web.Cut(up.Event, 64); up.Kind == UpEvent && up.Event == "" {
		c.touch(d, up.At, up.sessionEpoch)
		return
	}
	if f := d.P().Filter; f != nil && (up.Kind == UpProps || up.Kind == UpEvent) && !up.filter(f) {
		c.touch(d, up.At, up.sessionEpoch)
		return
	}
	var changed map[string]any
	switch up.Kind {
	case UpProps:
		changed = c.applyProps(up)
		if up.Old || len(up.Props) == 0 {
			return
		}
	case UpEvent:
		if err := c.saveEvent(up); err != nil {
			slog.Error("event not saved", "device", d.Code, "err", err)
		}
	case UpReply:
		c.cmds.reply(up)
	case UpInfo:
		c.applyInfo(up)
	case UpBeat:
		c.touch(d, up.At, up.sessionEpoch)
		return
	}
	c.touch(d, up.At, up.sessionEpoch)
	for _, f := range c.hooks {
		f(up, changed)
	}
	c.Hub.device(up, changed)
}

// Vars describes the device to scripts, templates and other systems.
func (d *Device) Vars() map[string]any {
	return map[string]any{"id": d.ID, "code": d.Code, "name": d.Name(), "product": d.P().Key, "productName": d.P().Name}
}

// Vars is the message as rules and scripts see it.
func (up *Uplink) Vars() map[string]any {
	m := map[string]any{"kind": up.Kind, "device": up.Dev.Vars(), "at": up.At.UnixMilli()}
	if up.Props != nil {
		m["props"] = up.Props
	}
	if up.Event != "" {
		m["event"] = up.Event
	}
	if up.Data != nil {
		m["data"] = up.Data
	}
	return m
}

// filter runs the data script of the product. false means that the script dropped the message.
func (up *Uplink) filter(f *codec.Script) bool {
	v, err := f.Transform(up.Vars())
	if err != nil {
		slog.Warn("data script failed, message kept as it is", "device", up.Dev.Code, "err", err)
		return true
	}
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if up.Kind == UpProps {
		up.Props, _ = m["props"].(map[string]any)
		up.tidy()
		return len(up.Props) > 0
	}
	if e, ok := m["event"].(string); ok && e != "" {
		up.Event = e
	}
	up.Data, _ = m["data"].(map[string]any)
	up.tidy() // the script may have cut a text in the middle of a character
	up.Event = web.Cut(up.Event, 64)
	return true
}

func (c *Core) applyProps(up *Uplink) map[string]any {
	d := up.Dev
	t := d.P().TSL
	clean := make(map[string]any, len(up.Props))
	for k, v := range up.Props {
		p := t.Prop(k)
		if p == nil {
			continue // not in the thing model: ignored, visible in the raw message log
		}
		x, err := p.Coerce(v, false)
		if err != nil {
			c.stats.errs.Add(1)
			slog.Debug("value ignored", "device", d.Code, "prop", k, "value", v)
			continue
		}
		clean[k] = x
	}
	ms := up.At.UnixMilli()
	changed := map[string]any{}
	d.mu.Lock()
	if !up.Old {
		for _, f := range d.P().formulas {
			if v, ok := f.eval(clean, d.reported); ok {
				if x, err := f.prop.Coerce(v, false); err == nil {
					clean[f.prop.ID] = x
				}
			}
		}
		for k, v := range clean {
			old, had := d.reported[k]
			if had && old.T > ms {
				continue // an older message overtook this one
			}
			if !had || !same(old.V, v) {
				changed[k] = v
			}
			d.reported[k] = Value{v, ms}
			if want, ok := d.desired[k]; ok && same(want.V, v) {
				delete(d.desired, k)
			}
		}
		d.dirty = true
	}
	d.mu.Unlock()
	for k, v := range clean {
		if t.Prop(k).Keep() {
			c.ts.add(d, k, v, ms)
		}
	}
	up.Props = clean
	return changed
}

func same(a, b any) bool {
	if x, ok := Num(a); ok {
		if y, ok := Num(b); ok {
			return x == y
		}
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func (c *Core) saveEvent(up *Uplink) error {
	d := up.Dev
	e := model.DeviceEvent{TenantID: d.TenantID, DeptID: d.DeptID, DeviceID: d.ID, Ident: up.Event, Level: "info", Data: model.ToJSON(up.Data), CreatedAt: up.At}
	switch up.Kind {
	case UpOnline:
		e.Ident, e.Name = "$online", "设备上线"
	case UpGone:
		e.Ident, e.Name, e.Level = "$offline", "设备离线", "warn"
	default:
		if def := d.P().TSL.Event(up.Event); def != nil {
			e.Name, e.Level = def.Name, def.Level
		} else {
			e.Name = up.Event
		}
	}
	return c.DB.Create(&e).Error
}

// applyInfo stores what a device tells about itself: firmware version, SIM card, signal, position.
func (c *Core) applyInfo(up *Uplink) {
	set := map[string]any{}
	str := func(k, col string, n int) {
		if v, ok := up.Data[k]; ok && v != nil {
			set[col] = web.Cut(scalar(v), n)
		}
	}
	str("firmware", "firmware", 64)
	str("version", "firmware", 64)
	str("iccid", "iccid", 32)
	str("address", "address", 255)
	num := func(k, col string, lo, hi float64) {
		if f, ok := Num(up.Data[k]); ok && f >= lo && f <= hi {
			set[col] = f
		}
	}
	num("lng", "lng", -180, 180)
	num("lat", "lat", -90, 90)
	if a, ok := set["lng"].(float64); !ok || set["lat"] == nil || a == 0 && set["lat"] == 0.0 {
		delete(set, "lng")
		delete(set, "lat")
	}
	if f, ok := Num(up.Data["rssi"]); ok {
		set["rssi"] = int(f)
	}
	if _, ok := up.Data["version"]; !ok || len(up.Data) > 1 { // a version alone does not replace the other details
		set["summary"] = model.ToJSON(up.Data)
	}
	if len(set) == 0 {
		return
	}
	if err := c.DB.Model(&model.Device{}).Where("id = ? AND tenant_id = ?", up.Dev.ID, up.Dev.TenantID).Updates(set).Error; err != nil {
		slog.Error("device info not saved", "device", up.Dev.Code, "err", err)
		return
	}
	d := up.Dev
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := set["firmware"].(string); ok {
		d.firmware = v
	}
	if v, ok := set["lng"].(float64); ok {
		d.lng = v
	}
	if v, ok := set["lat"].(float64); ok {
		d.lat = v
	}
}

// touch records activity and switches an offline device to online.
func (c *Core) touch(d *Device, at time.Time, epoch uint64) {
	d.mu.Lock()
	// A final report may still be queued after the transport has closed.
	// Its values and replies count, but it cannot bring that connection back.
	if epoch != d.sessionEpoch.Load() {
		d.mu.Unlock()
		return
	}
	if at.After(d.lastSeen) {
		d.lastSeen = at
	}
	d.dirty = true
	was := d.state
	d.mu.Unlock()
	if was != "online" {
		c.transition(d, "online", "", epoch)
	}
}

func (c *Core) setState(d *Device, st, reason string) {
	c.transition(d, st, reason, d.sessionEpoch.Load())
}

func (c *Core) transition(d *Device, st, reason string, epoch uint64) {
	d.persistState.Lock()
	d.mu.Lock()
	if epoch != d.sessionEpoch.Load() || d.state == st {
		d.mu.Unlock()
		d.persistState.Unlock()
		return
	}
	was := d.state
	d.state = st
	if st == "online" {
		d.node = c.Node
	}
	remote := ""
	if d.session != nil {
		remote = d.session.Remote()
	}
	d.mu.Unlock()
	now := time.Now()
	set := map[string]any{"state": st, "state_at": now}
	if st == "online" {
		set["node"], set["last_seen"] = c.Node, now
		if remote != "" {
			set["ip"] = remote
		}
	}
	q := c.DB.Model(&model.Device{}).Where("id = ? AND tenant_id = ?", d.ID, d.TenantID)
	if err := q.Updates(set).Error; err != nil {
		slog.Error("device state not saved", "device", d.Code, "err", err)
	}
	if was == "never" && st == "online" {
		if err := c.DB.Model(&model.Device{}).Where("id = ? AND tenant_id = ? AND active_at IS NULL", d.ID, d.TenantID).Update("active_at", now).Error; err != nil {
			slog.Error("device state not saved", "device", d.Code, "err", err)
		}
	}
	d.persistState.Unlock()
	kind := UpOnline
	if st != "online" {
		kind = UpGone
	}
	if st == "online" || st == "offline" {
		up := &Uplink{Dev: d, Kind: kind, At: now}
		if reason != "" {
			up.Data = map[string]any{"reason": reason}
		}
		if err := c.saveEvent(up); err != nil {
			slog.Error("event not saved", "device", d.Code, "err", err)
		}
		for _, f := range c.hooks {
			f(up, nil)
		}
		c.Hub.device(up, nil)
	}
	if st == "online" {
		go c.resync(d)
	} else {
		c.offlineChildren(d)
	}
}

// offlineChildren takes the sub-devices of a gateway offline with it.
func (c *Core) offlineChildren(d *Device) {
	if d.P().NodeType != "gateway" {
		return
	}
	var ids []int64
	if err := c.DB.Model(&model.Device{}).Where("gateway_id = ? AND state = ?", d.ID, "online").Pluck("id", &ids).Error; err != nil {
		slog.Error("sub-devices not updated", "gateway", d.Code, "err", err)
		return
	}
	for _, id := range ids {
		if s, err := c.ByID(id); err == nil {
			c.setState(s, "offline", "网关离线")
		}
	}
}

// Attach makes s the live connection of the device; an older connection is closed.
func (c *Core) Attach(d *Device, s Session) {
	d.mu.Lock()
	old := d.session
	d.session = s
	epoch := d.sessionEpoch.Add(1)
	d.mu.Unlock()
	if old != nil && old != s {
		old.Close("replaced by a new connection")
	}
	c.touch(d, time.Now(), epoch)
}

// Detach ends the live connection, unless another one has replaced it already.
func (c *Core) Detach(d *Device, s Session, reason string) {
	d.mu.Lock()
	if d.session != s {
		d.mu.Unlock()
		return
	}
	d.session = nil
	epoch := d.sessionEpoch.Add(1)
	d.mu.Unlock()
	c.transition(d, "offline", reason, epoch)
}

// Gone takes a device without a session offline: the connection is known to have ended.
func (c *Core) Gone(d *Device, reason string) {
	d.mu.Lock()
	if d.session != nil {
		d.mu.Unlock()
		return
	}
	epoch := d.sessionEpoch.Add(1)
	d.mu.Unlock()
	c.transition(d, "offline", reason, epoch)
}

// SessionOf returns the live connection of the device on this node.
func (d *Device) SessionOf() Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.session
}

// flushLoop saves shadows in batches: a device that reports every second costs one write every few seconds.
func (c *Core) flushLoop() {
	defer c.wg.Done()
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
			c.flushShadows()
		}
	}
}

func (c *Core) flushShadows() {
	type item struct {
		d        *Device
		rep, des model.JSON
		seen     time.Time
	}
	var l []item
	c.devMu.RLock()
	for _, d := range c.devs {
		d.mu.Lock()
		if d.dirty {
			l = append(l, item{d, model.ToJSON(d.reported), model.ToJSON(d.desired), d.lastSeen})
			d.dirty = false
		}
		d.mu.Unlock()
	}
	c.devMu.RUnlock()
	for len(l) > 0 {
		n := min(len(l), 200)
		err := c.DB.Transaction(func(tx *gorm.DB) error {
			for _, x := range l[:n] {
				set := map[string]any{"reported": x.rep, "desired": x.des}
				if !x.seen.IsZero() {
					set["last_seen"] = x.seen
				}
				if err := tx.Model(&model.Device{}).Where("id = ? AND tenant_id = ?", x.d.ID, x.d.TenantID).UpdateColumns(set).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			slog.Error("shadows not saved, will retry", "err", err)
			for _, x := range l[:n] {
				x.d.mu.Lock()
				x.d.dirty = true
				x.d.mu.Unlock()
			}
		}
		l = l[n:]
	}
}

// offlineLoop finds devices without a live connection that have been silent for too long.
func (c *Core) offlineLoop() {
	defer c.wg.Done()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		var gone []*Device
		c.devMu.RLock()
		for _, d := range c.devs {
			d.mu.Lock()
			limit := time.Duration(max(d.P().OfflineS, 10)) * time.Second
			if d.state == "online" && d.session == nil && time.Since(d.lastSeen) > limit {
				gone = append(gone, d)
			}
			d.mu.Unlock()
		}
		c.devMu.RUnlock()
		for _, d := range gone {
			c.setState(d, "offline", "超时没有数据")
		}
	}
}

func (d *Device) servedBy(node string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.node == node && d.state == "online"
}
