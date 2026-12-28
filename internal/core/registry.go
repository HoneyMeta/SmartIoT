package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"time"

	"smartiot/internal/codec"
	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/web"
)

// Product returns a product by id, parsed and cached.
func (c *Core) Product(id int64) (*Product, error) {
	c.prodMu.RLock()
	p := c.products[id]
	c.prodMu.RUnlock()
	if p != nil {
		return p, nil
	}
	var m model.Product
	if err := c.DB.Limit(1).Find(&m, id).Error; err != nil {
		return nil, err
	}
	if m.ID == 0 {
		return nil, fmt.Errorf("product %d does not exist", id)
	}
	return c.parseProduct(m)
}

func (c *Core) parseProduct(m model.Product) (*Product, error) {
	p := &Product{Product: m, Conf: map[string]any{}}
	var err error
	if p.TSL, err = ParseTSL(m.TSL); err != nil {
		slog.Error("thing model cannot be used", "product", m.Name, "err", err)
		p.TSL = &TSL{}
		_ = p.TSL.build()
	}
	if err := m.Config.To(&p.Conf); err != nil {
		slog.Error("product config cannot be used", "product", m.Name, "err", err)
	}
	for i := range p.TSL.Properties {
		x := &p.TSL.Properties[i]
		if x.Formula == "" {
			continue
		}
		f, err := newFormula(x)
		if err != nil {
			slog.Error("formula cannot be used", "product", m.Name, "prop", x.ID, "err", err)
			continue
		}
		p.formulas = append(p.formulas, f)
	}
	var l []model.Script
	if err := c.DB.Where("product_id = ? AND active = ?", m.ID, true).Order("id").Find(&l).Error; err != nil {
		return nil, err
	}
	for _, s := range l {
		x, err := codec.Compile(string(s.Code))
		if err != nil {
			slog.Error("script cannot be used", "product", m.Name, "script", s.Name, "err", err)
		}
		if s.Kind == "filter" {
			p.Filter = x
		} else {
			p.Script, p.ScriptErr = x, err
		}
	}
	c.prodMu.Lock()
	c.products[m.ID], c.keys[m.Key] = p, m.ID
	c.prodMu.Unlock()
	return p, nil
}

// ProductByKey finds a product by its key.
func (c *Core) ProductByKey(key string) (*Product, error) {
	c.prodMu.RLock()
	id := c.keys[key]
	c.prodMu.RUnlock()
	if id > 0 {
		return c.Product(id)
	}
	key = tidy(key)
	var m model.Product
	if err := c.DB.Where("key_ = ?", key).Limit(1).Find(&m).Error; err != nil {
		return nil, err
	}
	if m.ID == 0 {
		return nil, fmt.Errorf("product key %q does not exist", key)
	}
	return c.parseProduct(m)
}

func (c *Core) ByID(id int64) (*Device, error) {
	c.devMu.RLock()
	d := c.devs[id]
	c.devMu.RUnlock()
	if d != nil {
		return d, nil
	}
	var m model.Device
	if err := c.DB.Limit(1).Find(&m, id).Error; err != nil {
		return nil, err
	}
	return c.cacheDevice(m)
}

func (c *Core) ByCode(code string) (*Device, error) {
	c.devMu.RLock()
	d := c.devs[c.codes[code]]
	c.devMu.RUnlock()
	if d != nil {
		return d, nil
	}
	if tidy(code) != code {
		return nil, ErrUnknownDevice // some databases refuse even to look for it
	}
	var m model.Device
	if err := c.DB.Where("code = ?", code).Limit(1).Find(&m).Error; err != nil {
		return nil, err
	}
	return c.cacheDevice(m)
}

func (c *Core) cacheDevice(m model.Device) (*Device, error) {
	if m.ID == 0 {
		return nil, ErrUnknownDevice
	}
	p, err := c.Product(m.ProductID)
	if err != nil {
		return nil, err
	}
	d := &Device{ID: m.ID, TenantID: m.TenantID, DeptID: m.DeptID, Code: m.Code, GatewayID: m.GatewayID, SubAddr: m.SubAddr, ChannelID: m.ChannelID, Conf: map[string]any{},
		name: m.Name, enabled: m.Enabled, state: m.State, reported: map[string]Value{}, desired: map[string]Value{}, secret: secret.Must(m.Secret),
		createdB: m.CreatedBy, firmware: m.Firmware, lng: m.Lng, lat: m.Lat, node: m.Node}
	d.product.Store(p)
	if err := errors.Join(m.Config.To(&d.Conf), m.Reported.To(&d.reported), m.Desired.To(&d.desired)); err != nil {
		slog.Error("device state cannot be read", "device", m.Code, "err", err)
	}
	if m.LastSeen != nil {
		d.lastSeen = *m.LastSeen
	}
	c.devMu.Lock()
	defer c.devMu.Unlock()
	if x := c.devs[m.ID]; x != nil {
		return x, nil // loaded by another goroutine in the meantime: keep one object per device
	}
	c.devs[m.ID], c.codes[m.Code] = d, m.ID
	return d, nil
}

// SubDevice finds a sub-device of a gateway by its address, or by its code.
func (c *Core) SubDevice(gw *Device, addr string) (*Device, error) {
	c.devMu.RLock()
	id := c.subs[gw.ID][addr]
	c.devMu.RUnlock()
	if id > 0 {
		return c.ByID(id)
	}
	var m model.Device
	if err := c.DB.Where("gateway_id = ? AND (sub_addr = ? OR code = ?)", gw.ID, addr, addr).Limit(1).Find(&m).Error; err != nil {
		return nil, err
	}
	d, err := c.cacheDevice(m)
	if err != nil {
		return nil, err
	}
	c.devMu.Lock()
	if c.subs[gw.ID] == nil {
		c.subs[gw.ID] = map[string]int64{}
	}
	c.subs[gw.ID][addr] = d.ID
	c.devMu.Unlock()
	return d, nil
}

// Changed drops cached objects. what is "product" or "device".
func (c *Core) Changed(what string, id int64) {
	msg := what + " " + strconv.FormatInt(id, 10)
	c.dropCache(msg)
	c.Bus.Publish("cache", nil) // whoever keeps something of its own about devices
}

func (c *Core) dropCache(s string) {
	what, ids, _ := strings.Cut(s, " ")
	id, _ := strconv.ParseInt(ids, 10, 64)
	switch what {
	case "device":
		c.reload(id)
	case "product":
		c.prodMu.Lock()
		if p := c.products[id]; p != nil {
			delete(c.keys, p.Key)
			delete(c.products, id)
		}
		c.prodMu.Unlock()
		p, err := c.Product(id)
		if err != nil {
			return // deleted
		}
		c.devMu.RLock()
		for _, d := range c.devs {
			if d.P().ID != id {
				continue
			}
			d.product.Store(p)
		}
		c.devMu.RUnlock()
	}
}

// Forget removes a device from the cache.
func (c *Core) Forget(id int64) {
	c.devMu.Lock()
	defer c.devMu.Unlock()
	if d := c.devs[id]; d != nil {
		delete(c.devs, id)
		delete(c.codes, d.Code)
		for _, m := range c.subs {
			for a, x := range m {
				if x == id {
					delete(m, a)
				}
			}
		}
		delete(c.subs, id)
	}
}

// reload applies a change of the device record. Changes that affect the connection close it, so that the device signs in again.
func (c *Core) reload(id int64) {
	c.devMu.RLock()
	d := c.devs[id]
	c.devMu.RUnlock()
	if d == nil {
		return
	}
	var m model.Device
	if err := c.DB.Limit(1).Find(&m, id).Error; err != nil {
		slog.Error("device not reloaded", "id", id, "err", err)
		return
	}
	d.mu.Lock()
	sec := secret.Must(m.Secret)
	conf := map[string]any{}
	_ = m.Config.To(&conf)
	kick := m.ID == 0 || !m.Enabled || sec != d.secret || m.ProductID != d.P().ID || m.GatewayID != d.GatewayID || m.SubAddr != d.SubAddr ||
		m.TenantID != d.TenantID || m.DeptID != d.DeptID || m.ChannelID != d.ChannelID || !reflect.DeepEqual(conf, d.Conf)
	d.name, d.enabled, d.secret, d.lng, d.lat = m.Name, m.Enabled && m.ID > 0, sec, m.Lng, m.Lat
	s := d.session
	if kick {
		d.session = nil
		d.sessionEpoch.Add(1)
	}
	d.mu.Unlock()
	if !kick {
		return
	}
	// Sessions hold the old object, so it leaves the cache together with its connection and the device signs in again.
	c.flushShadows()
	if m.ID > 0 && d.servedBy(c.Node) {
		c.setState(d, "offline", "设备设置已修改")
	}
	c.Forget(id)
	if s != nil {
		s.Close("device changed")
	}
}

// ───────────── device sign-in ─────────────

// Credentials are what a device presents. Protocols fill in what they have.
type Credentials struct {
	ProductKey string // optional: needed for automatic creation
	Code       string
	Password   string
	Cert       bool // the TLS layer verified a client certificate whose common name is Code
}

var ErrBadLogin = errors.New("wrong device credentials")

// Sign is the one-time form of a password: hex(HMAC-SHA256(secret, code + timestamp)). Devices that must not send the secret itself use it.
func Sign(sec, code, ts string) string {
	m := hmac.New(sha256.New, []byte(sec))
	m.Write([]byte(code + ts))
	return hex.EncodeToString(m.Sum(nil))
}

func passwordOK(sec, code, pw string) bool {
	if sec == "" || pw == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(sec), []byte(pw)) == 1 {
		return true
	}
	// "<unix seconds>:<signature>", valid for 10 minutes around the server clock.
	ts, sig, ok := strings.Cut(pw, ":")
	n, err := strconv.ParseInt(ts, 10, 64)
	if !ok || err != nil {
		return false
	}
	if d := time.Since(time.Unix(n, 0)); d > 10*time.Minute || d < -10*time.Minute {
		return false
	}
	return hmac.Equal([]byte(strings.ToLower(sig)), []byte(Sign(sec, code, ts)))
}

// Login checks the credentials and returns the device. Products that allow it create unknown devices on the first login.
func (c *Core) Login(cr Credentials) (*Device, error) {
	d, err := c.ByCode(cr.Code)
	if err != nil && !errors.Is(err, ErrUnknownDevice) {
		return nil, err
	}
	if err != nil {
		p, err := c.ProductByKey(cr.ProductKey)
		if err != nil {
			return nil, ErrUnknownDevice
		}
		if !p.AutoCreate {
			return nil, ErrUnknownDevice
		}
		if !(p.AuthMode == "none" || (cr.Cert && p.AuthMode == "cert") || (p.AuthMode == "product" && passwordOK(secret.Must(p.Secret), cr.Code, cr.Password))) {
			return nil, ErrBadLogin
		}
		return c.CreateDevice(p, 0, cr.Code, "", 0, "")
	}
	if !d.Enabled() {
		return nil, ErrDisabled
	}
	if cr.ProductKey != "" && cr.ProductKey != d.P().Key {
		return nil, ErrBadLogin
	}
	ok := false
	switch d.P().AuthMode {
	case "none":
		ok = true
	case "cert":
		ok = cr.Cert
	case "product":
		ok = passwordOK(secret.Must(d.P().Secret), cr.Code, cr.Password) || passwordOK(d.Secret(), cr.Code, cr.Password)
	default:
		ok = passwordOK(d.Secret(), cr.Code, cr.Password)
	}
	if !ok {
		return nil, ErrBadLogin
	}
	return d, nil
}

var codeRe = func(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

// ValidCode reports whether s can be a device code: it appears in MQTT topics and URLs.
func ValidCode(s string) bool { return codeRe(s) }

// CreateDevice adds a device that announced itself. tenant 0 means the owner of the product; shared products are used by other tenants too.
func (c *Core) CreateDevice(p *Product, tenant int64, code, name string, gateway int64, sub string) (*Device, error) {
	if !ValidCode(code) {
		return nil, fmt.Errorf("device code %q is not valid", code)
	}
	dept := p.DeptID
	if tenant == 0 {
		tenant = p.TenantID
	} else if tenant != p.TenantID {
		dept = 0
	}
	if gateway > 0 {
		g, err := c.ByID(gateway)
		if err != nil {
			return nil, err
		}
		tenant, dept = g.TenantID, g.DeptID
	}
	if name == "" {
		name = p.Name + " " + code
	}
	m := model.Device{Base: model.Base{TenantID: tenant, DeptID: dept, CreatedBy: "device", UpdatedBy: "device"}, Code: code, Name: web.Cut(name, 120),
		ProductID: p.ID, GatewayID: gateway, SubAddr: sub, Secret: secret.Enc(web.NewToken(16)), State: "never", Enabled: true}
	if err := c.DB.Create(&m).Error; err != nil {
		if db.IsDuplicate(err) {
			return c.ByCode(code)
		}
		return nil, err
	}
	slog.Info("device created on first contact", "device", code, "product", p.Name)
	return c.cacheDevice(m)
}
