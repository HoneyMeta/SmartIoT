package web

import (
	"sort"
	"sync"
	"time"
)

// Only literal route patterns registered by the server can be dimensions.
// Never retain request paths, bodies, headers, SQL, identities or error text.
const windowMinutes = 10

type activity struct {
	mu      sync.Mutex
	buckets [windowMinutes]minute
}
type minute struct {
	stamp   int64
	entries map[string]*RouteSummary
}

type RouteSummary struct {
	Pattern   string  `json:"pattern"`
	Calls     int64   `json:"calls"`
	Slow      int64   `json:"slow"`
	Failures  int64   `json:"failures"`
	MaxMS     int64   `json:"maxMs"`
	AvgMS     float64 `json:"avgMs"`
	LastIssue int64   `json:"lastIssue"`
	elapsed   time.Duration
}

func (m *activity) observe(pattern string, start, end time.Time, status int) {
	if status == 0 || end.Before(start) {
		return
	}
	took := end.Sub(start)
	stamp := end.Unix() / 60
	m.mu.Lock()
	defer m.mu.Unlock()
	b := &m.buckets[stamp%windowMinutes]
	if b.stamp > stamp {
		return
	}
	if b.stamp != stamp || b.entries == nil {
		*b = minute{stamp, map[string]*RouteSummary{}}
	}
	e := b.entries[pattern]
	if e == nil {
		e = &RouteSummary{Pattern: pattern}
		b.entries[pattern] = e
	}
	e.Calls++
	e.elapsed += took
	if took >= time.Second {
		e.Slow++
	}
	if status >= 500 {
		e.Failures++
	}
	if status >= 500 || took >= time.Second {
		e.LastIssue = max(e.LastIssue, end.UnixMilli())
	}
	e.MaxMS = max(e.MaxMS, took.Milliseconds())
}

// Activity returns the slowest or failing routes in this node's current window.
func (a *App) Activity(now time.Time) map[string]any {
	stamp := now.Unix() / 60
	totals := map[string]*RouteSummary{}
	a.activity.mu.Lock()
	for _, b := range a.activity.buckets {
		if b.stamp <= stamp-windowMinutes || b.stamp > stamp {
			continue
		}
		for name, r := range b.entries {
			t := totals[name]
			if t == nil {
				t = &RouteSummary{Pattern: name}
				totals[name] = t
			}
			t.Calls += r.Calls
			t.Slow += r.Slow
			t.Failures += r.Failures
			t.MaxMS = max(t.MaxMS, r.MaxMS)
			t.LastIssue = max(t.LastIssue, r.LastIssue)
			t.elapsed += r.elapsed
		}
	}
	a.activity.mu.Unlock()
	var calls, slow, failures int64
	issues := []RouteSummary{}
	for _, e := range totals {
		calls += e.Calls
		slow += e.Slow
		failures += e.Failures
		if e.LastIssue != 0 {
			e.AvgMS = float64(e.elapsed.Microseconds()/e.Calls) / 1000
			issues = append(issues, *e)
		}
	}
	sort.Slice(issues, func(i, j int) bool {
		x, y := issues[i], issues[j]
		if x.Failures != y.Failures {
			return x.Failures > y.Failures
		}
		if x.Slow != y.Slow {
			return x.Slow > y.Slow
		}
		if x.MaxMS != y.MaxMS {
			return x.MaxMS > y.MaxMS
		}
		return x.Pattern < y.Pattern
	})
	return map[string]any{"calls": calls, "slow": slow, "failures": failures, "minutes": windowMinutes, "routes": issues[:min(len(issues), 20)]}
}
