package server

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"smartiot/internal/model"
	"smartiot/internal/virtual"
)

// mail makes a channel that sends through a mail server of this test, and gives the messages it receives.
func (r *rig) mail() (channel int64, got chan string) {
	r.t.Helper()
	addr, got := postbox(r.t, "LOGIN")
	host, port, _ := net.SplitHostPort(addr)
	return r.add("notify_channel", obj{"name": "mail", "kind": "email", "enabled": true,
		"config": obj{"host": host, "port": num(port), "tls": "none", "user": "u", "password": "p", "from": "IoT <iot@example.com>"}}), got
}

func plain(raw string) string {
	_, s, _ := strings.Cut(raw, "\r\n\r\n")
	b, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(s, "\r\n", ""))
	return string(b)
}

func TestAccounts(t *testing.T) {
	r := boot(t)
	c := &client{t: t, base: r.base}
	r.add("user", obj{"username": "wang", "name": "王工", "password": "User-12345", "email": "w@example.com", "enabled": true})
	c.login("wang", "User-12345")

	// Own data and password; every other session of the account ends.
	c.ok("PUT", "/api/me", obj{"name": "王五", "email": "w@example.com"})
	c.fails(400, "PUT", "/api/me", obj{"name": " "})
	if m := c.ok("GET", "/api/me", nil); m["name"] != "王五" || m["email"] != "w@example.com" {
		t.Fatal(m)
	}
	second := r.as("wang", "User-12345")
	c.fails(400, "POST", "/api/me/password", obj{"old": "wrong", "new": "Other-12345"})
	c.fails(400, "POST", "/api/me/password", obj{"old": "User-12345", "new": "short1"})
	c.ok("POST", "/api/me/password", obj{"old": "User-12345", "new": "Other-12345"})
	c.ok("GET", "/api/me", nil)
	second.fails(401, "GET", "/api/me", nil)

	// The administrator resets it, sees who is signed in and ends a session.
	uid := num(r.rows("/api/e/user?f.username=wang")[0]["id"])
	r.ok("POST", fmt.Sprintf("/api/user/%d/password", uid), obj{"password": "Third-12345"})
	c.fails(401, "GET", "/api/me", nil)
	c.login("wang", "Third-12345")
	c.fails(403, "GET", "/api/sessions", nil)
	for _, s := range r.ok("GET", "/api/sessions", nil)["list"].([]any) {
		if num(s.(obj)["userId"]) == uid {
			r.ok("DELETE", fmt.Sprintf("/api/sessions/%d", num(s.(obj)["id"])), nil)
		}
	}
	c.fails(401, "GET", "/api/me", nil)

	// After three wrong passwords the picture is needed.
	for range 3 {
		c.fails(400, "POST", "/api/login", obj{"username": "wang", "password": "no"})
	}
	if s := c.fails(400, "POST", "/api/login", obj{"username": "wang", "password": "Third-12345"}); s != "验证码不对" {
		t.Fatal(s)
	}
	c.ok("POST", "/api/login", c.captcha(obj{"username": "wang", "password": "Third-12345"}))

	// Forgotten password: the code goes to the address the account knows, works once, and never gets into the log.
	ask := func() obj { return c.captcha(obj{"kind": "email", "to": "w@example.com"}) }
	c.fails(502, "POST", "/api/login/code", c.captcha(obj{"kind": "email", "to": "early@example.com"})) // no channel yet
	ch, box := r.mail()
	r.add("notify_template", obj{"name": "code", "channelId": ch, "biz": "code", "title": "验证码", "content": "code=${code}", "enabled": true})
	c.fails(400, "POST", "/api/login/code", obj{"kind": "email", "to": "w@example.com", "captchaId": "x", "captcha": "1234"})
	once := ask()
	c.ok("POST", "/api/login/code", once)
	c.fails(400, "POST", "/api/login/code", once)  // a captcha is good for one message
	c.fails(429, "POST", "/api/login/code", ask()) // and an address gets only one in a while
	_, v, _ := strings.Cut(plain(<-box), "code=")
	in := obj{"kind": "email", "to": "w@example.com", "code": "000000x", "password": "Fourth-12345"}
	c.fails(400, "POST", "/api/password/forget", in)
	in["code"] = v
	c.ok("POST", "/api/password/forget", in)
	in["password"] = "Fifth-12345"
	c.fails(400, "POST", "/api/password/forget", in)
	c.login("wang", "Fourth-12345")
	if l := r.rows("/api/e/notify_log"); len(l) == 0 || strings.Contains(fmt.Sprint(l), v) {
		t.Fatal("the code is in the log", l)
	}
}

func TestMessages(t *testing.T) {
	r := boot(t)
	hook := newInbox(t)
	uid := r.add("user", obj{"username": "zhang", "name": "张工", "password": "User-12345", "phone": "13800000001", "email": "z@example.com", "enabled": true})
	n := 0
	send := func(channel int64) model.NotifyLog {
		t.Helper()
		n++
		id := r.add("notify_template", obj{"name": fmt.Sprint("t", n), "channelId": channel, "biz": "alert", "title": "${alert}", "content": "${device}：${detail}", "enabled": true})
		r.s.Notify.Send(1, []int64{id}, []int64{uid}, map[string]any{"alert": "温度过高", "device": "1 号泵", "detail": "86 °C & 上升", "level": "严重"}, "/alerts?id=7")
		var l []model.NotifyLog
		until(t, "the message", func() bool { l = nil; r.s.App.DB.Where("template_id = ?", id).Find(&l); return len(l) > 0 })
		return l[0]
	}
	channel := func(kind string, conf obj) int64 {
		return r.add("notify_channel", obj{"name": kind, "kind": kind, "config": conf, "enabled": true})
	}
	last := func(path string) obj {
		t.Helper()
		l := hook.all()
		if len(l) == 0 || l[len(l)-1]["_path"] != path {
			t.Fatalf("nothing arrived at %s: %v", path, l)
		}
		return l[len(l)-1]
	}
	const key = "test-key"
	if l := send(channel("dingtalk", obj{"url": hook.URL + "/robot/send?access_token=abc", "secret": key})); !l.OK {
		t.Fatal(l.Result)
	}
	g := last("/robot/send")
	if s := fmt.Sprint(at(g, "markdown", "text")); !strings.Contains(s, "1 号泵") || !strings.Contains(s, "@13800000001") || !strings.Contains(fmt.Sprint(g["_query"]), "sign=") {
		t.Fatal(g)
	}
	if l := send(channel("wecom", obj{"url": hook.URL + "/webhook/send?key=abc"})); !l.OK || fmt.Sprint(at(last("/webhook/send"), "text", "mentioned_mobile_list")) != "[13800000001]" {
		t.Fatal(l.Result, hook.all())
	}
	if l := send(channel("feishu", obj{"url": hook.URL + "/hook/abc", "secret": key})); !l.OK {
		t.Fatal(l.Result)
	}
	if g = last("/hook/abc"); g["sign"] != base64.StdEncoding.EncodeToString(mac([]byte(fmt.Sprint(g["timestamp"])+"\n"+key), "")) {
		t.Fatal("signature", g)
	}
	if l := send(channel("webhook", obj{"url": hook.URL + "/n", "secret": key})); !l.OK || last("/n")["title"] != "温度过高" || last("/n")["_sig"] == "" {
		t.Fatal(l.Result, hook.all())
	}
	ch, box := r.mail()
	if l := send(ch); !l.OK || !strings.Contains(plain(<-box), "1 号泵：86 °C") {
		t.Fatal("e-mail:", l.Result)
	}

	// What goes wrong is in the log, and the test button says it.
	bad := channel("webhook", obj{"url": "http://127.0.0.1:9/n"})
	if l := send(bad); l.OK || l.Result == "" {
		t.Fatalf("%+v", l)
	}
	id := r.add("notify_template", obj{"name": "bad", "channelId": bad, "biz": "alert", "title": "x", "content": "y", "enabled": true})
	r.fails(502, "POST", "/api/notify/test", obj{"templateId": id, "to": ""})
}

// TestModbusTCP reads and writes a controller on the network, and notices when it is away and when it is back.
func TestModbusTCP(t *testing.T) {
	r := boot(t)
	bank := &regs{v: map[uint16]uint16{0: 235, 5: 100, 10: 0x42B9, 11: 0x0000}} // 92.5 as a float
	addr := free(t, "tcp")
	serve := func() (stop func()) {
		s := &virtual.Modbus{}
		s.Add(1, bank)
		ctx, end := context.WithCancel(context.Background())
		until(t, "the port is free", func() bool { return s.Listen(ctx, addr) == nil })
		return end
	}
	stop := serve()
	p := r.product("pump", "points", obj{"transport": "modbus"})
	for _, x := range []obj{
		{"ident": "temp", "addr": "hr:0", "dataType": "int16", "scale": 0.1},
		{"ident": "feed", "addr": "hr:10", "dataType": "float32"},
		{"ident": "setp", "addr": "hr:5", "dataType": "uint16", "scale": 0.5, "writable": true},
	} {
		if x["ident"] == "feed" {
			x["ident"] = "temp2"
			tsl := r.row("product", p)["tsl"].(obj)
			tsl["properties"] = append(tsl["properties"].([]any), obj{"id": "temp2", "name": "回水温度", "type": "float", "unit": "°C"})
			r.ok("PUT", fmt.Sprintf("/api/product/%d/tsl", p), tsl)
			r.ok("POST", fmt.Sprintf("/api/product/%d/release", p), nil)
		}
		x["productId"], x["periodS"], x["bit"], x["enabled"] = p, 1, -1, true
		r.add("poll_point", x)
	}
	ch := r.add("channel", obj{"name": "bus", "kind": "modbus_tcp", "addr": addr, "config": obj{"timeout": 300, "retries": 0}, "enabled": true})
	id, _ := r.device(p, "PU-1", obj{"channelId": ch, "subAddr": "1"})
	r.waitValue(id, "temp", 23.5)
	r.waitValue(id, "temp2", 92.5)
	r.waitState(id, "online")
	if x := r.command(id, obj{"kind": "property", "params": obj{"setp": 60}, "wait": true}); x["status"] != "ok" {
		t.Fatalf("writing: %v", x)
	}
	if v := bank.get(5); v != 120 {
		t.Fatalf("register is %d", v)
	}
	r.waitValue(id, "setp", 60)
	if o := r.ok("POST", "/api/channel/test", obj{"channel": ch, "unit": "1", "point": obj{"ident": "temp", "addr": "hr:0", "dataType": "int16", "scale": 0.1, "bit": -1}}); !strings.Contains(fmt.Sprint(o), "23.5") {
		t.Fatalf("try-out: %v", o)
	}

	stop()
	r.waitState(id, "offline")
	bank.set(0, 300)
	defer serve()()
	end := time.Now().Add(30 * time.Second)
	for fmt.Sprint(r.value(id, "temp")) != "30" {
		if time.Now().After(end) {
			t.Fatal("no values after the controller came back")
		}
		time.Sleep(100 * time.Millisecond)
	}
	r.waitState(id, "online")
}
