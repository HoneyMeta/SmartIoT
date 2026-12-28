package poll

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

// Line is a byte stream to a field bus: a serial port, or a TCP connection to a serial server or DTU.
type Line struct {
	w     io.WriteCloser
	in    chan []byte
	done  chan struct{}
	err   error
	once  sync.Once
	Gap   time.Duration // silence between two frames on a serial line
	Idle  func([]byte)  // bytes that arrive outside a request, e.g. the heartbeat of a DTU
	last  time.Time
	extra []byte
}

// NewLine reads r in the background until it fails.
func NewLine(rw io.ReadWriteCloser) *Line {
	l := &Line{w: rw, in: make(chan []byte, 64), done: make(chan struct{})}
	go func() {
		b := make([]byte, 2048)
		for {
			n, err := rw.Read(b)
			if n > 0 {
				select {
				case l.in <- append([]byte(nil), b[:n]...):
				case <-l.done:
					return
				}
			}
			if err != nil {
				l.fail(err)
				return
			}
			if n == 0 {
				// Serial ports return without data after their timeout.
				select {
				case <-l.done:
					return
				default:
				}
			}
		}
	}()
	return l
}

func (l *Line) fail(err error) {
	l.once.Do(func() {
		l.err = err
		close(l.done)
		_ = l.w.Close()
	})
}

func (l *Line) Close() error { l.fail(net.ErrClosed); return nil }

// Done is closed when the connection has ended.
func (l *Line) Done() <-chan struct{} { return l.done }

func (l *Line) Err() error { return l.err }

func (l *Line) drain() {
	for {
		select {
		case b := <-l.in:
			if l.Idle != nil {
				l.Idle(b)
			}
		default:
			return
		}
	}
}

// Ask sends a request and collects bytes until parse finds the answer. parse returns nil while the answer is incomplete.
func (l *Line) Ask(ctx context.Context, req []byte, timeout time.Duration, parse func(buf []byte) ([]byte, error)) ([]byte, error) {
	l.drain()
	if d := l.Gap - time.Since(l.last); d > 0 {
		time.Sleep(d)
	}
	if c, ok := l.w.(net.Conn); ok {
		_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	}
	if _, err := l.w.Write(req); err != nil {
		l.fail(err)
		return nil, Broken(err)
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	defer func() { l.last = time.Now() }()
	var buf []byte
	for {
		select {
		case b := <-l.in:
			buf = append(buf, b...)
			if out, err := parse(buf); out != nil || err != nil {
				return out, err
			}
			if len(buf) > 4096 {
				return nil, errors.New("回复内容不对")
			}
		case <-t.C:
			if len(buf) > 0 && l.Idle != nil {
				l.Idle(buf)
			}
			return nil, ErrTimeout
		case <-l.done:
			return nil, Broken(l.err)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Send writes without waiting for an answer.
func (l *Line) Send(b []byte) error {
	if _, err := l.w.Write(b); err != nil {
		l.fail(err)
		return Broken(err)
	}
	return nil
}

// ErrTimeout means that the device did not answer in time.
var ErrTimeout = errors.New("设备没有回复")

// Serial describes a serial port.
type Serial struct {
	Port   string `json:"port" yaml:"port"`
	Baud   int    `json:"baud" yaml:"baud"`
	Data   int    `json:"data" yaml:"data"`
	Parity string `json:"parity" yaml:"parity"` // N E O
	Stop   int    `json:"stop" yaml:"stop"`
}

// OpenLine opens a serial port ("COM3", "/dev/ttyS1") or, when addr has a port number, a TCP connection to a serial server.
func OpenLine(ctx context.Context, addr string, s Serial, dial func(ctx context.Context, network, addr string) (net.Conn, error)) (*Line, error) {
	if host, port, err := net.SplitHostPort(addr); err == nil && host != "" && port != "" {
		c, err := dial(ctx, "tcp", addr)
		if err != nil {
			return nil, err
		}
		return NewLine(c), nil
	}
	m := &serial.Mode{BaudRate: s.Baud, DataBits: s.Data}
	if m.BaudRate == 0 {
		m.BaudRate = 9600
	}
	if m.DataBits == 0 {
		m.DataBits = 8
	}
	switch strings.ToUpper(s.Parity) {
	case "E":
		m.Parity = serial.EvenParity
	case "O":
		m.Parity = serial.OddParity
	}
	if s.Stop == 2 {
		m.StopBits = serial.TwoStopBits
	}
	p, err := serial.Open(addr, m)
	if err != nil {
		return nil, fmt.Errorf("串口 %s 打不开：%w", addr, err)
	}
	_ = p.SetReadTimeout(200 * time.Millisecond)
	l := NewLine(p)
	// 3.5 characters of silence separate RTU frames.
	l.Gap = max(time.Duration(float64(time.Second)*38.5/float64(m.BaudRate)), 5*time.Millisecond)
	return l, nil
}
