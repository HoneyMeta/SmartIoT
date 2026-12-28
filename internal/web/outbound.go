package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"
)

var errPrivate = errors.New("不允许访问内网地址")

func dialer(tenant int64) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return Dialer(tenant).DialContext
}

// Dialer opens connections for a tenant. It is for libraries that want a net.Dialer; Dial does the same.
func Dialer(tenant int64) *net.Dialer {
	d := &net.Dialer{Timeout: 8 * time.Second}
	if tenant != PlatformTenant {
		// Tenants may enter any URL. Keep them away from the server's own network; the check runs on the resolved address.
		d.ControlContext = func(_ context.Context, _, address string, _ syscallConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if private(ap.Addr()) {
				return errPrivate
			}
			return nil
		}
	}
	return d
}

func private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || cgnat.Contains(ip)
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func client(tenant int64) *http.Client {
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: dialer(tenant), TLSHandshakeTimeout: 8 * time.Second,
		MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true}}
}

var trusted, guarded = client(PlatformTenant), client(0)

// Outbound is the HTTP client for addresses entered by users of a tenant.
func Outbound(tenant int64) *http.Client {
	if tenant == PlatformTenant {
		return trusted
	}
	return guarded
}

// Dial opens a TCP or UDP connection for a tenant under the same rules.
func Dial(ctx context.Context, tenant int64, network, addr string) (net.Conn, error) {
	return dialer(tenant)(ctx, network, addr)
}
