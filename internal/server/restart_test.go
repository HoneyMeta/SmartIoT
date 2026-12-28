package server

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/tsdb"
)

// TestSecondStart starts a server again on a database that is in use. Nothing may be created or changed then, and a column or an index of a newer version
// is added without a loss.
func TestSecondStart(t *testing.T) {
	r := boot(t)
	p := r.product("st", "json", nil)
	id, k := r.device(p, "ST-1", nil)
	r.httpPost("ST-1", k, `{"temp":21.5}`)
	r.waitValue(id, "temp", 21.5)
	missing := func(g *gorm.DB) {
		t.Helper()
		l, err := db.Missing(g, model.All()...)
		if err != nil || len(l) > 0 {
			t.Fatalf("missing: %q %v", l, err)
		}
	}
	missing(r.s.App.DB)
	r.s.Stop()

	// An older version did not have these.
	d, err := db.Dialector(r.s.Conf.DB.Driver, r.s.Conf.DB.DSN)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gorm.Open(d, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	q := "DROP INDEX idx_iot_device_group_id"
	for _, q := range []string{q, "ALTER TABLE iot_device DROP COLUMN address"} {
		if err := g.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if c, err := g.DB(); err == nil {
		c.Close()
	}
	s, err := New(r.s.Conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	missing(s.App.DB)
	r.base = "http://" + s.Addr
	r.login("admin", "Test-1234")
	if x := r.row("device", id); x["code"] != "ST-1" {
		t.Fatal(x)
	}
	r.waitValue(id, "temp", 21.5)
	r.ok("PUT", fmt.Sprintf("/api/e/device/%d", id), obj{"address": "一号楼"})
	two, k := r.device(p, "ST-2", nil)
	r.fails(409, "POST", "/api/e/device", obj{"productId": p, "code": "ST-2", "name": "twice"})
	r.httpPost("ST-2", k, `{"temp":3}`)
	r.waitValue(two, "temp", 3)
}

// TestNumbers stores the numbers a device may send. One that a database cannot store would hold up those of all other devices.
func TestNumbers(t *testing.T) {
	r := boot(t)
	p := r.product("nu", "json", nil)
	r.ok("PUT", fmt.Sprintf("/api/product/%d/tsl", p), obj{"properties": []obj{{"id": "level", "name": "液位", "type": "float"}}})
	r.ok("POST", fmt.Sprintf("/api/product/%d/release", p), nil)
	id, k := r.device(p, "NU-1", nil)
	from := time.Now().Add(-time.Hour).Truncate(time.Second)
	want := map[int64]float64{}
	for i, x := range []struct {
		send string
		num  float64
	}{
		{"0", 0}, {"-0.0", 0}, {"0.1", 0.1}, {"-273.15", -273.15}, {"9007199254740993", 9007199254740992}, {"123456789012345678901234567890", 123456789012345678901234567890},
		{"1e-320", 0}, {"2.3e-308", 0}, {"1e-124", 1e-124}, {"-1e-120", -1e-120}, {"9.5e124", 9.5e124}, {"-1.5e100", -1.5e100},
		{"1e126", math.NaN()}, {"1e308", math.NaN()}, {"-1.7976931348623157e308", math.NaN()},
	} {
		ts := from.Add(time.Duration(i) * time.Second).UnixMilli()
		want[ts] = x.num
		r.httpPost("NU-1", k, fmt.Sprintf(`{"ts":%d,"props":{"level":%s}}`, ts, x.send))
	}
	var l []tsdb.Row
	until(t, "all points stored", func() bool {
		l, _ = r.s.Core.TS.Range(id, "level", from.UnixMilli(), time.Now().UnixMilli(), false, 0, 100)
		return len(l) == len(want)
	})
	for _, x := range l {
		w := want[x.TS]
		switch {
		case math.IsNaN(w) && (x.Num != nil || x.Str == nil || len(*x.Str) < 100):
			t.Errorf("a huge number is not kept as text: %v", x)
		case !math.IsNaN(w) && (x.Num == nil || math.Abs(*x.Num-w) > math.Abs(w)*1e-14):
			t.Errorf("%v is not stored as such: %v", w, x.Num)
		}
	}
}

// TestMixedPoints writes numbers, short and long texts together, the second time over the first.
func TestMixedPoints(t *testing.T) {
	r := boot(t)
	id, _ := r.device(r.product("mx", "json", nil), "MX-1", nil)
	s := r.s.Core.TS
	from := time.Now().Add(-time.Hour).UnixMilli() // stay inside the configured retention period
	long, empty := strings.Repeat("长", 1000), ""
	check := func(t *testing.T, ident string, nulls bool) {
		t.Helper()
		for _, add := range []float64{1, 2} {
			var points []tsdb.Point
			for i := range 40 {
				p := tsdb.Point{Device: id, Tenant: 1, Ident: ident, TS: from + int64(i)}
				n, short := float64(i)+add, fmt.Sprint(add)
				switch i % 4 {
				case 0:
					p.Num = &n
				case 1:
					p.Str = &short
				case 2:
					p.Str = &long
				case 3:
					if !nulls {
						p.Str = &empty
					}
				}
				points = append(points, p)
			}
			if err := s.Write(points); err != nil {
				t.Fatal(err)
			}
			n, err := s.Count(id, ident, from, from+1000)
			if err != nil || n != int64(len(points)) {
				t.Fatalf("write %v: count %d, want %d, err %v", add, n, len(points), err)
			}
			rows, err := s.Range(id, ident, from, from+1000, false, 0, 100)
			if err != nil || len(rows) != len(points) {
				t.Fatalf("write %v: got %d rows, want %d, err %v", add, len(rows), len(points), err)
			}
			for i, p := range points {
				x := rows[i]
				ok := x.TS == p.TS
				switch {
				case p.Num != nil:
					ok = ok && x.Str == nil && x.Num != nil && *x.Num == *p.Num
				case p.Str != nil:
					ok = ok && x.Num == nil && x.Str != nil && *x.Str == *p.Str
				default:
					ok = ok && x.Num == nil && x.Str == nil
				}
				if !ok {
					t.Fatalf("write %v: unexpected time, type or value at point %d", add, i)
				}
			}
		}
	}
	// A normal tsdb.Point always supplies either a number or a string, including "".
	t.Run("values", func(t *testing.T) { check(t, "x", false) })
	// Keep the original SQL batch regression, including rows with two NULL columns.
	t.Run("sqlNulls", func(t *testing.T) { check(t, "nullable", true) })
}
