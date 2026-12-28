package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// mqttDevice connects a simulated device. Received messages go to the channel as topic + body.
type mqttDevice struct {
	paho.Client
	in chan [2]string
}

func (r *rig) mqttTry(user, pw string) (*mqttDevice, error) {
	d := &mqttDevice{in: make(chan [2]string, 100)}
	o := paho.NewClientOptions().AddBroker("tcp://" + r.s.Conf.MQTT.Listen).SetClientID("c-" + user).SetUsername(user).SetPassword(pw).
		SetAutoReconnect(false).SetConnectTimeout(5 * time.Second).SetOrderMatters(true)
	d.Client = paho.NewClient(o)
	t := d.Connect()
	t.WaitTimeout(6 * time.Second)
	return d, t.Error()
}

func (r *rig) mqtt(user, pw string, subs ...string) *mqttDevice {
	r.t.Helper()
	d, err := r.mqttTry(user, pw)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { d.Disconnect(0) })
	for _, s := range subs {
		t := d.Subscribe(s, 1, func(_ paho.Client, m paho.Message) { d.in <- [2]string{m.Topic(), string(m.Payload())} })
		if !t.WaitTimeout(5*time.Second) || t.Error() != nil {
			r.t.Fatal("subscribe", s, t.Error())
		}
	}
	return d
}

func (d *mqttDevice) send(t *testing.T, topic string, v any) {
	t.Helper()
	b, ok := v.([]byte)
	if !ok {
		b, _ = json.Marshal(v)
	}
	if k := d.Publish(topic, 1, false, b); !k.WaitTimeout(5*time.Second) || k.Error() != nil {
		t.Fatal("publish", topic, k.Error())
	}
}

func (d *mqttDevice) next(t *testing.T) (string, obj) {
	t.Helper()
	select {
	case m := <-d.in:
		o := obj{}
		if err := json.Unmarshal([]byte(m[1]), &o); err != nil {
			t.Fatalf("%s: %q", m[0], m[1])
		}
		return m[0], o
	case <-time.After(12 * time.Second):
		t.Fatal("no message for the device")
	}
	return "", nil
}

func TestMQTT(t *testing.T) {
	r := boot(t)
	p := r.product("meter", "json", nil)
	id, key := r.device(p, "M-1", nil)
	other, okey := r.device(p, "M-2", nil)
	_ = okey

	// Wrong secrets, unknown devices and disabled devices stay outside.
	if _, err := r.mqttTry("M-1", "wrong"); err == nil {
		t.Fatal("wrong secret accepted")
	}
	if _, err := r.mqttTry("nobody", "x"); err == nil {
		t.Fatal("unknown device accepted")
	}
	r.waitState(id, "never")

	w := r.ws(obj{"devices": []int64{id, other}})
	d := r.mqtt("M-1", key, "iot/meter/M-1/down/#")
	r.waitState(id, "online")
	up := "iot/meter/M-1/up/"
	d.send(t, up+"property", obj{"temp": 21.55, "hum": 40, "unknown": 1})
	r.waitValue(id, "temp", 21.6) // one digit
	r.waitValue(id, "feel", 25.6)
	time.Sleep(3 * time.Millisecond) // history has one value for each millisecond
	d.send(t, up+"property", obj{"props": obj{"temp": 22}, "ts": time.Now().UnixMilli()})
	r.waitValue(id, "temp", 22)
	time.Sleep(3 * time.Millisecond)
	// The declared range limits what users may set. A measured value is stored as it is, a value of the wrong type is not.
	d.send(t, up+"property", obj{"temp": 900})
	r.waitValue(id, "temp", 900)
	d.send(t, up+"property", obj{"temp": "broken", "hum": 41})
	r.waitValue(id, "hum", 41)
	if v := r.value(id, "temp"); fmt.Sprint(v) != "900" {
		t.Fatalf("text stored as a number: %v", v)
	}

	// The live channel shows the change.
	seen, got := false, []string{}
	_ = w.SetReadDeadline(time.Now().Add(5 * time.Second))
	for !seen {
		_, b, err := w.ReadMessage()
		if err != nil {
			t.Fatal("live push:", err, got)
		}
		got = append(got, string(b))
		seen = strings.Contains(string(b), "22")
	}

	// Event.
	d.send(t, up+"event", obj{"event": "hot", "data": obj{"t": 99}})
	until(t, "event", func() bool { return len(r.rows(fmt.Sprintf("/api/e/device_event?f.ident=hot&f.deviceId=%d", id))) == 1 })

	// Command with an answer.
	go func() {
		m := <-d.in
		o := obj{}
		_ = json.Unmarshal([]byte(m[1]), &o)
		b, _ := json.Marshal(obj{"no": o["no"], "ok": true, "data": obj{"took": 3}})
		d.Publish(up+"reply", 1, false, b)
		b, _ = json.Marshal(o["props"])
		d.Publish(up+"property", 1, false, b)
	}()
	c := r.command(id, obj{"kind": "property", "params": obj{"sw": true, "setp": 55.5}, "wait": true})
	if c["status"] != "ok" {
		t.Fatalf("command: %v", c)
	}
	r.waitValue(id, "sw", true)
	r.waitValue(id, "setp", 55.5)

	// Refused by the device.
	go func() {
		m := <-d.in
		o := obj{}
		_ = json.Unmarshal([]byte(m[1]), &o)
		if !strings.HasSuffix(m[0], "/down/service") || o["id"] != "reboot" {
			t.Errorf("service message: %v", m)
		}
		b, _ := json.Marshal(obj{"no": o["no"], "ok": false, "msg": "busy"})
		d.Publish(up+"reply", 1, false, b)
	}()
	if c = r.command(id, obj{"kind": "service", "ident": "reboot", "params": obj{"delay": 1}, "wait": true}); c["status"] != "failed" || !strings.Contains(fmt.Sprint(c["error"]), "busy") {
		t.Fatalf("refused command: %v", c)
	}
	// No answer.
	if c = r.command(id, obj{"kind": "property", "params": obj{"sw": false}, "wait": true, "timeout": 1}); c["status"] != "timeout" {
		t.Fatalf("command without answer: %v", c)
	}
	d.next(t)
	// Values the thing model does not allow never reach the device.
	r.fails(400, "POST", fmt.Sprintf("/api/device/%d/command", id), obj{"kind": "property", "params": obj{"setp": 500}})
	r.fails(400, "POST", fmt.Sprintf("/api/device/%d/command", id), obj{"kind": "property", "params": obj{"temp": 5}})
	r.fails(400, "POST", fmt.Sprintf("/api/device/%d/command", id), obj{"kind": "service", "ident": "none"})

	// Time and shadow questions.
	d.send(t, up+"time", obj{})
	if tp, o := d.next(t); tp != "iot/meter/M-1/down/time" || time.Since(time.UnixMilli(num(o["ts"]))).Abs() > 5*time.Second {
		t.Fatalf("time: %s %v", tp, o)
	}
	d.send(t, up+"shadow", obj{})
	if tp, o := d.next(t); tp != "iot/meter/M-1/down/shadow" || len(o) == 0 {
		t.Fatalf("shadow: %s %v", tp, o)
	}

	// Topics of other devices are closed: a foreign publication has no effect, a foreign subscription gets nothing.
	d.Publish("iot/meter/M-2/up/property", 1, false, `{"temp":1}`).WaitTimeout(2 * time.Second)
	for _, f := range []string{"iot/meter/M-2/down/#", "#", "iot/#", "iot/meter/+/down/#", "$SYS/#"} {
		tk := d.Subscribe(f, 1, func(_ paho.Client, m paho.Message) { t.Error("foreign message", m.Topic()) })
		if !tk.WaitTimeout(5 * time.Second) {
			t.Fatal("no answer to a subscription")
		}
		if c, ok := tk.(*paho.SubscribeToken).Result()[f]; tk.Error() == nil && (!ok || c < 0x80) {
			t.Errorf("subscription to %s granted: %v %v", f, c, ok)
		}
	}
	if v := r.value(other, "temp"); v != nil {
		t.Fatalf("foreign publication stored: %v", v)
	}

	// History, raw values and aggregates.
	var stored obj
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(stored)
		}
	})
	until(t, "history", func() bool {
		stored = r.ok("GET", fmt.Sprintf("/api/device/%d/history?ident=temp", id), nil)
		return num(stored["total"]) == 3
	})
	h := r.ok("GET", fmt.Sprintf("/api/device/%d/history?ident=temp,hum&step=auto", id), nil)
	if s, _ := h["series"].(obj); s == nil || len(s["temp"].([]any)) == 0 {
		t.Fatalf("aggregates: %v", h)
	}
	if st, b := r.raw("GET", fmt.Sprintf("/api/device/%d/history/export?ident=temp,hum", id), nil); st != 200 || !bytes.HasPrefix(b, []byte("PK")) {
		t.Fatalf("export: %d %.60s", st, b)
	}

	// Offline: a queued command goes out on reconnection, one that is not queued fails.
	d.Disconnect(0)
	r.waitState(id, "offline")
	if c = r.command(id, obj{"kind": "property", "params": obj{"sw": true}, "wait": true}); c["status"] != "failed" {
		t.Fatalf("command to an offline device: %v", c)
	}
	r.command(id, obj{"kind": "property", "params": obj{"setp": 12}, "queue": true})
	d = r.mqtt("meter/M-1", key, "iot/meter/M-1/down/#")
	if tp, o := d.next(t); tp != "iot/meter/M-1/down/property" || o["props"].(obj)["setp"] != 12.0 {
		t.Fatalf("queued command: %s %v", tp, o)
	}

	// Disabling a device throws it out.
	r.ok("PUT", fmt.Sprintf("/api/e/device/%d", id), obj{"enabled": false})
	until(t, "disabled device is disconnected", func() bool { return !d.IsConnectionOpen() })
	if _, err := r.mqttTry("M-1", key); err == nil {
		t.Fatal("disabled device accepted")
	}
	r.ok("PUT", fmt.Sprintf("/api/e/device/%d", id), obj{"enabled": true})
	// A new secret makes the old one useless.
	n := fmt.Sprint(r.ok("POST", fmt.Sprintf("/api/device/%d/secret", id), nil)["secret"])
	if _, err := r.mqttTry("M-1", key); err == nil || n == key {
		t.Fatal("the old secret still works")
	}
	d = r.mqtt("M-1", n)
	r.waitState(id, "online")
	// The same device connecting again replaces the first connection and stays online.
	d2 := r.mqtt("M-1", n)
	until(t, "first connection is replaced", func() bool { return !d.IsConnectionOpen() })
	time.Sleep(300 * time.Millisecond)
	if s := r.detail(id)["state"]; s != "online" || !d2.IsConnectionOpen() {
		t.Fatalf("after a takeover: %v", s)
	}
}

func TestSignedAndProductLogin(t *testing.T) {
	r := boot(t)
	p := r.product("sig", "json", nil)
	id, key := r.device(p, "SG-1", nil)
	sign := func(at int64) string {
		m := hmac.New(sha256.New, []byte(key))
		fmt.Fprintf(m, "%s%d", "SG-1", at)
		return fmt.Sprintf("%d:%s", at, hex.EncodeToString(m.Sum(nil)))
	}
	r.mqtt("SG-1", sign(time.Now().Unix()))
	r.waitState(id, "online")
	if _, err := r.mqttTry("SG-1", sign(time.Now().Add(-3*time.Hour).Unix())); err == nil {
		t.Fatal("old signature accepted")
	}

	// One secret for the whole product: devices appear on their first connection.
	q := r.product("auto", "json", obj{"authMode": "product", "autoCreate": true})
	s := r.ok("GET", fmt.Sprintf("/api/product/%d/secret", q), nil)["secret"].(string)
	d := r.mqtt("auto/NEW-7", s)
	d.send(t, "iot/auto/NEW-7/up/property", obj{"temp": 5})
	until(t, "device record", func() bool { return len(r.rows("/api/e/device?f.code=NEW-7")) == 1 })
	r.waitValue(num(r.rows("/api/e/device?f.code=NEW-7")[0]["id"]), "temp", 5)
	if _, err := r.mqttTry("auto/NEW-8", "wrong"); err == nil {
		t.Fatal("wrong product secret accepted")
	}
	if n := len(r.rows("/api/e/device?f.code=NEW-8")); n != 0 {
		t.Fatal("a refused device was created")
	}
}

func TestGateway(t *testing.T) {
	r := boot(t)
	gp := r.product("gw", "json", obj{"nodeType": "gateway"})
	sp := r.product("probe", "json", obj{"nodeType": "sub"})
	g, key := r.device(gp, "GW-1", nil)
	a, _ := r.device(sp, "PR-1", obj{"gatewayId": g, "subAddr": "1"})
	b, _ := r.device(sp, "PR-2", obj{"gatewayId": g, "subAddr": "2"})
	r.fails(409, "POST", "/api/e/device", obj{"productId": sp, "code": "PR-3", "name": "x", "gatewayId": g, "subAddr": "2"})
	d := r.mqtt("GW-1", key, "iot/gw/GW-1/down/#")
	d.send(t, "iot/gw/GW-1/up/sub", obj{"devices": []obj{{"device": "1", "props": obj{"temp": 11}}, {"device": "PR-2", "props": obj{"temp": 12}}}})
	r.waitValue(a, "temp", 11)
	r.waitValue(b, "temp", 12)
	r.waitState(a, "online")
	// A gateway may also use the topics of its sub-devices.
	d.send(t, "iot/probe/PR-1/up/property", obj{"temp": 13})
	r.waitValue(a, "temp", 13)
	r.command(b, obj{"kind": "property", "params": obj{"sw": true}})
	tp, o := d.next(t)
	if !strings.HasPrefix(tp, "iot/gw/GW-1/down/") || o["device"] != "2" {
		t.Fatalf("command to a sub-device: %s %v", tp, o)
	}
	// The gateway answers with the number alone, and asks for the state of a sub-device by its address.
	d.send(t, "iot/gw/GW-1/up/reply", obj{"no": o["no"], "ok": true})
	no := o["no"].(string)
	until(t, "the answer of the gateway", func() bool { return r.rows("/api/e/command?f.no=" + no)[0]["status"] == "ok" })
	r.command(b, obj{"kind": "property", "params": obj{"sw": false}})
	d.next(t)
	d.send(t, "iot/gw/GW-1/up/shadow", obj{"device": "2"})
	if tp, o = d.next(t); !strings.HasSuffix(tp, "/down/shadow") || o["device"] != "2" || o["desired"].(map[string]any)["sw"] != false {
		t.Fatalf("shadow of a sub-device: %s %v", tp, o)
	}
	// Sub-devices go offline with their gateway.
	d.Disconnect(0)
	r.waitState(g, "offline")
	r.waitState(a, "offline")
	r.fails(409, "DELETE", fmt.Sprintf("/api/e/device/%d", g), nil)
}

func TestHTTPDevice(t *testing.T) {
	r := boot(t)
	p := r.product("web1", "json", obj{"transport": "http"})
	id, key := r.device(p, "H-1", nil)
	dev := &client{t: t, base: r.base}
	path := "/d/web1/H-1/property"
	if st, _ := dev.call("POST", path, obj{"temp": 1}); st != 401 {
		t.Fatal("no credentials:", st)
	}
	if st, _ := dev.call("POST", path, obj{"temp": 1}, "X-Device-Secret", "no"); st != 401 {
		t.Fatal("wrong secret:", st)
	}
	if st, o := dev.call("POST", path, obj{"temp": 7.5}, "X-Device-Secret", key); st != 200 || o["ok"] != true {
		t.Fatal(st, o)
	}
	r.waitValue(id, "temp", 7.5)
	r.waitState(id, "online")

	// Basic and Digest.
	q, _ := http.NewRequest("POST", r.base+path, strings.NewReader(`{"temp":8}`))
	q.SetBasicAuth("H-1", key)
	if a, err := http.DefaultClient.Do(q); err != nil || a.StatusCode != 200 {
		t.Fatal("basic:", err, a.StatusCode)
	}
	r.waitValue(id, "temp", 8)
	a, err := http.Post(r.base+path, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var ch string
	for _, h := range a.Header.Values("WWW-Authenticate") {
		if strings.HasPrefix(h, "Digest") {
			ch = h
		}
	}
	part := func(k string) string { s := ch[strings.Index(ch, k+`="`)+len(k)+2:]; return s[:strings.Index(s, `"`)] }
	h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	send := func(resp func(string) string, nonce string) int {
		ha1, ha2 := h("H-1:"+part("realm")+":"+key), h("POST:"+path)
		q, _ := http.NewRequest("POST", r.base+path, strings.NewReader(`{"temp":9}`))
		q.Header.Set("Authorization", fmt.Sprintf(`Digest username="H-1", realm="%s", nonce="%s", uri="%s", qop=auth, nc=00000001, cnonce="abc", response="%s"`,
			part("realm"), nonce, path, resp(h(ha1+":"+nonce+":00000001:abc:auth:"+ha2))))
		a, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		return a.StatusCode
	}
	if st := send(func(s string) string { return s }, part("nonce")); st != 200 {
		t.Fatal("digest:", st)
	}
	r.waitValue(id, "temp", 9)
	if st := send(func(s string) string { return h(s) }, part("nonce")); st != 401 {
		t.Fatal("wrong digest:", st)
	}
	if st := send(func(s string) string { return s }, "made-up"); st != 401 {
		t.Fatal("made-up nonce:", st)
	}

	// A command waits until the device asks.
	c := r.command(id, obj{"kind": "property", "params": obj{"sw": true}})
	_, o := dev.call("POST", "/d/web1/H-1/beat", obj{}, "X-Device-Secret", key)
	l, _ := o["commands"].([]any)
	if len(l) != 1 || l[0].(obj)["no"] != c["no"] {
		t.Fatalf("waiting commands: %v", o)
	}
	dev.call("POST", "/d/web1/H-1/reply", obj{"no": c["no"], "ok": true}, "X-Device-Secret", key)
	until(t, "answered", func() bool { return r.rows("/api/e/command?f.no=" + c["no"].(string))[0]["status"] == "ok" })
	if _, o = dev.call("POST", "/d/web1/H-1/beat", obj{}, "X-Device-Secret", key); len(o["commands"].([]any)) != 0 {
		t.Fatalf("command sent twice: %v", o)
	}
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	var c net.Conn
	var err error
	for range 100 {
		if c, err = net.DialTimeout("tcp", addr, time.Second); err == nil {
			t.Cleanup(func() { c.Close() })
			return c
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal(err)
	return nil
}

func read(t *testing.T, c net.Conn) []byte {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
	b := make([]byte, 4096)
	n, err := c.Read(b)
	if err != nil {
		t.Fatal("read:", err)
	}
	return b[:n]
}

const tcpScript = `
// frame: AA len cmd data… sum
function decode(bytes, ctx) {
  if (bytes[2] === 1) return { props: { temp: (bytes[3] << 8 | bytes[4]) / 10, hum: bytes[5] }, answer: null };
  if (bytes[2] === 2) return { kind: "reply", no: String(bytes[3]), ok: bytes[4] === 0 };
  return null;
}
function encode(cmd) {
  if (cmd.kind === "property" && "sw" in cmd.params) return [0xAA, 5, 0x10, cmd.params.sw ? 1 : 0, 0x55];
  throw new Error("not supported");
}`

func TestTCPScript(t *testing.T) {
	r := boot(t)
	p := r.product("tcp1", "script", obj{"transport": "tcp", "authMode": "none"})
	guarded := r.product("tcp2", "script", obj{"transport": "tcp"})
	r.device(guarded, "T-9", nil)
	r.add("script", obj{"productId": p, "name": "v1", "kind": "codec", "code": tcpScript, "active": true})
	id, _ := r.device(p, "T-1", nil)
	addr := free(t, "tcp")
	r.add("channel", obj{"name": "tcp", "kind": "tcp_server", "addr": addr, "productId": p, "enabled": true, "config": obj{
		"frame": obj{"mode": "length", "header": "AA", "offset": 1, "bytes": 1}, "register": obj{"mode": "regex", "pattern": `^REG:(?P<code>[\w-]+)`, "answer": "OK"},
		"beat": obj{"text": "PING", "answer": "PONG"}}})
	c := dial(t, addr)
	fmt.Fprint(c, "REG:T-1")
	if b := read(t, c); string(b) != "OK" {
		t.Fatalf("sign-in answer: %q", b)
	}
	r.waitState(id, "online")
	// Two frames in one packet, the third one cut in half.
	_, _ = c.Write([]byte{0xAA, 7, 1, 0, 200, 50, 0, 0xAA, 7, 1, 0, 210, 51, 0, 0xAA, 7, 1})
	r.waitValue(id, "temp", 21)
	_, _ = c.Write([]byte{0, 220, 52, 0})
	r.waitValue(id, "temp", 22)
	r.waitValue(id, "hum", 52)
	r.command(id, obj{"kind": "property", "params": obj{"sw": true}})
	if b := read(t, c); !bytes.Equal(b, []byte{0xAA, 5, 0x10, 1, 0x55}) {
		t.Fatalf("command bytes: % x", b)
	}
	if x := r.command(id, obj{"kind": "property", "params": obj{"note": "x"}, "wait": true}); x["status"] != "failed" {
		t.Fatalf("script error: %v", x)
	}
	c.Close()
	r.waitState(id, "offline")

	// Unknown devices, and devices whose product asks for a secret, get no answer to a bare registration packet.
	for _, x := range []string{"NOBODY", "T-9"} {
		c = dial(t, addr)
		fmt.Fprint(c, "REG:"+x)
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		if n, err := c.Read(make([]byte, 10)); err == nil {
			t.Fatalf("%s got %d bytes", x, n)
		}
	}
	// Registration and data in one packet.
	c = dial(t, addr)
	_, _ = c.Write(append([]byte("REG:T-1"), 0xAA, 7, 1, 1, 0, 60, 0))
	r.waitValue(id, "temp", 25.6)
}

func TestUDP(t *testing.T) {
	r := boot(t)
	p := r.product("udp1", "json", obj{"transport": "udp", "authMode": "none"})
	id, _ := r.device(p, "U-1", nil)
	addr := free(t, "udp")
	r.add("channel", obj{"name": "udp", "kind": "udp_server", "addr": addr, "productId": p, "enabled": true, "config": obj{"register": obj{"mode": "json"}}})
	c, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	until(t, "value over UDP", func() bool {
		_, _ = c.Write([]byte(`{"device":"U-1","props":{"temp":4}}`))
		time.Sleep(60 * time.Millisecond)
		return fmt.Sprint(r.value(id, "temp")) == "4"
	})
	r.command(id, obj{"kind": "property", "params": obj{"sw": true}})
	b := make([]byte, 2000)
	_ = c.SetReadDeadline(time.Now().Add(6 * time.Second))
	for {
		n, err := c.Read(b)
		if err != nil {
			t.Fatal("command over UDP:", err)
		}
		if strings.Contains(string(b[:n]), `"sw":true`) {
			break
		}
	}
}
