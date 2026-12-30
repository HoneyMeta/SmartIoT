package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"smartiot/internal/db"
	"smartiot/internal/model"
)

func TestPages(t *testing.T) {
	r := boot(t)
	st, b := r.raw("GET", "/", nil)
	if st != 200 || !strings.Contains(string(b), "<html") && !strings.Contains(string(b), "<!doctype") {
		t.Fatalf("start page: %d %.80s", st, b)
	}
	if st, _ := r.raw("GET", "/devices/3", nil); st != 200 {
		t.Fatal("a page path must give the start page, got", st)
	}
	if st, _ := r.raw("GET", "/assets/none.js", nil); st != 404 {
		t.Fatal("missing file:", st)
	}
	if st, _ := r.raw("GET", "/api/none", nil); st != 404 {
		t.Fatal("missing API:", st)
	}
	m := r.ok("GET", "/api/meta", nil)
	if len(m) == 0 {
		t.Fatal("no metadata")
	}
	r.ok("GET", "/api/me", nil)
	r.ok("GET", "/api/public", nil)
	r.ok("GET", "/api/home", nil)
	status := r.ok("GET", "/api/server", nil)
	if num(at(status, "activity", "calls")) == 0 || num(at(status, "devices", "capacity")) == 0 {
		t.Fatal("missing server diagnostics")
	}
}

// The first page after an installation: there is nothing to count yet, but a page still expects lists.
func TestNothingYet(t *testing.T) {
	r := boot(t)
	for path, names := range map[string][]string{
		"/api/home":        {"states", "products", "trend"},
		"/api/alert/stats": {"levels", "left", "status", "devices", "days"},
	} {
		m := r.ok("GET", path, nil)
		for _, n := range names {
			if _, ok := m[n].([]any); !ok {
				t.Errorf("%s: %s is %v", path, n, m[n])
			}
		}
	}
}

// Every registered table must list, filter, sort, search and give a template without an SQL error on the database in use.
func TestEveryEntity(t *testing.T) {
	r := boot(t)
	ents, _ := r.ok("GET", "/api/meta", nil)["entities"].(obj)
	if len(ents) < 15 {
		t.Fatalf("only %d entities", len(ents))
	}
	for name, x := range ents {
		e := x.(obj)
		base := "/api/e/" + name
		if st, o := r.call("GET", base+"?q=x&size=5", nil); st != 200 {
			t.Errorf("%s list: %d %v", name, st, o)
			continue
		}
		fields, _ := e["fields"].([]any)
		for _, f := range fields {
			k := fmt.Sprint(f.(obj)["name"])
			if st, o := r.call("GET", base+"?sort="+k, nil); st != 200 && st != 400 {
				t.Errorf("%s sort by %s: %d %v", name, k, st, o)
			}
			if st, o := r.call("GET", base+"?f."+k+"=1", nil); st != 200 && st != 400 {
				t.Errorf("%s filter by %s: %d %v", name, k, st, o)
			}
		}
		if st, o := r.call("GET", base+"/options", nil); st != 200 && st != 404 { // 404: a table without a name column has no choices
			t.Errorf("%s options: %d %v", name, st, o)
		}
		if st, _ := r.call("GET", base+"/999999", nil); st != 404 {
			t.Errorf("%s missing record: %d", name, st)
		}
	}
}

func TestLoginGuard(t *testing.T) {
	r := boot(t)
	c := &client{t: t, base: r.base}
	c.fails(401, "GET", "/api/me", nil)
	c.fails(401, "GET", "/api/e/device", nil)
	for range 3 {
		c.fails(400, "POST", "/api/login", obj{"username": "admin", "password": "wrong"})
	}
	// Now even the right password needs the picture code.
	if m := c.fails(400, "POST", "/api/login", obj{"username": "admin", "password": "Test-1234"}); !strings.Contains(m, "验证码") {
		t.Fatal(m)
	}
	for range 12 {
		c.call("POST", "/api/login", obj{"username": "someone", "password": "x"})
	}
	old := r.token
	r.ok("POST", "/api/logout", nil)
	r.token = old
	r.fails(401, "GET", "/api/me", nil)
}

// A database whose passwords were encrypted with another key must not start: nothing stored in it could be used.
func TestOtherSecret(t *testing.T) {
	r := boot(t)
	r.s.Stop()
	try := func() error {
		s, err := New(r.s.Conf)
		if s != nil {
			s.Stop()
		}
		return err
	}
	if err := try(); err != nil {
		t.Fatalf("with its own key: %v", err)
	}
	// What another key has written looks like this. The key itself is common to all tests of this program, so it cannot be changed here.
	other := "enc:" + strings.Repeat("Ab3x", 16)
	g, err := db.Open(r.s.Conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Model(&model.Setting{}).Where("tenant_id = 0 AND key_ = ?", "secret_check").Update("value", other).Error; err != nil {
		t.Fatal(err)
	}
	if d, err := g.DB(); err == nil {
		d.Close()
	}
	if err := try(); err == nil || !strings.Contains(err.Error(), "secret.key") {
		t.Fatalf("started with another key: %v", err)
	}
}

func TestDataScope(t *testing.T) {
	r := boot(t)
	d1 := r.add("dept", obj{"name": "一车间"})
	d2 := r.add("dept", obj{"name": "二车间"})
	role := r.add("role", obj{"name": "只看本部门", "code": "local", "scope": "dept", "perms": []string{"device:read", "device:update", "product:read"}, "enabled": true})
	r.add("user", obj{"username": "u1", "name": "U1", "password": "User-12345", "deptId": d1, "roles": []int64{role}, "enabled": true})
	u := r.as("u1", "User-12345")
	p := r.product("p1", "json", nil)
	a, _ := r.device(p, "S-1", obj{"deptId": d1})
	b, _ := r.device(p, "S-2", obj{"deptId": d2})
	l := u.rows("/api/e/device")
	if len(l) != 1 || num(l[0]["id"]) != a {
		t.Fatalf("scope: %v", l)
	}
	u.fails(404, "GET", fmt.Sprintf("/api/device/%d", b), nil)
	u.fails(403, "POST", "/api/e/device", obj{"productId": p, "code": "S-3", "name": "x"})
	u.fails(403, "POST", fmt.Sprintf("/api/device/%d/command", a), obj{"kind": "property", "params": obj{"sw": true}})

}

// Long texts and names of the full length in Chinese must come back unchanged from every database.
func TestLongTexts(t *testing.T) {
	r := boot(t)
	name := strings.Repeat("蜂", 128)
	id := r.product("long", "json", obj{"name": name})
	if got := r.row("product", id)["name"]; got != name {
		t.Fatalf("name: %d characters came back", len([]rune(fmt.Sprint(got))))
	}
	sid := r.add("script", obj{"productId": id, "name": "s", "kind": "codec", "code": ""})
	for _, n := range []int{0, 1, 1300, 3999, 4001, 12000, 33000, 400000} {
		text := strings.Repeat("a'蜂\"\\\n", n/6) + strings.Repeat("元", n%6)
		r.ok("PUT", fmt.Sprintf("/api/e/script/%d", sid), obj{"code": text})
		if got, _ := r.row("script", sid)["code"].(string); got != text {
			t.Errorf("script of %d characters: %d came back", len([]rune(text)), len([]rune(got)))
		}
		x := r.add("script", obj{"productId": id, "name": "n", "kind": "codec", "code": text})
		if got, _ := r.row("script", x)["code"].(string); got != text {
			t.Errorf("new script of %d characters: %d came back", len([]rune(text)), len([]rune(got)))
		}
	}
}

// The rows of drop-downs come straight from the database, so the names of their columns differ from one kind to another.
func TestOptions(t *testing.T) {
	r := boot(t)
	id := r.product("opt", "json", obj{"name": "泵"})
	var l []obj
	_, b := r.raw("GET", "/api/e/product/options?q=泵&f.nodeType=direct", nil)
	if err := json.Unmarshal(b, &l); err != nil || len(l) != 1 || num(l[0]["id"]) != id || l[0]["label"] != "泵" || l[0]["key"] != "opt" {
		t.Fatalf("product options: %v, %d rows, expected matching id, label and key", err, len(l))
	}
	did, _ := r.device(id, "OPT-D1", obj{"name": "进口泵 A"})
	_, b = r.raw("GET", fmt.Sprintf("/api/e/device/options?ids=%d", did), nil)
	if err := json.Unmarshal(b, &l); err != nil || len(l) != 1 || num(l[0]["id"]) != did || l[0]["label"] != "进口泵 A" || l[0]["code"] != "OPT-D1" || num(l[0]["productId"]) != id || l[0]["name"] != nil {
		t.Fatalf("device options: %v, %d rows, expected matching id, label, code and productId", err, len(l))
	}
}
