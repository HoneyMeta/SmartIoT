package poll

import (
	"context"
	"fmt"
	"net"
	"time"
)

// Conf are the parameters of a connection to field devices. Every kind uses its part.
type Conf struct {
	Serial
	RTU     bool `json:"rtu"`     // Modbus over TCP with RTU framing (serial server)
	Timeout int  `json:"timeout"` // milliseconds
	Retries int  `json:"retries"`
	MaxRegs int  `json:"maxRegs"`
	RegGap  int  `json:"regGap"`
	Single  bool `json:"write16"` // write single registers with function 16
}

// Kinds are the connections that Open understands.
var Kinds = []string{"modbus_tcp", "modbus_rtu"}

// Dialer opens network connections.
type Dialer = func(ctx context.Context, network, addr string) (net.Conn, error)

func (c Conf) timeout() time.Duration { return time.Duration(c.Timeout) * time.Millisecond }

// Modbus is the driver for a line that is open already.
func (c Conf) Modbus(l *Line, tcp bool) *Modbus {
	return &Modbus{Line: l, TCP: tcp, Timeout: c.timeout(), Retries: c.Retries, Max: c.MaxRegs, Gap: c.RegGap, Single: c.Single}
}

// Open connects a driver.
func Open(ctx context.Context, kind, addr string, c Conf, dial Dialer) (Driver, error) {
	switch kind {
	case "modbus_tcp", "modbus_rtu":
		l, err := OpenLine(ctx, addr, c.Serial, dial)
		if err != nil {
			return nil, err
		}
		return c.Modbus(l, kind == "modbus_tcp" && !c.RTU), nil
	}
	return nil, fmt.Errorf("通道类型不对：%s", kind)
}

// Sample reads one point once.
func Sample(ctx context.Context, d Driver, unit string, p *Point) (any, error) {
	res, err := d.Read(ctx, &Unit{Addr: unit}, []*Point{p})
	if err == nil {
		err = res[0].Err
	}
	if err != nil {
		return nil, err
	}
	return p.Convert(res[0].Value), nil
}
