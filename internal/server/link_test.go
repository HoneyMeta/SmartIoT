package server

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"smartiot/internal/virtual"
)

// TestTCPClient lets the platform connect to a device that waits for a connection.
func TestTCPClient(t *testing.T) {
	r := boot(t)
	p := r.product("instr", "script", obj{"transport": "tcp", "authMode": "none"})
	r.add("script", obj{"productId": p, "name": "v1", "kind": "codec", "active": true, "code": `
		function decode(b){ var m = /^T=(-?[\d.]+)/.exec(text(b)); return m ? {props: {temp: parseFloat(m[1])}} : null }
		function encode(c){ return "SET " + (c.params.sw ? 1 : 0) + "\n" }`})
	id, _ := r.device(p, "I-1", nil)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conns := make(chan net.Conn, 5)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	ch := r.add("channel", obj{"name": "仪表", "kind": "tcp_client", "addr": l.Addr().String(), "productId": p, "enabled": true, "config": obj{"device": "I-1", "frame": obj{"mode": "delimiter", "delimiter": "0a"},
		"queries": []obj{{"data": "READ?\\n", "every": 1}}}})
	next := func() net.Conn {
		t.Helper()
		select {
		case c := <-conns:
			t.Cleanup(func() { c.Close() })
			return c
		case <-time.After(8 * time.Second):
			t.Fatal("the platform does not connect")
		}
		return nil
	}
	c := next()
	for range 2 { // asked again and again
		if b := read(t, c); string(b) != "READ?\n" {
			t.Fatalf("%q", b)
		}
		fmt.Fprint(c, "T=21.5\n")
	}
	r.waitValue(id, "temp", 21.5)
	r.waitState(id, "online")
	fmt.Fprint(c, "T=-3")
	fmt.Fprint(c, ".5\n")
	r.waitValue(id, "temp", -3.5)
	r.command(id, obj{"kind": "property", "params": obj{"sw": true}})
	for s := ""; !strings.Contains(s, "SET 1\n"); {
		s += string(read(t, c))
	}
	c.Close()
	r.waitState(id, "offline")
	c = next() // it comes back on its own
	fmt.Fprint(c, "T=5\n")
	r.waitValue(id, "temp", 5)
	until(t, "the state of the channel", func() bool { x := r.row("channel", ch); return x["state"] == "running" && num(x["conns"]) == 1 })
	l.Close()
	c.Close()
	until(t, "the fault", func() bool { x := r.row("channel", ch); return x["state"] == "error" && x["error"] != "" })
}

// slaves answers Modbus requests on a connection the device side has opened: RTU as a transparent converter passes them on, or with TCP framing.
func slaves(c net.Conn, tcp bool, banks map[byte]virtual.Bank, silent *atomic.Bool) {
	buf := make([]byte, 512)
	for {
		head := 8 // address, function, start, number, CRC
		if tcp {
			head = 12
		}
		if _, err := io.ReadFull(c, buf[:head]); err != nil {
			return
		}
		b, id := buf[1:6], buf[0]
		if tcp {
			b, id = buf[7:12], buf[6]
		}
		if b[0] == 16 { // the byte count and the data follow
			more := 1 + 2*int(binary.BigEndian.Uint16(b[3:]))
			if _, err := io.ReadFull(c, buf[head:head+more]); err != nil {
				return
			}
			b = buf[1 : 6+more]
			if tcp {
				b = buf[7 : 12+more]
			}
		}
		bank := banks[id]
		if bank == nil || silent.Load() {
			continue
		}
		out := virtual.PDU(bank, b)
		if tcp {
			x := append([]byte{buf[0], buf[1], 0, 0, 0, byte(len(out) + 1), id}, out...)
			_, _ = c.Write(x)
			continue
		}
		x := append([]byte{id}, out...)
		x = append(x, crc(x)...)
		_, _ = c.Write(x[:3]) // a converter cuts the answer where it likes
		time.Sleep(5 * time.Millisecond)
		_, _ = c.Write(x[3:])
	}
}

func crc(b []byte) []byte {
	c := uint16(0xFFFF)
	for _, x := range b {
		c ^= uint16(x)
		for range 8 {
			if c&1 == 1 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return binary.LittleEndian.AppendUint16(nil, c)
}

// TestDTU polls meters behind a 4G converter that connects to the platform, and a controller that connects with Modbus TCP.
func TestDTU(t *testing.T) {
	for _, tcp := range []bool{false, true} {
		t.Run(map[bool]string{false: "rtu", true: "tcp"}[tcp], func(t *testing.T) {
			r := boot(t)
			kind := map[bool]string{false: "modbus_dtu", true: "modbus_tcp_server"}[tcp]
			dtu := r.product("dtu", "json", obj{"nodeType": "gateway", "transport": "tcp", "authMode": "none"})
			meter := r.product("meter", "points", obj{"transport": "modbus", "nodeType": "sub"})
			r.add("poll_point", obj{"productId": meter, "ident": "temp", "addr": "hr:0", "dataType": "int16", "scale": 0.1, "periodS": 1, "bit": -1, "enabled": true})
			r.add("poll_point", obj{"productId": meter, "ident": "setp", "addr": "hr:5", "dataType": "uint16", "scale": 0.5, "periodS": 1, "bit": -1, "writable": true, "enabled": true})
			gw, _ := r.device(dtu, "860000000000001", nil)
			m1, _ := r.device(meter, "E-1", obj{"gatewayId": gw, "subAddr": "1"})
			m2, _ := r.device(meter, "E-2", obj{"gatewayId": gw, "subAddr": "2"})
			addr := free(t, "tcp")
			r.add("channel", obj{"name": "DTU", "kind": kind, "addr": addr, "productId": dtu, "enabled": true,
				"config": obj{"register": obj{"mode": "text"}, "beat": obj{"text": "hex:fe"}, "timeout": 300, "retries": 0}})
			one, two := &regs{v: map[uint16]uint16{0: 235, 5: 100}}, &regs{v: map[uint16]uint16{0: 0xFFF6, 5: 7}}
			var quiet atomic.Bool
			connect := func() net.Conn {
				c := dial(t, addr)
				fmt.Fprint(c, "860000000000001")
				go slaves(c, tcp, map[byte]virtual.Bank{1: one, 2: two}, &quiet)
				return c
			}
			c := connect()
			r.waitState(gw, "online")
			r.waitValue(m1, "temp", 23.5)
			r.waitValue(m2, "temp", -1)
			r.waitValue(m2, "setp", 3.5)
			_, _ = c.Write([]byte{0xfe}) // a heartbeat between the answers does not disturb
			if x := r.command(m1, obj{"kind": "property", "params": obj{"setp": 60}, "wait": true}); x["status"] != "ok" {
				t.Fatalf("writing: %v", x)
			}
			if v, _ := one.Read('h', 5, 1); v[0] != 120 {
				t.Fatalf("register is %d", v[0])
			}
			r.waitValue(m1, "setp", 60)
			// The meters are silent while the converter stays connected.
			quiet.Store(true)
			r.waitState(m1, "offline")
			if r.detail(gw)["state"] != "online" {
				t.Fatal("the converter is still there")
			}
			quiet.Store(false)
			c.Close()
			r.waitState(gw, "offline")
			one.Write('h', 0, []uint16{300})
			c = connect()
			r.waitValue(m1, "temp", 30)
			r.waitState(m1, "online")
			c.Close()
		})
	}
}
