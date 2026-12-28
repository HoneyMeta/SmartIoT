package core

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"smartiot/internal/i18n"
	"smartiot/internal/web"
)

// Hub pushes live data to web pages and apps over WebSocket. A client subscribes to devices, or to "alerts" and "messages".
type Hub struct {
	c    *Core
	mu   sync.RWMutex
	subs map[*wsClient]bool
}

type wsClient struct {
	core  *Core
	p     *web.Principal
	conn  *websocket.Conn
	out   chan []byte
	mu    sync.RWMutex
	devs  map[int64]bool
	kinds map[string]bool
	token string // shared screens: only the devices of that screen
}

type pushMsg struct {
	Tenant int64           `json:"t"`
	Kind   string          `json:"kind"`
	Device int64           `json:"device,omitempty"`
	Data   json.RawMessage `json:"data"`
	At     int64           `json:"at"`
	Node   string          `json:"n,omitempty"`
}

func newHub(c *Core) *Hub { return &Hub{c: c, subs: map[*wsClient]bool{}} }

// Push sends a message to the clients of a tenant.
func (h *Hub) Push(tenant int64, kind string, device int64, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	m, err := json.Marshal(pushMsg{tenant, kind, device, b, time.Now().UnixMilli(), h.c.Node})
	if err != nil {
		return
	}
	h.c.Bus.Publish("push."+strconv.FormatInt(tenant, 10), m)
}

func (h *Hub) fromBus(_ string, b []byte) {
	if !h.watched() {
		return
	}
	var m pushMsg
	if json.Unmarshal(b, &m) != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	var other []byte // the same message for readers of the other language
	for w := range h.subs {
		if w.p.TenantID != m.Tenant {
			continue
		}
		w.mu.RLock()
		want := w.kinds[m.Kind] || (m.Device > 0 && w.devs[m.Device])
		w.mu.RUnlock()
		if !want || m.Kind == "raw" && !w.p.Can("device:debug") {
			continue
		}
		b := b
		if w.p.Language() == "en-US" {
			if other == nil {
				other = inEnglish(b, m)
			}
			b = other
		}
		select {
		case w.out <- b:
		default: // a client that cannot keep up misses messages; the page reloads its state when it reconnects
		}
	}
}

// inEnglish translates the texts that the platform has written into a message. Data of devices stays as it is.
func inEnglish(b []byte, m pushMsg) []byte {
	if m.Kind != "command" && m.Kind != "alert" && !strings.HasPrefix(m.Kind, "user.") {
		return b
	}
	var x map[string]json.RawMessage
	if json.Unmarshal(m.Data, &x) != nil {
		return b
	}
	for _, k := range []string{"error", "detail", "title", "content"} {
		var s string
		if json.Unmarshal(x[k], &s) == nil && s != "" {
			x[k], _ = json.Marshal(i18n.Text("en-US", s))
		}
	}
	m.Data, _ = json.Marshal(x)
	b, _ = json.Marshal(m)
	return b
}

func (h *Hub) watched() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs) > 0
}

func (h *Hub) device(up *Uplink, changed map[string]any) {
	// Nobody is listening most of the time, so skip the encoding.
	if !h.watched() {
		return
	}
	switch up.Kind {
	case UpProps:
		h.Push(up.Dev.TenantID, "props", up.Dev.ID, map[string]any{"props": up.Props, "at": up.At.UnixMilli()})
	case UpEvent:
		h.Push(up.Dev.TenantID, "event", up.Dev.ID, map[string]any{"event": up.Event, "data": up.Data, "at": up.At.UnixMilli()})
	case UpOnline, UpGone:
		h.Push(up.Dev.TenantID, "state", up.Dev.ID, map[string]any{"state": up.Kind, "at": up.At.UnixMilli()})
	}
}

var upgrader = websocket.Upgrader{ReadBufferSize: 2048, WriteBufferSize: 4096, CheckOrigin: func(r *http.Request) bool {
	// The session token travels in the URL, not in a cookie, so a foreign page has nothing to abuse. Apps send no origin.
	return true
}}

// Allowed filters device ids to those the principal may see.
func (c *Core) Allowed(p *web.Principal, ids []int64) []int64 {
	var out []int64
	for _, id := range ids {
		if d, err := c.ByID(id); err == nil && c.Access(p, d).Visible {
			out = append(out, id)
		}
	}
	return out
}

// CanSee is for operations returning an unfiltered device. Use Access and
// project each field when presenting a limited share.
func (c *Core) CanSee(p *web.Principal, d *Device) bool {
	return p.Sees(d.Base()) || c.Access(p, d).FullRead
}

// CanControl is intentionally conservative for consumers without per-field checks.
func (c *Core) CanControl(p *web.Principal, d *Device) bool {
	return c.Access(p, d).FullControl
}

// Serve is the /ws endpoint. Messages from the client: {"devices":[1,2]} replaces the device list, {"kinds":["alert"]} the kinds.
func (h *Hub) Serve(c *web.Ctx) (any, error) {
	conn, err := upgrader.Upgrade(c.W, c.R, nil)
	if err != nil {
		return web.Done, nil // the upgrader has answered already
	}
	w := &wsClient{core: h.c, p: c.User, conn: conn, out: make(chan []byte, 256), devs: map[int64]bool{}, kinds: map[string]bool{}}
	h.mu.Lock()
	h.subs[w] = true
	h.mu.Unlock()
	go w.write()
	defer func() {
		h.mu.Lock()
		delete(h.subs, w)
		h.mu.Unlock()
		close(w.out)
		conn.Close()
	}()
	conn.SetReadLimit(256 << 10)
	wait := func() error { return conn.SetReadDeadline(time.Now().Add(75 * time.Second)) }
	conn.SetPongHandler(func(string) error { return wait() })
	for {
		if err := wait(); err != nil {
			return web.Done, nil
		}
		_, b, err := conn.ReadMessage()
		if err != nil {
			return web.Done, nil
		}
		var in struct {
			Devices *[]int64  `json:"devices"`
			Kinds   *[]string `json:"kinds"`
		}
		if json.Unmarshal(b, &in) != nil {
			continue
		}
		if in.Devices != nil {
			set := map[int64]bool{}
			if len(*in.Devices) <= 2000 {
				for _, id := range h.c.Allowed(w.p, *in.Devices) {
					set[id] = true
				}
			}
			w.mu.Lock()
			w.devs = set
			w.mu.Unlock()
		}
		if in.Kinds != nil {
			set := map[string]bool{}
			for _, k := range *in.Kinds {
				// These kinds are not tied to a device the client asked for, so they need full visibility inside the tenant.
				if k == "alert" && w.p.Can("alert:read") && w.p.Scope == "all" || strings.HasPrefix(k, "user.") && k == "user."+strconv.FormatInt(w.p.UserID, 10) {
					set[k] = true
				}
			}
			w.mu.Lock()
			w.kinds = set
			w.mu.Unlock()
		}
	}
}

func (w *wsClient) write() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case b, ok := <-w.out:
			if !ok {
				return
			}
			b = w.core.delivery(w.p, b)
			if len(b) == 0 {
				continue
			}
			_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if w.conn.WriteMessage(websocket.TextMessage, b) != nil {
				w.conn.Close()
				return
			}
		case <-t.C:
			if w.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				w.conn.Close()
				return
			}
		}
	}
}
