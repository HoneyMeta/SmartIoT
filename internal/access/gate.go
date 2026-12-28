// Package access connects devices: MQTT, HTTP, TCP, UDP and polled Modbus devices. It handles connections, sign-in and
// framing; everything that is decoded goes to the core as an uplink.
package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"smartiot/internal/codec"
	"smartiot/internal/core"
	"smartiot/internal/web"
)

// Gate is what all protocols share.
type Gate struct {
	Core *core.Core
	App  *web.App

	mqtt      *broker
	channels  *Channels
	apps      apps
	strangers strangers
}

func New(c *core.Core) *Gate {
	g := &Gate{Core: c, App: c.App}
	g.channels = newChannels(g)
	c.AddSender(g.channels.send) // before the gateway: a polled device may also be entered as a sub-device
	c.AddSender(g.viaGateway)
	c.OnUplink(g.forward)
	g.httpRoutes()
	return g
}

// Start opens the listeners.
func (g *Gate) Start(ctx context.Context) error {
	m := g.App.Conf.MQTT
	if m.Enabled {
		g.mqtt = newBroker(g)
		if err := g.mqtt.start(); err != nil {
			return fmt.Errorf("MQTT: %w", err)
		}
		go g.mqtt.watch(ctx)
	}
	return g.channels.start(ctx)
}

func (g *Gate) Stop() {
	g.channels.stop()
	if g.mqtt != nil {
		g.mqtt.stop()
	}
}

// Channels gives the API access to the channel manager.
func (g *Gate) Channels() *Channels { return g.channels }

// ───────────── from the device ─────────────

// oldAfter is the age from which a message counts as buffered data: it goes into the history without touching the current values.
const oldAfter = 10 * time.Minute

// From describes where a payload came from.
type From struct {
	Transport string
	Topic     string // MQTT topic or URL path
	Kind      string // property | event | reply | info | beat | sub | raw, taken from the topic; "" = the payload says it
	Remote    string
}

// Receive decodes a payload with the codec of the product and submits it. The returned bytes go back to the device.
func (g *Gate) Receive(d *core.Device, payload []byte, f From) (reply []byte, err error) {
	if !d.Enabled() {
		return nil, core.ErrDisabled
	}
	var msgs []codec.Message
	var logs any
	p := d.P()
	std := f.Kind != "" && f.Kind != "raw"
	switch {
	case std || p.Codec == "json" || p.Codec == "" && p.Script == nil:
		msgs, err = parseJSON(f.Kind, payload)
	case p.Codec == "raw":
		msgs = []codec.Message{{Kind: "props", Props: map[string]any{"raw": string(payload)}}}
	case p.ScriptErr != nil:
		err = fmt.Errorf("解析脚本不能用：%w", p.ScriptErr)
	case p.Script == nil:
		err = errors.New("产品还没有生效的解析脚本")
	default:
		var r *codec.Result
		r, err = p.Script.Decode(payload, g.scriptCtx(d, f))
		if r != nil {
			msgs, reply, logs = r.Messages, r.Reply, r.Logs
		}
	}
	if d.TraceUntil() > 0 {
		g.Core.Trace(d, "up", f.Transport, f.Topic, payload, map[string]any{"messages": msgs, "logs": logs}, err)
	}
	if err != nil {
		slog.Debug("payload not decoded", "device", d.Code, "transport", f.Transport, "err", err)
		// Something arrived, so the device is alive even if nobody understands it.
		g.beat(d)
		return reply, err
	}
	if len(msgs) == 0 {
		g.beat(d)
	}
	for i := range msgs {
		g.submit(d, &msgs[i])
	}
	return reply, nil
}

func (g *Gate) beat(d *core.Device) { g.Core.Submit(&core.Uplink{Dev: d, Kind: core.UpBeat}) }

func (g *Gate) scriptCtx(d *core.Device, f From) codec.Context {
	c := codec.Context{Device: d.Code, Addr: d.SubAddr, Topic: f.Topic, Remote: f.Remote, Props: map[string]any{}}
	for k, v := range d.Reported() {
		c.Props[k] = v.V
	}
	return c
}

// submit hands one decoded message to the core, for the device itself or one of its sub-devices.
func (g *Gate) submit(d *core.Device, m *codec.Message) {
	if m.Device != "" && m.Device != d.Code {
		s, err := g.sub(d, m.Device)
		if err != nil {
			slog.Debug("sub-device unknown", "gateway", d.Code, "sub", m.Device, "err", err)
			return
		}
		g.beat(d)
		d = s
	}
	up := &core.Uplink{Dev: d, Kind: m.Kind, Props: m.Props, Event: m.Event, Data: m.Data, No: m.No, OK: m.OK, Err: m.Msg}
	if m.TS > 0 {
		ts := m.TS
		if ts < 1e11 {
			ts *= 1000 // seconds
		}
		t, now := time.UnixMilli(ts), time.Now()
		if t.Before(now.Add(time.Hour)) && t.After(now.AddDate(-5, 0, 0)) { // a wrong device clock must not spoil the history
			up.At = t
			up.Old = m.Kind == "props" && now.Sub(t) > oldAfter
		}
	}
	g.Core.Submit(up)
}

// sub finds a sub-device of a gateway. Gateways whose product allows it register new sub-devices on first contact.
func (g *Gate) sub(gw *core.Device, addr string) (*core.Device, error) {
	s, err := g.Core.SubDevice(gw, addr)
	if err == nil || !errors.Is(err, core.ErrUnknownDevice) {
		return s, err
	}
	key := gw.SettingStr("subProduct", "")
	if key == "" {
		return nil, err
	}
	p, err := g.Core.ProductByKey(key)
	if err != nil {
		return nil, err
	}
	if !p.AutoCreate || p.TenantID != gw.TenantID && !p.Shared {
		return nil, core.ErrUnknownDevice
	}
	code := addr
	if gw.SettingStr("subPrefix", "true") == "true" {
		code = gw.Code + "-" + addr
	}
	return g.Core.CreateDevice(p, 0, code, "", gw.ID, addr)
}

// body is the platform's own JSON message. A plain object without any of the reserved names is taken as property values.
type body struct {
	Props   map[string]any
	Event   string
	Data    map[string]any
	Reply   string
	No      any
	OK      *bool
	Msg     string
	Info    map[string]any
	TS      int64
	Device  any
	Devices []any
}

// newBody takes the reserved names out of an object. encoding/json could do that, but it does not care about capitals: a property
// called "OK" or "Event" would be taken for the reserved name.
func newBody(all map[string]any) (*body, error) {
	x := &body{No: all["no"], Device: all["device"]}
	var err error
	is := func(k string, f func(v any) bool) {
		if v := all[k]; v != nil && !f(v) && err == nil {
			err = fmt.Errorf("%s 的类型不对", k)
		}
	}
	object := func(to *map[string]any) func(any) bool {
		return func(v any) (ok bool) { *to, ok = v.(map[string]any); return }
	}
	text := func(to *string) func(any) bool { return func(v any) (ok bool) { *to, ok = v.(string); return } }
	is("props", object(&x.Props))
	is("data", object(&x.Data))
	is("info", object(&x.Info))
	is("event", text(&x.Event))
	is("reply", text(&x.Reply))
	is("msg", text(&x.Msg))
	is("ok", func(v any) bool { b, ok := v.(bool); x.OK = &b; return ok })
	is("ts", func(v any) bool { f, ok := v.(float64); x.TS = int64(f); return ok && math.Abs(f) < 1<<53 })
	is("devices", func(v any) (ok bool) { x.Devices, ok = v.([]any); return })
	return x, err
}

var reserved = map[string]bool{"props": true, "event": true, "reply": true, "info": true, "beat": true, "devices": true, "data": true, "ts": true,
	"device": true, "no": true, "ok": true, "msg": true}

func parseJSON(kind string, payload []byte) ([]codec.Message, error) {
	b := bytes.TrimSpace(payload)
	if len(b) == 0 {
		return nil, nil
	}
	if b[0] == '[' {
		var l []json.RawMessage
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, err
		}
		if len(l) > 5000 {
			return nil, errors.New("一次最多 5000 条")
		}
		var out []codec.Message
		for _, x := range l {
			if t := bytes.TrimSpace(x); len(t) > 0 && t[0] == '[' {
				return nil, errors.New("数组里要是对象")
			}
			m, err := parseJSON(kind, x)
			if err != nil {
				return nil, err
			}
			out = append(out, m...)
		}
		return out, nil
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		if kind == "beat" {
			return []codec.Message{{Kind: "beat"}}, nil
		}
		return nil, fmt.Errorf("不是 JSON 对象：%w", err)
	}
	x, err := newBody(all)
	if err != nil {
		return nil, err
	}
	return x.messages(kind, all, 0)
}

func (x *body) messages(kind string, all map[string]any, depth int) ([]codec.Message, error) {
	base := codec.Message{TS: x.TS, No: str(x.No), OK: x.OK == nil || *x.OK, Msg: x.Msg, Device: str(x.Device)}
	rest := map[string]any{} // everything that is not a reserved name
	for k, v := range all {
		if !reserved[k] {
			rest[k] = v
		}
	}
	or := func(l ...map[string]any) map[string]any {
		for _, m := range l {
			if m != nil {
				return m
			}
		}
		return rest
	}
	one := func(kind string, f func(m *codec.Message)) codec.Message {
		m := base
		m.Kind = kind
		f(&m)
		return m
	}
	var out []codec.Message
	add := func(kind string, f func(m *codec.Message)) { out = append(out, one(kind, f)) }
	switch kind {
	case "property":
		if x.Props != nil || len(rest) > 0 || x.Data != nil {
			add("props", func(m *codec.Message) { m.Props = or(x.Props, x.Data) })
		}
	case "event":
		if x.Event == "" && len(x.Devices) == 0 {
			return nil, errors.New("缺少 event")
		}
		if x.Event != "" {
			add("event", func(m *codec.Message) { m.Event, m.Data = x.Event, or(x.Data) })
		}
	case "reply":
		add("reply", func(m *codec.Message) { m.Data = or(x.Data) })
	case "info":
		add("info", func(m *codec.Message) { m.Data = or(x.Info, x.Data) })
	case "beat":
		add("beat", func(*codec.Message) {})
	default:
		if x.Props != nil {
			add("props", func(m *codec.Message) { m.Props = x.Props })
		}
		if x.Event != "" {
			add("event", func(m *codec.Message) { m.Event, m.Data = x.Event, x.Data })
		}
		if x.Info != nil {
			add("info", func(m *codec.Message) { m.Data = x.Info })
		}
		if x.Reply != "" {
			add("reply", func(m *codec.Message) { m.No, m.Data = x.Reply, x.Data })
		}
		if len(out) == 0 && len(x.Devices) == 0 {
			if len(rest) > 0 {
				add("props", func(m *codec.Message) { m.Props = rest })
			} else {
				add("beat", func(*codec.Message) {})
			}
		}
	}
	if depth > 0 {
		return out, nil
	}
	for _, v := range x.Devices {
		a, ok := v.(map[string]any)
		if !ok {
			return nil, errors.New("devices 里要是对象")
		}
		s, err := newBody(a)
		if err != nil {
			return nil, err
		}
		if s.TS == 0 {
			s.TS = x.TS
		}
		k := kind
		if k == "sub" {
			k = ""
		}
		m, err := s.messages(k, a, 1)
		if err != nil {
			return nil, err
		}
		out = append(out, m...)
	}
	return out, nil
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// ───────────── to the device ─────────────

// Message is a command in the platform's own JSON format.
type Message struct {
	No     string         `json:"no"`
	Kind   string         `json:"kind"` // property | service
	ID     string         `json:"id,omitempty"`
	Device string         `json:"device,omitempty"` // sub-device address when sent through a gateway
	Props  map[string]any `json:"props,omitempty"`
	Params map[string]any `json:"params,omitempty"`
	TS     int64          `json:"ts"`
}

// Encode turns a command into the bytes for the device. through is the device that owns the connection.
func (g *Gate) Encode(through *core.Device, dl *core.Downlink) ([]byte, error) {
	d := dl.Dev
	if dl.Kind == "raw" {
		return rawBytes(dl.Params)
	}
	// The product whose device is spoken to knows the format; sub-devices without a script use the one of their gateway.
	p := d.P()
	if p.Script == nil && d != through {
		p = through.P()
	}
	if p.Codec != "json" && p.Codec != "" && p.Script.Has("encode") {
		b, _, err := p.Script.Encode(codec.Command{No: dl.No, Kind: dl.Kind, Ident: dl.Ident, Params: dl.Params, Device: d.Code, Addr: d.SubAddr},
			g.scriptCtx(d, From{}))
		return b, err
	}
	if p.Codec == "script" {
		return nil, errors.New("解析脚本里没有 encode 函数，不能下发指令")
	}
	m := Message{No: dl.No, Kind: dl.Kind, TS: dl.At.UnixMilli()}
	if d != through {
		if m.Device = d.SubAddr; m.Device == "" {
			m.Device = d.Code
		}
	}
	if dl.Kind == "property" {
		m.Props = dl.Params
	} else {
		m.ID, m.Params = dl.Ident, dl.Params
	}
	return json.Marshal(m)
}

// rawBytes reads the payload of a raw command: {"data": "...", "hex": true}.
func rawBytes(p map[string]any) ([]byte, error) {
	s, _ := p["data"].(string)
	if h, _ := p["hex"].(bool); h {
		return HexBytes(s)
	}
	return []byte(s), nil
}

// HexBytes reads hexadecimal text with optional spaces.
func HexBytes(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \n\r\t,", r) {
			return -1
		}
		return r
	}, s)
	if len(s)%2 != 0 {
		return nil, web.Bad("十六进制报文的位数要是偶数")
	}
	b := make([]byte, 0, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		n, err := strconv.ParseUint(s[i:i+2], 16, 8)
		if err != nil {
			return nil, web.Bad("十六进制报文里有不对的字符：%s", s[i:i+2])
		}
		b = append(b, byte(n))
	}
	return b, nil
}

// viaGateway sends the command of a sub-device through the connection of its gateway.
func (g *Gate) viaGateway(ctx context.Context, d *core.Device, dl *core.Downlink) (bool, error) {
	if d.GatewayID == 0 {
		return false, nil
	}
	gw, err := g.Core.ByID(d.GatewayID)
	if err != nil {
		return false, nil
	}
	s := gw.SessionOf()
	if s == nil {
		return false, nil
	}
	return true, s.Send(ctx, dl)
}
