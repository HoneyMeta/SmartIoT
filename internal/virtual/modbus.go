package virtual

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
)

// Bank answers for one Modbus slave. table is c (coils), d (discrete inputs), h (holding) or i (input registers).
type Bank interface {
	Read(table byte, addr, n uint16) ([]uint16, bool)
	Write(table byte, addr uint16, v []uint16) bool
}

// Modbus is a Modbus TCP server with several slaves.
type Modbus struct {
	mu     sync.RWMutex
	Slaves map[byte]Bank
	l      net.Listener
}

func (m *Modbus) Add(id byte, b Bank) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Slaves == nil {
		m.Slaves = map[byte]Bank{}
	}
	m.Slaves[id] = b
}

// Listen serves until ctx ends.
func (m *Modbus) Listen(ctx context.Context, addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	m.l = l
	context.AfterFunc(ctx, func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			context.AfterFunc(ctx, func() { c.Close() })
			go func() { _ = m.serve(c); c.Close() }()
		}
	}()
	return nil
}

func (m *Modbus) serve(c net.Conn) error {
	h := make([]byte, 7)
	for {
		if _, err := io.ReadFull(c, h); err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(h[4:]))
		if n < 2 || n > 260 {
			return errors.New("bad length")
		}
		b := make([]byte, n-1)
		if _, err := io.ReadFull(c, b); err != nil {
			return err
		}
		m.mu.RLock()
		s := m.Slaves[h[6]]
		m.mu.RUnlock()
		if s == nil {
			continue // a slave that does not exist stays silent
		}
		out := PDU(s, b)
		r := append(append([]byte{}, h[:4]...), 0, 0, h[6])
		binary.BigEndian.PutUint16(r[4:], uint16(len(out)+1))
		if _, err := c.Write(append(r, out...)); err != nil {
			return err
		}
	}
}

// PDU answers one request, without the framing of the transport.
func PDU(s Bank, b []byte) []byte {
	bad := func(code byte) []byte { return []byte{b[0] | 0x80, code} }
	if len(b) < 5 {
		return bad(3)
	}
	addr, n := binary.BigEndian.Uint16(b[1:]), binary.BigEndian.Uint16(b[3:])
	table := map[byte]byte{1: 'c', 2: 'd', 3: 'h', 4: 'i', 5: 'c', 6: 'h', 15: 'c', 16: 'h'}[b[0]]
	switch b[0] {
	case 1, 2, 3, 4:
		v, ok := s.Read(table, addr, n)
		if !ok {
			return bad(2)
		}
		if b[0] <= 2 {
			out := make([]byte, 2+(len(v)+7)/8)
			out[0], out[1] = b[0], byte(len(out)-2)
			for i, x := range v {
				if x != 0 {
					out[2+i/8] |= 1 << (i % 8)
				}
			}
			return out
		}
		out := []byte{b[0], byte(2 * len(v))}
		for _, x := range v {
			out = binary.BigEndian.AppendUint16(out, x)
		}
		return out
	case 5, 6:
		v := n
		if b[0] == 5 && n != 0 {
			v = 1
		}
		if !s.Write(table, addr, []uint16{v}) {
			return bad(2)
		}
		return b[:5]
	case 15, 16:
		if len(b) < 6 || len(b) < 6+int(b[5]) {
			return bad(3)
		}
		d := b[6 : 6+int(b[5])]
		v := make([]uint16, n)
		for i := range v {
			switch {
			case b[0] == 15 && i/8 < len(d):
				v[i] = uint16(d[i/8]) >> (i % 8) & 1
			case b[0] == 16 && 2*i+1 < len(d):
				v[i] = binary.BigEndian.Uint16(d[2*i:])
			default:
				return bad(3)
			}
		}
		if !s.Write(table, addr, v) {
			return bad(2)
		}
		return b[:5]
	}
	return bad(1)
}
