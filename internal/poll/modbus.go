package poll

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Modbus is a master for RTU and TCP framing.
type Modbus struct {
	Line    *Line
	TCP     bool // MBAP framing; otherwise RTU with CRC
	Timeout time.Duration
	Retries int
	Max     int  // registers per request
	Gap     int  // unused registers that a request may span
	Single  bool // write one register with function 16 instead of 6

	txn uint16
	bad map[string]bool // ranges that a device refused as a whole
}

// Exception is an error answer of a device.
type Exception byte

func (e Exception) Error() string {
	s := map[Exception]string{1: "不支持这个功能码", 2: "地址不存在", 3: "数据不对", 4: "设备故障", 5: "已收到，处理中", 6: "设备忙", 8: "校验错误",
		10: "网关路径不可用", 11: "网关后面的设备没有回复"}[e]
	if s == "" {
		s = "未知错误"
	}
	return fmt.Sprintf("Modbus 异常 %d：%s", byte(e), s)
}

func crc16(b []byte) uint16 {
	c := uint16(0xFFFF)
	for _, x := range b {
		c ^= uint16(x)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return c
}

// Do sends one request and returns the answer without function code.
func (m *Modbus) Do(ctx context.Context, slave byte, pdu []byte) ([]byte, error) {
	var err error
	var out []byte
	for try := 0; try <= m.Retries; try++ {
		if out, err = m.once(ctx, slave, pdu); err == nil || !errors.Is(err, ErrTimeout) {
			return out, err
		}
	}
	return nil, err
}

func (m *Modbus) once(ctx context.Context, slave byte, pdu []byte) ([]byte, error) {
	t := m.Timeout
	if t <= 0 {
		t = time.Second
	}
	fn := pdu[0]
	if m.TCP {
		m.txn++
		id := m.txn
		req := binary.BigEndian.AppendUint16(nil, id)
		req = append(req, 0, 0)
		req = binary.BigEndian.AppendUint16(req, uint16(len(pdu)+1))
		req = append(append(req, slave), pdu...)
		return m.Line.Ask(ctx, req, t, func(b []byte) ([]byte, error) {
			// Late answers to earlier requests and heartbeats of a DTU may come first.
			for i := 0; i+8 <= len(b); i++ {
				if binary.BigEndian.Uint16(b[i:]) != id || b[i+2] != 0 || b[i+3] != 0 {
					continue
				}
				n := int(binary.BigEndian.Uint16(b[i+4:]))
				if n < 2 || n > 260 {
					continue
				}
				if len(b) < i+6+n {
					return nil, nil
				}
				return answer(b[i+7:i+6+n], fn)
			}
			return nil, nil
		})
	}
	req := append([]byte{slave}, pdu...)
	req = binary.LittleEndian.AppendUint16(req, crc16(req))
	return m.Line.Ask(ctx, req, t, func(b []byte) ([]byte, error) {
		for i := 0; i+5 <= len(b); i++ {
			if b[i] != slave || b[i+1]&0x7F != fn {
				continue
			}
			n := 8
			if b[i+1]&0x80 != 0 {
				n = 5
			} else if fn <= 4 {
				n = 5 + int(b[i+2])
			}
			if len(b) < i+n || crc16(b[i:i+n-2]) != binary.LittleEndian.Uint16(b[i+n-2:]) {
				continue
			}
			return answer(b[i+1:i+n-2], fn)
		}
		return nil, nil
	})
}

func answer(p []byte, fn byte) ([]byte, error) {
	if len(p) >= 2 && p[0] == fn|0x80 {
		return nil, Exception(p[1])
	}
	if len(p) < 2 || p[0] != fn {
		return nil, errors.New("回复的功能码不对")
	}
	return p[1:], nil
}

// ModbusAddr reads hr:0, ir:10, coil:3, di:5 (also 0x for hexadecimal), the 40001 / 30001 / 10001 / 00001 notation, or a plain number
// for a holding register. fn is the function code that reads it.
func ModbusAddr(s string) (fn byte, addr int, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	area, num, ok := strings.Cut(s, ":")
	if !ok {
		num = s
		area = "hr"
		if n := len(s); (n == 5 || n == 6) && !strings.HasPrefix(s, "0x") {
			if v, e := strconv.Atoi(s[1:]); e == nil && v >= 1 {
				switch s[0] {
				case '4':
					return 3, v - 1, nil
				case '3':
					return 4, v - 1, nil
				case '1':
					return 2, v - 1, nil
				case '0':
					return 1, v - 1, nil
				}
			}
		}
	}
	v, e := strconv.ParseInt(strings.TrimSpace(num), 0, 32)
	if e != nil || v < 0 || v > 65535 {
		return 0, 0, fmt.Errorf("Modbus 地址不对：%s", s)
	}
	switch area {
	case "hr", "4x":
		fn = 3
	case "ir", "3x":
		fn = 4
	case "di", "1x":
		fn = 2
	case "coil", "co", "0x":
		fn = 1
	default:
		return 0, 0, fmt.Errorf("Modbus 地址不对：%s", s)
	}
	return fn, int(v), nil
}

type span struct {
	slave byte
	fn    byte
	from  int
	to    int // exclusive
	pts   []int
	addrs []int
}

func slaveOf(u *Unit, p *Point) (byte, error) {
	n := p.Slave
	if n == 0 {
		n = 1
		if u.Addr != "" {
			x, err := strconv.Atoi(strings.TrimSpace(u.Addr))
			if err != nil {
				return 0, fmt.Errorf("从站号不对：%s", u.Addr)
			}
			n = x
		}
	}
	if n < 0 || n > 255 {
		return 0, fmt.Errorf("从站号不对：%d", n)
	}
	return byte(n), nil
}

// Read merges neighbouring points into few requests.
func (m *Modbus) Read(ctx context.Context, u *Unit, pts []*Point) ([]Result, error) {
	out := make([]Result, len(pts))
	limit, gap := m.Max, m.Gap
	if limit <= 0 || limit > 125 {
		limit = 100
	}
	if gap <= 0 {
		gap = 8
	}
	var one []span
	for i, p := range pts {
		fn, a, err := ModbusAddr(p.Addr)
		var s byte
		if err == nil {
			s, err = slaveOf(u, p)
		}
		if err != nil {
			out[i].Err = err
			continue
		}
		n := 1
		if fn >= 3 {
			n = (Size(p.Type, p.Len) + 1) / 2
		}
		one = append(one, span{s, fn, a, a + n, []int{i}, []int{a}})
	}
	sort.SliceStable(one, func(i, j int) bool {
		a, b := one[i], one[j]
		if a.slave != b.slave {
			return a.slave < b.slave
		}
		if a.fn != b.fn {
			return a.fn < b.fn
		}
		return a.from < b.from
	})
	var spans []span
	for _, s := range one {
		if k := len(spans) - 1; k >= 0 {
			l := &spans[k]
			top := limit
			if s.fn <= 2 {
				top = 1000
			}
			if l.slave == s.slave && l.fn == s.fn && s.from <= l.to+gap && max(s.to, l.to)-l.from <= top && !m.bad[key(l.slave, s.fn, l.from, max(s.to, l.to))] {
				l.to = max(l.to, s.to)
				l.pts, l.addrs = append(l.pts, s.pts...), append(l.addrs, s.addrs...)
				continue
			}
		}
		spans = append(spans, s)
	}
	silent := false
	for len(spans) > 0 {
		s := spans[0]
		spans = spans[1:]
		if silent {
			// The device did not answer: asking for the other blocks would only block the line.
			for _, i := range s.pts {
				out[i].Err = ErrTimeout
			}
			continue
		}
		b, err := m.readSpan(ctx, s)
		if errors.Is(err, ErrBroken) || ctx.Err() != nil {
			return nil, err
		}
		var ex Exception
		if errors.As(err, &ex) && len(s.pts) > 1 {
			// One of the registers in between does not exist: remember that and read the points one by one.
			if m.bad == nil {
				m.bad = map[string]bool{}
			}
			m.bad[key(s.slave, s.fn, s.from, s.to)] = true
			for k, i := range s.pts {
				n := 1
				if s.fn >= 3 {
					n = (Size(pts[i].Type, pts[i].Len) + 1) / 2
				}
				spans = append(spans, span{s.slave, s.fn, s.addrs[k], s.addrs[k] + n, []int{i}, []int{s.addrs[k]}})
			}
			continue
		}
		if errors.Is(err, ErrTimeout) {
			silent = true
		}
		for k, i := range s.pts {
			if err != nil {
				out[i].Err = err
				continue
			}
			at := s.addrs[k] - s.from
			if s.fn <= 2 {
				out[i].Value = b[at/8]>>(at%8)&1 == 1
				continue
			}
			out[i].Value, out[i].Err = Decode(pts[i].kind(), pts[i].Order, b[at*2:at*2+Size(pts[i].Type, pts[i].Len)])
		}
	}
	return out, nil
}

func key(slave, fn byte, from, to int) string { return fmt.Sprintf("%d/%d/%d/%d", slave, fn, from, to) }

func (m *Modbus) readSpan(ctx context.Context, s span) ([]byte, error) {
	n := s.to - s.from
	pdu := []byte{s.fn, byte(s.from >> 8), byte(s.from), byte(n >> 8), byte(n)}
	b, err := m.Do(ctx, s.slave, pdu)
	if err != nil {
		return nil, err
	}
	want := n * 2
	if s.fn <= 2 {
		want = (n + 7) / 8
	}
	if int(b[0]) != want || len(b) < 1+want {
		return nil, errors.New("回复的长度不对")
	}
	return b[1:], nil
}

func (m *Modbus) Write(ctx context.Context, u *Unit, p *Point, v any) error {
	fn, a, err := ModbusAddr(p.Addr)
	if err != nil {
		return err
	}
	s, err := slaveOf(u, p)
	if err != nil {
		return err
	}
	switch fn {
	case 1:
		f, _ := num(v)
		pdu := []byte{5, byte(a >> 8), byte(a), 0, 0}
		if f != 0 {
			pdu[3] = 0xFF
		}
		_, err = m.Do(ctx, s, pdu)
		return err
	case 3:
	default:
		return errors.New("这个区域不能写")
	}
	var b []byte
	if p.Bit >= 0 && p.Bit < 16 {
		// Change one bit and keep the others.
		cur, err := m.readSpan(ctx, span{slave: s, fn: 3, from: a, to: a + 1})
		if err != nil {
			return err
		}
		x := binary.BigEndian.Uint16(arrange(cur[:2], p.Order))
		if f, _ := num(v); f != 0 {
			x |= 1 << p.Bit
		} else {
			x &^= 1 << p.Bit
		}
		b = arrange(binary.BigEndian.AppendUint16(nil, x), p.Order)
	} else if b, err = Encode(p.Type, p.Order, p.Len, v); err != nil {
		return err
	}
	if len(b) == 2 && !m.Single {
		_, err = m.Do(ctx, s, []byte{6, byte(a >> 8), byte(a), b[0], b[1]})
		if ex := Exception(0); !errors.As(err, &ex) || ex != 1 {
			return err
		}
	}
	n := len(b) / 2
	_, err = m.Do(ctx, s, append([]byte{16, byte(a >> 8), byte(a), byte(n >> 8), byte(n), byte(len(b))}, b...))
	return err
}

func (m *Modbus) Close() error { return m.Line.Close() }
