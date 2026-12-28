package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestLocalizedNames(t *testing.T) {
	r := boot(t)
	p := r.product("names", "json", nil)
	doc := r.row("product", p)["tsl"].(obj)
	url := fmt.Sprintf("/api/product/%d/tsl", p)
	prop := doc["properties"].([]any)[0].(obj)
	prop["nameEn"] = strings.Repeat("a", 129)
	r.fails(400, "PUT", url, doc)
	prop["nameEn"] = "Inlet temperature"
	doc["services"].([]any)[0].(obj)["nameEn"] = "Restart motor"
	doc["events"].([]any)[0].(obj)["nameEn"] = "Motor too hot"
	r.ok("PUT", url, doc)
	id, _ := r.device(p, "LANG-1", nil)
	r.simulate(id, obj{"temp": 22.5})
	r.waitValue(id, "temp", 22.5)
	for _, l := range [][2]string{{"en-US", "Inlet temperature"}, {"zh-CN", "温度"}, {"en-US", "Inlet temperature"}} {
		st, data := r.call("GET", fmt.Sprintf("/api/device/states?ids=%d&show=2", id), nil, "X-Lang", l[0])
		if st != 200 {
			t.Fatal(st)
		}
		card := data[fmt.Sprint(id)].(obj)["show"].([]any)[0].(obj)
		if card["name"] != l[1] || card["text"] != "22.5" {
			t.Fatal("incorrect localized label or value")
		}
	}
	saved := r.row("product", p)["tsl"].(obj)
	if saved["services"].([]any)[0].(obj)["nameEn"] != "Restart motor" || saved["events"].([]any)[0].(obj)["nameEn"] != "Motor too hot" || saved["properties"].([]any)[0].(obj)["id"] != "temp" || saved["properties"].([]any)[0].(obj)["name"] != "温度" {
		t.Fatal("localized label corrupted model")
	}
}
