package server

import (
	"fmt"
	"testing"
	"time"

	"smartiot/internal/model"
)

func TestAlertRecipientsAndLimit(t *testing.T) {
	r := boot(t)
	g := r.s.App.DB
	p := r.product("recipients", "json", nil)
	a, _ := r.device(p, "ROUTE_A", nil)
	b, _ := r.device(p, "ROUTE_B", nil)
	admin := num(r.rows("/api/e/user?f.username=admin")[0]["id"])
	second := model.User{Base: model.Base{TenantID: 1}, Username: "tech-route", Name: "值班员", Enabled: true}
	if err := g.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	route := func(id, user int64) obj { return obj{"deviceId": id, "users": []int64{user}} }
	input := obj{"name": "线路超温", "level": "warn", "productId": p, "enabled": true,
		"trigger": obj{"type": "prop", "items": []obj{{"prop": "temp", "op": ">", "value": 80}}},
		"users":   []int64{admin}, "repeatS": 60, "repeatLimit": 1}
	for _, bad := range [][]obj{{route(b, second.ID), route(b, admin)}, {route(b, 99445511)}, {route(99445511, second.ID)}} {
		input["deviceUsers"] = bad
		r.fails(400, "POST", "/api/e/alert_rule", input)
	}
	input["deviceUsers"] = []obj{route(b, second.ID)}
	rule := r.add("alert_rule", input)
	r.simulate(a, obj{"temp": 91})
	r.simulate(b, obj{"temp": 92})
	var alarms []model.Alert
	until(t, "both devices", func() bool {
		return g.Where("rule_id = ?", rule).Order("device_id").Find(&alarms).Error == nil && len(alarms) == 2
	})
	messages := func(id, user int64) int64 {
		var n int64
		if err := g.Model(&model.Message{}).Where("link = ? AND user_id = ?", fmt.Sprintf("/alerts?id=%d", id), user).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, x := range alarms {
		expected := admin
		if x.DeviceID == b {
			expected = second.ID
		}
		until(t, "first notice", func() bool { return messages(x.ID, expected) == 1 })
	}
	for range 2 {
		if err := g.Model(&model.Alert{}).Where("rule_id = ?", rule).UpdateColumn("notified_at", time.Now().Add(-time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		if err := r.s.Rule.WatchAlerts(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range alarms {
		want, other := admin, second.ID
		if x.DeviceID == b {
			want, other = other, want
		}
		if messages(x.ID, want) != 2 || messages(x.ID, other) != 0 {
			t.Fatalf("unexpected reminders for device %d: expected user %d received %d, other %d", x.DeviceID, want, messages(x.ID, want), messages(x.ID, other))
		}
	}
	r.simulate(b, obj{"temp": 50})
	until(t, "recovery message", func() bool { return messages(alarms[1].ID, second.ID) == 3 })
	r.simulate(b, obj{"temp": 90})
	until(t, "new cycle", func() bool { return messages(alarms[1].ID, second.ID) == 4 })
	var reopened model.Alert
	if err := g.First(&reopened, alarms[1].ID).Error; err != nil || reopened.RepeatCount != 0 || reopened.Count != 2 {
		t.Fatal(reopened.RepeatCount, reopened.Count, err)
	}
}

func TestAlertOpenLimit(t *testing.T) {
	r := boot(t)
	g := r.s.App.DB
	p := r.product("alert-open-limit", "json", nil)
	a, _ := r.device(p, "LIMIT-A", nil)
	b, _ := r.device(p, "LIMIT-B", nil)
	admin := num(r.rows("/api/e/user?f.username=admin")[0]["id"])
	body := obj{"productId": p, "name": "机组过热", "enabled": true, "level": "warn",
		"trigger": obj{"type": "prop", "items": []obj{{"prop": "temp", "op": ">", "value": 80}}},
		"repeatS": 3600, "repeatLimit": 1, "users": []int64{admin}, "upgradeS": 86400, "upUsers": []int64{admin}}
	for _, bad := range []int{-1, 1000001} {
		body["openLimit"] = bad
		r.fails(400, "POST", "/api/e/alert_rule", body)
	}
	body["openLimit"] = 2
	rule := r.add("alert_rule", body)
	r.simulate(a, obj{"temp": 90})
	r.simulate(b, obj{"temp": 93})
	var alerts []model.Alert
	until(t, "two unhandled alerts", func() bool {
		return g.Where("rule_id = ? AND status = ?", rule, "open").Order("device_id").Find(&alerts).Error == nil && len(alerts) == 2
	})
	notices := func(id int64) int64 {
		var n int64
		if err := g.Model(&model.Message{}).Where("user_id = ? AND link = ?", admin, fmt.Sprintf("/alerts?id=%d", id)).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	x, y := alerts[0].ID, alerts[1].ID
	until(t, "initial alerts still reach recipients", func() bool { return notices(x) == 1 && notices(y) == 1 })
	past := time.Now().Add(-48 * time.Hour)
	if err := g.Model(&model.Alert{}).Where("rule_id = ?", rule).UpdateColumns(map[string]any{"created_at": past, "notified_at": past}).Error; err != nil {
		t.Fatal(err)
	}
	run := func() {
		if err := r.s.Rule.WatchAlerts(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	for _, id := range []int64{x, y} {
		var row model.Alert
		if err := g.First(&row, id).Error; err != nil || !row.Upgraded || row.RepeatCount != 0 || notices(id) != 2 {
			t.Fatalf("expected escalation only for %d: %v", id, err)
		}
	}
	r.simulate(b, obj{"temp": 30})
	until(t, "recovery at threshold", func() bool { return notices(y) == 3 })
	run()
	run()
	if notices(x) != 3 || notices(y) != 3 {
		t.Fatal("only the remaining open alert should repeat once")
	}
}
