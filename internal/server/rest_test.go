package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestGroups uses groups below groups wherever devices can be named by a group.
func TestGroups(t *testing.T) {
	r := boot(t)
	top := r.add("device_group", obj{"name": "厂区"})
	mid := r.add("device_group", obj{"name": "一号楼", "parentId": top})
	low := r.add("device_group", obj{"name": "机房", "parentId": mid})
	r.fails(400, "PUT", fmt.Sprintf("/api/e/device_group/%d", top), obj{"parentId": low}) // no circles
	p := r.product("meter", "json", nil)
	r.device(p, "G-1", obj{"groupId": low})
	r.device(p, "G-2", obj{"groupId": top})
	r.device(p, "G-3", nil)
	sees := func(g int64) string {
		t.Helper()
		out := []string{}
		for _, x := range r.rows(fmt.Sprintf("/api/e/device?sort=code&group=%d", g)) {
			out = append(out, fmt.Sprint(x["code"]))
		}
		return strings.Join(out, " ")
	}
	for g, want := range map[int64]string{top: "G-1 G-2", mid: "G-1", low: "G-1"} {
		if s := sees(g); s != want {
			t.Errorf("group %d: %s", g, s)
		}
	}

	r.fails(409, "DELETE", fmt.Sprintf("/api/e/device_group/%d", mid), nil) // there is a group below it
}

// A role that sees its department and everything below it.
func TestDepartments(t *testing.T) {
	r := boot(t)
	d1 := r.add("dept", obj{"name": "工厂"})
	d2 := r.add("dept", obj{"name": "车间", "parentId": d1})
	d3 := r.add("dept", obj{"name": "班组", "parentId": d2})
	d4 := r.add("dept", obj{"name": "别处"})
	p := r.product("p", "json", nil)
	for i, d := range []int64{d1, d2, d3, d4} {
		r.device(p, fmt.Sprintf("T-%d", i+1), obj{"deptId": d})
	}
	sees := func(scope string, more obj) string {
		t.Helper()
		in := obj{"name": scope, "code": "r-" + scope, "scope": scope, "perms": []string{"device:read"}, "enabled": true}
		for k, v := range more {
			in[k] = v
		}
		r.add("user", obj{"username": "u-" + scope, "name": "U", "password": "User-12345", "deptId": d2, "roles": []int64{r.add("role", in)}, "enabled": true})
		out := []string{}
		for _, x := range r.as("u-"+scope, "User-12345").rows("/api/e/device?sort=code") {
			out = append(out, fmt.Sprint(x["code"]))
		}
		return strings.Join(out, " ")
	}
	for scope, want := range map[string]string{"all": "T-1 T-2 T-3 T-4", "dept_tree": "T-2 T-3", "dept": "T-2", "self": ""} {
		if s := sees(scope, nil); s != want {
			t.Errorf("%s: %s", scope, s)
		}
	}
	if s := sees("custom", obj{"depts": []int64{d4, d1}}); s != "T-1 T-4" {
		t.Errorf("custom: %s", s)
	}
}

// A product leaves as a file and comes back as a copy; devices that are refused are listed.
func TestProductFile(t *testing.T) {
	r := boot(t)
	if x := r.ok("GET", "/api/product_template/meter_3p", nil); x["key"] != "meter_3p" || len(x["points"].([]any)) < 5 {
		t.Fatalf("template: %v", x)
	}
	r.fails(404, "GET", "/api/product_template/nothing", nil)
	from := num(r.ok("POST", "/api/product_template/meter_3p", obj{"key": "m1"})["id"])
	r.add("script", obj{"productId": from, "name": "s", "kind": "filter", "code": "function transform(m){ return m }", "active": true})
	st, b := r.raw("GET", fmt.Sprintf("/api/product/%d/export", from), nil)
	file := obj{}
	if err := json.Unmarshal(b, &file); err != nil || st != 200 {
		t.Fatal(st, err)
	}
	file["product"].(obj)["key"] = "m2"
	to := num(r.ok("POST", "/api/product/import", file)["id"])
	x, y := r.row("product", from), r.row("product", to)
	for _, k := range []string{"name", "nodeType", "transport", "codec", "authMode", "offlineS", "tsl"} {
		if fmt.Sprint(x[k]) != fmt.Sprint(y[k]) {
			t.Errorf("%s: %v became %v", k, x[k], y[k])
		}
	}
	for _, e := range []string{"poll_point", "script"} {
		if n, m := len(r.rows(fmt.Sprintf("/api/e/%s?size=200&f.productId=%d", e, from))), len(r.rows(fmt.Sprintf("/api/e/%s?size=200&f.productId=%d", e, to))); n == 0 || n != m {
			t.Errorf("%s: %d became %d", e, n, m)
		}
	}
	file["format"] = "other"
	r.fails(400, "POST", "/api/product/import", file)

	p := r.product("known", "json", nil)
	r.device(p, "K-1", nil)
	for _, x := range [][2]string{{"known/K-1", "wrong"}, {"known/K-9", "x"}, {"known/K-9", "x"}, {"nobody/K-9", "x"}} {
		if _, err := r.mqttTry(x[0], x[1]); err == nil {
			t.Fatalf("%v is let in", x)
		}
	}
	type stranger struct {
		Device, Product, Via, Error string
		N                           int
	}
	list := func(c *client, q string) (l []stranger) {
		t.Helper()
		_, b := c.raw("GET", "/api/access/strangers"+q, nil)
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		return l
	}
	l := list(r.client, "?product=known")
	if len(l) != 2 || l[0].Device != "K-9" || l[0].N < 2 || !strings.Contains(l[0].Error, "没有这个设备编号") || l[1].Device != "K-1" || !strings.Contains(l[1].Error, "密钥不对") || l[1].Via != "mqtt" {
		t.Errorf("refused: %+v", l)
	}
	if l := list(r.client, ""); len(l) != 3 {
		t.Errorf("all refused: %+v", l)
	}
}

// Jobs that people plan themselves.
func TestPlannedJobs(t *testing.T) {
	r := boot(t)
	p := r.product("p", "json", nil)
	id, _ := r.device(p, "J-1", nil)
	scene := r.add("scene", obj{"name": "夜间", "mode": "form", "enabled": true, "triggers": []obj{{"type": "manual"}},
		"actions": []obj{{"type": "device", "device": id, "kind": "property", "params": obj{"sw": true}}}})
	run := func(kind string, params obj) string {
		t.Helper()
		j := r.add("job", obj{"name": kind, "kind": kind, "cron": "0 3 * * *", "params": params, "enabled": true})
		_, o := r.call("POST", fmt.Sprintf("/api/job/%d/run", j), nil)
		x := r.row("job", j)
		return fmt.Sprint(x["lastOk"], " ", x["lastMsg"], " ", o["error"])
	}
	if s := run("scene", obj{"scene": scene}); !strings.HasPrefix(s, "true ") {
		t.Error(s)
	}
	until(t, "the scene has run", func() bool { return len(r.rows(fmt.Sprintf("/api/e/command?f.deviceId=%d", id))) == 1 })
	if s := run("scene", obj{}); !strings.HasPrefix(s, "false ") {
		t.Error(s)
	}
	if s := run("scene", obj{"scene": 999}); !strings.Contains(s, "场景不存在") {
		t.Error(s)
	}
}
