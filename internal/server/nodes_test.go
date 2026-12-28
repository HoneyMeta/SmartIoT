package server

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// flow makes a scene out of nodes that follow each other; every node is type + settings.
func flow(name string, trigger obj, nodes ...obj) obj {
	g := []obj{{"id": "t", "type": trigger["type"], "data": trigger}}
	edges, last := []obj{}, "t"
	for i, n := range nodes {
		id := fmt.Sprintf("n%d", i+1)
		port, _ := n["after"].(string)
		g = append(g, obj{"id": id, "type": n["type"], "data": n})
		edges = append(edges, obj{"from": last, "to": id, "port": port})
		last = id
	}
	return obj{"name": name, "mode": "flow", "enabled": true, "graph": obj{"nodes": g, "edges": edges}}
}

// runs waits for the n-th entry in the log of a scene and returns its steps by node.
func (c *client) runs(scene int64, n int) (ok bool, steps map[string]obj) {
	c.t.Helper()
	var l []obj
	until(c.t, fmt.Sprintf("run %d of scene %d", n, scene), func() bool {
		l = c.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d&sort=-id", scene))
		return len(l) >= n
	})
	steps = map[string]obj{}
	x, _ := l[0]["steps"].([]any)
	for _, s := range x {
		steps[fmt.Sprint(s.(obj)["node"])] = s.(obj)
	}
	return l[0]["ok"] == true, steps
}

func TestSceneNodes(t *testing.T) {
	r := boot(t)
	hook := newInbox(t)
	p := r.product("nd", "json", nil)
	a, _ := r.device(p, "ND-1", nil)
	b, _ := r.device(p, "ND-2", nil)
	uid := num(r.rows("/api/e/user?f.username=admin")[0]["id"])
	for _, v := range []float64{10, 20, 60} {
		r.simulate(b, obj{"temp": v})
		r.waitValue(b, "temp", v)
		time.Sleep(3 * time.Millisecond)
	}
	until(t, "three stored values", func() bool {
		return num(r.ok("GET", fmt.Sprintf("/api/device/%d/history?ident=temp", b), nil)["total"]) == 3
	})
	ch := r.add("notify_channel", obj{"name": "hook", "kind": "webhook", "config": obj{"url": hook.URL + "/note"}, "enabled": true})
	tpl := r.add("notify_template", obj{"name": "tpl", "channelId": ch, "biz": "scene", "title": "${title}", "content": "${detail}", "enabled": true})
	event := obj{"type": "trigger.device", "on": "event", "event": "hot", "product": p}
	hot := func(id int64, v float64) {
		t.Helper()
		r.ok("POST", fmt.Sprintf("/api/device/%d/simulate", id), obj{"event": "hot", "data": obj{"t": v}})
	}
	key := r.ok("POST", "/api/apikeys", obj{"name": "app", "perms": []string{"device:read"}, "enabled": true})
	app := r.mqtt("app:"+fmt.Sprint(key["appId"]), fmt.Sprint(key["secret"]), "out/1/rule/#")

	target := r.add("scene", flow("被调用", obj{"type": "trigger.manual"}, obj{"type": "log", "text": "收到 ${vars.sum} 来自 ${name}"}))
	long := r.add("scene", flow("一条龙", event,
		obj{"type": "set", "vars": obj{"twice": "= t * 2", "who": "设备 ${name}", "raw": "${data.t}"}},
		obj{"type": "read", "device": b, "props": obj{"temp": "other", "hum": ""}},
		obj{"type": "stat", "device": b, "prop": "temp", "fn": "avg", "seconds": 3600},
		obj{"type": "stat", "device": b, "prop": "temp", "fn": "diff", "seconds": 3600, "as": "sum"},
		obj{"type": "cond", "items": []obj{{"type": "expr", "expr": "twice == 84 && other == 60 && temp_avg == 30"}}},
		obj{"type": "delay", "seconds": 0.05, "after": "yes"},
		obj{"type": "notify", "templates": []int64{tpl}, "users": []int64{uid}, "title": "${vars.who}", "content": "平均 ${vars.temp_avg}"},
		obj{"type": "mqtt", "topic": "rule/${device.code}", "body": obj{"v": "${vars.raw}"}},
		obj{"type": "scene", "scene": target},
		obj{"type": "log"},
	))
	hot(a, 42)
	ok, st := r.runs(long, 1)
	if !ok || len(st) != 10 {
		t.Fatalf("%d steps, ok %v: %v", len(st), ok, st)
	}
	if s := fmt.Sprint(st["n1"]["text"]); !strings.Contains(s, `"twice":84`) || !strings.Contains(s, "设备 D ND-1") {
		t.Fatal(s)
	}
	arrived := func(path string) (g obj) {
		until(t, "something at "+path, func() bool {
			for _, x := range hook.all() {
				if x["_path"] == path {
					g = x
				}
			}
			return g != nil
		})
		return
	}
	if g := arrived("/note"); g["title"] != "设备 D ND-1" || g["content"] != "平均 30" {
		t.Fatalf("notice: %v", g)
	}
	if topic, o := app.next(t); topic != "out/1/rule/ND-1" || o["v"] != 42.0 {
		t.Fatal(topic, o)
	}
	if m := r.ok("GET", "/api/messages?unread=true", nil); !strings.Contains(fmt.Sprint(m["rows"]), "平均 30") {
		t.Fatalf("message: %v", m)
	}
	if _, st = r.runs(target, 1); st["n1"]["text"] != "收到 50 来自 D ND-1" {
		t.Fatalf("the scene that was called: %v", st)
	}

	// Once in a while, per device; and only the third time.
	slow := r.add("scene", flow("间隔", event, obj{"type": "throttle", "seconds": 60}, obj{"type": "log", "text": "x"}))
	third := r.add("scene", flow("三次", event, obj{"type": "count", "times": 3, "seconds": 60, "per": "all"}, obj{"type": "log", "text": "x"}))
	for i, id := range []int64{a, a, b, a} {
		hot(id, 1)
		_, s1 := r.runs(slow, i+1)
		if want := i == 0 || i == 2; (s1["n2"] != nil) != want {
			t.Fatalf("message %d, throttle: %v", i+1, s1)
		}
		_, s2 := r.runs(third, i+1)
		if want := i == 2; (s2["n2"] != nil) != want {
			t.Fatalf("message %d, count: %v", i+1, s2)
		}
	}
	r.ok("POST", "/api/e/scene/delete", obj{"ids": []int64{slow, third, long}})

	// A scene that calls itself ends.
	loop := r.add("scene", flow("自己", obj{"type": "trigger.manual"}, obj{"type": "log", "text": "x"}))
	r.ok("PUT", fmt.Sprintf("/api/e/scene/%d", loop), flow("自己", obj{"type": "trigger.manual"}, obj{"type": "scene", "scene": loop}))
	r.ok("POST", fmt.Sprintf("/api/scene/%d/run", loop), nil)
	if r.runs(loop, 6); !strings.Contains(fmt.Sprint(r.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d", loop))), "超过 5 层") {
		t.Fatal("no end reported")
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(r.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d", loop))); n != 6 {
		t.Fatalf("%d runs of a scene that calls itself", n)
	}

	// A device that is away fails the branch.
	wait := r.add("scene", flow("等回复", event, obj{"type": "device", "device": b, "kind": "property", "params": obj{"sw": true}, "wait": true}, obj{"type": "log", "text": "没有成功", "after": "fail"}))
	hot(a, 1)
	if ok, st = r.runs(wait, 1); ok || st["n2"]["text"] != "没有成功" {
		t.Fatalf("a device that is away: %v", st)
	}

	// Try-out: the same nodes say what they would do and leave nothing behind.
	before := len(hook.all())
	o := r.ok("POST", "/api/scene/try", obj{"device": a, "msg": obj{"kind": "event", "event": "hot", "data": obj{"t": 42}}, "scene": flow("试", event,
		obj{"type": "delay", "seconds": 600}, obj{"type": "throttle", "seconds": 60}, obj{"type": "notify", "users": []int64{uid}, "title": "a"}, obj{"type": "alert", "name": "告警"},
		obj{"type": "mqtt", "topic": "a"}, obj{"type": "scene", "scene": target},
		obj{"type": "device", "kind": "property", "params": obj{"sw": true}})})
	if l := o["steps"].([]any); o["ok"] != true || len(l) != 7 || len(hook.all()) != before || len(r.rows("/api/e/alert")) != 0 {
		t.Fatalf("try-out: %v", o)
	}

	// Nodes that are not filled in are refused with the name of the node.
	for _, n := range []obj{{"type": "set"}, {"type": "read"}, {"type": "stat", "prop": "temp", "fn": "median", "seconds": 5}, {"type": "stat"}, {"type": "delay"}, {"type": "delay", "seconds": 5000}, {"type": "throttle"},
		{"type": "count", "times": 1, "seconds": 5}, {"type": "notify"}, {"type": "alert"}, {"type": "alert", "name": "x", "level": "terrible"},
		{"type": "mqtt"}, {"type": "scene"}, {"type": "cond"}, {"type": "switch"}, {"type": "device"}, {"type": "device", "kind": "service"}, {"type": "script", "code": "x("}} {
		if s := r.fails(400, "POST", "/api/e/scene", flow("bad", event, n)); !strings.Contains(s, "节点“n1”") {
			t.Errorf("%v: %s", n, s)
		}
	}
}
