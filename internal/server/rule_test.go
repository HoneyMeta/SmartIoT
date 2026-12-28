package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// inbox is a web server that remembers what it was sent.
type inbox struct {
	*httptest.Server
	mu  sync.Mutex
	got []obj
}

func newInbox(t *testing.T) *inbox {
	x := &inbox{}
	x.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		o := obj{}
		_ = json.Unmarshal(b, &o)
		o["_path"], o["_query"], o["_sig"] = r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Signature")
		x.mu.Lock()
		x.got = append(x.got, o)
		x.mu.Unlock()
		_, _ = w.Write([]byte(`{"errcode":0,"value":42}`))
	}))
	t.Cleanup(x.Close)
	return x
}

func (x *inbox) all() []obj {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]obj(nil), x.got...)
}

func (c *client) simulate(id int64, props obj) {
	c.t.Helper()
	c.ok("POST", fmt.Sprintf("/api/device/%d/simulate", id), obj{"props": props})
}

func TestAlerts(t *testing.T) {
	r := boot(t)
	hook := newInbox(t)
	p := r.product("al", "json", nil)
	id, key := r.device(p, "AL-1", obj{"address": "一楼"})
	other, _ := r.device(p, "AL-2", nil)
	ch := r.add("notify_channel", obj{"name": "hook", "kind": "webhook", "config": obj{"url": hook.URL + "/n", "secret": "s"}, "enabled": true})
	tpl := r.add("notify_template", obj{"name": "tpl", "channelId": ch, "biz": "alert", "title": "${alert}", "content": "${device} ${detail} ${address} ${level}", "enabled": true})
	uid := num(r.rows("/api/e/user?f.username=admin")[0]["id"])
	r.fails(400, "POST", "/api/e/alert_rule", obj{"name": "bad", "level": "warn", "productId": p, "trigger": obj{"type": "prop"}, "enabled": true})
	rule := r.add("alert_rule", obj{"name": "温度过高", "level": "serious", "productId": p, "devices": []int64{id}, "enabled": true, "notify": []int64{tpl}, "users": []int64{uid},
		"trigger": obj{"type": "prop", "items": []obj{{"prop": "temp", "op": ">", "value": 80}}},
		"recover": obj{"items": []obj{{"prop": "temp", "op": "<", "value": 70}}}})
	alerts := func() []obj { return r.rows(fmt.Sprintf("/api/e/alert?f.ruleId=%d", rule)) }

	r.simulate(id, obj{"temp": 60})
	r.simulate(other, obj{"temp": 99})
	r.simulate(id, obj{"temp": 86})
	until(t, "alert", func() bool { return len(alerts()) == 1 })
	a := alerts()[0]
	if a["status"] != "open" || a["level"] != "serious" || !strings.Contains(fmt.Sprint(a["detail"]), "温度 86.0 °C") {
		t.Fatalf("alert: %v", a)
	}
	until(t, "notice", func() bool { return len(hook.all()) == 1 })
	if g := hook.all()[0]; g["title"] != "温度过高" || !strings.Contains(fmt.Sprint(g["content"]), "D AL-1") || !strings.Contains(fmt.Sprint(g["content"]), "一楼 严重") || g["_sig"] == "" {
		t.Fatalf("notice: %v", g)
	}
	until(t, "inbox message", func() bool { return len(r.ok("GET", "/api/messages", nil)["rows"].([]any)) >= 1 })
	// Still too hot: no second alert. Between the limits: neither new nor recovered.
	r.simulate(id, obj{"temp": 90})
	r.simulate(id, obj{"temp": 75})
	time.Sleep(200 * time.Millisecond)
	if l := alerts(); len(l) != 1 || l[0]["status"] != "open" || num(l[0]["count"]) != 1 {
		t.Fatalf("no new alert expected: %v", l)
	}
	r.simulate(id, obj{"temp": 65})
	until(t, "recovered", func() bool { return alerts()[0]["status"] == "recovered" })
	until(t, "recovery notice", func() bool {
		g := hook.all()
		return len(g) == 2 && strings.Contains(fmt.Sprint(g[1]["title"]), "已恢复")
	})
	// Again, before anybody closed it: the same record is reopened.
	r.simulate(id, obj{"temp": 88})
	until(t, "reopened", func() bool { l := alerts(); return len(l) == 1 && l[0]["status"] == "open" && num(l[0]["count"]) == 2 })
	// Closed while still hot: quiet until it has recovered once.
	r.ok("POST", "/api/alert/handle", obj{"ids": []any{alerts()[0]["id"]}, "status": "closed", "result": "已处理"})
	r.simulate(id, obj{"temp": 89})
	time.Sleep(200 * time.Millisecond)
	if l := alerts(); len(l) != 1 || l[0]["status"] != "closed" || l[0]["handler"] == "" {
		t.Fatalf("closed alert came back: %v", l)
	}
	r.simulate(id, obj{"temp": 50})
	r.simulate(id, obj{"temp": 95})
	until(t, "a new alert after recovery", func() bool { return len(alerts()) == 2 })
	r.ok("GET", "/api/alert/stats", nil)

	// A condition that has to last.
	r.add("alert_rule", obj{"name": "潮湿", "level": "warn", "productId": p, "enabled": true, "forS": 1, "trigger": obj{"type": "prop", "items": []obj{{"prop": "hum", "op": ">=", "value": 90}}}})
	wet := func() int { return len(r.rows("/api/e/alert?f.name=潮湿")) }
	r.simulate(id, obj{"hum": 95})
	time.Sleep(100 * time.Millisecond)
	r.simulate(id, obj{"hum": 40})
	r.simulate(other, obj{"hum": 95})
	time.Sleep(300 * time.Millisecond)
	if wet() != 0 {
		t.Fatal("raised too early")
	}
	until(t, "alert after the hold time", func() bool { return wet() == 1 })
	if d := num(r.rows("/api/e/alert?f.name=潮湿")[0]["deviceId"]); d != other {
		t.Fatalf("wrong device %d", d)
	}

	// Events and offline.
	r.add("alert_rule", obj{"name": "过热事件", "level": "critical", "productId": p, "enabled": true, "trigger": obj{"type": "event", "event": "hot"}})
	r.add("alert_rule", obj{"name": "掉线", "level": "warn", "productId": p, "enabled": true, "trigger": obj{"type": "offline"}})
	d := r.mqtt("AL-1", key)
	r.waitState(id, "online")
	d.send(t, "iot/al/AL-1/up/event", obj{"event": "hot", "data": obj{"t": 99}})
	until(t, "event alert", func() bool {
		l := r.rows("/api/e/alert?f.name=过热事件")
		return len(l) == 1 && strings.Contains(fmt.Sprint(l[0]["detail"]), "温度 99")
	})
	d.Disconnect(0)
	until(t, "offline alert", func() bool { return len(r.rows("/api/e/alert?f.name=掉线")) == 1 })
	d = r.mqtt("AL-1", key)
	until(t, "online again", func() bool { return r.rows("/api/e/alert?f.name=掉线")[0]["status"] == "recovered" })
	_ = d
}

func TestScenes(t *testing.T) {
	r := boot(t)
	hook := newInbox(t)
	p := r.product("sc", "json", nil)
	a, _ := r.device(p, "SC-1", nil)
	b, bkey := r.device(p, "SC-2", nil)
	d := r.mqtt("SC-2", bkey, "iot/sc/SC-2/down/#")
	r.waitState(b, "online")

	// Form: when device 1 gets hot, switch device 2 on and set a computed value.
	form := obj{"name": "联动", "mode": "form", "enabled": true,
		"triggers": []obj{{"type": "device", "on": "props", "devices": []int64{a}, "conds": obj{"items": []obj{{"prop": "temp", "op": ">", "value": 30}}}}},
		"conds":    obj{"items": []obj{{"type": "time", "from": "00:00", "to": "24:00"}}},
		"actions": []obj{{"type": "device", "device": b, "kind": "property", "params": obj{"sw": true, "setp": "= temp / 2", "note": "来自 ${device}"}},
			{"type": "http", "url": hook.URL + "/x?v=${props.temp}&n=${device}", "body": obj{"t": "${props.temp}"}}}}
	form["conds"] = obj{"items": []obj{{"type": "time", "from": "00:00", "to": "23:59"}, {"type": "state", "device": b, "state": "online"}}}
	id := r.add("scene", form)
	if time.Now().Format("15:04") == "23:59" {
		t.Skip("the time condition does not hold in this minute")
	}
	r.simulate(a, obj{"temp": 20})
	r.simulate(a, obj{"temp": 40})
	tp, o := d.next(t)
	pr := o["props"].(obj)
	if !strings.HasSuffix(tp, "/down/property") || pr["sw"] != true || pr["setp"] != 20.0 || pr["note"] != "来自 D SC-1" {
		t.Fatalf("command: %s %v", tp, o)
	}
	until(t, "HTTP action", func() bool { return len(hook.all()) == 1 })
	if g := hook.all()[0]; g["t"] != 40.0 || g["_query"] != "v=40&n=D+SC-1" {
		t.Fatalf("HTTP action: %v", g)
	}
	// Staying hot does not trigger again; cooling down and heating up does.
	r.simulate(a, obj{"temp": 41})
	time.Sleep(200 * time.Millisecond)
	if n := len(r.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d", id))); n != 1 {
		t.Fatalf("%d runs", n)
	}
	r.simulate(a, obj{"temp": 10})
	r.simulate(a, obj{"temp": 45})
	d.next(t)
	l := r.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d", id))
	until(t, "second run in the log", func() bool {
		l = r.rows(fmt.Sprintf("/api/e/scene_log?f.sceneId=%d", id))
		return len(l) == 2
	})
	if l[0]["ok"] != true {
		t.Fatalf("log: %v", l[0])
	}

	// Flow: script → switch → two branches, HTTP answer used afterwards.
	graph := obj{"nodes": []obj{
		{"id": "t", "type": "trigger.device", "data": obj{"on": "event", "event": "hot", "product": p}},
		{"id": "s", "type": "script", "data": obj{"code": `function transform(m) { m.vars = { big: m.data.t > 50, t: m.data.t }; return m }`}},
		{"id": "w", "type": "switch", "data": obj{"value": "${vars.t}", "cases": []obj{{"op": "between", "value": 0, "value2": 50, "port": "low"}, {"op": ">", "value": 50, "port": "high"}}}},
		{"id": "h", "type": "http", "data": obj{"url": hook.URL + "/high"}},
		{"id": "l", "type": "http", "data": obj{"url": hook.URL + "/low"}},
		{"id": "x", "type": "device", "data": obj{"device": b, "kind": "service", "ident": "reboot", "params": obj{"delay": "${vars.http.body.value}"}}},
		{"id": "f", "type": "alert", "data": obj{"name": "调用失败"}},
	}, "edges": []obj{{"from": "t", "to": "s"}, {"from": "s", "to": "w"}, {"from": "w", "to": "h", "port": "high"}, {"from": "w", "to": "l", "port": "low"}, {"from": "h", "to": "x", "port": "ok"},
		{"from": "h", "to": "f", "port": "fail"}}}
	flow := obj{"name": "流程", "mode": "flow", "enabled": true, "graph": graph}
	r.add("scene", flow)
	r.ok("POST", fmt.Sprintf("/api/device/%d/simulate", a), obj{"event": "hot", "data": obj{"t": 77}})
	if tp, o = d.next(t); !strings.HasSuffix(tp, "/down/service") || o["params"].(obj)["delay"] != 42.0 {
		t.Fatalf("flow: %s %v", tp, o)
	}
	for _, g := range hook.all() {
		if g["_path"] == "/low" {
			t.Fatal("wrong branch")
		}
	}

	// A circle, an unknown node and an unfinished node are refused.
	bad := func(change func(g obj)) string {
		x := obj{}
		raw, _ := json.Marshal(graph)
		_ = json.Unmarshal(raw, &x)
		change(x)
		return r.fails(400, "POST", "/api/e/scene", obj{"name": "bad", "mode": "flow", "enabled": true, "graph": x})
	}
	if m := bad(func(g obj) { g["edges"] = append(g["edges"].([]any), obj{"from": "x", "to": "s"}) }); !strings.Contains(m, "圈") {
		t.Fatal(m)
	}
	bad(func(g obj) { g["nodes"].([]any)[1].(obj)["type"] = "nonsense" })
	bad(func(g obj) { g["nodes"].([]any)[3].(obj)["data"] = obj{"url": "file:///etc/passwd"} })

	// Try-out: nothing is sent.
	n := len(hook.all())
	res := r.ok("POST", "/api/scene/try", obj{"scene": flow, "device": a, "msg": obj{"kind": "event", "event": "hot", "data": obj{"t": 10}}})
	st := res["steps"].([]any)
	if res["ok"] != true || len(st) != 3 || st[2].(obj)["node"] != "l" || len(hook.all()) != n {
		t.Fatalf("try-out: %v", res)
	}

	// Manual run and silence.
	m := r.add("scene", obj{"name": "手动", "mode": "form", "enabled": true, "silentS": 60, "triggers": []obj{{"type": "manual"}},
		"actions": []obj{{"type": "device", "device": b, "kind": "property", "params": obj{"sw": false}}}})
	r.ok("POST", fmt.Sprintf("/api/scene/%d/run", m), nil)
	if x := r.ok("GET", fmt.Sprintf("/api/e/scene/%d", m), nil)["row"].(obj); num(x["runs"]) != 1 || x["lastAt"] == nil {
		t.Fatalf("a run by hand is not counted at once: %v, last %v", x["runs"], x["lastAt"])
	}
	if _, o = d.next(t); o["props"].(obj)["sw"] != false {
		t.Fatalf("manual run: %v", o)
	}
	r.fails(409, "POST", fmt.Sprintf("/api/scene/%d/run", m), nil)

	// Timer: the leader starts it; the next full minute is too far away for a test, so only the schedule is checked.
	r.fails(400, "POST", "/api/e/scene", obj{"name": "t", "mode": "form", "enabled": true, "triggers": []obj{{"type": "timer", "cron": "61 * * * *"}}, "actions": []obj{{"type": "log"}}})
}
