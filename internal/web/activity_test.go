package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestActivityWindow(t *testing.T) {
	var a App
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	add := func(s string, ms int, st int, at time.Time) {
		a.activity.observe(s, at.Add(-time.Duration(ms)*time.Millisecond), at, st)
	}
	add("a", 20, 200, now)
	add("a", 1200, 200, now.Add(-time.Minute))
	add("a", 1100, 500, now)
	add("b", 12, 503, now)
	add("gone", 2000, 500, now.Add(-11*time.Minute))
	add("normal", 80, 200, now)
	d := a.Activity(now)
	list := d["routes"].([]RouteSummary)
	if d["calls"] != int64(5) || d["failures"] != int64(2) || d["slow"] != int64(2) || len(list) != 2 || list[0].Pattern != "a" || list[0].Calls != 3 || list[0].MaxMS != 1200 {
		t.Fatal("window counts", d)
	}
	if len(a.Activity(now.Add(10 * time.Minute))["routes"].([]RouteSummary)) != 0 {
		t.Fatal("expired calls retained")
	}
}
func TestActivityUsesTemplate(t *testing.T) {
	a := &App{Mux: http.NewServeMux()}
	a.Handle("GET /test/{sample}", Public, func(c *Ctx) (any, error) { return nil, Err(502, "暂时无法访问") })
	a.Mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/test/private-string?q=some-detail", nil))
	b, _ := json.Marshal(a.Activity(time.Now()))
	if strings.Contains(string(b), "private-string") || strings.Contains(string(b), "some-detail") || !strings.Contains(string(b), "{sample}") {
		t.Fatal("route dimensions")
	}
}
