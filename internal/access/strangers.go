package access

import (
	"encoding/hex"
	"errors"
	"net"
	"sync"
	"time"
	"unicode/utf8"

	"smartiot/internal/core"
	"smartiot/internal/web"
)

// Stranger is an attempt to connect that was refused. The list answers the first question of every installation: why does my device not appear?
type Stranger struct {
	At      time.Time `json:"at"`
	Via     string    `json:"via"` // mqtt http tcp udp
	Channel int64     `json:"channel,omitempty"`
	Product string    `json:"product"`
	Device  string    `json:"device"`
	Remote  string    `json:"remote"`
	Packet  string    `json:"packet,omitempty"`
	Hex     bool      `json:"hex,omitempty"`
	Error   string    `json:"error"`
	N       int       `json:"n"`

	tenant int64
}

const maxStrangers = 400

type strangers struct {
	mu   sync.Mutex
	list []*Stranger // newest first
}

func why(err error, password bool) string {
	switch {
	case errors.Is(err, core.ErrUnknownDevice):
		return "平台上没有这个设备编号，产品也没有打开“允许自动建档”"
	case errors.Is(err, core.ErrBadLogin) && !password:
		return "没有带密钥。设备本来就没有密钥时，把产品的认证方式改成“不认证”"
	case errors.Is(err, core.ErrBadLogin):
		return "密钥不对，或产品标识和设备对不上"
	case errors.Is(err, core.ErrDisabled):
		return "设备已禁用"
	}
	return err.Error()
}

// strange notes a refused device. channel is 0 for the listeners of the platform itself; tenant 0 is found out from what the device said.
func (g *Gate) strange(tenant, channel int64, via string, cr core.Credentials, remote string, packet []byte, err error) {
	if tenant == 0 {
		tenant = web.PlatformTenant
		if d, e := g.Core.ByCode(cr.Code); e == nil {
			tenant = d.TenantID
		} else if p, e := g.Core.ProductByKey(cr.ProductKey); e == nil {
			tenant = p.TenantID
		}
	}
	if h, _, e := net.SplitHostPort(remote); e == nil {
		remote = h
	}
	if cr.Password != "" {
		packet = nil
	} // Registration packets may contain credentials.
	if !core.ValidCode(cr.Code) {
		cr.Code = "" // a packet that is no registration
	}
	x := &Stranger{At: time.Now(), Via: via, Channel: channel, Product: web.Cut(cr.ProductKey, 64), Device: web.Cut(cr.Code, 64), Remote: remote,
		Error: why(err, cr.Password != "" || cr.Cert), N: 1, tenant: tenant}
	if packet = packet[:min(len(packet), 256)]; len(packet) > 0 {
		if x.Packet = string(packet); !utf8.Valid(packet) || hasControl(x.Packet) {
			x.Packet, x.Hex = hex.EncodeToString(packet), true
		}
	}
	s := &g.strangers
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, o := range s.list {
		if o.tenant == x.tenant && o.Via == x.Via && o.Channel == x.Channel && o.Device == x.Device && o.Product == x.Product && o.Remote == x.Remote && o.Error == x.Error {
			x.N = o.N + 1
			s.list = append(s.list[:i], s.list[i+1:]...)
			break
		}
	}
	s.list = append([]*Stranger{x}, s.list[:min(len(s.list), maxStrangers-1)]...)
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 32 && r != '\r' && r != '\n' && r != '\t' {
			return true
		}
	}
	return false
}

// Strangers lists the refused devices of a tenant on this node, newest first. channel and product narrow the list when they are set.
func (g *Gate) Strangers(tenant, channel int64, product string) []Stranger {
	g.strangers.mu.Lock()
	defer g.strangers.mu.Unlock()
	out := []Stranger{}
	for _, x := range g.strangers.list {
		if x.tenant == tenant && (channel == 0 || x.Channel == channel) && (product == "" || x.Product == product) && len(out) < 50 {
			out = append(out, *x)
		}
	}
	return out
}
