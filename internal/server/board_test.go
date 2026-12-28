package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

func sampleBoard(t *testing.T, r *rig, register bool) int64 {
	t.Helper()
	doc, err := os.ReadFile("../../examples/product.json")
	if err != nil {
		t.Fatal(err)
	}
	var pkg obj
	if err := json.Unmarshal(doc, &pkg); err != nil {
		t.Fatal(err)
	}
	if register {
		opts := pkg["product"].(obj)
		opts["authMode"], opts["autoCreate"] = "product", true
	}
	id := num(r.ok("POST", "/api/product/import", pkg)["id"])
	r.ok("POST", fmt.Sprintf("/api/product/%d/release", id), nil)
	return id
}

func TestBoardModel(t *testing.T) {
	r := boot(t)
	p := sampleBoard(t, r, false)
	id, key := r.device(p, "SW-1", nil)
	d := r.mqtt("demo_board/SW-1", key)
	d.send(t, "iot/demo_board/SW-1/up/property", obj{"sw": false, "uptime": 3})
	r.waitValue(id, "uptime", 3)
	r.waitValue(id, "sw", false)
}

// Use the same program and MQTT connection logic as on the Pi. A second
// connection takes its slot to exercise reconnect and resubscribe.
func TestBoardMQTT(t *testing.T) {
	py := os.Getenv("SMARTIOT_BOARD_PYTHON")
	if py == "" {
		t.Skip("set SMARTIOT_BOARD_PYTHON to Python with paho-mqtt 2.1")
	}
	r := boot(t)
	p := sampleBoard(t, r, true)
	host, port, err := net.SplitHostPort(r.s.Conf.MQTT.Listen)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("expected a loopback broker")
	}
	key := r.ok("GET", fmt.Sprintf("/api/product/%d/secret", p), nil)["secret"].(string)
	data, _ := json.Marshal(obj{"host": host, "port": port, "product": "demo_board", "device": "PI-1", "secret": key, "lab": true})
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	pi := exec.CommandContext(ctx, py, "../../examples/raspberry-pi/main.py")
	pi.Stdin = bytes.NewReader(data)
	if err := pi.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = pi.Wait() }()
	devices := func() []obj { return r.rows("/api/e/device?f.code=PI-1") }
	until(t, "first connection should create one device", func() bool { return len(devices()) == 1 })
	id := num(devices()[0]["id"])
	r.waitState(id, "online")
	r.waitValue(id, "sw", false)
	command := func(value bool) {
		res := r.command(id, obj{"kind": "property", "params": obj{"sw": value}, "wait": true})
		if res["status"] != "ok" {
			t.Fatal("missing command acknowledgement", res["status"])
		}
		r.waitValue(id, "sw", value)
	}
	command(true)
	second := r.mqtt("demo_board/PI-1", key)
	until(t, "Pi reconnects", func() bool { return !second.IsConnectionOpen() })
	r.waitState(id, "online")
	until(t, "updated uptime after reconnect", func() bool { return num(r.value(id, "uptime")) >= 1 })
	command(false)
	if len(devices()) != 1 {
		t.Fatal("duplicate record after reconnect")
	}
}
