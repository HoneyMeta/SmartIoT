package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"smartiot/internal/core"
)

// Other systems can take part in MQTT with an API key: user name "app:{app id}", password = the secret of the key.
// They may only subscribe, and only below out/{tenant id}/:
//
//	out/{tenant}/device/{product key}/{device code}/{props|event|online|offline|reply}   everything the devices of the tenant send
//	out/{tenant}/{topic}                                                                  what data bridges and notifications publish
const outRoot = "out/"

type apps struct {
	in sync.Map // *mqtt.Client → appSession
	n  atomic.Int64
}

type appSession struct {
	tenant int64
	id     string
}

// watch ends the connections of keys that have been disabled or deleted, or have expired.
func (b *broker) watch(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		valid := map[string]bool{}
		b.g.apps.in.Range(func(k, v any) bool {
			id := v.(appSession).id
			ok, seen := valid[id]
			if !seen {
				p, err := b.g.App.KeyUser(id)
				ok = err != nil || p != nil && p.Can("device:read")
				valid[id] = ok
			}
			if !ok {
				slog.Info("application disconnected, its key is no longer valid", "application", id)
				_ = b.srv.DisconnectClient(k.(*mqtt.Client), packets.ErrNotAuthorized)
			}
			return true
		})
	}
}

func (a *apps) login(g *Gate, user, pw, ip string) (tenant int64, app string, ok bool) {
	app, is := strings.CutPrefix(user, "app:")
	if !is {
		return 0, "", false
	}
	p, err := g.App.KeyAuth(app, pw, ip)
	if err != nil || !p.Can("device:read") {
		return 0, app, false
	}
	return p.TenantID, app, true
}

func (a *apps) maySubscribe(tenant int64, filter string) bool {
	return strings.HasPrefix(filter, outRoot+strconv.FormatInt(tenant, 10)+"/")
}

// forward gives the messages of devices to connected applications.
func (g *Gate) forward(up *core.Uplink, _ map[string]any) {
	if g.apps.n.Load() == 0 {
		return
	}
	kind, body := up.Kind, map[string]any{"device": up.Dev.Code, "at": up.At.UnixMilli()}
	switch up.Kind {
	case core.UpProps:
		body["props"] = up.Props
	case core.UpEvent:
		body["event"], body["data"] = up.Event, up.Data
	case core.UpReply:
		body["no"], body["ok"], body["data"] = up.No, up.OK, up.Data
	case core.UpOnline:
		kind = "online"
	case core.UpGone:
		kind = "offline"
	default:
		return
	}
	b, err := json.Marshal(body)
	if err != nil {
		return
	}
	g.emit(fmt.Sprintf("%s%d/device/%s/%s/%s", outRoot, up.Dev.TenantID, up.Dev.P().Key, up.Dev.Code, kind), b)
}

func (g *Gate) emit(topic string, b []byte) {
	if g.mqtt != nil {
		_ = g.mqtt.publish(topic, b)
	}
}

// PublishTopic publishes for the applications of a tenant, below out/{tenant}/.
func (g *Gate) PublishTopic(tenant int64, topic string, b []byte) error {
	topic = strings.Trim(topic, "/")
	if topic == "" || strings.ContainsAny(topic, "+#\x00") || len(topic) > 200 {
		return errors.New("MQTT 主题不对")
	}
	if g.mqtt == nil {
		return errors.New("MQTT 没有开启")
	}
	g.emit(outRoot+strconv.FormatInt(tenant, 10)+"/"+topic, b)
	return nil
}
