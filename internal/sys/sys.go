// Package sys is the administration part: accounts, roles, settings, files, messages, logs and scheduled jobs.
package sys

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/crud"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

type Service struct {
	App   *web.App
	CRUD  *crud.Registry
	Files *Files
	Jobs  *Jobs

	// SendCode delivers a verification code by e-mail. The notify package sets it.
	SendCode func(tenant int64, kind, to, code string) error

	guard    guard
	settings sync.Map // tenant/key → cachedSetting
	OnChange func(topic string, tenant int64)

	// Extra lets other packages add their own numbers to the server page.
	Extra map[string]func() any
}

const (
	gSys = "系统管理"
	gLog = "日志"
)

func New(app *web.App, reg *crud.Registry) *Service {
	s := &Service{App: app, CRUD: reg, Extra: map[string]func() any{}}
	s.guard.init()
	s.Files = &Files{s: s}
	s.Jobs = newJobs(s)
	s.entities()
	s.routes()
	return s
}

func (s *Service) entities() {
	users := func(old, row any) { s.App.UsersChanged() }
	s.CRUD.Add(&crud.Entity{Name: "dept", Label: "部门", Group: gSys, Model: &model.Dept{}, Order: "sort, id", Ops: "rcudx", NoDept: true, Commit: users,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				var n int64
				if err := tx.Model(&model.User{}).Where("dept_id = ?", old.(*model.Dept).ID).Count(&n).Error; err != nil {
					return err
				}
				if n > 0 {
					return web.Err(409, "部门里还有 %d 个用户，不能删除", n)
				}
				return nil
			}
			return NoLoop(tx, "sys_dept", row.(*model.Dept).ID, row.(*model.Dept).ParentID)
		}})
	s.CRUD.Add(&crud.Entity{Name: "role", Label: "角色", Group: gSys, Model: &model.Role{}, Ops: "rcud", NoDept: true, Commit: users,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if old != nil && old.(*model.Role).Code == "admin" && (row == nil || row.(*model.Role).Code != "admin" || !row.(*model.Role).Enabled) {
				return web.Bad("管理员角色不能删除、改编码或停用")
			}
			if row == nil {
				return nil
			}
			r := row.(*model.Role)
			if old == nil || old.(*model.Role).Code != r.Code {
				if err := unique(tx, &model.Role{}, r.TenantID, r.ID, "code", r.Code, "角色编码"); err != nil {
					return err
				}
				if r.Code == "admin" && old != nil {
					return web.Bad("管理员角色已经有了")
				}
			}
			return grantable(c, r.Perms)
		}})
	s.CRUD.Add(&crud.Entity{Name: "user", Label: "用户", Group: gSys, Model: &model.User{}, Commit: users, Before: s.beforeUser})
	s.CRUD.Add(&crud.Entity{Name: "api_key", Label: "接口密钥", Group: gSys, Model: &model.APIKey{}, Ops: "rud", NoDept: true, Commit: users,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				return nil
			}
			return grantable(c, row.(*model.APIKey).Perms)
		}})
	s.CRUD.Add(&crud.Entity{Name: "dict", Label: "字典", Group: gSys, Model: &model.Dict{}, Order: "type, sort, id", NoDept: true})
	s.CRUD.Add(&crud.Entity{Name: "notice", Label: "通知公告", Group: gSys, Model: &model.Notice{}, Order: "pinned desc, id desc", Ops: "rcud", NoDept: true})
	s.CRUD.Add(&crud.Entity{Name: "file", Label: "文件", Group: gSys, Model: &model.File{}, Ops: "rd",
		Commit: func(old, row any) {
			if row == nil {
				s.Files.drop(old.(*model.File))
			}
		}})
	s.CRUD.Add(&crud.Entity{Name: "job", Label: "定时任务", Group: gSys, Model: &model.Job{}, Ops: "rcud", NoDept: true, Before: s.Jobs.check,
		Commit: func(old, row any) { s.Jobs.Reload() }})
	s.CRUD.Add(&crud.Entity{Name: "op_log", Label: "操作日志", Group: gLog, Model: &model.OpLog{}, Ops: "rx"})
}

func (s *Service) beforeUser(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		if old.(*model.User).ID == c.User.UserID {
			return web.Bad("不能删除自己")
		}
		if err := s.lastAdmin(tx, old.(*model.User)); err != nil {
			return err
		}
		return tx.Where("user_id = ?", old.(*model.User).ID).Delete(&model.Session{}).Error
	}
	u := row.(*model.User)
	if !c.User.Super {
		// Without this, a user manager could hand out more rights than they have.
		var ids []int64
		_ = u.Roles.To(&ids)
		var before []int64
		if old != nil {
			_ = old.(*model.User).Roles.To(&before)
		}
		if fmt.Sprint(ids) != fmt.Sprint(before) {
			var roles []model.Role
			if err := tx.Where("id IN ?", append(ids, 0)).Find(&roles).Error; err != nil {
				return err
			}
			for _, r := range roles {
				if r.Code == "admin" {
					return web.Err(403, "只有管理员能设置管理员角色")
				}
				if err := grantable(c, r.Perms); err != nil {
					return err
				}
			}
		}
	}
	if old != nil {
		o := old.(*model.User)
		if o.ID == c.User.UserID && !u.Enabled {
			return web.Bad("不能停用自己")
		}
		if (o.Enabled && !u.Enabled) || string(o.Roles) != string(u.Roles) {
			keep := *u
			if !keep.Enabled {
				keep.Roles = nil
			}
			ok, err := isAdmin(tx, &keep)
			if err != nil {
				return err
			}
			if !ok {
				return s.lastAdmin(tx, o)
			}
		}
		return nil
	}
	var in struct {
		Password string `json:"password"`
	}
	_ = c.Bind(&in)
	if in.Password == "" {
		in.Password = web.NewToken(8) // nobody knows it: the account needs a reset before the first login
	} else if err := strong(in.Password); err != nil {
		return err
	}
	h, err := web.HashPassword(in.Password)
	u.Password = h
	return err
}

func isAdmin(tx *gorm.DB, u *model.User) (bool, error) {
	var ids []int64
	_ = u.Roles.To(&ids)
	var n int64
	err := tx.Model(&model.Role{}).Where("id IN ? AND tenant_id = ? AND code = ?", append(ids, 0), u.TenantID, "admin").Count(&n).Error
	return n > 0, err
}

// lastAdmin refuses to remove the only administrator of a tenant.
func (s *Service) lastAdmin(tx *gorm.DB, u *model.User) error {
	if ok, err := isAdmin(tx, u); err != nil || !ok {
		return err
	}
	var all []model.User
	if err := tx.Where("tenant_id = ? AND enabled = ? AND id <> ?", u.TenantID, true, u.ID).Find(&all).Error; err != nil {
		return err
	}
	for i := range all {
		if ok, err := isAdmin(tx, &all[i]); err != nil || ok {
			return err
		}
	}
	return web.Bad("至少要留一个管理员")
}

// grantable refuses permissions that the caller does not have.
func grantable(c *web.Ctx, perms model.JSON) error {
	var l []string
	if err := perms.To(&l); err != nil {
		return web.Bad("%s的格式不对", "功能权限")
	}
	for _, p := range l {
		if !c.User.Can(p) {
			return web.Err(403, "不能授予自己没有的权限：%s", p)
		}
	}
	return nil
}

func unique(tx *gorm.DB, m any, tenant, id int64, col, v, label string) error {
	var n int64
	if err := tx.Model(m).Where("tenant_id = ? AND id <> ? AND "+col+" = ?", tenant, id, v).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return web.Err(409, "%s重复", label)
	}
	return nil
}

// NoLoop refuses a parent that is the row itself or one of its descendants.
func NoLoop(tx *gorm.DB, table string, id, parent int64) error {
	for n := 0; parent != 0 && id != 0; n++ {
		if parent == id || n > 100 {
			return web.Bad("上级不能是自己或自己的下级")
		}
		var p []int64
		if err := tx.Table(table).Where("id = ?", parent).Pluck("parent_id", &p).Error; err != nil {
			return err
		}
		if len(p) == 0 {
			return nil
		}
		parent = p[0]
	}
	return nil
}

// ───────────── settings ─────────────

type cachedSetting struct {
	v     string
	until time.Time
}

// Setting reads a tenant setting; a tenant without its own value uses the platform's.
func (s *Service) Setting(tenant int64, key, def string) string {
	k := fmt.Sprintf("%d/%s", tenant, key)
	if v, ok := s.settings.Load(k); ok && time.Now().Before(v.(cachedSetting).until) {
		if x := v.(cachedSetting).v; x != "" {
			return x
		}
		return def
	}
	var l []model.Setting
	if err := s.App.DB.Where("key_ = ? AND tenant_id IN ?", key, []int64{tenant, web.PlatformTenant}).Find(&l).Error; err != nil {
		slog.Error("setting not read", "key", key, "err", err)
		return def
	}
	v := ""
	for _, x := range l {
		if x.TenantID == tenant || v == "" {
			v = string(x.Value)
		}
	}
	s.settings.Store(k, cachedSetting{v, time.Now().Add(30 * time.Second)})
	if v == "" {
		return def
	}
	return v
}

func (s *Service) SaveSetting(tenant int64, key, value, by string) error {
	x := model.Setting{}
	if err := s.App.DB.Where("key_ = ? AND tenant_id = ?", key, tenant).Limit(1).Find(&x).Error; err != nil {
		return err
	}
	x.TenantID, x.Key, x.Value, x.UpdatedBy, x.UpdatedAt = tenant, key, model.Text(value), by, time.Now()
	if err := s.App.DB.Save(&x).Error; err != nil {
		return err
	}
	s.ForgetSettings()
	if s.OnChange != nil {
		s.OnChange("setting", tenant)
	}
	return nil
}

func (s *Service) ForgetSettings() { s.settings.Clear() }

// Known settings, shown on the settings page.
type settingDef struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Def      string `json:"def"`
	Hint     string `json:"hint"`
	Group    string `json:"group"`
	Platform bool   `json:"-"`
	Secret   bool   `json:"secret"`
}

var Settings = []settingDef{
	{Key: "title", Label: "系统名称", Type: "str", Def: "蜂元智能 IoT", Group: "基本"},
	{Key: "logo", Label: "标志图片", Type: "image", Group: "基本"},
	{Key: "copyright", Label: "版权信息", Type: "str", Group: "基本"},
	{Key: "lang", Label: "通知使用的语言", Type: "str", Def: "zh-CN", Group: "基本", Hint: "邮件和群消息用这种语言；页面按每个人自己的设置"},
	{Key: "captcha", Label: "登录验证码", Type: "bool", Def: "true", Group: "安全", Platform: true, Hint: "输错 3 次密码后出现"},
	{Key: "pwd_days", Label: "密码有效天数", Type: "num", Def: "0", Group: "安全", Hint: "0 表示不强制更换"},
	{Key: "keep_ts", Label: "历史数据保留天数", Type: "num", Def: "365", Group: "数据", Platform: true},
	{Key: "keep_log", Label: "日志保留天数", Type: "num", Def: "180", Group: "数据", Platform: true},
	{Key: "keep_bin", Label: "回收站保留天数", Type: "num", Def: "30", Group: "数据", Platform: true, Hint: "到期后彻底删除，设备的历史数据一起删除。0 表示一直保留"},
	{Key: "keep_raw", Label: "原始报文保留天数", Type: "num", Def: "7", Group: "数据", Platform: true},
}

func (d settingDef) enabled(p *web.Principal) bool { return !d.Platform || p.Platform() }

// seedTenant gives a new tenant its administrator role.
func seedTenant(tx *gorm.DB, id int64) error {
	now := time.Now()
	b := model.Base{TenantID: id, CreatedBy: "system", UpdatedBy: "system", CreatedAt: now, UpdatedAt: now}
	return tx.Create(&model.Role{Base: b, Code: "admin", Name: "管理员", Scope: "all", Enabled: true, Remark: "拥有全部权限"}).Error
}

// Seed prepares an empty database: the platform tenant and its first administrator.
func (s *Service) Seed(password string) (created bool, err error) {
	var n int64
	if err := s.App.DB.Model(&model.Tenant{}).Count(&n).Error; err != nil || n > 0 {
		return false, err
	}
	return true, s.App.DB.Transaction(func(tx *gorm.DB) error {
		t := model.Tenant{Code: "platform", Name: "平台", Enabled: true}
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		if t.ID != web.PlatformTenant {
			return fmt.Errorf("the platform tenant got id %d instead of %d: use an empty database", t.ID, web.PlatformTenant)
		}
		if err := seedTenant(tx, t.ID); err != nil {
			return err
		}
		var r model.Role
		if err := tx.Where("tenant_id = ? AND code = ?", t.ID, "admin").First(&r).Error; err != nil {
			return err
		}
		h, err := web.HashPassword(password)
		if err != nil {
			return err
		}
		u := model.User{Base: model.Base{TenantID: t.ID, CreatedBy: "system", UpdatedBy: "system"}, Username: "admin", Name: "管理员", Password: h,
			Roles: model.ToJSON([]int64{r.ID}), Enabled: true}
		if err := tx.Create(&u).Error; err != nil {
			return err
		}
		jobs := []model.Job{
			{Name: "清理过期数据", Kind: "clean", Cron: "20 3 * * *", Enabled: true},
		}
		for i := range jobs {
			jobs[i].Base = model.Base{TenantID: t.ID, CreatedBy: "system", UpdatedBy: "system"}
		}
		return tx.Create(&jobs).Error
	})
}

func raw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
