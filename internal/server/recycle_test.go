package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"smartiot/internal/model"
)

func TestRecycle(t *testing.T) {
	r := boot(t)
	p := r.product("recover", "json", nil)
	script := r.add("script", obj{"productId": p, "name": "recycle-script", "kind": "codec", "code": ""})
	first, old := r.device(p, "BOX-1", nil)
	second, _ := r.device(p, "BOX-2", nil)
	note := r.add("poll_point", obj{"deviceId": first, "ident": "temp", "addr": "hr:0", "periodS": 2})
	general := r.add("poll_point", obj{"productId": p, "ident": "hum", "addr": "hr:1", "periodS": 3})
	role := r.add("role", obj{"name": "设备人员", "code": "binreader", "scope": "self", "enabled": true, "perms": []string{"device:read", "device:delete", "device:create"}})
	user, _ := viewer(r, "binreader", role)
	r.simulate(first, obj{"temp": 18})
	hist := fmt.Sprintf("/api/device/%d/history?ident=temp", first)
	until(t, "history flushed", func() bool { return num(r.ok("GET", hist, nil)["total"]) == 1 })
	e := func(kind string, id int64) string { return fmt.Sprintf("/api/e/%s/%d", kind, id) }
	bin := func(kind string, id int64) string { return fmt.Sprintf("/api/recycle/%s/%d", kind, id) }
	recover := func(kind string, id int64) { t.Helper(); r.ok("POST", bin(kind, id)+"/restore", nil) }
	r.fails(409, "DELETE", e("product", p), nil)
	if len(r.rows("/api/recycle/product")) != 0 {
		t.Fatal("failed deletion left an entry")
	}
	r.ok("POST", "/api/e/device/delete", obj{"ids": []int64{first, second}})
	r.fails(404, "GET", e("device", first), nil)
	r.fails(404, "GET", hist, nil)
	r.fails(404, "GET", e("poll_point", note), nil)
	if len(r.rows("/api/e/device")) != 0 || len(user.rows("/api/recycle/device")) != 0 {
		t.Fatal("retired row leaked")
	}
	user.fails(404, "POST", bin("device", first)+"/restore", nil)
	rows := r.rows("/api/recycle/device?q=BOX-1")
	if len(rows) != 1 || num(rows[0]["id"]) != first || num(rows[0]["links"].(obj)["points"]) != 1 {
		t.Fatal("bad relation inventory")
	}
	_, b := r.raw("GET", "/api/recycle/device", nil)
	if strings.Contains(string(b), old) || strings.Contains(string(b), "reported") || strings.Contains(string(b), "config") {
		t.Fatal("sensitive field in recycle bin")
	}
	r.ok("DELETE", e("product", p), nil)
	r.fails(404, "GET", e("script", script), nil)
	r.fails(400, "POST", bin("device", first)+"/restore", nil)
	recover("product", p)
	r.row("script", script)
	r.row("poll_point", general)
	r.fails(404, "GET", e("poll_point", note), nil)
	recover("device", first)
	r.fails(404, "GET", e("device", second), nil)
	r.row("poll_point", note)
	if row := r.row("device", first); row["code"] != "BOX-1" || row["enabled"] != false || num(r.ok("GET", hist, nil)["total"]) != 1 {
		t.Fatal("lost identity or history")
	}
	r.ok("PUT", e("device", first), obj{"enabled": true})
	if _, err := r.mqttTry("BOX-1", old); err == nil {
		t.Fatal("old credentials survived")
	}
	r.fails(404, "DELETE", bin("device", first), nil)
	r.ok("DELETE", bin("device", second), nil)
	r.fails(404, "POST", bin("device", second)+"/restore", nil)
	scene := r.add("scene", flow("手动测试", obj{"type": "trigger.manual"}, obj{"type": "log", "text": "ok"}))
	r.ok("DELETE", e("scene", scene), nil)
	r.fails(404, "GET", e("scene", scene), nil)
	recover("scene", scene)
	if r.row("scene", scene)["enabled"] != false {
		t.Fatal("restored scene started itself")
	}
}

// The daily clean-up empties the recycle bin of what has been there for too long.
func TestRecycleExpires(t *testing.T) {
	r := boot(t)
	p := r.product("expire", "json", nil)
	old, _ := r.device(p, "EXP-1", nil)
	fresh, _ := r.device(p, "EXP-2", nil)
	kept, _ := r.device(p, "EXP-3", nil)
	r.add("poll_point", obj{"deviceId": old, "ident": "temp", "addr": "hr:0", "periodS": 2})
	r.simulate(old, obj{"temp": 18})
	r.simulate(kept, obj{"temp": 19})
	history := func(id int64) (n int64) {
		r.s.App.DB.Model(&model.TSPoint{}).Where("device_id = ?", id).Count(&n)
		return
	}
	until(t, "history flushed", func() bool { return history(old) == 1 && history(kept) == 1 })
	r.ok("POST", "/api/e/device/delete", obj{"ids": []int64{old, fresh}})
	q := r.product("expire2", "json", nil)
	r.ok("DELETE", fmt.Sprintf("/api/e/product/%d", q), nil)
	age := func(m any, id int64, days int) {
		t.Helper()
		if err := r.s.App.DB.Unscoped().Model(m).Where("id = ?", id).UpdateColumn("retired_at", time.Now().AddDate(0, 0, -days)).Error; err != nil {
			t.Fatal(err)
		}
	}
	age(&model.Device{}, old, 31)
	age(&model.Device{}, fresh, 29)
	age(&model.Product{}, q, 31)
	job := r.add("job", obj{"name": "clean now", "kind": "clean", "cron": "0 3 1 1 *", "enabled": true})
	clean := func() { t.Helper(); r.ok("POST", fmt.Sprintf("/api/job/%d/run", job), nil) }

	r.ok("PUT", "/api/settings", obj{"keep_bin": "0"}) // 0 keeps everything
	clean()
	if n := len(r.rows("/api/recycle/device")); n != 2 {
		t.Fatalf("%d devices in the bin, although it is kept forever", n)
	}
	r.ok("PUT", "/api/settings", obj{"keep_bin": "30"})
	clean()
	if l := r.rows("/api/recycle/device"); len(l) != 1 || num(l[0]["id"]) != fresh {
		t.Fatalf("recycle bin: %v", l)
	}
	if n := len(r.rows("/api/recycle/product")); n != 0 {
		t.Fatalf("%d products are left in the bin", n)
	}
	var points int64
	r.s.App.DB.Unscoped().Model(&model.PollPoint{}).Where("device_id = ?", old).Count(&points)
	if points != 0 {
		t.Fatal("points of the removed device are left")
	}
	var waiting int64 // the values themselves go within the next minute
	r.s.App.DB.Model(&model.HistoryRemoval{}).Where("device_id = ?", old).Count(&waiting)
	if waiting+history(old) == 0 || waiting == 0 && history(old) > 0 {
		t.Fatal("nobody removes the history of the device")
	}
	if history(kept) != 1 || r.row("device", kept)["code"] != "EXP-3" {
		t.Fatal("a device that is in use was touched")
	}
	r.ok("POST", fmt.Sprintf("/api/recycle/device/%d/restore", fresh), nil)
}
