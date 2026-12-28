// Package notify sends messages to people: inside the platform, by e-mail, through group robots and webhooks.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"strings"
	"time"

	"smartiot/internal/access"
	"smartiot/internal/core"
	"smartiot/internal/crud"
	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/sys"
	"smartiot/internal/web"
)

type Service struct {
	App  *web.App
	Core *core.Core
	Sys  *sys.Service
	Gate *access.Gate

	queue chan job
}

type job struct {
	t     model.NotifyTemplate
	users []int64
	vars  map[string]any
	link  string
}

const group = "告警和通知"

func New(c *core.Core, reg *crud.Registry, s *sys.Service, g *access.Gate) *Service {
	x := &Service{App: c.App, Core: c, Sys: s, Gate: g, queue: make(chan job, 2000)}
	reg.Add(&crud.Entity{Name: "notify_channel", Label: "通知渠道", Group: group, Model: &model.NotifyChannel{}, Ops: "rcud", NoDept: true})
	reg.Add(&crud.Entity{Name: "notify_template", Label: "通知模板", Group: group, Model: &model.NotifyTemplate{}, Ops: "rcud", NoDept: true})
	reg.Add(&crud.Entity{Name: "notify_log", Label: "通知记录", Group: group, Model: &model.NotifyLog{}, Ops: "rx", NoDept: true})
	c.App.Handle("POST /api/notify/test", "notify_template:update", x.test)
	s.SendCode = x.sendCode
	return x
}

// Run sends queued messages until ctx ends.
func (s *Service) Run(ctx context.Context) {
	for range 8 {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-s.queue:
					c, cancel := context.WithTimeout(ctx, time.Minute)
					_ = s.deliver(c, &j.t, j.users, "", j.vars, j.link)
					cancel()
				}
			}
		}()
	}
}

// Send queues messages: every template goes to the users and to the fixed addresses of the template.
func (s *Service) Send(tenant int64, templates, users []int64, vars map[string]any, link string) {
	if len(templates) == 0 {
		return
	}
	var l []model.NotifyTemplate
	if err := s.App.DB.Where("tenant_id = ? AND enabled = ? AND id IN ?", tenant, true, templates).Find(&l).Error; err != nil {
		slog.Error("notification templates not read", "err", err)
		return
	}
	if lang := s.Sys.Setting(tenant, "lang", "zh-CN"); lang != "zh-CN" {
		vars = maps.Clone(vars)
		for _, k := range []string{"alert", "level", "detail", "status", "title"} {
			if x, ok := vars[k].(string); ok {
				vars[k] = i18n.Text(lang, x)
			}
		}
	}
	for _, t := range l {
		select {
		case s.queue <- job{t, users, vars, link}:
		default:
			slog.Error("too many notifications waiting, message dropped", "template", t.Name)
		}
	}
}

var varRe = regexp.MustCompile(`\$\{\s*([\w.$]+)\s*\}`)

// Render replaces ${name} and ${props.temp}. Unknown names become empty.
func Render(s string, vars map[string]any) string {
	return varRe.ReplaceAllStringFunc(s, func(m string) string {
		v := Lookup(vars, varRe.FindStringSubmatch(m)[1])
		if d, ok := v.(map[string]any); ok && d["code"] != nil && d["name"] != nil {
			v = d["name"] // ${device} prints the name, ${device.code} still works
		}
		return Text(v)
	})
}

// Lookup follows a dotted path.
func Lookup(vars map[string]any, path string) any {
	var v any = vars
	for _, k := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Text writes a value the way people expect it in a message.
func Text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64, int, int64, bool:
		b, _ := json.Marshal(x)
		return string(b)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func split(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\n' || r == '、'
	})
}

func decode(ch *model.NotifyChannel) (*Config, error) {
	c := &Config{}
	if len(ch.Config) == 0 {
		return c, nil
	}
	if err := json.Unmarshal(secret.DecJSON(ch.Config), c); err != nil {
		return nil, errors.New("渠道的账号参数格式不对")
	}
	return c, nil
}

// deliver sends one template now. only replaces all receivers (test messages and verification codes).
func (s *Service) deliver(ctx context.Context, t *model.NotifyTemplate, users []int64, only string, vars map[string]any, link string) error {
	var ch model.NotifyChannel
	if err := s.App.DB.Where("tenant_id = ?", t.TenantID).First(&ch, t.ChannelID).Error; err != nil {
		return err
	}
	if !ch.Enabled {
		return errors.New("通知渠道已停用")
	}
	c, err := decode(&ch)
	if err != nil {
		return err
	}
	m := &Msg{Tenant: t.TenantID, Title: Render(t.Title, vars), Content: Render(string(t.Content), vars), Vars: vars}
	if m.Title == "" {
		m.Title = t.Name
	}
	m.Link, m.Lang = s.outside(link), s.Sys.Setting(t.TenantID, "lang", "zh-CN")
	var people []model.User
	if len(users) > 0 && only == "" {
		if err := s.App.DB.Where("tenant_id = ? AND enabled = ? AND id IN ?", t.TenantID, true, users).Find(&people).Error; err != nil {
			return err
		}
	}
	addr := split(t.Extra)
	if only != "" {
		addr = split(only)
	}
	pick := func(f func(u *model.User) string) []string {
		seen, out := map[string]bool{}, []string{}
		for i := range people {
			if a := f(&people[i]); a != "" && !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
		for _, a := range addr {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
		return out
	}
	phones := func() []string { return pick(func(u *model.User) string { return u.Phone }) }

	var errs []error
	once := func(to string, err error) {
		s.log(t, &ch, to, m, err)
		if err != nil {
			errs = append(errs, err)
		}
	}
	switch ch.Kind {
	case "inbox":
		ids := make([]int64, 0, len(people))
		for _, u := range people {
			ids = append(ids, u.ID)
		}
		err := s.Sys.Notify(t.TenantID, ids, t.Biz, m.Title, m.Content, link)
		for _, id := range ids {
			s.Core.Hub.Push(t.TenantID, fmt.Sprintf("user.%d", id), 0, map[string]string{"title": m.Title, "content": m.Content, "link": link})
		}
		once(fmt.Sprintf("%d 人", len(ids)), err)
	case "email":
		to := pick(func(u *model.User) string { return u.Email })
		if len(to) == 0 {
			once("", errors.New("没有接收人：所选用户没有填邮箱"))
		} else {
			once(strings.Join(to, ","), mail(ctx, c, to, m, nil))
		}
	case "dingtalk":
		p := phones()
		once(strings.Join(p, ","), dingRobot(ctx, c, p, m))
	case "wecom":
		p := phones()
		once(strings.Join(p, ","), wecomRobot(ctx, c, p, m))
	case "feishu":
		once("", feishuRobot(ctx, c, m))
	case "webhook":
		once(c.URL, webhook(ctx, c, m))
	case "mqtt":
		b, _ := json.Marshal(map[string]any{"title": m.Title, "content": m.Content, "vars": vars, "at": time.Now().UnixMilli()})
		topic := Render(c.Topic, vars)
		once(topic, s.Gate.PublishTopic(t.TenantID, topic, b))
	default:
		once("", fmt.Errorf("不认识的渠道类型：%s", ch.Kind))
	}
	return errors.Join(errs...)
}

// outside turns the address of a page into one that works outside the platform. Without a public address there is none.
func (s *Service) outside(link string) string {
	if !strings.HasPrefix(link, "/") {
		return link
	}
	if u := s.Sys.BaseURL(nil); u != "" {
		return u + "/#" + link
	}
	return ""
}

func (s *Service) log(t *model.NotifyTemplate, ch *model.NotifyChannel, to string, m *Msg, err error) {
	l := model.NotifyLog{TenantID: t.TenantID, ChannelID: ch.ID, TemplateID: t.ID, To: web.Cut(to, 250), Title: web.Cut(m.Title, 190), Content: model.Text(m.Content),
		OK: err == nil, CreatedAt: time.Now()}
	if err != nil {
		l.Result = web.Cut(err.Error(), 480)
		slog.Warn("notification failed", "channel", ch.Name, "err", err)
	}
	if t.Biz == "code" {
		l.Content = "******" // verification codes do not belong into a log
	}
	if err := s.App.DB.Create(&l).Error; err != nil {
		slog.Error("notification log not saved", "err", err)
	}
}

func (s *Service) test(c *web.Ctx) (any, error) {
	var in struct {
		TemplateID int64
		To         string
		Vars       map[string]any
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var t model.NotifyTemplate
	if err := c.DB().Where("tenant_id = ?", c.User.TenantID).Limit(1).Find(&t, in.TemplateID).Error; err != nil {
		return nil, err
	}
	if t.ID == 0 {
		return nil, web.ErrNotFound
	}
	vars := Sample()
	for k, v := range in.Vars {
		vars[k] = v
	}
	users := []int64{c.User.UserID}
	if err := s.deliver(c.Context(), &t, users, in.To, vars, ""); err != nil {
		return nil, web.Err(502, "没有发出去：%s", err.Error())
	}
	return nil, c.Log(nil, "action", "notify_template", t.ID, "测试通知 "+t.Name, nil)
}

// Direct puts a message into the inbox of the users, unless one of the templates already does so: nobody wants the same message twice.
func (s *Service) Direct(tenant int64, tpl, users []int64, biz, title, content, link string) {
	if len(users) == 0 {
		return
	}
	if len(tpl) > 0 {
		var n int64
		inbox := s.App.DB.Model(&model.NotifyChannel{}).Select("id").Where("tenant_id = ? AND kind = ? AND enabled = ?", tenant, "inbox", true)
		if err := s.App.DB.Model(&model.NotifyTemplate{}).Where("tenant_id = ? AND enabled = ? AND id IN ? AND channel_id IN (?)", tenant, true, tpl, inbox).Count(&n).Error; err == nil && n > 0 {
			return
		}
	}
	if err := s.Sys.Notify(tenant, users, biz, title, content, link); err != nil {
		slog.Error("message not saved", "err", err)
	}
	for _, u := range users {
		s.Core.Hub.Push(tenant, fmt.Sprintf("user.%d", u), 0, map[string]string{"title": title, "content": content, "link": link})
	}
}

// Sample are the variables of a test message; they show what a real one can contain.
func Sample() map[string]any {
	return map[string]any{"device": "1 号水泵", "code": "PUMP-01", "product": "水泵控制器", "alert": "温度过高", "level": "严重", "time": time.Now().Format("2006-01-02 15:04:05"),
		"detail": "温度 86 °C，超过 80 °C", "status": "未处理", "value": 86, "props": map[string]any{"temp": 86}, "title": "测试", "number": 1}
}

// sendCode sends a verification code by e-mail, through the template for that purpose.
func (s *Service) sendCode(tenant int64, kind, to, code string) error {
	if kind != "email" {
		return errors.New("还没配置邮件渠道")
	}
	var t model.NotifyTemplate
	sub := s.App.DB.Model(&model.NotifyChannel{}).Select("id").Where("tenant_id = ? AND enabled = ? AND kind = ?", tenant, true, kind)
	if err := s.App.DB.Where("tenant_id = ? AND enabled = ? AND biz = ? AND channel_id IN (?)", tenant, true, "code", sub).Order("id").Limit(1).Find(&t).Error; err != nil {
		return err
	}
	if t.ID == 0 {
		return errors.New("还没配置用途为“验证码”的通知模板")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return s.deliver(ctx, &t, nil, to, map[string]any{"code": code, "minutes": 5, "time": time.Now().Format("15:04:05")}, "")
}
