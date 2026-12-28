package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"smartiot/internal/model"
)

// workbook makes a sheet from rows.
func workbook(t *testing.T, rows [][]any) []byte {
	t.Helper()
	x := excelize.NewFile()
	defer x.Close()
	for i, l := range rows {
		c, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := x.SetSheetRow("Sheet1", c, &l); err != nil {
			t.Fatal(err)
		}
	}
	b, err := x.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (c *client) importRows(entity string, rows [][]any) (ok int64, failed string) {
	c.t.Helper()
	body, kind := form(c.t, "file", "x.xlsx", workbook(c.t, rows))
	st, o := c.call("POST", "/api/e/"+entity+"/import", body, "Content-Type", kind)
	if st != 200 {
		c.t.Fatalf("import: %d %v", st, o)
	}
	return num(o["ok"]), fmt.Sprint(o["failed"])
}

func ids(l []obj) (out []int64) {
	for _, x := range l {
		out = append(out, num(x["id"]))
	}
	slices.Sort(out)
	return
}

func TestSheets(t *testing.T) {
	r := boot(t)
	p := r.product("sh", "json", nil)
	g := r.add("device_group", obj{"name": "一车间"})

	// The template tells what to fill in; its note row is skipped when it comes back.
	st, b := r.raw("GET", "/api/e/device/template", nil)
	if st != 200 {
		t.Fatal(st)
	}
	tpl := sheet(t, b)
	if len(tpl) != 2 || !slices.Contains(tpl[0], "设备名称") || slices.Contains(tpl[0], "设备密钥") || !strings.HasPrefix(tpl[1][0], "#") {
		t.Fatalf("template: %v", tpl)
	}
	note := []any{"#x"}
	n, bad := r.importRows("device", [][]any{
		{"设备编号", "设备名称", "产品", "分组", "启用", "没有这一列"}, note,
		{"SH-1", "一号", "P sh", "一车间", "是", "x"},
		{"SH-2", "=1+2", "sh", "", "否", ""},
		{"", "", "", ""},
		{"SH-1", "重复", "sh"},
		{"SH-3", "没有产品", "nothing"},
		{"SH-4", "错的是否", "sh", "", "也许"},
		{"SH-5", "没有的分组", "sh", "二车间"},
		{"SH-6", "", "sh"},
	})
	if n != 2 {
		t.Fatalf("%d imported, failed: %s", n, bad)
	}
	for _, x := range []string{"row:6", "产品里没有“nothing”", "row:7", "启用要填“是”或“否”", "分组里没有“二车间”", "row:10"} {
		if !strings.Contains(bad, x) {
			t.Errorf("%q is missing in %s", x, bad)
		}
	}
	a := r.rows("/api/e/device?f.code=SH-1")[0]
	if num(a["groupId"]) != g || a["enabled"] != true {
		t.Fatalf("first row: %v", a)
	}
	if x := r.rows("/api/e/device?f.code=SH-2")[0]; x["enabled"] != false {
		t.Fatalf("second row: %v", x)
	}

	// The export writes names instead of numbers, and text that looks like a formula stays text.
	st, b = r.raw("GET", "/api/e/device/export?sort=id", nil)
	out := sheet(t, b)
	if st != 200 || len(out) != 3 {
		t.Fatal(st, out)
	}
	col := func(row int, name string) string {
		if i := slices.Index(out[0], name); i >= 0 && i < len(out[row]) {
			return out[row][i]
		}
		return ""
	}
	if col(1, "产品") != "P sh" || col(1, "分组") != "一车间" || col(1, "启用") != "是" || col(2, "设备名称") != "'=1+2" || slices.Contains(out[0], "设备密钥") {
		t.Fatalf("export: %v", out)
	}
	_, b = r.raw("GET", "/api/e/device/export", nil, "X-Lang", "en-US")
	if out = sheet(t, b); !slices.Contains(out[0], "Device name") && !slices.Contains(out[0], "Name") {
		t.Fatalf("English export: %v", out[0])
	}
	body, kind := form(t, "file", "x.xlsx", []byte("not a workbook"))
	if st, _ := r.call("POST", "/api/e/device/import", body, "Content-Type", kind); st != 400 {
		t.Fatal("rubbish:", st)
	}

	// Delete several: all or none.
	l := ids(r.rows("/api/e/device"))
	r.fails(404, "POST", "/api/e/device/delete", obj{"ids": append(slices.Clone(l), 99999)})
	if len(r.rows("/api/e/device")) != 2 {
		t.Fatal("deleted in part")
	}
	r.ok("POST", "/api/e/device/delete", obj{"ids": l})
	if len(r.rows("/api/e/device")) != 0 {
		t.Fatal("not deleted")
	}
	_ = p
}

func TestManyDevices(t *testing.T) {
	r := boot(t)
	p := r.product("md", "json", nil)
	top := r.add("device_group", obj{"name": "厂"})
	sub := r.add("device_group", obj{"name": "线", "parentId": top})
	r.fails(400, "PUT", fmt.Sprintf("/api/e/device_group/%d", top), obj{"parentId": sub})

	// Codes for production: the sheet has what the label and the device need.
	st, b := r.raw("POST", "/api/device/generate", obj{"productId": p, "count": 3, "prefix": "MD-", "start": 9, "digits": 4, "groupId": sub})
	l := sheet(t, b)
	if st != 200 || len(l) != 4 || l[1][0] != "MD-0009" || l[3][0] != "MD-0011" || l[1][3] != "md/MD-0009" {
		t.Fatal(st, l)
	}
	r.fails(409, "POST", "/api/device/generate", obj{"productId": p, "count": 3, "prefix": "MD-", "start": 11, "digits": 4})
	r.fails(400, "POST", "/api/device/generate", obj{"productId": p, "count": 1, "prefix": "空 格"})
	if st, _ := r.raw("POST", "/api/device/generate", obj{"productId": p, "count": 2}); st != 200 {
		t.Fatal(st)
	}
	r.httpPost("MD-0009", l[1][1], `{"temp":21.5}`)
	all := r.rows("/api/e/device?sort=id")
	if len(all) != 5 {
		t.Fatalf("%d devices", len(all))
	}
	one, two, three := num(all[0]["id"]), num(all[1]["id"]), num(all[2]["id"])
	r.waitValue(one, "temp", 21.5)
	if x := r.rows(fmt.Sprintf("/api/e/device?group=%d", top)); len(x) != 3 {
		t.Fatalf("devices below the upper group: %d", len(x))
	}

	// Batches.
	many := func(action string, value int64, id ...int64) int64 {
		t.Helper()
		return num(r.ok("POST", "/api/device/batch", obj{"ids": id, "action": action, "value": value})["done"])
	}
	if many("disable", 0, one, two) != 2 || r.row("device", two)["enabled"] != false || many("enable", 0, one, two) != 2 {
		t.Fatal("enable and disable")
	}
	dept := r.add("dept", obj{"name": "生产部", "enabled": true})
	if many("dept", dept, one) != 1 || num(r.row("device", one)["deptId"]) != dept || many("group", top, two) != 1 || num(r.row("device", two)["groupId"]) != top {
		t.Fatal("department and group")
	}
	for _, x := range []obj{{"ids": []int64{one}, "action": "group", "value": 9999}, {"ids": []int64{one}, "action": "gateway", "value": one}, {"ids": []int64{}, "action": "enable"}, {"ids": []int64{one}, "action": "explode"}} {
		if st, o := r.call("POST", "/api/device/batch", x); st != 400 && st != 404 {
			t.Errorf("%v: %d %v", x, st, o)
		}
	}
	gw := r.product("mg", "json", obj{"nodeType": "gateway"})
	g1, _ := r.device(gw, "MG-1", nil)
	g2, _ := r.device(gw, "MG-2", nil)
	if many("gateway", g1, two, three) != 2 {
		t.Fatal("gateway")
	}
	r.fails(400, "POST", "/api/device/batch", obj{"ids": []int64{g1}, "action": "gateway", "value": g2})   // has devices of its own
	r.fails(400, "POST", "/api/device/batch", obj{"ids": []int64{one}, "action": "gateway", "value": two}) // is itself below one
	many("gateway", 0, two, three)

	// One command for several devices; each failure is named.
	r.s.App.DB.Model(&model.Device{}).Where("id = ?", two).Update("enabled", false)
	r.s.Core.Changed("device", two)
	o := r.ok("POST", "/api/device/command", obj{"ids": []int64{one, two, 9999}, "kind": "property", "params": obj{"sw": true}, "queue": true})
	if num(o["sent"]) != 1 || len(o["failed"].([]any)) != 2 {
		t.Fatalf("commands: %v", o)
	}
	r.fails(400, "POST", "/api/device/command", obj{"ids": []int64{}, "kind": "property"})

	// The message log of one device, for a limited time.
	raw := fmt.Sprintf("/api/device/%d/raw", one)
	if o = r.ok("GET", raw, nil); len(o["rows"].([]any)) != 0 {
		t.Fatalf("log without asking: %v", o)
	}
	r.fails(400, "POST", fmt.Sprintf("/api/device/%d/trace", one), obj{"minutes": 100000})
	r.ok("POST", fmt.Sprintf("/api/device/%d/trace", one), obj{"minutes": 5})
	until(t, "the log is on", func() bool { return num(r.ok("GET", raw, nil)["until"]) > time.Now().Unix() })
	r.httpPost("MD-0009", l[1][1], `{"temp":22.5}`)
	until(t, "a message in the log", func() bool {
		x := r.ok("GET", raw, nil)["rows"].([]any)
		return len(x) > 0 && strings.Contains(fmt.Sprint(x), "22.5")
	})
	x0 := r.ok("GET", raw, nil)["rows"].([]any)
	if o = r.ok("GET", fmt.Sprintf("%s?before=%d", raw, num(at(x0, len(x0)-1, "id"))), nil); len(o["rows"].([]any)) != 0 {
		t.Fatalf("older messages: %v", o)
	}

	// Board.
	if err := r.s.App.DB.Create(&model.Alert{TenantID: 1, DeviceID: three, Name: "热", Status: "open"}).Error; err != nil {
		t.Fatal(err)
	}
	x := r.ok("GET", "/api/device/board", nil)
	if num(x["total"]) != 7 || num(at(x, "rows", 0, "id")) != three || at(x, "rows", 0, "alarm") != true || at(x, "rows", 1, "alarm") != false {
		t.Fatalf("board: %v", x)
	}
	if o = r.ok("GET", fmt.Sprintf("/api/product/%d/access", p), nil); !strings.Contains(fmt.Sprint(o), "md") {
		t.Fatalf("access: %v", o)
	}
}

// httpPost lets a device report over HTTP.
func (r *rig) httpPost(code, secret, body string) {
	r.t.Helper()
	key := strings.ToLower(strings.SplitN(code, "-", 2)[0])
	st, b := (&client{t: r.t, base: r.base}).raw("POST", "/d/"+key+"/"+code+"/property", body, "X-Device-Secret", secret)
	if st != 200 {
		r.t.Fatalf("report of %s: %d %s", code, st, b)
	}
}

func TestJobs(t *testing.T) {
	r := boot(t)
	p := r.product("jb", "json", nil)
	id, _ := r.device(p, "JB-1", nil)
	hook := newInbox(t)
	run := func(want int, b obj) string {
		t.Helper()
		b["cron"], b["enabled"], b["name"] = "0 3 * * *", true, fmt.Sprint(b["kind"])
		j := r.add("job", b)
		st, o := r.call("POST", fmt.Sprintf("/api/job/%d/run", j), nil)
		if st != want {
			t.Fatalf("%v: %d %v", b, st, o)
		}
		if x := r.row("job", j); x["lastOk"] != (want == 200) || x["lastAt"] == nil {
			t.Fatalf("result not kept: %v", x)
		}
		return fmt.Sprint(o["message"], o["error"])
	}
	r.fails(400, "POST", "/api/e/job", obj{"name": "x", "kind": "http", "cron": "99 * * * *"})

	if s := run(200, obj{"kind": "command", "params": obj{"devices": []int64{id, 999}, "kind": "property", "params": obj{"sw": true}}}); !strings.Contains(s, "1 / 2") {
		t.Fatal(s)
	}
	if l := r.rows(fmt.Sprintf("/api/e/command?f.deviceId=%d", id)); len(l) != 1 || l[0]["status"] != "pending" {
		t.Fatalf("command: %v", l)
	}
	run(400, obj{"kind": "command", "params": obj{"devices": []int64{999}, "kind": "property", "params": obj{"sw": true}}})
	run(400, obj{"kind": "command", "params": obj{}})
	run(200, obj{"kind": "http", "params": obj{"url": hook.URL + "/job?x=1", "method": "POST", "body": `{"a":5}`, "headers": obj{"X-Signature": "s"}}})
	if g := hook.all(); len(g) != 1 || g[0]["a"] != 5.0 || g[0]["_path"] != "/job" || g[0]["_sig"] != "s" {
		t.Fatalf("call: %v", g)
	}
	run(400, obj{"kind": "http", "params": obj{}})

	// Clean-up: old logs go, new ones stay.
	old := time.Now().AddDate(0, 0, -200)
	r.s.App.DB.Create(&[]model.DeviceEvent{{TenantID: 1, DeviceID: id, Ident: "a", CreatedAt: old}, {TenantID: 1, DeviceID: id, Ident: "b", CreatedAt: time.Now()}})
	r.s.App.DB.Create(&[]model.RawLog{{TenantID: 1, DeviceID: id, CreatedAt: time.Now().AddDate(0, 0, -8)}, {TenantID: 1, DeviceID: id, CreatedAt: time.Now().AddDate(0, 0, -6)}})
	run(200, obj{"kind": "clean"})
	var events, raws int64
	r.s.App.DB.Model(&model.DeviceEvent{}).Count(&events)
	r.s.App.DB.Model(&model.RawLog{}).Count(&raws)
	if events != 1 || raws != 1 {
		t.Fatal(events, raws)
	}

}
