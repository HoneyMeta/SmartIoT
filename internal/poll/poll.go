// Package poll reads and writes points of field devices in cycles. A Bus is one connection (a serial line, a PLC, a server) with the devices
// behind it; the protocols are Drivers. The server and the edge gateway use the same code.
package poll

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"smartiot/internal/safe"
)

// Point is one register, node or tag.
type Point struct {
	Ident    string        `json:"ident" yaml:"ident"`
	Addr     string        `json:"addr" yaml:"addr"`
	Type     string        `json:"type" yaml:"type"`   // bool int16 uint16 int32 uint32 int64 uint64 float32 float64 bcd16 bcd32 string
	Order    string        `json:"order" yaml:"order"` // ABCD CDAB BADC DCBA
	Slave    int           `json:"slave" yaml:"slave"` // overrides the address of the unit
	Bit      int           `json:"bit" yaml:"bit"`     // -1 = whole value
	Len      int           `json:"len" yaml:"len"`     // registers of a string
	Scale    float64       `json:"scale" yaml:"scale"`
	Offset   float64       `json:"offset" yaml:"offset"`
	Period   time.Duration `json:"period" yaml:"period"`
	Write    bool          `json:"write" yaml:"write"`
	OnChange bool          `json:"onChange" yaml:"onChange"`
	Deadband float64       `json:"deadband" yaml:"deadband"`

	next time.Time
	last any
	sent time.Time
}

// Unit is one device on the bus.
type Unit struct {
	ID     int64    `json:"id"`
	Addr   string   `json:"addr"` // slave number, meter number …
	Points []*Point `json:"points"`

	fails int
	skip  time.Time // a device that does not answer is asked less often, so that it does not slow the others down
	state int8      // 0 unknown, 1 answers, -1 silent
}

// Result is the raw value of one point: float64, bool or string.
type Result struct {
	Value any
	Err   error
}

// Driver speaks one protocol over one connection. The bus calls it from one goroutine.
type Driver interface {
	// Read returns one result per point. An error means that the connection itself is broken.
	Read(ctx context.Context, u *Unit, pts []*Point) ([]Result, error)
	Write(ctx context.Context, u *Unit, p *Point, v any) error
	Close() error
}

// ErrBroken wraps errors that make the connection unusable.
var ErrBroken = errors.New("connection broken")

// Broken marks an error as fatal for the connection.
func Broken(err error) error { return fmt.Errorf("%w: %w", ErrBroken, err) }

// Bus polls the units of one connection.
type Bus struct {
	Open  func(ctx context.Context) (Driver, error)
	Units []*Unit
	// Emit gets the values of a unit; at least once per period even without changes unless the point reports on change only.
	Emit func(u *Unit, props map[string]any)
	// State reports connection changes. err is nil when connected.
	State func(err error)
	// Alive reports that a unit answers (true) or has stopped answering.
	Alive func(u *Unit, ok bool, err error)

	mu     sync.Mutex
	writes chan *writeReq
	once   sync.Once
}

type writeReq struct {
	ctx  context.Context
	unit int64
	vals map[string]any
	do   func(Driver) error
	res  chan error
}

func (b *Bus) init() { b.once.Do(func() { b.writes = make(chan *writeReq, 32) }) }

// Write sets points of a unit and waits for the result.
func (b *Bus) Write(ctx context.Context, unit int64, vals map[string]any) error {
	return b.ask(&writeReq{ctx: ctx, unit: unit, vals: vals})
}

// Do calls f with the open connection, between two reads.
func (b *Bus) Do(ctx context.Context, f func(Driver) error) error {
	return b.ask(&writeReq{ctx: ctx, do: f})
}

func (b *Bus) ask(r *writeReq) error {
	b.init()
	r.res = make(chan error, 1)
	ctx := r.ctx
	select {
	case b.writes <- r:
	case <-ctx.Done():
		return errors.New("采集通道忙，指令没有发出")
	}
	select {
	case err := <-r.res:
		return err
	case <-ctx.Done():
		return errors.New("设备没有回复")
	}
}

const (
	maxFails = 3
	backoff  = 30 * time.Second
	refresh  = 5 * time.Minute // an unchanged on-change point is still sent this often
)

// Run connects and polls until ctx ends.
func (b *Bus) Run(ctx context.Context) {
	b.init()
	wait := time.Second
	for ctx.Err() == nil {
		d, err := b.Open(ctx)
		if err == nil {
			b.report(nil)
			t := time.Now()
			err = b.guarded(ctx, d)
			_ = d.Close()
			if time.Since(t) > time.Minute {
				wait = time.Second
			}
		}
		if ctx.Err() != nil {
			return
		}
		b.report(err)
		for _, u := range b.Units {
			b.alive(u, false, err)
		}
		if !b.idle(ctx, wait, err) {
			return
		}
		wait = min(wait*2, time.Minute)
	}
}

// guarded: an answer nobody expected ends this connection, not the program.
func (b *Bus) guarded(ctx context.Context, d Driver) (err error) {
	defer safe.Error(&err, "polling")
	return b.poll(ctx, d)
}

func (b *Bus) report(err error) {
	if b.State != nil {
		b.State(err)
	}
}

func (b *Bus) alive(u *Unit, ok bool, err error) {
	s := int8(1)
	if !ok {
		s = -1
	}
	if u.state != s && b.Alive != nil {
		b.Alive(u, ok, err)
	}
	u.state = s
}

// idle waits for the next connection attempt and refuses commands meanwhile.
func (b *Bus) idle(ctx context.Context, d time.Duration, why error) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		case w := <-b.writes:
			w.res <- fmt.Errorf("采集通道没有连上：%w", why)
		}
	}
}

func (b *Bus) poll(ctx context.Context, d Driver) error {
	now := time.Now()
	for _, u := range b.Units {
		u.fails, u.skip = 0, time.Time{}
		for _, p := range u.Points {
			p.next = now
		}
	}
	for {
		next := time.Now().Add(time.Second)
		for _, u := range b.Units {
			if err := b.pending(ctx, d); err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			n, err := b.unit(ctx, d, u)
			if err != nil {
				return err
			}
			if n.Before(next) {
				next = n
			}
		}
		t := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case w := <-b.writes:
			t.Stop()
			if err := b.write(d, w); err != nil {
				return err
			}
		case <-t.C:
		}
	}
}

// pending runs the commands that arrived while a unit was being read: they go before the next read.
func (b *Bus) pending(_ context.Context, d Driver) error {
	for {
		select {
		case w := <-b.writes:
			if err := b.write(d, w); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

// unit reads the due points of one device and returns when the next ones are due.
func (b *Bus) unit(ctx context.Context, d Driver, u *Unit) (next time.Time, err error) {
	now := time.Now()
	next = now.Add(time.Second)
	if now.Before(u.skip) {
		return u.skip, nil
	}
	var due []*Point
	for _, p := range u.Points {
		// Points that are due within the next 50 ms go into the same request.
		if p.next.Sub(now) < 50*time.Millisecond {
			due = append(due, p)
			step := max(p.Period, 100*time.Millisecond)
			if p.next = p.next.Add(step); p.next.Before(now) {
				p.next = now.Add(step)
			}
		}
		if p.next.Before(next) {
			next = p.next
		}
	}
	if len(due) == 0 {
		return next, nil
	}
	res, err := d.Read(ctx, u, due)
	if err != nil {
		return next, err
	}
	props, good, bad := map[string]any{}, 0, error(nil)
	for i, r := range res {
		if r.Err != nil {
			bad = fmt.Errorf("%s: %w", due[i].Ident, r.Err)
			continue
		}
		good++
		if v, ok := due[i].accept(r.Value, now); ok {
			props[due[i].Ident] = v
		}
	}
	if good == 0 {
		if u.fails++; u.fails >= maxFails {
			b.alive(u, false, bad)
			u.skip = time.Now().Add(backoff)
		}
		return next, nil
	}
	u.fails = 0
	b.alive(u, true, bad)
	if b.Emit != nil {
		b.Emit(u, props) // also when nothing changed: it shows that the device is alive
	}
	return next, nil
}

// accept scales a raw value and decides whether it is reported.
func (p *Point) accept(v any, now time.Time) (any, bool) {
	v = p.Convert(v)
	if p.OnChange && p.last != nil && now.Sub(p.sent) < refresh {
		a, x := p.last.(float64)
		c, y := v.(float64)
		if x && y && math.Abs(a-c) <= p.Deadband || !(x && y) && p.last == v {
			return nil, false
		}
	}
	p.last, p.sent = v, now
	return v, true
}

// kind is the type to decode: a single bit is taken from an unsigned register.
func (p *Point) kind() string {
	if p.Type == "bool" && p.Bit >= 0 {
		return "uint16"
	}
	return p.Type
}

// Convert applies bit selection, scale and offset.
func (p *Point) Convert(v any) any {
	f, ok := v.(float64)
	if !ok {
		return v
	}
	if p.Bit >= 0 && p.Bit < 64 && p.Type != "float32" && p.Type != "float64" {
		return uint64(int64(f))>>uint(p.Bit)&1 == 1
	}
	if p.Scale != 0 && p.Scale != 1 || p.Offset != 0 {
		s := p.Scale
		if s == 0 {
			s = 1
		}
		f = f*s + p.Offset
		// 0.1 * 253 is 25.3, not 25.300000000000004.
		f = math.Round(f*1e9) / 1e9
	}
	return f
}

// Invert turns a wanted value into the raw one.
func (p *Point) Invert(v any) (any, error) {
	if s, ok := v.(string); ok && p.Type == "string" {
		return s, nil
	}
	f, ok := num(v)
	if !ok {
		return nil, fmt.Errorf("值不对：%v", v)
	}
	if p.Type == "bool" || p.Bit >= 0 {
		return f != 0, nil
	}
	s := p.Scale
	if s == 0 {
		s = 1
	}
	f = (f - p.Offset) / s
	if p.Type != "float32" && p.Type != "float64" {
		f = math.Round(f)
	}
	return f, nil
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		var f float64
		_, err := fmt.Sscan(x, &f)
		return f, err == nil
	}
	return 0, false
}

func (b *Bus) write(d Driver, w *writeReq) error {
	if w.ctx.Err() != nil {
		w.res <- w.ctx.Err()
		return nil
	}
	if w.do != nil {
		err := w.do(d)
		w.res <- err
		if errors.Is(err, ErrBroken) {
			return err
		}
		return nil
	}
	var u *Unit
	for _, x := range b.Units {
		if x.ID == w.unit {
			u = x
		}
	}
	if u == nil {
		w.res <- errors.New("设备不在这个通道上")
		return nil
	}
	ids := make([]string, 0, len(w.vals))
	for id := range w.vals {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		var p *Point
		for _, x := range u.Points {
			if x.Ident == id {
				p = x
			}
		}
		if p == nil {
			w.res <- fmt.Errorf("点表里没有 %s", id)
			return nil
		}
		if !p.Write {
			w.res <- fmt.Errorf("%s 不可写", id)
			return nil
		}
		v, err := p.Invert(w.vals[id])
		if err == nil {
			err = d.Write(w.ctx, u, p, v)
		}
		if err != nil {
			w.res <- err
			if errors.Is(err, ErrBroken) {
				return err
			}
			return nil
		}
		p.next = time.Now().Add(300 * time.Millisecond) // read back soon
	}
	w.res <- nil
	return nil
}
