package core

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

// TraceOn switches the raw message log of a device on for the given time (0 = off), on every node.
func (c *Core) TraceOn(id int64, d time.Duration) {
	until := int64(0)
	if d > 0 {
		until = time.Now().Add(d).Unix()
	}
	c.Bus.Publish("trace", []byte(fmt.Sprintf("%d %d", id, until)))
}

func (c *Core) traceMsg(_ string, b []byte) {
	a, u, _ := strings.Cut(string(b), " ")
	id, _ := strconv.ParseInt(a, 10, 64)
	until, _ := strconv.ParseInt(u, 10, 64)
	if d, err := c.ByID(id); err == nil {
		d.rawUntil.Store(until)
	}
}

// TraceUntil is the time until which raw messages of the device are kept (unix seconds, 0 = off).
func (d *Device) TraceUntil() int64 {
	if t := d.rawUntil.Load(); t > time.Now().Unix() {
		return t
	}
	return 0
}

// Trace stores one raw message if the log of the device is on. result is what the decoder made of it.
func (c *Core) Trace(d *Device, dir, transport, topic string, payload []byte, result any, err error) {
	if d == nil || d.TraceUntil() == 0 {
		return
	}
	r := model.RawLog{TenantID: d.TenantID, DeviceID: d.ID, Dir: dir, Transport: transport, Topic: web.Cut(topic, 250), Result: model.ToJSON(result), CreatedAt: time.Now()}
	if len(payload) > 8192 {
		payload = payload[:8192]
	}
	if utf8.Valid(payload) && !strings.ContainsFunc(string(payload), func(x rune) bool { return x < 32 && x != '\n' && x != '\r' && x != '\t' }) {
		r.Payload = model.Text(payload)
	} else {
		r.Payload, r.Hex = model.Text(hex.EncodeToString(payload)), true
	}
	if err != nil {
		r.Error = web.Cut(err.Error(), 480)
	}
	if e := c.DB.Create(&r).Error; e != nil {
		slog.Error("raw message not saved", "device", d.Code, "err", e)
	}
	c.Hub.Push(d.TenantID, "raw", d.ID, r)
}
