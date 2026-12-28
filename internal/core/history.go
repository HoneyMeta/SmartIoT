package core

import (
	"log/slog"
	"math"
	"sync"
	"time"

	"smartiot/internal/expr"
	"smartiot/internal/tsdb"
)

// tsWriter batches history points: a full batch or half a second, whichever comes first.
type tsWriter struct {
	c   *Core
	mu  sync.Mutex
	buf []tsdb.Point
	hit chan struct{}

	failed int // times in a row; only run uses it
}

const (
	tsBatch = 2000   // enough to write without waiting
	tsMost  = 10000  // in one go when the database is behind
	tsMax   = 500000 // points kept in memory while the database is unreachable
)

func (c *Core) Range(d *Device, ident string, from, to int64, desc bool, offset, limit int) ([]tsdb.Row, error) {
	return c.TS.Range(d.ID, ident, from, to, desc, offset, limit)
}

func (c *Core) Count(d *Device, ident string, from, to int64) (int64, error) {
	return c.TS.Count(d.ID, ident, from, to)
}

func (c *Core) Buckets(d *Device, ident string, from, to, step int64) ([]tsdb.Bucket, error) {
	return c.TS.Buckets(d.ID, ident, from, to, step)
}

func newTSWriter(c *Core) *tsWriter { return &tsWriter{c: c, hit: make(chan struct{}, 1)} }

func (w *tsWriter) add(d *Device, ident string, v any, ms int64) {
	p := tsdb.Point{Device: d.ID, Tenant: d.TenantID, Ident: ident, TS: ms}
	if f, ok := number(v); ok {
		p.Num = &f
	} else if b, ok := v.(bool); ok {
		f := 0.0
		if b {
			f = 1
		}
		p.Num = &f
	} else {
		s := scalar(v)
		p.Str = &s
	}
	w.mu.Lock()
	if len(w.buf) >= tsMax {
		w.buf = w.buf[tsMax/10:]
		slog.Error("history buffer is full, the oldest points are lost")
	}
	w.buf = append(w.buf, p)
	full := len(w.buf) >= tsBatch
	w.mu.Unlock()
	if full {
		select {
		case w.hit <- struct{}{}:
		default:
		}
	}
}

// number returns a value that every database can store as a number. No sensor measures values close to the limits of a float64: tiny ones become 0,
// huge ones are kept as text.
func number(v any) (float64, bool) {
	f, ok := v.(float64)
	if a := math.Abs(f); a < 1e-125 {
		f = 0
	} else if !(a < 1e125) {
		return 0, false
	}
	return f, ok
}

func (w *tsWriter) pending() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.buf) }

func (w *tsWriter) run() {
	defer w.c.wg.Done()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-w.c.ctx.Done():
			return
		case <-w.hit:
		case <-t.C:
		}
		for w.flush() {
		}
	}
}

// flush writes one batch and reports whether another full batch is waiting.
func (w *tsWriter) flush() bool {
	w.mu.Lock()
	n := min(len(w.buf), tsMost)
	if n == 0 {
		w.mu.Unlock()
		return false
	}
	l := append([]tsdb.Point(nil), w.buf[:n]...)
	w.mu.Unlock()
	if err := w.c.TS.Write(l); err != nil {
		if w.failed++; w.failed < 3 || !w.sift(l) {
			slog.Error("history not written, will retry", "points", n, "err", err)
			select {
			case <-w.c.ctx.Done():
			case <-time.After(time.Second):
			}
			return false
		}
	}
	w.failed = 0
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = w.buf[min(n, len(w.buf)):]
	if len(w.buf) == 0 {
		w.buf = nil // give the memory of a burst back
	}
	return len(w.buf) >= tsBatch
}

// sift writes a batch in parts and leaves out the points that the database does not take, so that one of them cannot hold up all the others. When it
// takes none at all, the fault lies with the database, and sift reports false.
func (w *tsWriter) sift(l []tsdb.Point) bool {
	var bad []tsdb.Point
	var why error
	good := 0
	todo := [][]tsdb.Point{l}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		err := w.c.TS.Write(x)
		switch {
		case err == nil:
			good += len(x)
		case len(x) > 1:
			todo = append(todo, x[len(x)/2:], x[:len(x)/2])
		default:
			bad, why = append(bad, x[0]), err
			if good == 0 && len(bad) >= 5 {
				return false
			}
		}
	}
	if good == 0 {
		return false
	}
	for i, p := range bad {
		if i == 5 {
			break
		}
		slog.Error("the history does not take this value, it is lost", "device", p.Device, "property", p.Ident, "time", time.UnixMilli(p.TS), "of", len(bad), "err", why)
	}
	return true
}

// formula is a computed property.
type formula struct {
	prop *Prop
	e    *expr.Expr
}

func newFormula(p *Prop) (*formula, error) {
	e, err := expr.Parse(p.Formula)
	if err != nil {
		return nil, err
	}
	return &formula{p, e}, nil
}

// eval computes the value when at least one input has just been reported and all inputs are known.
func (f *formula) eval(now map[string]any, all map[string]Value) (any, bool) {
	fresh := false
	for _, n := range f.e.Vars() {
		if _, ok := now[n]; ok {
			fresh = true
		}
	}
	if !fresh {
		return nil, false
	}
	v, err := f.e.Eval(func(n string) (any, bool) {
		if v, ok := now[n]; ok {
			return v, true
		}
		v, ok := all[n]
		return v.V, ok
	})
	return v, err == nil
}
