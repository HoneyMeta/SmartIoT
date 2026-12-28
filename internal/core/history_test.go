package core

import (
	"errors"
	"testing"

	"smartiot/internal/tsdb"
)

// picky refuses some points, or everything while it is down.
type picky struct {
	tsdb.Store
	down  bool
	got   map[string]int
	tries int
}

func (p *picky) Write(l []tsdb.Point) error {
	p.tries++
	for _, x := range l {
		if p.down || x.TS < 0 {
			return errors.New("no")
		}
	}
	for _, x := range l {
		p.got[x.Ident]++
	}
	return nil
}

func TestOneBadPoint(t *testing.T) {
	s := &picky{got: map[string]int{}, down: true}
	w := &tsWriter{c: &Core{TS: s}}
	var l []tsdb.Point
	for i := range 1000 {
		p := tsdb.Point{Device: 1, Ident: "a", TS: int64(i)}
		if i == 13 || i == 700 {
			p.TS, p.Ident = -1, "bad"
		}
		l = append(l, p)
	}
	if w.sift(l) || s.tries > 30 {
		t.Fatal("a database that is down took the batch, or was asked too often:", s.tries)
	}
	s.down, s.tries = false, 0
	if !w.sift(l) || s.got["a"] != 998 || s.got["bad"] != 0 || s.tries > 60 {
		t.Fatal(s.got, s.tries)
	}
	if w.sift(l[13:14]) {
		t.Fatal("one bad point alone looks like a database that is down, and has to wait for another one")
	}
}
