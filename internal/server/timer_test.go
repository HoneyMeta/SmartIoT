package server

import (
	"testing"
	"time"
)

func TestTimerPreview(t *testing.T) {
	r := boot(t)
	const path = "/api/scene/timer-preview"
	for _, spec := range []string{"not a timer", "61 25 * * *", "0 12 31 2 *", "TZ=bad", ""} {
		r.fails(400, "POST", path, obj{"cron": spec})
	}
	x := r.ok("POST", path, obj{"cron": "  0   8 1 * * "})
	l := x["times"].([]any)
	if len(l) != 3 || x["cron"] != "0 8 1 * *" {
		t.Fatal("bad preview")
	}
	var last time.Time
	for _, y := range l {
		when, err := time.Parse("2006-01-02 15:04:05 -07:00", y.(string))
		if err != nil || when.Day() != 1 || when.Hour() != 8 || !when.After(last) {
			t.Fatal("bad monthly schedule")
		}
		last = when
	}
	if len(r.rows("/api/e/scene")) != 0 {
		t.Fatal("preview created a scene")
	}
}
