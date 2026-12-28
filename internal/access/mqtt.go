package access

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"smartiot/internal/core"
	"smartiot/internal/safe"
	"smartiot/internal/web"
)

// broker is the built-in MQTT server.
type broker struct {
	mqtt.HookBase
	g   *Gate
	srv *mqtt.Server
	dev sync.Map // *mqtt.Client → *mqttSession
}

type mqttSession struct {
	b      *broker
	cl     *mqtt.Client
	d      *core.Device
	remote string
	once   sync.Once
}

func (s *mqttSession) Remote() string { return s.remote }

func (s *mqttSession) Close(string) {
	s.once.Do(func() { go func() { _ = s.b.srv.DisconnectClient(s.cl, packets.ErrSessionTakenOver) }() })
}

func (s *mqttSession) Send(_ context.Context, dl *core.Downlink) error {
	b, err := s.b.g.Encode(s.d, dl)
	if err != nil {
		return err
	}
	t := downTopic(s.d, dl)
	if len(s.b.srv.Topics.Subscribers(t).Subscriptions) == 0 {
		err = errors.New("设备在线，但没有订阅下行主题 " + t)
	} else {
		err = s.b.publish(t, b)
	}
	s.b.g.Core.Trace(dl.Dev, "down", "mqtt", t, b, nil, err)
	return err
}

func (b *broker) publish(topic string, p []byte) error { return b.srv.Publish(topic, p, false, 1) }

func newBroker(g *Gate) *broker {
	caps := mqtt.NewDefaultServerCapabilities()
	caps.MaximumPacketSize = 4 << 20
	caps.MaximumSessionExpiryInterval = 7 * 86400
	caps.MaximumClientWritesPending = 2048
	b := &broker{g: g}
	b.srv = mqtt.New(&mqtt.Options{InlineClient: true, Capabilities: caps, ClientNetReadBufferSize: 1024, ClientNetWriteBufferSize: 1024,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), SysTopicResendInterval: 3600})
	return b
}

func (b *broker) start() error {
	c := b.g.App.Conf.MQTT
	if err := b.srv.AddHook(b, nil); err != nil {
		return err
	}
	add := func(l listeners.Listener) error {
		if err := b.srv.AddListener(l); err != nil {
			return err
		}
		slog.Info("MQTT listening", "id", l.ID(), "address", l.Address())
		return nil
	}
	if c.Listen != "" {
		if err := add(listeners.NewTCP(listeners.Config{ID: "tcp", Address: c.Listen})); err != nil {
			return err
		}
	}
	if c.TLS != "" {
		if c.CertFile == "" {
			return errors.New("mqtt.tls needs cert_file and key_file")
		}
		tc, err := web.ServerTLS(c.CertFile, c.KeyFile, c.CAFile)
		if err != nil {
			return err
		}
		if err := add(listeners.NewTCP(listeners.Config{ID: "tls", Address: c.TLS, TLSConfig: tc})); err != nil {
			return err
		}
	}
	if c.WS != "" {
		if err := add(listeners.NewWebsocket(listeners.Config{ID: "ws", Address: c.WS})); err != nil {
			return err
		}
	}
	return b.srv.Serve()
}

func (b *broker) stop() { _ = b.srv.Close() }

func (b *broker) ID() string { return "smartiot" }

func (b *broker) Provides(x byte) bool {
	switch x {
	case mqtt.OnConnectAuthenticate, mqtt.OnACLCheck, mqtt.OnSessionEstablished, mqtt.OnDisconnect, mqtt.OnPublish, mqtt.OnPacketRead:
		return true
	}
	return false
}

func (b *broker) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) (in bool) {
	defer safe.Catch("MQTT sign-in", "client", cl.ID)
	host, _, err := net.SplitHostPort(cl.Net.Remote)
	if err != nil {
		host = cl.Net.Remote
	}
	if strings.HasPrefix(string(pk.Connect.Username), "app:") {
		tenant, app, ok := b.g.apps.login(b.g, string(pk.Connect.Username), string(pk.Connect.Password), host)
		if !ok {
			slog.Info("MQTT sign-in refused", "application", app, "remote", cl.Net.Remote)
			return false
		}
		cl.ID = "a:" + app + ":" + cl.ID
		b.g.apps.in.Store(cl, appSession{tenant, app})
		b.g.apps.n.Add(1)
		return true
	}
	key, code := mqttLogin(string(pk.Connect.Username), pk.Connect.ClientIdentifier)
	cr := core.Credentials{ProductKey: key, Code: code, Password: string(pk.Connect.Password)}
	if t, ok := cl.Net.Conn.(*tls.Conn); ok {
		if pc := t.ConnectionState().PeerCertificates; len(pc) > 0 {
			cr.Cert = pc[0].Subject.CommonName == code
		}
	}
	d, err := b.g.Core.Login(cr)
	if err != nil {
		slog.Info("MQTT sign-in refused", "client", cl.ID, "device", code, "remote", cl.Net.Remote, "err", err)
		b.g.strange(0, 0, "mqtt", cr, cl.Net.Remote, nil, err)
		return false
	}
	// Two devices with the same client id would push each other off; the device code is unique, so it becomes the id.
	cl.ID = "d:" + d.Code
	b.dev.Store(cl, &mqttSession{b: b, cl: cl, d: d, remote: host})
	return true
}

func (b *broker) session(cl *mqtt.Client) *mqttSession {
	if v, ok := b.dev.Load(cl); ok {
		return v.(*mqttSession)
	}
	return nil
}

func (b *broker) OnSessionEstablished(cl *mqtt.Client, _ packets.Packet) {
	if s := b.session(cl); s != nil {
		b.g.Core.Attach(s.d, s)
	}
}

func (b *broker) OnDisconnect(cl *mqtt.Client, err error, _ bool) {
	if _, ok := b.g.apps.in.LoadAndDelete(cl); ok {
		b.g.apps.n.Add(-1)
		return
	}
	s := b.session(cl)
	if s == nil {
		return
	}
	b.dev.Delete(cl)
	if errors.Is(cl.StopCause(), packets.ErrSessionTakenOver) {
		// The same device has just connected again: its new session replaces this one, and no offline event is due.
		time.AfterFunc(10*time.Second, func() { b.g.Core.Detach(s.d, s, "连接断开") })
		return
	}
	reason := "连接断开"
	if err == nil {
		reason = "设备主动断开"
	} else if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
		reason = "心跳超时"
	}
	b.g.Core.Detach(s.d, s, reason)
}

func (b *broker) OnACLCheck(cl *mqtt.Client, topic string, write bool) (may bool) {
	defer safe.Catch("MQTT permission", "client", cl.ID, "topic", topic)
	if cl.Net.Inline {
		return true
	}
	if a, ok := b.g.apps.in.Load(cl); ok {
		return !write && b.g.apps.maySubscribe(a.(appSession).tenant, topic)
	}
	s := b.session(cl)
	if s == nil {
		return false
	}
	if write {
		_, _, ok := b.g.mayPublish(s.d, topic)
		return ok
	}
	return b.g.maySubscribe(s.d, topic)
}

func (b *broker) OnPacketRead(cl *mqtt.Client, pk packets.Packet) (packets.Packet, error) {
	if pk.FixedHeader.Type == packets.Pingreq {
		if s := b.session(cl); s != nil {
			b.g.beat(s.d)
		}
	}
	return pk, nil
}

// OnPublish takes the messages of devices. They are not distributed to other clients: data leaves the platform through its API and bridges.
func (b *broker) OnPublish(cl *mqtt.Client, pk packets.Packet) (_ packets.Packet, err error) {
	defer safe.Error(&err, "MQTT message", "client", cl.ID, "topic", pk.TopicName)
	if cl.Net.Inline {
		return pk, nil
	}
	s := b.session(cl)
	if s == nil {
		return pk, packets.ErrRejectPacket
	}
	pk.FixedHeader.Retain = false
	if d, kind, ok := b.g.mayPublish(s.d, pk.TopicName); ok {
		b.g.handleMQTT(s.d, d, kind, pk.TopicName, s.remote, pk.Payload, b.publish)
	}
	return pk, packets.CodeSuccessIgnore
}

// Clients is the number of open MQTT connections.
func (g *Gate) Clients() int64 {
	if g.mqtt == nil {
		return 0
	}
	return g.mqtt.srv.Info.Clone().ClientsConnected
}

func (g *Gate) put(topic string, b []byte) error {
	if g.mqtt != nil {
		return g.mqtt.publish(topic, b)
	}
	return errors.New("MQTT is off")
}
