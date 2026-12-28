package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestGatewayProductScope(t *testing.T) {
	r := boot(t)
	a := r.product("heat", "json", obj{"nodeType": "sub"})
	b := r.product("flow", "json", obj{"nodeType": "sub"})
	other := r.product("motor", "json", nil)
	gw := r.product("mixed", "json", obj{"nodeType": "gateway", "childProducts": []int64{a, b}})
	parent, _ := r.device(gw, "GW-SCOPE", nil)
	n, bad := r.importRows("device", [][]any{
		{"设备编号", "设备名称", "产品", "所属网关", "子设备地址"},
		{"HEAT-A", "一区", "heat", "GW-SCOPE", "10"},
		{"FLOW-A", "流量", "flow", "GW-SCOPE", "11"},
		{"FLOW-B", "冲突", "flow", "GW-SCOPE", "10"},
		{"MOTOR-A", "未允许", "motor", "GW-SCOPE", "12"},
	})
	if n != 2 || !strings.Contains(bad, "已经有地址") || !strings.Contains(bad, "允许的子产品") {
		t.Fatal(n, bad)
	}
	r.fails(409, "PUT", fmt.Sprintf("/api/e/product/%d", gw), obj{"childProducts": []int64{a}})
	r.fails(400, "POST", "/api/e/device", obj{"name": "未允许", "code": "M-02", "productId": other, "gatewayId": parent})
	r.fails(409, "POST", "/api/e/device", obj{"name": "冲突", "code": "F-02", "productId": b, "gatewayId": parent, "subAddr": "HEAT-A"})
	one, _ := r.device(a, "MOVE-A", obj{"subAddr": "12"})
	two, _ := r.device(b, "MOVE-B", obj{"subAddr": "12"})
	three, _ := r.device(other, "MOVE-C", nil)
	move := func(ids ...int64) obj { return obj{"action": "gateway", "value": parent, "ids": ids} }
	r.fails(409, "POST", "/api/device/batch", move(one, two))
	r.fails(400, "POST", "/api/device/batch", move(one, three))
	if num(r.row("device", one)["gatewayId"]) != 0 {
		t.Fatal("partial batch move")
	}
	r.ok("PUT", fmt.Sprintf("/api/e/device/%d", two), obj{"subAddr": "13"})
	if num(r.ok("POST", "/api/device/batch", move(one, two))["done"]) != 2 {
		t.Fatal("valid mixed move")
	}
	r.fails(400, "PUT", fmt.Sprintf("/api/e/device/%d", one), obj{"productId": other})
	r.fails(409, "PUT", fmt.Sprintf("/api/e/device/%d", parent), obj{"productId": other})
}
