package access

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"smartiot/internal/core"
)

// Topics. A device publishes to iot/{product key}/{device code}/up/{kind} and subscribes to iot/{product key}/{device code}/down/#.
//
//	up/property  property values               down/property  set properties
//	up/event     event                         down/service   call a service
//
//	up/reply     answer to a command
//
//	up/info      firmware version, SIM, position
//	up/beat      heartbeat                     down/time      answer to up/time
//	up/time      asks for the server time      down/shadow    answer to up/shadow: current and wanted values
//	up/sub       several sub-devices at once
//	up/raw       anything the script of the product understands; down/raw is the way back
//
// Products can declare their own topics in the access parameters: {"topics":{"up":["dev/{device}/data"],"down":"dev/{device}/cmd"}}.
const root = "iot/"

type customTopics struct {
	up   []string
	down string
}

func topicsOf(d *core.Device) *customTopics {
	t, ok := d.Setting("topics").(map[string]any)
	if !ok {
		return nil
	}
	fill := strings.NewReplacer("{product}", d.P().Key, "{device}", d.Code).Replace
	c := &customTopics{}
	add := func(v any) {
		if s := strings.TrimSpace(str(v)); s != "" {
			c.up = append(c.up, fill(s))
		}
	}
	if l, ok := t["up"].([]any); ok {
		for _, x := range l {
			add(x)
		}
	} else {
		add(t["up"])
	}
	c.down = fill(strings.TrimSpace(str(t["down"])))
	if len(c.up) == 0 && c.down == "" {
		return nil
	}
	return c
}

// topicMatch is the MQTT wildcard match.
func topicMatch(filter, topic string) bool {
	f, t := strings.Split(filter, "/"), strings.Split(topic, "/")
	for i, x := range f {
		if x == "#" {
			return true
		}
		if i >= len(t) || x != "+" && x != t[i] {
			return false
		}
	}
	return len(f) == len(t)
}

// covers reports whether everything a filter can match is also matched by the wider filter.
func covers(wider, filter string) bool {
	w, f := strings.Split(wider, "/"), strings.Split(filter, "/")
	for i, x := range w {
		if x == "#" {
			return true
		}
		if i >= len(f) || f[i] == "#" || x != "+" && x != f[i] {
			return false
		}
	}
	return len(w) == len(f)
}

// mqttLogin splits an MQTT user name: "device code" or "product key/device code".
func mqttLogin(user, client string) (key, code string) {
	if user == "" {
		user = client
	}
	if k, c, ok := strings.Cut(user, "/"); ok {
		return k, c
	}
	return "", user
}

// mayPublish checks a topic a device publishes to and returns the target device and the message kind.
func (g *Gate) mayPublish(d *core.Device, topic string) (dev *core.Device, kind string, ok bool) {
	if rest, is := strings.CutPrefix(topic, root); is {
		p := strings.SplitN(rest, "/", 4)
		if len(p) != 4 || p[2] != "up" {
			return nil, "", false
		}
		kind, _, _ = strings.Cut(p[3], "/")
		if p[1] == d.Code {
			return d, kind, p[0] == d.P().Key
		}
		// A gateway may speak for its own sub-devices.
		s, err := g.Core.ByCode(p[1])
		if err != nil || s.GatewayID != d.ID || s.P().Key != p[0] {
			return nil, "", false
		}
		return s, kind, true
	}
	if c := topicsOf(d); c != nil {
		for _, f := range c.up {
			if topicMatch(f, topic) {
				return d, "", true
			}
		}
	}
	return nil, "", false
}

func (g *Gate) maySubscribe(d *core.Device, filter string) bool {
	if strings.HasPrefix(filter, "$") {
		return false
	}
	if rest, is := strings.CutPrefix(filter, root); is {
		p := strings.SplitN(rest, "/", 4)
		if len(p) < 4 || p[2] != "down" || strings.ContainsAny(p[0]+p[1], "+#") {
			return false
		}
		if p[1] == d.Code {
			return p[0] == d.P().Key
		}
		s, err := g.Core.ByCode(p[1])
		return err == nil && s.GatewayID == d.ID
	}
	c := topicsOf(d)
	return c != nil && c.down != "" && covers(c.down, filter)
}

// ask processes a message and returns the answer. The kinds time, shadow and ota are questions; everything else is data.
func (g *Gate) ask(d *core.Device, payload []byte, f From) (answer []byte, err error) {
	question := true
	switch f.Kind {
	case "time":
		var in map[string]any
		_ = json.Unmarshal(payload, &in)
		now := time.Now()
		answer, _ = json.Marshal(map[string]any{"ts": now.UnixMilli(), "time": now.Format("2006-01-02 15:04:05"), "echo": in["echo"]})
	case "shadow":
		var in struct{ Device any }
		_ = json.Unmarshal(payload, &in)
		of, addr := d, ""
		if in.Device != nil { // a gateway asks for one of its sub-devices
			addr = fmt.Sprint(in.Device)
			of, err = g.sub(d, addr)
		}
		if err == nil {
			answer = shadow(of, addr)
		}
	default:
		question = false
		answer, err = g.Receive(d, payload, f)
	}
	if question {
		g.Core.Trace(d, "up", f.Transport, f.Topic, payload, nil, err)
		g.beat(d)
	}
	return answer, err
}

// handleMQTT processes a published message. publish sends an answer back to the device.
func (g *Gate) handleMQTT(conn, d *core.Device, kind, topic, remote string, payload []byte, publish func(topic string, b []byte) error) {
	answer, err := g.ask(d, payload, From{Transport: "mqtt", Topic: topic, Kind: kind, Remote: remote})
	if err != nil || len(answer) == 0 {
		return
	}
	to := down(d, "raw")
	if kind == "time" || kind == "shadow" {
		to = down(d, kind)
	} else if c := topicsOf(conn); kind == "" && c != nil && c.down != "" {
		to = plainTopic(c.down, "reply")
	}
	err = publish(to, answer)
	g.Core.Trace(d, "down", "mqtt", to, answer, nil, err)
}

func down(d *core.Device, kind string) string {
	return root + d.P().Key + "/" + d.Code + "/down/" + kind
}

// plainTopic turns a filter into a topic that can be published to.
func plainTopic(filter, last string) string {
	return strings.NewReplacer("#", last, "+", last).Replace(filter)
}

func shadow(d *core.Device, addr string) []byte {
	rep, des := map[string]any{}, map[string]any{}
	for k, v := range d.Reported() {
		rep[k] = v.V
	}
	for k, v := range d.Desired() {
		des[k] = v.V
	}
	out := map[string]any{"reported": rep, "desired": des, "ts": time.Now().UnixMilli()}
	if addr != "" {
		out["device"] = addr
	}
	b, _ := json.Marshal(out)
	return b
}

// downTopic picks the topic for a command.
func downTopic(conn *core.Device, dl *core.Downlink) string {
	if c := topicsOf(conn); c != nil && c.down != "" {
		return plainTopic(c.down, dl.Kind)
	}
	p := dl.Dev.P()
	if p.Script == nil {
		p = conn.P()
	}
	if dl.Kind == "raw" || p.Codec != "json" && p.Script.Has("encode") {
		return down(conn, "raw")
	}
	return down(conn, dl.Kind)
}
