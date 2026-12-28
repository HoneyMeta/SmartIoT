package server

import (
	"crypto/tls"
	"strings"
	"testing"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// broker connects to an MQTT address with any kind of login.
func (r *rig) broker(url, id, user, pw string, clean bool) (*mqttDevice, error) {
	d := &mqttDevice{in: make(chan [2]string, 100)}
	o := paho.NewClientOptions().AddBroker(url).SetClientID(id).SetUsername(user).SetPassword(pw).SetCleanSession(clean).SetAutoReconnect(false).SetConnectTimeout(5 * time.Second).
		SetTLSConfig(&tls.Config{InsecureSkipVerify: true}).SetDefaultPublishHandler(func(_ paho.Client, m paho.Message) {})
	d.Client = paho.NewClient(o)
	t := d.Connect()
	t.WaitTimeout(6 * time.Second)
	r.t.Cleanup(func() { d.Disconnect(0) })
	return d, t.Error()
}

// subscribe reports whether the broker has accepted the filter.
func (d *mqttDevice) subscribe(filter string) bool {
	k := d.Subscribe(filter, 1, func(_ paho.Client, m paho.Message) { d.in <- [2]string{m.Topic(), string(m.Payload())} })
	ok := k.WaitTimeout(5*time.Second) && k.Error() == nil
	for _, code := range k.(*paho.SubscribeToken).Result() { // of a shared subscription the client gives another name than filter
		ok = ok && code < 0x80
	}
	return ok
}

// TestWebSocket connects a device through MQTT over WebSocket, as browsers and mini programs do.
func TestWebSocket(t *testing.T) {
	r := boot(t)
	p := r.product("meter", "json", nil)
	id, key := r.device(p, "W-1", nil)
	url := "ws://" + r.s.Conf.MQTT.WS
	if _, err := r.broker(url, "x", "W-1", "wrong", true); err == nil {
		t.Fatal("wrong secret accepted")
	}
	d, err := r.broker(url+"/mqtt", "x", "W-1", key, true)
	if err != nil {
		t.Fatal(err)
	}
	r.waitState(id, "online")
	if !d.subscribe("iot/meter/W-1/down/#") || d.subscribe("iot/meter/W-2/down/#") || d.subscribe("#") {
		t.Fatal("subscriptions")
	}
	d.send(t, "iot/meter/W-1/up/property", obj{"temp": 7, "note": strings.Repeat("长", 900)})
	r.waitValue(id, "temp", 7)
	r.command(id, obj{"kind": "property", "params": obj{"sw": true}})
	if topic, m := d.next(t); topic != "iot/meter/W-1/down/property" || m["props"].(obj)["sw"] != true {
		t.Fatal(topic, m)
	}
	d.Disconnect(0)
	r.waitState(id, "offline")
}
