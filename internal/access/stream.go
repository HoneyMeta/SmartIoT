package access

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"smartiot/internal/codec"
	"smartiot/internal/core"
	"smartiot/internal/poll"
	"smartiot/internal/safe"
	"smartiot/internal/web"
)

// Query is a fixed request that the platform sends in cycles, for instruments with a private protocol that only answer.
type Query struct {
	Data  string `json:"data"` // "hex:…" or text
	Every int    `json:"every"`
}

// stream serves the raw TCP and UDP channels, and the TCP connections of DTUs that carry Modbus.
type stream struct {
	g    *Gate
	r    *runner
	reg  *registrar
	conn atomic.Int64
}

func newStream(g *Gate, r *runner) (*stream, error) {
	s := &stream{g: g, r: r}
	var err error
	if _, err = newFramer(r.conf.Frame); err != nil {
		return nil, err
	}
	s.reg, err = newRegistrar(r.conf.Register, r.conf.Beat)
	return s, err
}

func (s *stream) idle() time.Duration {
	if s.r.conf.Idle > 0 {
		return time.Duration(s.r.conf.Idle) * time.Second
	}
	return 10 * time.Minute
}

// listen accepts TCP connections until ctx ends.
func (s *stream) listen(ctx context.Context) error {
	l, err := net.Listen("tcp", s.r.m.Addr)
	if err != nil {
		return err
	}
	s.r.running()
	go func() { <-ctx.Done(); _ = l.Close() }()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := l.Accept()
		if ctx.Err() != nil {
			if err == nil {
				_ = c.Close()
			}
			return nil
		}
		if err != nil {
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			slog.Warn("connection not accepted", "channel", s.r.m.Name, "err", err)
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if limit := s.r.conf.MaxConns; limit > 0 && int(s.conn.Load()) >= limit {
			_ = c.Close()
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.serve(ctx, c) }()
	}
}

// dial keeps one connection to a device open.
func (s *stream) dial(ctx context.Context) error {
	wait := time.Second
	for ctx.Err() == nil {
		c, err := web.Dial(ctx, s.r.m.TenantID, "tcp", s.r.m.Addr)
		if err == nil {
			s.r.running()
			t := time.Now()
			s.serve(ctx, c)
			err = errors.New("连接断开，正在重连")
			if time.Since(t) > time.Minute {
				wait = time.Second
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		s.r.fault(err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		wait = min(wait*2, time.Minute)
	}
	return nil
}

// connSession is the live connection of a device on a raw TCP channel.
type connSession struct {
	g      *Gate
	d      *core.Device
	c      net.Conn
	kind   string
	mu     sync.Mutex
	remote string
}

func (s *connSession) Remote() string { return s.remote }
func (s *connSession) Close(string)   { _ = s.c.Close() }

func (s *connSession) write(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := s.c.Write(b)
	return err
}

func (s *connSession) Send(_ context.Context, dl *core.Downlink) error {
	b, err := s.g.Encode(s.d, dl)
	if err == nil {
		err = s.write(b)
	}
	s.g.Core.Trace(dl.Dev, "down", s.kind, s.remote, b, nil, err)
	return err
}

func host(a net.Addr) string {
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return h
}

// identify signs a device in with its first message. rest is what else the message contained.
func (s *stream) identify(b []byte, remote string) (d *core.Device, res *codec.Result, err error) {
	var cr core.Credentials
	defer func() {
		if err != nil {
			via := "tcp"
			if s.r.m.Kind == "udp_server" {
				via = "udp"
			}
			s.g.strange(s.r.m.TenantID, s.r.m.ID, via, cr, remote, b, err)
		}
	}()
	if s.r.conf.Device != "" {
		d, err = s.g.Core.ByCode(s.r.conf.Device)
		if err == nil && d.TenantID != s.r.m.TenantID {
			return nil, nil, core.ErrUnknownDevice
		}
		return d, nil, err
	}
	key := ""
	var p *core.Product
	if s.r.m.ProductID > 0 {
		if p, err = s.g.Core.Product(s.r.m.ProductID); err != nil {
			return nil, nil, err
		}
		key = p.Key
	}
	if s.reg.mode == "script" {
		if p == nil || p.Script == nil {
			return nil, nil, errors.New("通道的默认产品没有生效的解析脚本，认不出设备")
		}
		if res, err = p.Script.Decode(b, codec.Context{Remote: remote}); err != nil {
			return nil, nil, err
		}
		cr = core.Credentials{Code: res.Register, Password: res.Key}
		if !core.ValidCode(cr.Code) {
			return nil, res, errors.New("脚本没有返回 register")
		}
	} else {
		var ok bool
		if cr, ok = s.reg.read(b); !ok {
			return nil, nil, errors.New("不是注册包")
		}
	}
	if cr.ProductKey == "" {
		cr.ProductKey = key
	}
	d, err = s.g.Core.Login(cr)
	if errors.Is(err, core.ErrBadLogin) && cr.ProductKey == key && key != "" {
		// The device may belong to another product than the default one of the channel.
		cr.ProductKey = ""
		d, err = s.g.Core.Login(cr)
	}
	return d, res, err
}

const signInTime = 60 * time.Second

// plainSignIn recognises a registration packet that a serial converter sends on its own, outside the framing of the device data.
func (s *stream) plainSignIn(ses *connSession, f *framer, b []byte) (head, rest []byte, ok bool) {
	if ses != nil || s.reg.mode == "script" || f.c.Mode == "" || f.c.Mode == "none" || len(f.buf) > 0 {
		return nil, nil, false
	}
	if s.reg.isBeat(b) {
		return b, nil, true
	}
	if s.reg.mode == "regex" {
		// Device data may follow in the same packet.
		if m := s.reg.re.FindIndex(b); m != nil {
			return b[:m[1]], bytes.TrimLeft(b[m[1]:], "\r\n"), true
		}
		return nil, nil, false
	}
	_, ok = s.reg.read(b)
	return b, nil, ok
}

func (s *stream) serve(ctx context.Context, c net.Conn) {
	s.conn.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); _ = c.Close(); s.conn.Add(-1) }()
	defer safe.Catch("TCP connection", "channel", s.r.m.Name, "remote", c.RemoteAddr())
	go func() { <-ctx.Done(); _ = c.Close() }()
	if t, ok := c.(*net.TCPConn); ok {
		_ = t.SetKeepAlivePeriod(45 * time.Second)
	}
	f, err := newFramer(s.r.conf.Frame)
	if err != nil {
		return
	}
	modbus := s.r.m.Kind == "modbus_dtu" || s.r.m.Kind == "modbus_tcp_server"
	remote := host(c.RemoteAddr())
	var ses *connSession
	var first []byte
	reason := "连接断开"
	if s.reg.mode == "none" || s.r.conf.Device != "" {
		// Nothing to wait for: the channel itself says which device this is.
		d, _, err := s.identify(nil, remote)
		if err != nil {
			s.r.fault(fmt.Errorf("设备 %s 不能用：%w", s.r.conf.Device, err))
			return
		}
		ses = &connSession{g: s.g, d: d, c: c, kind: "tcp", remote: remote}
		if modbus {
			s.dtu(ctx, ses, nil)
			return
		}
		s.g.Core.Attach(d, ses)
		s.queries(ctx, ses)
	}
	defer func() {
		if ses != nil {
			s.g.Core.Detach(ses.d, ses, reason)
		}
	}()
	buf := make([]byte, 4096)
	started, misses := time.Now(), 0
	for {
		limit := s.idle()
		if ses == nil {
			if limit = signInTime - time.Since(started); limit <= 0 {
				return
			}
		}
		_ = c.SetReadDeadline(time.Now().Add(limit))
		n, err := c.Read(buf)
		data := buf[:n]
		for gap := f.c.Gap; err == nil && gap > 0 && (f.c.Mode == "" || f.c.Mode == "none") && len(data) < f.c.Max; {
			// The message ends when nothing more comes for a moment.
			more := make([]byte, 4096)
			_ = c.SetReadDeadline(time.Now().Add(time.Duration(gap) * time.Millisecond))
			k, e := c.Read(more)
			data = append(data[:len(data):len(data)], more[:k]...)
			if e != nil {
				if ne := net.Error(nil); !errors.As(e, &ne) || !ne.Timeout() {
					err = e
				}
				break
			}
		}
		if len(data) > 0 {
			var frames [][]byte
			var ferr error
			if head, rest, ok := s.plainSignIn(ses, f, data); ok {
				frames = [][]byte{bytes.Clone(head)} // data is reused by the next read
				if len(rest) > 0 {
					var more [][]byte
					more, ferr = f.feed(rest)
					frames = append(frames, more...)
				}
			} else {
				frames, ferr = f.feed(data)
			}
			for _, b := range frames {
				if ses != nil {
					s.message(ses, b, first)
					continue
				}
				if s.reg.isBeat(b) {
					continue
				}
				d, res, err := s.identify(b, remote)
				if err != nil {
					slog.Info("device not recognised", "channel", s.r.m.Name, "remote", remote, "packet", fmt.Sprintf("%.80q", b), "err", err)
					if misses++; misses >= 5 {
						return
					}
					continue
				}
				first = b
				ses = &connSession{g: s.g, d: d, c: c, kind: "tcp", remote: remote}
				s.g.Core.Trace(d, "up", "tcp", "register", b, nil, nil)
				_ = ses.write(s.reg.answer)
				if modbus {
					x := ses
					ses = nil // dtu attaches its own session
					s.dtu(ctx, x, first)
					return
				}
				s.g.Core.Attach(d, ses)
				s.queries(ctx, ses)
				if res != nil {
					_ = ses.write(res.Reply)
					for i := range res.Messages {
						s.g.submit(d, &res.Messages[i])
					}
				}
			}
			if ferr != nil {
				reason = "报文分包出错：" + ferr.Error()
				return
			}
		}
		if err != nil {
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				reason = "超时没有数据"
			}
			return
		}
	}
}

// message handles a frame of a signed-in device.
func (s *stream) message(ses *connSession, b, first []byte) {
	if s.reg.isBeat(b) {
		s.g.beat(ses.d)
		_ = ses.write(s.reg.beatAns)
		return
	}
	if len(first) > 0 && s.reg.mode != "script" && bytes.Equal(b, first) { // many DTUs repeat their registration packet
		s.g.beat(ses.d)
		_ = ses.write(s.reg.answer)
		return
	}
	reply, _ := s.g.Receive(ses.d, b, From{Transport: "tcp", Topic: ses.remote, Kind: "raw", Remote: ses.remote})
	if err := ses.write(reply); err != nil {
		slog.Debug("answer not sent", "device", ses.d.Code, "err", err)
	}
}

func (s *stream) queries(ctx context.Context, ses *connSession) {
	for _, q := range s.r.conf.Queries {
		b, err := literal(q.Data)
		if err != nil || len(b) == 0 {
			continue
		}
		go func() {
			t := time.NewTicker(time.Duration(max(q.Every, 1)) * time.Second)
			defer t.Stop()
			for {
				if ses.write(b) != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	}
}

// dtuSession carries commands to the poll loop of a DTU.
type dtuSession struct {
	*connSession
	bus atomic.Pointer[poll.Bus]
}

func (s *dtuSession) Send(ctx context.Context, dl *core.Downlink) error {
	if dl.Kind == "raw" {
		return s.connSession.Send(ctx, dl)
	}
	b := s.bus.Load()
	if b == nil {
		return errors.New("采集还没有开始")
	}
	return writePoints(ctx, b, dl)
}

// writePoints executes a property command on a polled device.
func writePoints(ctx context.Context, b *poll.Bus, dl *core.Downlink) error {
	if dl.Kind != "property" {
		return errors.New("按点表采集的设备只能设置属性")
	}
	if err := b.Write(ctx, dl.Dev.ID, dl.Params); err != nil {
		return err
	}
	dl.Done = true
	return nil
}

// dtu polls Modbus devices behind a connection that the device side opened.
func (s *stream) dtu(ctx context.Context, cs *connSession, first []byte) {
	line := poll.NewLine(cs.c)
	line.Idle = func(b []byte) {
		if s.reg.isBeat(b) {
			_ = cs.write(s.reg.beatAns)
		} else if len(first) > 0 && bytes.Equal(b, first) {
			_ = cs.write(s.reg.answer)
		}
		s.g.beat(cs.d)
	}
	ses := &dtuSession{connSession: cs}
	s.g.Core.Attach(cs.d, ses)
	defer s.g.Core.Detach(cs.d, ses, "连接断开")
	for ctx.Err() == nil {
		units, sig, err := s.g.channels.units(s.g.channels.behind(cs.d))
		if err != nil {
			slog.Error("points not read", "device", cs.d.Code, "err", err)
		}
		run, stop := context.WithCancel(ctx)
		if len(units) > 0 {
			b := s.g.channels.bus(units)
			b.Open = func(context.Context) (poll.Driver, error) {
				select {
				case <-line.Done():
					return nil, line.Err()
				default:
				}
				m := s.r.conf.Modbus(line, s.r.m.Kind == "modbus_tcp_server")
				return keep{m}, nil // the bus must not close the connection when it is rebuilt
			}
			ses.bus.Store(b)
			go b.Run(run)
		} else {
			ses.bus.Store(nil)
		}
		changed := s.g.channels.wait(run, line, func() string { _, x, _ := s.g.channels.units(s.g.channels.behind(cs.d)); return x }, sig, s.idle())
		stop()
		if !changed {
			return
		}
	}
}

// keep is a driver whose connection belongs to somebody else.
type keep struct{ poll.Driver }

func (keep) Close() error { return nil }

// ───────────── UDP ─────────────

type udpSession struct {
	g    *Gate
	d    *core.Device
	pc   net.PacketConn
	addr atomic.Pointer[net.Addr]
	seen atomic.Int64
}

func (s *udpSession) Remote() string { return host(*s.addr.Load()) }
func (s *udpSession) Close(string)   {}
func (s *udpSession) Send(_ context.Context, dl *core.Downlink) error {
	b, err := s.g.Encode(s.d, dl)
	if err == nil {
		_, err = s.pc.WriteTo(b, *s.addr.Load())
	}
	s.g.Core.Trace(dl.Dev, "down", "udp", s.Remote(), b, nil, err)
	return err
}

func (s *stream) udp(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", s.r.m.Addr)
	if err != nil {
		return err
	}
	s.r.running()
	go func() { <-ctx.Done(); _ = pc.Close() }()
	life := 3 * time.Minute // longer than that no router keeps the way back open
	if s.r.conf.Idle > 0 {
		life = time.Duration(s.r.conf.Idle) * time.Second
	}
	peers := map[string]*udpSession{} // source address → device; used by this goroutine only
	defer func() {
		for _, p := range peers {
			s.g.Core.Detach(p.d, p, "通道停止")
		}
	}()
	clean := time.Now()
	buf := make([]byte, 65535)
	for {
		_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, addr, err := pc.ReadFrom(buf)
		if ctx.Err() != nil {
			return nil
		}
		if now := time.Now(); now.Sub(clean) > 5*time.Second {
			clean = now
			for k, p := range peers {
				if now.Unix()-p.seen.Load() > int64(life/time.Second) {
					delete(peers, k)
					s.g.Core.Detach(p.d, p, "超时没有数据")
				}
			}
			s.conn.Store(int64(len(peers)))
		}
		if err != nil {
			if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			// Windows reports an earlier packet that could not be delivered as an error of this read.
			slog.Debug("UDP read", "channel", s.r.m.Name, "err", err)
			continue
		}
		s.datagram(pc, addr, append([]byte(nil), buf[:n]...), peers)
	}
}

func (s *stream) datagram(pc net.PacketConn, addr net.Addr, b []byte, peers map[string]*udpSession) {
	defer safe.Catch("UDP packet", "channel", s.r.m.Name, "remote", addr)
	k := addr.String()
	p := peers[k]
	send := func(x []byte) {
		if len(x) > 0 {
			_, _ = pc.WriteTo(x, addr)
		}
	}
	if p != nil && s.reg.isBeat(b) {
		p.seen.Store(time.Now().Unix())
		s.g.beat(p.d)
		send(s.reg.beatAns)
		return
	}
	// Every datagram may carry the identity; the address is only the fallback, because routers reuse addresses.
	d, res, err := s.identify(b, host(addr))
	switch {
	case err == nil:
		if p == nil || p.d != d {
			if p != nil {
				s.g.Core.Detach(p.d, p, "地址换给了另一台设备")
			}
			if old, ok := d.SessionOf().(*udpSession); ok && old.pc == pc {
				delete(peers, (*old.addr.Load()).String())
			}
			p = &udpSession{g: s.g, d: d, pc: pc}
			p.addr.Store(&addr)
			p.seen.Store(time.Now().Unix())
			peers[k] = p
			s.g.Core.Attach(d, p)
		}
		p.seen.Store(time.Now().Unix())
		if res != nil {
			s.g.Core.Trace(d, "up", "udp", host(addr), b, map[string]any{"messages": res.Messages, "logs": res.Logs}, nil)
			send(res.Reply)
			for i := range res.Messages {
				s.g.submit(d, &res.Messages[i])
			}
			if len(res.Messages) == 0 {
				s.g.beat(d)
			}
			return
		}
		if s.r.conf.Device == "" && s.reg.mode != "json" {
			s.g.beat(d)
			send(s.reg.answer)
			return
		}
	case p == nil:
		slog.Debug("device not recognised", "channel", s.r.m.Name, "remote", k, "err", err)
		return
	}
	p.seen.Store(time.Now().Unix())
	kind := "raw"
	if s.reg.mode == "json" {
		kind = ""
	}
	reply, _ := s.g.Receive(p.d, b, From{Transport: "udp", Topic: host(addr), Kind: kind, Remote: host(addr)})
	send(reply)
}
