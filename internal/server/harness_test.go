package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"smartiot/internal/conf"
)

// rig is a complete server on free ports with an empty database.
type rig struct {
	t *testing.T
	s *Server
	*client
}

// client is one signed-in user.
type client struct {
	t     *testing.T
	base  string
	token string
}

type obj = map[string]any

var nextPort atomic.Int32

// Parts of the suite that run at the same time get their own ports: SMARTIOT_TEST_PART = 0 to 7.
var firstPort = func() int32 {
	n, _ := strconv.Atoi(os.Getenv("SMARTIOT_TEST_PART"))
	return int32(21000 + n%8*1000)
}()

// free returns an address nobody uses. The range lies outside the ports that systems hand out for outgoing connections.
func free(t *testing.T, network string) string {
	t.Helper()
	for range 2000 {
		a := fmt.Sprintf("127.0.0.1:%d", firstPort+nextPort.Add(1)%1000)
		if network == "udp" {
			if c, err := net.ListenPacket("udp", a); err == nil {
				c.Close()
				return a
			}
		} else if l, err := net.Listen("tcp", a); err == nil {
			l.Close()
			return a
		}
	}
	t.Fatal("no free port")
	return ""
}

func TestMain(m *testing.M) {
	lv := slog.LevelWarn
	if os.Getenv("SMARTIOT_TEST_LOG") != "" {
		lv = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lv})))
	os.Setenv("SMARTIOT_ADMIN_PASSWORD", "Test-1234")
	os.Exit(m.Run())
}

func boot(t *testing.T, change ...func(*conf.Config)) *rig {
	t.Helper()
	t.Parallel()
	return start(t, change...)
}

// pgDatabase creates an empty database on the server of SMARTIOT_TEST_PG and returns its address.
func pgDatabase(t *testing.T) string {
	t.Helper()
	addr := os.Getenv("SMARTIOT_TEST_PG")
	if addr == "" {
		t.Skip("SMARTIOT_TEST_PG is not set")
	}
	db, err := sql.Open("pgx", "postgres://smartiot@"+addr+"/postgres")
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("test_%d_%d", os.Getpid(), nextPort.Add(1))
	if _, err := db.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); db.Close() })
	return "postgres://smartiot@" + addr + "/" + name
}

// database gives the configuration an empty database of its own, of the kind that is tested.
func database(t *testing.T, c *conf.Config) {
	t.Helper()
	c.DB.DSN = c.Data + "/t.db"
	if d := os.Getenv("SMARTIOT_TEST_DB"); d == "postgres" {
		c.DB.Driver, c.DB.DSN, c.DB.MaxOpen = d, pgDatabase(t), 8
	}
}

func start(t *testing.T, change ...func(*conf.Config)) *rig {
	t.Helper()
	c := conf.Default()
	c.Data = t.TempDir()
	database(t, c)
	c.Secret = "test-secret-test-secret-test-1234"
	c.Node = "n1"
	c.Listen = "127.0.0.1:0"
	c.MQTT.Listen, c.MQTT.WS = free(t, "tcp"), free(t, "tcp")
	for _, f := range change {
		f(c)
	}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, s: s, client: &client{t: t, base: "http://" + s.Addr}}
	t.Cleanup(s.Stop)
	r.login("admin", "Test-1234")
	return r
}

func (c *client) login(user, pw string) {
	c.t.Helper()
	c.token = ""
	c.token = c.ok("POST", "/api/login", obj{"username": user, "password": pw})["token"].(string)
}

// as signs in another user.
func (r *rig) as(user, pw string) *client {
	c := &client{t: r.t, base: r.base}
	c.login(user, pw)
	return c
}

func (c *client) raw(method, path string, body any, head ...string) (int, []byte) {
	c.t.Helper()
	var rd io.Reader
	switch x := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(x)
	case string:
		rd = strings.NewReader(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	q, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if c.token != "" {
		q.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(head); i += 2 {
		q.Header.Set(head[i], head[i+1])
	}
	p, err := http.DefaultClient.Do(q)
	if err != nil {
		c.t.Fatal(err)
	}
	defer p.Body.Close()
	b, err := io.ReadAll(p.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return p.StatusCode, b
}

// call sends a request and decodes the answer.
func (c *client) call(method, path string, body any, head ...string) (int, obj) {
	c.t.Helper()
	st, b := c.raw(method, path, body, head...)
	out := obj{}
	if len(b) > 0 && b[0] == '{' {
		if err := json.Unmarshal(b, &out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	} else if len(b) > 0 {
		var v any
		if json.Unmarshal(b, &v) == nil {
			out["list"] = v
		}
	}
	return st, out
}

func (c *client) ok(method, path string, body any) obj {
	c.t.Helper()
	st, o := c.call(method, path, body)
	if st != 200 {
		c.t.Fatalf("%s %s: %d %v", method, path, st, o)
	}
	return o
}

// fails expects an error status and returns its text.
func (c *client) fails(want int, method, path string, body any) string {
	c.t.Helper()
	st, o := c.call(method, path, body)
	if st != want {
		c.t.Fatalf("%s %s: got %d %v, want %d", method, path, st, o, want)
	}
	return fmt.Sprint(o["error"])
}

func (c *client) add(entity string, body obj) int64 {
	c.t.Helper()
	return num(c.ok("POST", "/api/e/"+entity, body)["id"])
}

// form packs a file the way a browser sends it.
func form(t *testing.T, field, name string, b []byte) (body []byte, kind string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	p, _ := w.CreateFormFile(field, name)
	_, _ = p.Write(b)
	_ = w.Close()
	return buf.Bytes(), w.FormDataContentType()
}

// upload stores a file and returns its record.
func (c *client) upload(name string, b []byte) obj {
	c.t.Helper()
	body, kind := form(c.t, "file", name, b)
	st, o := c.call("POST", "/api/files", body, "Content-Type", kind)
	if st != 200 {
		c.t.Fatalf("upload: %d %v", st, o)
	}
	return o
}

// row reads one record.
func (c *client) row(entity string, id int64) obj {
	c.t.Helper()
	x, _ := c.ok("GET", fmt.Sprintf("/api/e/%s/%d", entity, id), nil)["row"].(obj)
	return x
}

func (c *client) rows(path string) []obj {
	c.t.Helper()
	l, _ := c.ok("GET", path, nil)["rows"].([]any)
	out := make([]obj, len(l))
	for i, x := range l {
		out[i] = x.(obj)
	}
	return out
}

func num(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		var n int64
		_, _ = fmt.Sscan(x, &n)
		return n
	}
	return 0
}

// until polls a condition; the message is only built on failure.
func until(t *testing.T, what string, f func() bool) {
	t.Helper()
	end := time.Now().Add(8 * time.Second)
	for !f() {
		if time.Now().After(end) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// product creates a released product with a thing model.
func (c *client) product(key, codec string, more obj) int64 {
	c.t.Helper()
	b := obj{"key": key, "name": "P " + key, "codec": codec, "nodeType": "direct", "transport": "mqtt", "authMode": "device"}
	for k, v := range more {
		b[k] = v
	}
	id := c.add("product", b)
	c.ok("PUT", fmt.Sprintf("/api/product/%d/tsl", id), obj{
		"properties": []obj{
			{"id": "temp", "name": "温度", "type": "float", "unit": "°C", "digits": 1, "min": -40, "max": 125},
			{"id": "hum", "name": "湿度", "type": "int", "unit": "%"},
			{"id": "sw", "name": "开关", "type": "bool", "write": true},
			{"id": "setp", "name": "设定值", "type": "float", "write": true, "min": 0, "max": 100},
			{"id": "mode", "name": "模式", "type": "enum", "write": true, "enum": obj{"0": "停", "1": "自动", "2": "手动"}},
			{"id": "note", "name": "说明", "type": "text", "write": true},
			{"id": "feel", "name": "体感", "type": "float", "formula": "temp + hum / 10"},
		},
		"services": []obj{{"id": "reboot", "name": "重启", "input": []obj{{"id": "delay", "name": "延时", "type": "int"}}}},
		"events":   []obj{{"id": "hot", "name": "过热", "level": "warn", "output": []obj{{"id": "t", "name": "温度", "type": "float"}}}},
	})
	c.ok("POST", fmt.Sprintf("/api/product/%d/release", id), nil)
	return id
}

// device creates a device and returns its id and secret.
func (c *client) device(product int64, code string, more obj) (int64, string) {
	c.t.Helper()
	b := obj{"productId": product, "code": code, "name": "D " + code}
	for k, v := range more {
		b[k] = v
	}
	id := c.add("device", b)
	return id, fmt.Sprint(c.ok("GET", fmt.Sprintf("/api/device/%d/secret", id), nil)["secret"])
}

func (c *client) detail(id int64) obj {
	c.t.Helper()
	return c.ok("GET", fmt.Sprintf("/api/device/%d", id), nil)
}

// value is the current value of a property.
func (c *client) value(id int64, prop string) any {
	c.t.Helper()
	r, _ := c.detail(id)["reported"].(obj)
	switch x := r[prop].(type) {
	case []any:
		return x[0]
	case obj:
		return x["v"]
	}
	return nil
}

func (c *client) waitValue(id int64, prop string, want any) {
	c.t.Helper()
	var got any
	end := time.Now().Add(8 * time.Second)
	for {
		if got = c.value(id, prop); fmt.Sprint(got) == fmt.Sprint(want) {
			return
		}
		if time.Now().After(end) {
			c.t.Fatalf("device %d: %s is %v, want %v; reported: %v", id, prop, got, want, c.detail(id)["reported"])
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (c *client) waitState(id int64, want string) {
	c.t.Helper()
	until(c.t, fmt.Sprintf("device %d becomes %s (is %v)", id, want, c.detail(id)["state"]), func() bool { return c.detail(id)["state"] == want })
}

func (c *client) command(id int64, body obj) obj {
	c.t.Helper()
	return c.ok("POST", fmt.Sprintf("/api/device/%d/command", id), body)
}

// ws opens the live channel.
func (c *client) ws(sub obj) *websocket.Conn {
	c.t.Helper()
	w, p, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(c.base, "http")+"/ws?token="+c.token, nil)
	if err != nil {
		c.t.Fatal(err, p)
	}
	c.t.Cleanup(func() { w.Close() })
	if err := w.WriteJSON(sub); err != nil {
		c.t.Fatal(err)
	}
	return w
}
