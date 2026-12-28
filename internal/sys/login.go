package sys

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math/big"
	mrand "math/rand/v2"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/version"
	"smartiot/internal/web"
)

// guard slows down password guessing: per account and address, and per address alone. Many people can share an address, so that counts for a fifth.
type guard struct {
	mu    sync.Mutex
	fails map[string]*fail
	codes map[string]code // captcha id or e-mail → code
}

type fail struct {
	n     int
	until time.Time
	last  time.Time
}

type code struct {
	v     string
	until time.Time
	tries int
	sent  time.Time
}

const (
	captchaAfter = 3
	lockAfter    = 10
	lockFor      = 10 * time.Minute
)

func (g *guard) init() { g.fails, g.codes = map[string]*fail{}, map[string]code{} }

func (g *guard) locked(keys ...string) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for i, k := range keys {
		if f := g.fails[k]; f != nil {
			if time.Now().Before(f.until) {
				return f.n, true
			}
			n = max(n, f.n/(1+4*i))
		}
	}
	return n, false
}

func (g *guard) fail(keys ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, f := range g.fails {
		if now.Sub(f.last) > time.Hour {
			delete(g.fails, k)
		}
	}
	for i, k := range keys {
		f := g.fails[k]
		if f == nil {
			f = &fail{}
			g.fails[k] = f
		}
		f.n, f.last = f.n+1, now
		if f.n >= lockAfter*(1+4*i) {
			f.until = now.Add(lockFor)
		}
	}
}

func (g *guard) ok(k string) {
	g.mu.Lock()
	delete(g.fails, k)
	g.mu.Unlock()
}

func (g *guard) putCode(id, v string, life time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, c := range g.codes {
		if now.After(c.until) {
			delete(g.codes, k)
		}
	}
	g.codes[id] = code{v: v, until: now.Add(life), sent: now}
}

func (g *guard) recent(id string, d time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.codes[id]
	return ok && time.Since(c.sent) < d
}

func (g *guard) checkCode(id, v string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.codes[id]
	if !ok || time.Now().After(c.until) {
		return false
	}
	c.tries++
	if strings.EqualFold(c.v, strings.TrimSpace(v)) || c.tries >= 5 {
		delete(g.codes, id)
		return strings.EqualFold(c.v, strings.TrimSpace(v))
	}
	g.codes[id] = c
	return false
}

func digits(n int) string {
	b := make([]byte, n)
	for i := range b {
		x, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			panic(err)
		}
		b[i] = byte('0' + x.Int64())
	}
	return string(b)
}

func captchaPNG(text string) string {
	const w, h, scale = 48, 20, 3
	small := image.NewGray(image.Rect(0, 0, w, h))
	for i := range small.Pix {
		small.Pix[i] = 255
	}
	d := font.Drawer{Dst: small, Src: image.NewUniform(color.Black), Face: basicfont.Face7x13}
	for i, ch := range text {
		d.Dot = fixed.P(4+i*11+mrand.IntN(3), 12+mrand.IntN(6))
		d.DrawString(string(ch))
	}
	big := image.NewRGBA(image.Rect(0, 0, w*scale, h*scale))
	ink := color.RGBA{uint8(mrand.IntN(110)), uint8(mrand.IntN(110)), uint8(90 + mrand.IntN(110)), 255}
	shift := mrand.IntN(20)
	for y := range h * scale {
		dx := []int{0, 1, 2, 3, 3, 2, 1, 0, -1, -2, -3, -3, -2, -1}[(y/3+shift)%14]
		for x := range w * scale {
			c := color.RGBA{246, 248, 252, 255}
			if sx := (x + dx) / scale; sx < w && x+dx >= 0 && small.GrayAt(sx, y/scale).Y < 128 {
				c = ink
			} else if mrand.IntN(28) == 0 {
				c = color.RGBA{170, 180, 205, 255}
			}
			big.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, big)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func strong(p string) error {
	var a, d bool
	for _, r := range p {
		a = a || unicode.IsLetter(r)
		d = d || unicode.IsDigit(r)
	}
	if len(p) < 8 || !a || !d {
		return web.Bad("密码至少 8 位，要同时有字母和数字")
	}
	return nil
}

func (s *Service) routes() {
	a := s.App
	a.Perm(gSys, "setting:update", "修改系统设置")
	a.Perm(gSys, "session:manage", "管理在线用户")
	a.Perm(gSys, "user:password", "重置用户密码")
	a.Perm(gSys, "api_key:create", "新建接口密钥")
	a.PlatformPerm(gSys, "server:read", "查看服务器状态")

	a.Handle("GET /api/public", web.Public, s.public)
	a.Handle("GET /api/captcha", web.Public, func(c *web.Ctx) (any, error) {
		id, v := web.NewToken(16), digits(4)
		s.guard.putCode("cap:"+id, v, 3*time.Minute)
		return map[string]string{"id": id, "image": captchaPNG(v)}, nil
	})
	a.Handle("POST /api/login", web.Public, s.login)
	a.Handle("POST /api/login/code", web.Public, s.sendCode)
	a.Handle("POST /api/password/forget", web.Public, s.forgot)
	a.Handle("POST /api/logout", web.Login, func(c *web.Ctx) (any, error) {
		if c.User.Session > 0 {
			if err := c.DB().Delete(&model.Session{}, c.User.Session).Error; err != nil {
				return nil, err
			}
			s.App.UsersChanged()
		}
		return nil, nil
	})
	a.Handle("GET /api/me", web.Login, s.me)
	a.Handle("PUT /api/me", web.Login, s.saveMe)
	a.Handle("POST /api/me/password", web.Login, s.changePassword)
	a.Handle("GET /api/perms", web.Login, s.permTree)
	a.Handle("POST /api/user/{id}/password", "user:password", s.resetPassword)
	a.Handle("POST /api/apikeys", "api_key:create", s.newKey)
	a.Handle("GET /api/sessions", "session:manage", s.sessions)
	a.Handle("DELETE /api/sessions/{id}", "session:manage", s.kick)
	a.Handle("GET /api/settings", web.Login, s.getSettings)
	a.Handle("PUT /api/settings", "setting:update", s.putSettings)
	a.Handle("GET /api/dicts", web.Login, s.dicts)
	a.Handle("GET /api/messages", web.Login, s.messages)
	a.Handle("POST /api/messages/read", web.Login, s.readMessages)
	a.Handle("GET /api/notices", web.Login, s.notices)
	a.Handle("POST /api/files", web.Login, s.Files.upload)
	a.Handle("GET /api/files/{id}/{name}", web.Public, s.Files.download)
	a.Handle("POST /api/job/{id}/run", "job:update", s.Jobs.runNow)
	a.Handle("GET /api/server", "server:read", s.server)
}

func (s *Service) public(c *web.Ctx) (any, error) {
	t := web.PlatformTenant
	return map[string]any{"title": c.T(s.Setting(t, "title", "蜂元智能 IoT")), "logo": s.Setting(t, "logo", ""), "copyright": s.Setting(t, "copyright", ""),
		"version": Version}, nil
}

// Version is the release number.
var Version = version.Number

func (s *Service) login(c *web.Ctx) (any, error) {
	var in struct{ Username, Password, CaptchaID, Captcha, Client string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Username = strings.TrimSpace(in.Username)
	k1, k2 := "u:"+strings.ToLower(in.Username)+"|"+c.IP(), "ip:"+c.IP()
	n, locked := s.guard.locked(k1, k2)
	if locked {
		return nil, web.Err(429, "输错次数太多，请 %d 分钟后再试", int(lockFor.Minutes()))
	}
	need := s.Setting(web.PlatformTenant, "captcha", "true") == "true"
	if need && n >= captchaAfter && !s.guard.checkCode("cap:"+in.CaptchaID, in.Captcha) {
		return nil, &web.Error{Status: 400, Msg: "验证码不对", Data: map[string]bool{"captcha": true}}
	}
	var u model.User
	if err := c.DB().Where("username = ?", in.Username).Limit(1).Find(&u).Error; err != nil {
		return nil, err
	}
	hash := u.Password
	if u.ID == 0 {
		hash = "$2a$10$7EqJtq98hPqEX7fNZaFWoOhi5CqXH8qWq1Zp0hJpqzZ5yN8r3h2G2" // same amount of work for unknown accounts
	}
	if !web.CheckPassword(hash, in.Password) || u.ID == 0 {
		s.guard.fail(k1, k2)
		l := model.OpLog{TenantID: max(u.TenantID, web.PlatformTenant), Username: web.Cut(in.Username, 60), Kind: "login", Title: "登录失败：账号或密码不对", IP: c.IP(),
			CreatedAt: time.Now()}
		if err := c.DB().Create(&l).Error; err != nil {
			return nil, err
		}
		return nil, &web.Error{Status: 400, Msg: "账号或密码不对", Data: map[string]bool{"captcha": need && n+1 >= captchaAfter}}
	}
	s.guard.ok(k1)
	return s.finish(c, &u, in.Client, "登录")
}

// finish opens the session after any kind of successful authentication.
func (s *Service) finish(c *web.Ctx, u *model.User, client, title string) (any, error) {
	if !u.Enabled {
		return nil, web.Err(403, "账号已停用")
	}
	if _, err := s.App.LoadUser(u.ID); err != nil { // tenant disabled or expired
		return nil, err
	}
	t, err := s.App.NewSession(u, client, c.IP(), c.R.UserAgent())
	if err != nil {
		return nil, err
	}
	l := model.OpLog{TenantID: u.TenantID, DeptID: u.DeptID, Username: u.Username, Kind: "login", Title: title, IP: c.IP(), OK: true, CreatedAt: time.Now()}
	if err := c.DB().Create(&l).Error; err != nil {
		return nil, err
	}
	expired := false
	if d, _ := time.ParseDuration(s.Setting(u.TenantID, "pwd_days", "0") + "h"); d > 0 {
		at := u.CreatedAt
		if u.PwdAt != nil {
			at = *u.PwdAt
		}
		expired = time.Since(at) > d*24
	}
	return map[string]any{"token": t, "passwordExpired": expired}, nil
}

func (s *Service) sendCode(c *web.Ctx) (any, error) {
	var in struct{ Kind, To, CaptchaID, Captcha string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.To = strings.TrimSpace(in.To)
	if in.Kind != "email" || !strings.Contains(in.To, "@") {
		return nil, web.Bad("邮箱格式不对")
	}
	if !s.guard.checkCode("cap:"+in.CaptchaID, in.Captcha) {
		return nil, web.Bad("验证码不对")
	}
	id := in.Kind + ":" + in.To
	if s.guard.recent(id, time.Minute) {
		return nil, web.Err(429, "发送太频繁，请 1 分钟后再试")
	}
	// A message may reach a stranger: few to one address, not many from one computer.
	many := []string{"code:" + id, "codes:" + c.IP()}
	if _, full := s.guard.locked(many...); full {
		return nil, web.Err(429, "发送次数太多，请 %d 分钟后再试", int(lockFor.Minutes()))
	}
	s.guard.fail(many...)
	if s.SendCode == nil {
		return nil, web.Bad("还没配置邮件渠道")
	}
	v := digits(6)
	s.guard.putCode(id, v, 5*time.Minute)
	if err := s.SendCode(web.PlatformTenant, in.Kind, in.To, v); err != nil {
		return nil, web.Err(502, "验证码没发出去：%s", err.Error())
	}
	return nil, nil
}

func (s *Service) byContact(c *web.Ctx, kind, to string) (*model.User, error) {
	col := map[string]string{"email": "email"}[kind]
	if col == "" || to == "" {
		return nil, web.Bad("邮箱格式不对")
	}
	var l []model.User
	if err := c.DB().Where(col+" = ? AND enabled = ?", to, true).Limit(2).Find(&l).Error; err != nil {
		return nil, err
	}
	if len(l) != 1 {
		return nil, web.Bad("没有绑定这个邮箱的账号，或者绑定了多个账号")
	}
	return &l[0], nil
}

func (s *Service) forgot(c *web.Ctx) (any, error) {
	var in struct{ Kind, To, Code, Password string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := strong(in.Password); err != nil {
		return nil, err
	}
	if !s.guard.checkCode(in.Kind+":"+in.To, in.Code) {
		return nil, web.Bad("验证码不对")
	}
	u, err := s.byContact(c, in.Kind, in.To)
	if err != nil {
		return nil, err
	}
	return nil, s.setPassword(c, u, in.Password)
}

func (s *Service) setPassword(c *web.Ctx, u *model.User, p string) error {
	h, err := web.HashPassword(p)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := c.DB().Model(u).Updates(map[string]any{"password": h, "pwd_at": now}).Error; err != nil {
		return err
	}
	// Changing the password ends every other session of the account.
	q := c.DB().Where("user_id = ?", u.ID)
	if c.User != nil && c.User.UserID == u.ID {
		q = q.Where("id <> ?", c.User.Session)
	}
	if err := q.Delete(&model.Session{}).Error; err != nil {
		return err
	}
	s.App.UsersChanged()
	return nil
}

func (s *Service) me(c *web.Ctx) (any, error) {
	p := c.User
	out := map[string]any{"userId": p.UserID, "tenantId": p.TenantID, "username": p.Username, "name": p.Name, "platform": p.Platform(), "super": p.Super,
		"roles": p.Roles, "lang": p.Lang, "title": c.T(s.Setting(p.TenantID, "title", "蜂元智能 IoT")), "logo": s.Setting(p.TenantID, "logo", ""),
		"baseUrl": s.BaseURL(c.R)}
	perms := []string{}
	for _, i := range s.App.Perms() {
		if p.Can(i.Code) && (!i.Platform || p.Platform()) {
			perms = append(perms, i.Code)
		}
	}
	out["perms"] = perms
	if p.UserID > 0 {
		var u model.User
		if err := c.DB().First(&u, p.UserID).Error; err != nil {
			return nil, err
		}
		out["phone"], out["email"], out["avatar"] = u.Phone, u.Email, u.Avatar
	}
	var t model.Tenant
	if err := c.DB().First(&t, p.TenantID).Error; err != nil {
		return nil, err
	}
	out["tenant"] = t.Name
	if t.Title != "" {
		out["title"] = t.Title
	}
	if t.Logo != "" {
		out["logo"] = t.Logo
	}
	return out, nil
}

func (s *Service) saveMe(c *web.Ctx) (any, error) {
	if c.User.UserID == 0 {
		return nil, web.ErrDenied
	}
	var in struct{ Name, Phone, Email, Avatar, Lang *string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	set := map[string]any{}
	for k, v := range map[string]*string{"name": in.Name, "phone": in.Phone, "email": in.Email, "avatar": in.Avatar, "lang": in.Lang} {
		if v != nil {
			set[k] = web.Cut(strings.TrimSpace(*v), 128)
		}
	}
	if set["name"] == "" {
		return nil, web.Bad("请填写%s", "姓名")
	}
	if len(set) == 0 {
		return nil, nil
	}
	if err := c.DB().Model(&model.User{}).Where("id = ?", c.User.UserID).Updates(set).Error; err != nil {
		return nil, err
	}
	s.App.UsersChanged()
	return nil, nil
}

func (s *Service) changePassword(c *web.Ctx) (any, error) {
	var in struct{ Old, New string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var u model.User
	if err := c.DB().First(&u, c.User.UserID).Error; err != nil {
		return nil, err
	}
	k := "pw:" + u.Username
	if _, locked := s.guard.locked(k); locked {
		return nil, web.Err(429, "输错次数太多，请 %d 分钟后再试", int(lockFor.Minutes()))
	}
	if !web.CheckPassword(u.Password, in.Old) {
		s.guard.fail(k)
		return nil, web.Bad("原密码不对")
	}
	if err := strong(in.New); err != nil {
		return nil, err
	}
	if err := s.setPassword(c, &u, in.New); err != nil {
		return nil, err
	}
	return nil, c.Log(nil, "action", "user", u.ID, "修改自己的密码", nil)
}

func (s *Service) resetPassword(c *web.Ctx) (any, error) {
	var in struct{ Password string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := strong(in.Password); err != nil {
		return nil, err
	}
	v, err := s.CRUD.Load(c, "user", c.ID(), true)
	if err != nil {
		return nil, err
	}
	u := v.(*model.User)
	if !c.User.Super {
		admin, err := isAdmin(c.DB(), u)
		if err != nil {
			return nil, err
		}
		if admin {
			return nil, web.Err(403, "只有管理员能重置管理员的密码")
		}
	}
	if err := s.setPassword(c, u, in.Password); err != nil {
		return nil, err
	}
	return nil, c.Log(nil, "action", "user", u.ID, "重置用户密码："+u.Username, nil)
}

func (s *Service) permTree(c *web.Ctx) (any, error) {
	out := []web.PermInfo{}
	for _, i := range s.App.Perms() {
		if c.User.Can(i.Code) && (!i.Platform || c.User.Platform()) {
			i.Label, i.Group = i18n.Many(c.Lang, i.Label), i18n.Many(c.Lang, i.Group)
			out = append(out, i)
		}
	}
	return out, nil
}

func (s *Service) newKey(c *web.Ctx) (any, error) {
	var in model.APIKey
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, web.Bad("请填写%s", "名称")
	}
	k, sec, err := NewKey(c, in)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": k.ID, "appId": k.AppID, "secret": sec}, nil
}

// NewKey creates an API key and returns it with its secret, which is not kept anywhere.
func NewKey(c *web.Ctx, in model.APIKey) (*model.APIKey, string, error) {
	if err := grantable(c, in.Perms); err != nil {
		return nil, "", err
	}
	sec := web.NewToken(24)
	k := model.APIKey{Base: model.Base{TenantID: c.User.TenantID, DeptID: c.User.DeptID, CreatedBy: c.User.Username, UpdatedBy: c.User.Username},
		Name: web.Cut(in.Name, 120), AppID: "ak" + web.NewToken(9), Hash: web.HashToken(sec), Perms: in.Perms, IPs: in.IPs, Rate: max(in.Rate, 0),
		ExpireAt: in.ExpireAt, Enabled: true}
	if err := c.DB().Create(&k).Error; err != nil {
		return nil, "", err
	}
	return &k, sec, c.Log(nil, "create", "api_key", k.ID, "新增接口密钥 "+k.Name, nil)
}

func (s *Service) sessions(c *web.Ctx) (any, error) {
	l := []model.Session{}
	q := c.DB().Where("tenant_id = ? AND expire_at > ?", c.User.TenantID, time.Now()).Order("seen_at desc").Limit(500)
	return l, q.Find(&l).Error
}

func (s *Service) kick(c *web.Ctx) (any, error) {
	r := c.DB().Where("id = ? AND tenant_id = ?", c.ID(), c.User.TenantID).Delete(&model.Session{})
	if r.Error != nil {
		return nil, r.Error
	}
	if r.RowsAffected == 0 {
		return nil, web.ErrNotFound
	}
	s.App.UsersChanged()
	return nil, c.Log(nil, "action", "session", c.ID(), "让用户下线", nil)
}

func (s *Service) getSettings(c *web.Ctx) (any, error) {
	out := []map[string]any{}
	if !c.User.Can("setting:update") {
		return out, nil
	}
	for _, d := range Settings {
		if !d.enabled(c.User) {
			continue
		}
		v := s.Setting(c.User.TenantID, d.Key, d.Def)
		if d.Secret && v != "" {
			v = secret.Mask
		}
		out = append(out, map[string]any{"key": d.Key, "label": i18n.T(c.Lang, d.Label), "type": d.Type, "hint": i18n.T(c.Lang, d.Hint),
			"group": i18n.T(c.Lang, d.Group), "value": v, "secret": d.Secret})
	}
	return out, nil
}

func (s *Service) putSettings(c *web.Ctx) (any, error) {
	var in map[string]string
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var changed []string
	for _, d := range Settings {
		v, ok := in[d.Key]
		if !ok || !d.enabled(c.User) || (d.Secret && v == secret.Mask) {
			continue
		}
		if d.Secret {
			v = secret.Enc(v)
		}
		if err := s.SaveSetting(c.User.TenantID, d.Key, strings.TrimSpace(v), c.User.Username); err != nil {
			return nil, err
		}
		changed = append(changed, d.Label)
	}
	return nil, c.Log(nil, "update", "setting", 0, "修改系统设置", changed)
}

func (s *Service) dicts(c *web.Ctx) (any, error) {
	var l []model.Dict
	if err := c.DB().Where("tenant_id = ? AND enabled = ?", c.User.TenantID, true).Order("sort, id").Find(&l).Error; err != nil {
		return nil, err
	}
	out := map[string][]map[string]string{}
	for _, d := range l {
		out[d.Type] = append(out[d.Type], map[string]string{"value": d.Value, "label": d.Label, "color": d.Color})
	}
	return out, nil
}

func (s *Service) messages(c *web.Ctx) (any, error) {
	off, lim := c.Page()
	l := []model.Message{}
	q := c.DB().Model(&model.Message{}).Where("user_id = ?", c.User.UserID)
	var total, unread int64
	if err := c.DB().Model(&model.Message{}).Where("user_id = ? AND read_at IS NULL", c.User.UserID).Count(&unread).Error; err != nil {
		return nil, err
	}
	if c.Q("unread") == "true" {
		q = q.Where("read_at IS NULL")
	}
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	if err := q.Order("id desc").Offset(off).Limit(lim).Find(&l).Error; err != nil {
		return nil, err
	}
	for i := range l {
		l[i].Title, l[i].Content = c.T(l[i].Title), model.Text(c.T(string(l[i].Content)))
	}
	return map[string]any{"total": total, "unread": unread, "rows": l}, nil
}

func (s *Service) readMessages(c *web.Ctx) (any, error) {
	var in struct{ IDs []int64 }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	q := c.DB().Model(&model.Message{}).Where("user_id = ? AND read_at IS NULL", c.User.UserID)
	if len(in.IDs) > 0 {
		q = q.Where("id IN ?", in.IDs)
	}
	return nil, q.Update("read_at", time.Now()).Error
}

func (s *Service) notices(c *web.Ctx) (any, error) {
	l, now := []model.Notice{}, time.Now()
	err := c.DB().Where("tenant_id IN ? AND enabled = ?", []int64{c.User.TenantID, web.PlatformTenant}, true).
		Where("(start_at IS NULL OR start_at <= ?) AND (end_at IS NULL OR end_at >= ?)", now, now).Order("pinned desc, id desc").Limit(50).Find(&l).Error
	return l, err
}

// Notify stores an in-app message for users.
func (s *Service) Notify(tenant int64, users []int64, kind, title, content, link string) error {
	if len(users) == 0 {
		return nil
	}
	var ids []int64
	if err := s.App.DB.Model(&model.User{}).Where("tenant_id = ? AND id IN ?", tenant, users).Pluck("id", &ids).Error; err != nil {
		return err
	}
	l := make([]model.Message, 0, len(ids))
	for _, u := range ids {
		l = append(l, model.Message{TenantID: tenant, UserID: u, Title: web.Cut(title, 200), Content: model.Text(content), Kind: kind, Link: link, CreatedAt: time.Now()})
	}
	if len(l) == 0 {
		return nil
	}
	return s.App.DB.Create(&l).Error
}
