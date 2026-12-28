// Package tsdb stores the property history.
package tsdb

import (
	"time"

	"gorm.io/gorm"

	"smartiot/internal/conf"
)

// Point is one value. Exactly one of Num and Str is set.
type Point struct {
	Device int64
	Tenant int64
	Ident  string
	TS     int64 // unix milliseconds
	Num    *float64
	Str    *string
}

// Row is one history entry of a query.
type Row struct {
	TS  int64    `json:"t"`
	Num *float64 `json:"n,omitempty"`
	Str *string  `json:"s,omitempty"`
}

// Bucket is an aggregate over a time slice.
type Bucket struct {
	TS    int64   `json:"t"`
	Avg   float64 `json:"avg"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Sum   float64 `json:"sum"`
	First float64 `json:"first"`
	Last  float64 `json:"last"`
	Count int64   `json:"count"`
}

type Store interface {
	Name() string
	// Write stores points. Writing the same device, property and time again keeps one value.
	Write(l []Point) error
	// Range returns raw values in time order, newest first when desc.
	Range(device int64, ident string, from, to int64, desc bool, offset, limit int) ([]Row, error)
	Count(device int64, ident string, from, to int64) (int64, error)
	// Buckets aggregates numeric values into slices of step milliseconds, aligned to local midnight.
	Buckets(device int64, ident string, from, to, step int64) ([]Bucket, error)
	// Clean removes data older than the given time.
	Clean(before int64) (int64, error)
	DropDevice(device int64) error
	Close() error
}

// Open returns the store. The history lies in the database of the platform; another store only has to fulfil the interface.
func Open(_ *conf.Config, db *gorm.DB) (Store, error) { return newSQL(db) }

// align returns the start of the slice that ts belongs to. Slices of a day or less start at local midnight.
func align(ts, step int64) int64 {
	_, off := time.UnixMilli(ts).Zone()
	o := int64(off) * 1000
	x := ts + o
	return x - mod(x, step) - o
}

func mod(a, b int64) int64 {
	m := a % b
	if m < 0 {
		m += b
	}
	return m
}

func offset() int64 {
	_, o := time.Now().Zone()
	return int64(o) * 1000
}

// dedupe keeps the last value of each device, property and time: some databases reject duplicates inside one statement.
func dedupe(l []Point) []Point {
	type key struct {
		d  int64
		i  string
		ts int64
	}
	seen := make(map[key]int, len(l))
	out := l[:0:0]
	for _, p := range l {
		k := key{p.Device, p.Ident, p.TS}
		if i, ok := seen[k]; ok {
			out[i] = p
			continue
		}
		seen[k] = len(out)
		out = append(out, p)
	}
	return out
}

// AutoStep picks a step in milliseconds that gives about 300 points.
func AutoStep(ms int64) int64 {
	for _, s := range []int64{1, 5, 10, 30, 60, 300, 600, 1800, 3600, 3 * 3600, 6 * 3600, 86400} {
		if ms/(s*1000) <= 400 {
			return s * 1000
		}
	}
	return 7 * 86400 * 1000
}
