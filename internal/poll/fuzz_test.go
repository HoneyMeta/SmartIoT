package poll

import (
	"context"
	"io"
	"testing"
	"time"
)

// port answers every request with the same bytes, as a serial port does.
type port struct {
	in  chan []byte
	out []byte
}

func (x *port) Write(b []byte) (int, error) {
	select {
	case x.in <- x.out:
	default:
	}
	return len(b), nil
}

func (x *port) Read(b []byte) (int, error) {
	m, ok := <-x.in
	if !ok {
		return 0, io.EOF
	}
	return copy(b, m), nil
}

func (x *port) Close() error { return nil }

func FuzzAnswers(f *testing.F) {
	types := []string{"bool", "int16", "uint16", "int32", "uint32", "int64", "uint64", "float32", "float64", "string", "bcd16", "bcd32", "?"}
	f.Add([]byte{13, 1, 3, 0, 1, 0, 1, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		for i, typ := range types {
			_, _ = Decode(typ, []string{"ABCD", "BADC", "CDAB", "DCBA"}[i%4], b)
		}
	})
}

// FuzzBus sends arbitrary answers to the drivers that search a byte stream.
func FuzzBus(f *testing.F) {
	f.Add([]byte{1, 3, 4, 0, 1, 0, 2, 0x2a, 0x32})
	f.Add([]byte{0, 1, 0, 0, 0, 7, 1, 3, 4, 0, 1, 0, 2})
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 2000 {
			return
		}
		for i := range 2 {
			x := &port{in: make(chan []byte, 1), out: b}
			l := NewLine(x)
			_, _ = (&Modbus{Line: l, TCP: i == 1, Timeout: time.Millisecond}).once(context.Background(), 1, []byte{3, 0, 0, 0, 2})
			_ = l.Close()
			close(x.in)
		}
	})
}
