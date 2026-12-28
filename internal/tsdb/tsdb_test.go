package tsdb

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"smartiot/internal/conf"
	"smartiot/internal/db"
)

// open gives the store to test, in a database in a file.
func open(t *testing.T) Store {
	t.Helper()
	c := conf.Default()
	c.DB.DSN = t.TempDir() + "/a.db"
	g, err := db.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(c, g)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(c, g) // a second start finds everything there already
	if err != nil {
		t.Fatal(err)
	}
	_ = again.Close()
	t.Cleanup(func() {
		_ = s.Close()
		if q, err := g.DB(); err == nil {
			_ = q.Close()
		}
	})
	return s
}

func num(d int64, ident string, ts int64, v float64) Point {
	return Point{Device: d, Tenant: 1, Ident: ident, TS: ts, Num: &v}
}

func text(d int64, ident string, ts int64, v string) Point {
	return Point{Device: d, Tenant: 1, Ident: ident, TS: ts, Str: &v}
}

func TestStore(t *testing.T) {
	s := open(t)
	t.Log(s.Name())
	dev := time.Now().UnixNano() / 1000 % 1e12 // other tests may have used the same server
	write := func(l ...Point) {
		t.Helper()
		if err := s.Write(l); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(ident string, from, to int64, desc bool, offset, limit int) string {
		t.Helper()
		l, err := s.Range(dev, ident, from, to, desc, offset, limit)
		if err != nil {
			t.Fatal(ident, err)
		}
		var b strings.Builder
		for _, r := range l {
			switch {
			case r.Num != nil && r.Str == nil:
				fmt.Fprintf(&b, "%d=%v ", r.TS-from, *r.Num)
			case r.Str != nil && r.Num == nil:
				fmt.Fprintf(&b, "%d=%q ", r.TS-from, *r.Str)
			default:
				t.Fatalf("%s: %+v", ident, r)
			}
		}
		return strings.TrimSpace(b.String())
	}
	count := func(ident string, from, to int64) int64 {
		t.Helper()
		n, err := s.Count(dev, ident, from, to)
		if err != nil {
			t.Fatal(ident, err)
		}
		return n
	}
	want := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s\n got %v\nwant %v", what, got, want)
		}
	}
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, -2).UnixMilli()
	const h = int64(3600_000)

	// Nothing is there yet.
	want("a property without values", rows("temp", day, day+24*h, false, 0, 10), "")
	want("its number", count("temp", day, day+24*h), 0)
	if l, err := s.Buckets(dev, "temp", day, day+24*h, h); err != nil || len(l) != 0 {
		t.Error("its slices:", l, err)
	}

	write(num(dev, "temp", day, 1), num(dev, "temp", day+1, 2.5), num(dev, "temp", day+h-1, -4), num(dev, "temp", day+h, 0), num(dev, "temp", day+5*h, 1e-7),
		num(dev, "Temp", day, 77), num(dev, "temp_2", day, 78), num(dev+1, "temp", day, 79),
		num(dev, "big", day, 123456789012345), num(dev, "big", day+1, -1.5e300),
		text(dev, "note", day, "plain"), text(dev, "note", day+1, ""), text(dev, "note", day+2, "a'b\"c\\d\n第二行,é😀=x y"), text(dev, "note", day+3, strings.Repeat("字", 1000)))
	want("values", rows("temp", day, day+24*h, false, 0, 10), "0=1 1=2.5 3599999=-4 3600000=0 18000000=1e-07")
	want("the ends belong to it", rows("temp", day+1, day+h, false, 0, 10), "0=2.5 3599998=-4 3599999=0")
	want("newest first", rows("temp", day, day+24*h, true, 1, 2), "3600000=0 3599999=-4")
	want("other property with capitals", rows("Temp", day, day+24*h, false, 0, 10), "0=77")
	want("other property", rows("temp_2", day, day+24*h, false, 0, 10), "0=78")
	want("large numbers", rows("big", day, day+24*h, false, 0, 10), "0=1.23456789012345e+14 1=-1.5e+300")
	want("texts", rows("note", day, day+2, false, 0, 10), `0="plain" 1="" 2="a'b\"c\\d\n第二行,é😀=x y"`)
	want("a long text", len([]rune(rows("note", day+3, day+3, false, 0, 10))), 1000+4)
	want("number of values", count("temp", day, day+24*h), 5)
	want("number of texts", count("note", day, day+24*h), 4)

	// The same time again replaces the value.
	write(num(dev, "temp", day+1, 3), num(dev, "temp", day+1, 3.5))
	want("replaced", rows("temp", day, day+h-1, false, 0, 10), "0=1 1=3.5 3599999=-4")

	// Slices of an hour and of a day begin at local midnight.
	b, err := s.Buckets(dev, "temp", day, day+24*h, h)
	if err != nil || len(b) != 3 {
		t.Fatal("slices of an hour:", b, err)
	}
	x := b[0]
	if x.TS != day || x.Count != 3 || x.Min != -4 || x.Max != 3.5 || x.Sum != 0.5 || math.Abs(x.Avg-0.5/3) > 1e-9 || x.First != 1 || x.Last != -4 || b[1].TS != day+h || b[2].TS != day+5*h {
		t.Errorf("slices of an hour: %+v", b)
	}
	write(num(dev, "temp", day+26*h, 10))
	b, err = s.Buckets(dev, "temp", day, day+48*h, 24*h)
	if err != nil || len(b) != 2 || b[0].TS != day || b[0].Count != 5 || b[1].TS != day+24*h || b[1].Count != 1 || b[1].Last != 10 {
		t.Errorf("slices of a day: %+v %v", b, err)
	}
	if b, err = s.Buckets(dev, "note", day, day+48*h, h); err != nil || len(b) != 0 {
		t.Errorf("slices of texts: %+v %v", b, err)
	}
	week := align(day, 7*24*h)
	if b, err = s.Buckets(dev, "temp", week, day+48*h, 7*24*h); err != nil || len(b) == 0 || (b[0].TS-week)%(7*24*h) != 0 {
		t.Errorf("slices of a week: %+v %v, begin %d", b, err, week)
	}

	// Many at once.
	var many []Point
	for i := range int64(7000) {
		many = append(many, num(dev, "many", day+i*1000, float64(i)))
	}
	write(many...)
	want("many", count("many", day, day+24*h), 7000)
	want("the last of them", rows("many", day, day+24*h, true, 0, 1), "6999000=6999")

	// Old values go away; one that is too old from the start does no harm.
	old := now.AddDate(0, 0, -300).UnixMilli()
	write(num(dev, "temp", old, 5), num(dev, "temp", now.AddDate(-20, 0, 0).UnixMilli(), 5), num(dev, "temp", day+27*h, 11))
	want("old value", rows("temp", old, old, false, 0, 10), "0=5")
	if _, err := s.Clean(now.AddDate(0, 0, -90).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for i := 0; count("temp", old, old) != 0; i++ {
		if i == 60 {
			t.Error("the old value is still there")
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	want("the others", count("temp", day, day+48*h), 7)

	if err := s.DropDevice(dev); err != nil {
		t.Fatal(err)
	}
	for i := 0; count("temp", day, day+48*h)+count("note", day, day+48*h) != 0; i++ {
		if i == 60 {
			t.Error("the values of a deleted device are still there")
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if n, err := s.Count(dev+1, "temp", day, day+24*h); err != nil || n != 1 {
		t.Error("the other device:", n, err)
	}
	if err := s.DropDevice(dev + 1); err != nil {
		t.Fatal(err)
	}
	if err := s.DropDevice(dev + 2); err != nil {
		t.Error("a device without values:", err)
	}
	if err := s.Write([]Point{num(dev, "temp", day, 4)}); err != nil || count("temp", day, day) != 1 {
		t.Error("a new value after that:", err)
	}
	_ = s.DropDevice(dev)
}
