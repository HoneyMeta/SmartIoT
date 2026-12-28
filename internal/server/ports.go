package server

import (
	"fmt"
	"net"
)

// checkPorts finds a port that another program already uses. Windows lets us open [::]:1883 while someone else holds 0.0.0.0:1883, and devices
// would then reach the other program without any error here.
func (s *Server) checkPorts() error {
	c := s.Conf
	type port struct{ network, addr string }
	l := []port{{"tcp4", c.Listen}, {"tcp4", c.HTTPS}}
	if c.MQTT.Enabled {
		l = append(l, port{"tcp4", c.MQTT.Listen}, port{"tcp4", c.MQTT.WS}, port{"tcp4", c.MQTT.TLS})
	}
	for _, p := range l {
		host, n, err := net.SplitHostPort(p.addr)
		if p.addr == "" || err != nil || n == "0" || host != "" && host != "0.0.0.0" && host != "::" {
			continue // off, or an address that the listener itself checks
		}
		if p.network == "tcp4" {
			x, err := net.Listen("tcp4", "0.0.0.0:"+n)
			if err != nil {
				return err
			}
			_ = x.Close()
		} else {
			x, err := net.ListenPacket("udp4", "0.0.0.0:"+n)
			if err != nil {
				return fmt.Errorf("UDP: %w", err)
			}
			_ = x.Close()
		}
	}
	return nil
}
