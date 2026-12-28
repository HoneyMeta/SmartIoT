package core

import (
	"encoding/json"

	"smartiot/internal/web"
)

// DeviceAccess says what somebody may do with one device.
type DeviceAccess struct {
	Visible, FullRead, FullControl bool
}

func (a DeviceAccess) Control() bool        { return a.FullControl }
func (a DeviceAccess) CanRead(string) bool  { return a.FullRead }
func (a DeviceAccess) CanWrite(string) bool { return a.FullControl }
func (a DeviceAccess) CanCall(string) bool  { return a.FullControl }
func (a DeviceAccess) Model(src *TSL) *TSL  { return src }

func (a DeviceAccess) Allows(kind, ident string, params map[string]any) bool { return a.FullControl }

// KeepValues operates on the snapshot copies returned by Reported and Desired.
func (a DeviceAccess) KeepValues(values map[string]Value) map[string]Value {
	if !a.FullRead {
		clear(values)
	}
	return values
}

// Access follows the data scope of the caller's roles.
func (c *Core) Access(p *web.Principal, d *Device) DeviceAccess {
	a := DeviceAccess{}
	if p == nil || d == nil || p.TenantID != d.TenantID {
		return a
	}
	a.FullRead = p.Sees(d.Base())
	a.Visible = a.FullRead
	a.FullControl = a.FullRead && p.Can("device:control")
	return a
}

// Recheck at delivery, not just at subscription time: a role may have changed while the socket and its send queue stayed open.
func (c *Core) delivery(p *web.Principal, b []byte) []byte {
	var m pushMsg
	if json.Unmarshal(b, &m) != nil || p.TenantID != m.Tenant {
		return nil
	}
	if m.Kind == "alert" && !p.Can("alert:read") {
		return nil
	}
	if m.Device == 0 {
		return b
	}
	if d, err := c.ByID(m.Device); err != nil || !c.Access(p, d).Visible {
		return nil
	}
	return b
}
