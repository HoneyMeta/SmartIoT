package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"smartiot/internal/model"
)

// PlatformTenant is the organisation that the installation belongs to.
const PlatformTenant int64 = 1

const (
	sessionWeb = 12 * time.Hour
	sessionApp = 30 * 24 * time.Hour
	cacheFor   = 20 * time.Second
)

// Principal is who makes the request: a signed-in user or an API key.
type Principal struct {
	UserID   int64
	TenantID int64
	DeptID   int64
	Username string
	Name     string
	Super    bool // administrator of the tenant
	Perms    map[string]bool
	Scope    string  // all | depts | self
	Depts    []int64 // departments whose rows are visible when Scope is depts
	Roles    []string
	KeyID    int64
	Session  int64
	Lang     string // the language kept in the account
	speaks   string // the language of the present request
}

// Language is the one to answer in.
func (p *Principal) Language() string {
	if p.speaks != "" {
		return p.speaks
	}
	return p.Lang
}

// In returns a copy that is answered in another language.
func (p *Principal) In(lang string) *Principal {
	q := *p
	q.speaks = lang
	return &q
}

// Platform reports whether the caller belongs to the platform tenant.
func (p *Principal) Platform() bool { return p.TenantID == PlatformTenant }

// Can checks one permission.
func (p *Principal) Can(code string) bool {
	return p.Super || p.Perms[code]
}

// CanAny checks codes separated by |.
func (p *Principal) CanAny(codes string) bool {
	for _, s := range strings.Split(codes, "|") {
		if p.Can(s) {
			return true
		}
	}
	return false
}

// Narrow limits a query on a business table to the rows the caller may see.
func (p *Principal) Narrow(q *gorm.DB, table string) *gorm.DB {
	pre := ""
	if table != "" {
		pre = table + "."
	}
	q = q.Where(pre+"tenant_id = ?", p.TenantID)
	switch p.Scope {
	case "all":
	case "depts":
		q = q.Where(pre+"dept_id IN ?", append([]int64{-1}, p.Depts...))
	default:
		q = q.Where(pre+"created_by = ?", p.Username)
	}
	return q
}

// NarrowLog limits a query on a history table (tenant_id and dept_id, but no creator). People who only see their own records see none.
func (p *Principal) NarrowLog(q *gorm.DB) *gorm.DB {
	q = q.Where("tenant_id = ?", p.TenantID)
	switch p.Scope {
	case "all":
		return q
	case "depts":
		return q.Where("dept_id IN ?", append([]int64{-1}, p.Depts...))
	}
	return q.Where("1 = 0")
}

// Sees reports whether one row is visible to the caller.
func (p *Principal) Sees(b *model.Base) bool {
	if b.TenantID != p.TenantID {
		return false
	}
	switch p.Scope {
	case "all":
		return true
	case "depts":
		for _, d := range p.Depts {
			if d == b.DeptID {
				return true
			}
		}
		return false
	}
	return b.CreatedBy == p.Username
}

type authCache struct {
	mu   sync.RWMutex
	hits map[string]cached // session or key hash
	rate map[int64]*bucket // API key id → calls in the current minute
}

type cached struct {
	p     *Principal
	until time.Time
	ips   string
	limit int
}

type bucket struct {
	minute int64
	n      int
}

func (c *authCache) init() { c.hits, c.rate = map[string]cached{}, map[int64]*bucket{} }

func (c *authCache) get(k string) (cached, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.hits[k]
	return v, ok && time.Now().Before(v.until)
}

func (c *authCache) put(k string, v cached) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.hits) > 5000 {
		now := time.Now()
		for k, v := range c.hits {
			if now.After(v.until) {
				delete(c.hits, k)
			}
		}
	}
	v.until = time.Now().Add(cacheFor)
	c.hits[k] = v
}

func (c *authCache) clear() {
	c.mu.Lock()
	c.hits = map[string]cached{}
	c.mu.Unlock()
}

func (c *authCache) allow(key int64, limit int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := time.Now().Unix() / 60
	b := c.rate[key]
	if b == nil || b.minute != m {
		b = &bucket{minute: m}
		c.rate[key] = b
	}
	b.n++
	return b.n <= limit
}

// ForgetUsers drops cached accounts here; UsersChanged also tells the other nodes.
func (a *App) ForgetUsers() { a.auth.clear() }

func (a *App) UsersChanged() {
	a.auth.clear()
	if a.OnUserChange != nil {
		a.OnUserChange()
	}
}

func HashToken(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// NewToken returns n random bytes as hex.
func NewToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func HashPassword(s string) (string, error) {
	// bcrypt reads only 72 bytes; hashing first keeps long passphrases intact.
	h := sha256.Sum256([]byte(s))
	b, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(h[:])), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, s string) bool {
	h := sha256.Sum256([]byte(s))
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(hex.EncodeToString(h[:]))) == nil
}

func bearer(r *http.Request) string {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	// Browsers cannot set headers on WebSocket and download links.
	if r.Method == http.MethodGet {
		return r.URL.Query().Get("token")
	}
	return ""
}

func (a *App) authenticate(r *http.Request) (*Principal, error) {
	if id := r.Header.Get("X-App-Id"); id != "" {
		return a.KeyAuth(id, r.Header.Get("X-App-Secret"), ClientIP(r))
	}
	t := bearer(r)
	if t == "" {
		return nil, ErrLogin
	}
	return a.TokenAuth(t)
}

// TokenAuth resolves a session token.
func (a *App) TokenAuth(t string) (*Principal, error) {
	h := HashToken(t)
	if v, ok := a.auth.get(h); ok {
		return v.p, nil
	}
	var s model.Session
	if err := a.DB.Where("hash = ? AND expire_at > ?", h, time.Now()).Limit(1).Find(&s).Error; err != nil {
		return nil, err
	}
	if s.ID == 0 {
		return nil, Err(401, "登录已过期，请重新登录")
	}
	p, err := a.LoadUser(s.UserID)
	if err != nil {
		return nil, err
	}
	p.Session = s.ID
	now := time.Now()
	if now.Sub(s.SeenAt) > time.Minute {
		a.DB.Model(&s).Updates(map[string]any{"seen_at": now, "expire_at": now.Add(sessionLife(s.Client))})
	}
	a.auth.put(h, cached{p: p})
	return p, nil
}

func sessionLife(client string) time.Duration {
	if client == "web" {
		return sessionWeb
	}
	return sessionApp
}

// NewSession signs a user in and returns the token.
func (a *App) NewSession(u *model.User, client, ip, agent string) (string, error) {
	switch client {
	case "app", "mini":
	default:
		client = "web"
	}
	t, now := NewToken(32), time.Now()
	s := model.Session{Hash: HashToken(t), UserID: u.ID, TenantID: u.TenantID, Username: u.Username, Client: client, IP: ip, Agent: cut(agent, 250),
		SeenAt: now, ExpireAt: now.Add(sessionLife(client)), CreatedAt: now}
	if err := a.DB.Create(&s).Error; err != nil {
		return "", err
	}
	a.DB.Model(u).UpdateColumns(map[string]any{"last_login": now, "last_ip": ip})
	return t, nil
}

// KeyAuth resolves an API key.
func (a *App) KeyAuth(id, secret, ip string) (*Principal, error) {
	h := HashToken(id + "\n" + secret)
	v, ok := a.auth.get(h)
	if !ok {
		var k model.APIKey
		if err := a.DB.Where("app_id = ?", id).Limit(1).Find(&k).Error; err != nil {
			return nil, err
		}
		if k.ID == 0 || subtle.ConstantTimeCompare([]byte(k.Hash), []byte(HashToken(secret))) != 1 {
			return nil, Err(401, "AppID 或密钥不对")
		}
		p, err := a.keyUser(&k)
		if err != nil {
			return nil, err
		}
		v = cached{p: p, ips: k.IPs, limit: k.Rate}
		a.auth.put(h, v)
		a.DB.Model(&k).UpdateColumn("last_used", time.Now())
	}
	if v.ips != "" && !allowed(v.ips, ip) {
		return nil, Err(403, "这个地址不允许使用该密钥")
	}
	if v.limit > 0 && !a.auth.allow(v.p.KeyID, v.limit) {
		return nil, Err(429, "调用太频繁，请稍后再试")
	}
	return v.p, nil
}

// keyUser says what a key may do now.
func (a *App) keyUser(k *model.APIKey) (*Principal, error) {
	if !k.Enabled {
		return nil, Err(401, "AppID 或密钥不对")
	}
	if k.ExpireAt != nil && time.Now().After(*k.ExpireAt) {
		return nil, Err(401, "密钥已过期")
	}
	p := &Principal{TenantID: k.TenantID, DeptID: k.DeptID, Username: "key:" + k.AppID, Name: k.Name, Perms: permSet(k.Perms), Scope: "all", KeyID: k.ID}
	return p, nil
}

// KeyUser looks a key up again for a connection that has signed in with it earlier. It returns nil when the key is no longer valid;
// an error means that nobody knows at the moment.
func (a *App) KeyUser(id string) (*Principal, error) {
	var k model.APIKey
	if err := a.DB.Where("app_id = ?", id).Limit(1).Find(&k).Error; err != nil || k.ID == 0 {
		return nil, err
	}
	p, err := a.keyUser(&k)
	var x *Error
	if errors.As(err, &x) {
		return nil, nil
	}
	return p, err
}

// allowed checks an address against a list of addresses and networks such as "203.0.113.10, 10.0.0.0/8".
func allowed(list, ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, x := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == ' ' || r == '\n' }) {
		if n, err := netip.ParsePrefix(x); err == nil && n.Contains(a) {
			return true
		}
		if b, err := netip.ParseAddr(x); err == nil && b.Unmap() == a {
			return true
		}
	}
	return false
}

func permSet(j model.JSON) map[string]bool {
	var l []string
	_ = j.To(&l)
	m := make(map[string]bool, len(l))
	for _, s := range l {
		m[s] = true
	}
	return m
}

// LoadUser builds the principal of an account with its roles and data scope.
func (a *App) LoadUser(id int64) (*Principal, error) {
	var u model.User
	if err := a.DB.Limit(1).Find(&u, id).Error; err != nil {
		return nil, err
	}
	if u.ID == 0 || !u.Enabled {
		return nil, Err(401, "账号已停用")
	}
	p := &Principal{UserID: u.ID, TenantID: u.TenantID, DeptID: u.DeptID, Username: u.Username, Name: u.Name, Perms: map[string]bool{}, Scope: "self", Lang: u.Lang}
	var ids []int64
	if err := u.Roles.To(&ids); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return p, nil
	}
	var roles []model.Role
	if err := a.DB.Where("id IN ? AND tenant_id = ? AND enabled = ?", ids, u.TenantID, true).Find(&roles).Error; err != nil {
		return nil, err
	}
	depts := map[int64]bool{}
	for _, r := range roles {
		p.Roles = append(p.Roles, r.Code)
		if r.Code == "admin" {
			p.Super, p.Scope = true, "all"
		}
		for k := range permSet(r.Perms) {
			p.Perms[k] = true
		}
		// Several roles add up: the widest scope wins.
		switch r.Scope {
		case "all":
			p.Scope = "all"
		case "dept":
			depts[u.DeptID] = true
		case "dept_tree":
			sub, err := a.DeptTree(u.TenantID, u.DeptID)
			if err != nil {
				return nil, err
			}
			for _, d := range sub {
				depts[d] = true
			}
		case "custom":
			var l []int64
			_ = r.Depts.To(&l)
			for _, d := range l {
				depts[d] = true
			}
		}
	}
	if p.Scope != "all" && len(depts) > 0 {
		p.Scope = "depts"
		for d := range depts {
			if d > 0 {
				p.Depts = append(p.Depts, d)
			}
		}
	}
	return p, nil
}

// DeptTree returns a department and everything below it.
func (a *App) DeptTree(tenant, root int64) ([]int64, error) {
	if root == 0 {
		return nil, nil
	}
	var all []model.Dept
	if err := a.DB.Select("id", "parent_id").Where("tenant_id = ?", tenant).Find(&all).Error; err != nil {
		return nil, err
	}
	kids := map[int64][]int64{}
	for _, d := range all {
		kids[d.ParentID] = append(kids[d.ParentID], d.ID)
	}
	out, seen := []int64{root}, map[int64]bool{root: true}
	for i := 0; i < len(out); i++ {
		for _, k := range kids[out[i]] {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out, nil
}
