package rule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/core"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

// trigger is the stored condition of an alert rule.
type trigger struct {
	Type  string `json:"type"`  // prop | event | offline | silent
	Event string `json:"event"` // event identifier
	Group
}

type alertRule struct {
	model.AlertRule
	trig       trigger
	rec        *trigger
	recipients map[int64][]int64
	only       map[int64]bool
	watched    []string // properties whose report causes a check
}

type key struct{ rule, dev int64 }

// armed is the state of one rule on one device.
type armed struct {
	mu    sync.Mutex
	since time.Time // the condition has been met since then
	timer *time.Timer
	alert int64 // open alert
	done  bool  // somebody closed the alert while the condition was still met: quiet until it recovers
}

func compileRule(m model.AlertRule) (*alertRule, error) {
	r := &alertRule{AlertRule: m}
	if err := parse(m.Trigger, &r.trig); err != nil {
		return nil, err
	}
	if err := r.trig.compile(); err != nil {
		return nil, err
	}
	switch r.trig.Type {
	case "", "prop":
		r.trig.Type = "prop"
		if len(r.trig.Items) == 0 {
			return nil, web.Bad("还没填触发条件")
		}
		if r.watched = r.trig.props(); len(r.watched) == 0 {
			return nil, web.Bad("触发条件里至少要有一个本设备的属性")
		}
	case "event":
		if r.trig.Event == "" {
			return nil, web.Bad("还没选触发事件")
		}
	case "offline":
	case "silent":
		if m.ForS < 60 {
			return nil, web.Bad("“长时间没有数据”要填持续时间，至少 60 秒")
		}
	default:
		return nil, web.Bad("触发类型不对：%s", r.trig.Type)
	}
	if len(m.Recover) > 0 && string(m.Recover) != "{}" {
		rec := &trigger{}
		if err := parse(m.Recover, rec); err != nil {
			return nil, err
		}
		if err := rec.compile(); err != nil {
			return nil, err
		}
		if len(rec.Items) > 0 || rec.Event != "" {
			r.rec = rec
			r.watched = append(r.watched, rec.props()...)
		}
	}
	var ids []int64
	if err := m.Devices.To(&ids); err != nil {
		return nil, web.Bad("指定设备的格式不对")
	}
	if len(ids) > 0 {
		r.only = map[int64]bool{}
		for _, id := range ids {
			r.only[id] = true
		}
	}
	return r, r.compileRecipients()
}

func (r *alertRule) applies(d *core.Device) bool {
	return r.ProductID == d.P().ID && r.TenantID == d.TenantID && (r.only == nil || r.only[d.ID])
}

func (s *Service) state(k key) *armed {
	v, ok := s.armed.Load(k)
	if !ok {
		v, _ = s.armed.LoadOrStore(k, &armed{})
	}
	return v.(*armed)
}

// alerts checks the rules of a device. It runs on the pipeline goroutine and only touches memory; everything slow goes to a worker.
func (s *Service) alerts(up *core.Uplink, changed map[string]any) {
	set := s.rules.Load()
	if set == nil {
		return
	}
	d := up.Dev
	for _, r := range set.byProduct[d.P().ID] {
		if !r.applies(d) {
			continue
		}
		e := &env{c: s.Core, tenant: d.TenantID, dev: d, msg: Msg(up.Vars()), changed: changed, now: time.Now()}
		switch r.trig.Type {
		case "event":
			if up.Kind != core.UpEvent {
				continue
			}
			if up.Event == r.trig.Event {
				if hit, _, text := r.trig.eval(e); hit {
					s.hit(r, d, eventText(d, up, text), e.msg)
				}
			} else if r.rec != nil && up.Event == r.rec.Event {
				if hit, _, _ := r.rec.eval(e); hit {
					s.clear(r, d)
				}
			}
		case "offline":
			if up.Kind == core.UpGone {
				s.hit(r, d, "设备离线", e.msg)
			} else if up.Kind != core.UpOnline || d.State() == "online" {
				s.clear(r, d)
			}
		case "silent":
			s.clear(r, d)
		case "prop":
			if up.Kind != core.UpProps || !slices.ContainsFunc(r.watched, func(p string) bool { _, ok := up.Props[p]; return ok }) {
				continue
			}
			hit, known, text := r.trig.eval(e)
			if hit {
				s.hit(r, d, text, e.msg)
				continue
			}
			if !known {
				continue
			}
			if r.rec != nil {
				if ok, _, _ := r.rec.eval(e); !ok {
					s.disarm(r, d) // no longer over the limit, but not back to normal either
					continue
				}
			}
			s.clear(r, d)
		}
	}
}

func eventText(d *core.Device, up *core.Uplink, text string) string {
	name := up.Event
	var parts []string
	if ev := d.P().TSL.Event(up.Event); ev != nil {
		name = ev.Name
		for _, p := range ev.Output {
			if v, ok := up.Data[p.ID]; ok {
				u := p.Unit
				if u != "" {
					u = " " + u
				}
				parts = append(parts, p.Name+" "+p.Show(v)+u)
			}
		}
	}
	if len(parts) > 0 {
		return name + "：" + strings.Join(parts, "，")
	}
	if text != "" {
		return name + "：" + text
	}
	return name
}

func (s *Service) hit(r *alertRule, d *core.Device, text string, m Msg) {
	k := key{r.ID, d.ID}
	a := s.state(k)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done {
		return
	}
	if r.trig.Type == "event" {
		s.later(d.ID, func() { s.raise(r, d, text, m) })
		return
	}
	if a.alert != 0 {
		return
	}
	now := time.Now()
	if a.since.IsZero() {
		a.since = now
	}
	left := time.Duration(r.ForS)*time.Second - now.Sub(a.since)
	if left <= 0 {
		a.alert = -1 // being created
		s.later(d.ID, func() { s.raise(r, d, text, m) })
		return
	}
	if a.timer == nil {
		at := a.since
		a.timer = time.AfterFunc(left, func() {
			a.mu.Lock()
			due := a.since.Equal(at) && a.alert == 0 && !a.done
			a.timer = nil
			if due {
				a.alert = -1
			}
			a.mu.Unlock()
			if due {
				s.later(d.ID, func() { s.raise(r, d, text, m) })
			}
		})
	}
}

// disarm stops a pending alert.
func (s *Service) disarm(r *alertRule, d *core.Device) {
	v, ok := s.armed.Load(key{r.ID, d.ID})
	if !ok {
		return
	}
	a := v.(*armed)
	a.mu.Lock()
	a.since = time.Time{}
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	a.mu.Unlock()
}

// clear ends the condition and with it an open alert.
func (s *Service) clear(r *alertRule, d *core.Device) {
	s.disarm(r, d)
	v, ok := s.armed.Load(key{r.ID, d.ID})
	if !ok {
		return
	}
	a := v.(*armed)
	a.mu.Lock()
	open := a.alert != 0
	a.alert, a.done = 0, false
	a.mu.Unlock()
	if open {
		s.later(d.ID, func() { s.recovered(r, d) })
	}
}

var openStates = []string{"open", "doing"}

// raise writes the alert and tells everybody. A rule has at most one unfinished alert per device: a new occurrence counts it up.
func (s *Service) raise(r *alertRule, d *core.Device, text string, m Msg) {
	now := time.Now()
	var x model.Alert
	fresh := false
	err := s.App.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("rule_id = ? AND device_id = ? AND status IN ?", r.ID, d.ID, []string{"open", "doing", "recovered"}).Order("id DESC").Limit(1).Find(&x).Error; err != nil {
			return err
		}
		if x.ID == 0 {
			fresh = true
			x = model.Alert{TenantID: r.TenantID, DeptID: d.DeptID, RuleID: r.ID, DeviceID: d.ID, Name: r.Name, Level: r.Level, Detail: web.Cut(text, 480), Data: snapshot(m), Status: "open",
				Count: 1, CreatedAt: now, UpdatedAt: now, NotifiedAt: &now}
			return tx.Create(&x).Error
		}
		if x.Status != "recovered" && r.trig.Type != "event" {
			return nil // another node, or this one before a restart, has raised it already
		}
		fresh = x.Status == "recovered"
		set := map[string]any{"count_": x.Count + 1, "detail": web.Cut(text, 480), "data": snapshot(m), "updated_at": now, "recover_at": nil}
		if fresh {
			set["status"], set["notified_at"], x.Status = "open", now, "open"
			set["repeat_count"], set["upgraded"] = 0, false
			x.RepeatCount, x.Upgraded, x.NotifiedAt = 0, false, &now
		}
		x.Count, x.Detail = x.Count+1, web.Cut(text, 480)
		return tx.Model(&model.Alert{}).Where("id = ?", x.ID).Updates(set).Error
	})
	if err != nil {
		slog.Error("alert not saved", "rule", r.Name, "device", d.Code, "err", err)
		if r.trig.Type != "event" {
			a := s.state(key{r.ID, d.ID})
			a.mu.Lock()
			a.alert = 0 // the next report tries again
			a.mu.Unlock()
		}
		return
	}
	if r.trig.Type != "event" {
		s.share(key{r.ID, d.ID}, x.ID, false)
	}
	s.Core.AlertChanged(x)
	if !fresh {
		return
	}
	s.inform(r, d, &x, "raise")
	var ids []int64
	_ = r.SceneIDs.To(&ids)
	m = m.clone()
	m["alert"] = alertVars(&x)
	for _, id := range ids {
		s.RunScene(r.TenantID, id, d, m, "告警："+r.Name)
	}
	s.alertScenes(r, d, m, "raise")
}

func (s *Service) recovered(r *alertRule, d *core.Device) {
	now := time.Now()
	var x model.Alert
	if err := s.App.DB.Where("rule_id = ? AND device_id = ? AND status IN ?", r.ID, d.ID, openStates).Order("id DESC").Limit(1).Find(&x).Error; err != nil || x.ID == 0 {
		return
	}
	set := map[string]any{"recover_at": now, "updated_at": now}
	if x.Status == "open" {
		set["status"], x.Status = "recovered", "recovered"
	}
	q := s.App.DB.Model(&model.Alert{}).Where("id = ? AND recover_at IS NULL AND status IN ?", x.ID, openStates).Updates(set)
	if q.Error != nil {
		slog.Error("alert not updated", "id", x.ID, "err", q.Error)
		return
	}
	s.share(key{r.ID, d.ID}, 0, false)
	if q.RowsAffected == 0 {
		return
	}
	x.RecoverAt = &now
	s.Core.AlertChanged(x)
	s.inform(r, d, &x, "recover")
	s.alertScenes(r, d, Msg{"kind": "alert", "device": d.Vars(), "alert": alertVars(&x), "at": now.UnixMilli()}, "recover")
}

func snapshot(m Msg) model.JSON {
	out := map[string]any{}
	for _, k := range []string{"props", "event", "data"} {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return model.ToJSON(out)
}

func alertVars(x *model.Alert) map[string]any {
	return map[string]any{"id": x.ID, "name": x.Name, "level": x.Level, "detail": x.Detail, "status": x.Status, "rule": x.RuleID}
}

func label(enum, v string) string {
	for _, o := range model.Enums[enum] {
		if o.Value == v {
			return o.Label
		}
	}
	return v
}

func (s *Service) inform(r *alertRule, d *core.Device, x *model.Alert, what string) {
	var tpl, users []int64
	_ = r.Notify.To(&tpl)
	if chosen, ok := r.recipients[d.ID]; ok {
		users = slices.Clone(chosen)
	} else {
		_ = r.Users.To(&users)
	}
	head := map[string]string{"raise": "", "recover": "已恢复：", "repeat": "仍未处理：", "upgrade": "升级提醒："}[what]
	if what == "upgrade" {
		_ = r.UpUsers.To(&users)
	}
	vars := map[string]any{"device": d.Name(), "code": d.Code, "product": d.P().Name, "alert": head + x.Name, "level": label("alert_level", x.Level), "detail": x.Detail,
		"status": label("alert_status", x.Status), "time": x.CreatedAt.Format("2006-01-02 15:04:05"), "count": x.Count, "address": s.address(d.ID), "number": x.ID, "title": head + x.Name}
	props := map[string]any{}
	for k, v := range d.Reported() {
		props[k] = v.V
	}
	vars["props"] = props
	link := fmt.Sprintf("/alerts?id=%d", x.ID)
	s.Notify.Direct(r.TenantID, tpl, users, "alert", head+x.Name+" - "+d.Name(), x.Detail, link)
	if len(tpl) > 0 {
		s.Notify.Send(r.TenantID, tpl, users, vars, link)
	}
}

func (s *Service) address(id int64) string {
	var d model.Device
	s.App.DB.Select("address").Where("id = ?", id).Limit(1).Find(&d)
	return d.Address
}

type sharedState struct {
	Rule  int64 `json:"r"`
	Dev   int64 `json:"d"`
	Alert int64 `json:"a"`
	Done  bool  `json:"x"`
}

// share notes which alert of the device is open.
func (s *Service) share(k key, alert int64, done bool) {
	s.apply(sharedState{Rule: k.rule, Dev: k.dev, Alert: alert, Done: done})
}

func (s *Service) apply(x sharedState) {
	a := s.state(key{x.Rule, x.Dev})
	a.mu.Lock()
	defer a.mu.Unlock()
	if x.Alert == 0 && !x.Done && a.alert < 0 {
		return // a new alert is being written right now
	}
	a.alert, a.done = x.Alert, x.Done
}

// WatchAlerts is the periodic part: devices that stay offline or silent, repeated notices and escalation.
func (s *Service) WatchAlerts(ctx context.Context) error {
	set := s.rules.Load()
	if set == nil {
		return nil
	}
	now := time.Now()
	db := s.App.DB.WithContext(ctx)
	var errs []error
	for _, r := range set.byID {
		if r.trig.Type == "offline" || r.trig.Type == "silent" {
			q := db.Model(&model.Device{}).Where("tenant_id = ? AND product_id = ? AND enabled = ?", r.TenantID, r.ProductID, true)
			lim := now.Add(-time.Duration(max(r.ForS, 30)) * time.Second)
			if r.trig.Type == "offline" {
				q = q.Where("state = ? AND state_at < ?", "offline", lim)
			} else {
				q = q.Where("state <> ? AND last_seen < ?", "never", lim)
			}
			sub := db.Model(&model.Alert{}).Select("device_id").Where("rule_id = ? AND status IN ?", r.ID, openStates)
			var ids []int64
			if err := q.Where("id NOT IN (?)", sub).Limit(500).Pluck("id", &ids).Error; err != nil {
				errs = append(errs, err)
				continue
			}
			for _, id := range ids {
				d, err := s.Core.ByID(id)
				if err != nil || !r.applies(d) {
					continue
				}
				a := s.state(key{r.ID, id})
				a.mu.Lock()
				go1 := a.alert == 0 && !a.done
				if go1 {
					a.alert = -1
				}
				a.mu.Unlock()
				if go1 {
					text := "设备离线"
					if r.trig.Type == "silent" {
						text = fmt.Sprintf("超过 %s没有数据", span(r.ForS))
					}
					s.later(id, func() { s.raise(r, d, text, Msg{"kind": "offline", "device": d.Vars(), "at": now.UnixMilli()}) })
				}
			}
		}
		if r.RepeatS <= 0 && r.UpgradeS <= 0 {
			continue
		}
		var l []model.Alert
		if err := db.Where("tenant_id = ? AND rule_id = ? AND status = ?", r.TenantID, r.ID, "open").Find(&l).Error; err != nil {
			errs = append(errs, err)
			continue
		}
		// A noisy rule may pause its own recurring notices. Keep first
		// delivery, escalation and recovery independent of this limit.
		repeat := r.RepeatS > 0
		if repeat && r.OpenLimit > 0 && len(l) >= r.OpenLimit {
			n := 0
			for i := range l {
				if d, err := s.Core.ByID(l[i].DeviceID); err == nil && r.applies(d) {
					n++
					if n >= r.OpenLimit {
						repeat = false
						break
					}
				}
			}
			if !repeat && r.UpgradeS <= 0 {
				continue
			}
		}
		for i := range l {
			x := &l[i]
			d, err := s.Core.ByID(x.DeviceID)
			if err != nil || !r.applies(d) {
				continue
			}
			if r.UpgradeS > 0 && !x.Upgraded && now.Sub(x.CreatedAt) >= time.Duration(r.UpgradeS)*time.Second {
				claim := db.Model(x).Where("status = ? AND upgraded = ?", "open", false).UpdateColumns(map[string]any{"upgraded": true})
				if claim.Error != nil {
					errs = append(errs, claim.Error)
					continue
				}
				if claim.RowsAffected == 1 {
					s.inform(r, d, x, "upgrade")
				}
			}
			if repeat && (r.RepeatLimit == 0 || x.RepeatCount < r.RepeatLimit) && (x.NotifiedAt == nil || now.Sub(*x.NotifiedAt) >= time.Duration(r.RepeatS)*time.Second) {
				// Claim the slot before delivery. Duplicate scheduler ticks must not send twice.
				q := db.Model(x).Where("status = ? AND repeat_count = ?", "open", x.RepeatCount)
				if x.NotifiedAt == nil {
					q = q.Where("notified_at IS NULL")
				} else {
					q = q.Where("notified_at = ?", *x.NotifiedAt)
				}
				claim := q.UpdateColumns(map[string]any{"notified_at": now, "repeat_count": x.RepeatCount + 1})
				if claim.Error != nil {
					errs = append(errs, claim.Error)
					continue
				}
				if claim.RowsAffected == 1 {
					s.inform(r, d, x, "repeat")
				}
			}
		}
	}
	return errors.Join(errs...)
}

func span(sec int) string {
	switch {
	case sec%86400 == 0:
		return fmt.Sprintf("%d 天", sec/86400)
	case sec%3600 == 0:
		return fmt.Sprintf("%d 小时", sec/3600)
	case sec%60 == 0:
		return fmt.Sprintf("%d 分钟", sec/60)
	}
	return fmt.Sprintf("%d 秒", sec)
}

// ───────────── handling by people ─────────────

// handled is the alert as it is after the update.
func handled(x model.Alert, set map[string]any) model.Alert {
	at := set["handled_at"].(time.Time)
	x.Status, x.Handler, x.HandledAt, x.UpdatedAt = set["status"].(string), set["handler"].(string), &at, at
	if v, ok := set["result"].(string); ok {
		x.Result = v
	}
	return x
}

func (s *Service) handleAlert(c *web.Ctx) (any, error) {
	var in struct {
		IDs    []int64 `json:"ids"`
		Status string  `json:"status"`
		Result string  `json:"result"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Status != "doing" && in.Status != "closed" && in.Status != "ignored" {
		return nil, web.Bad("处理状态不对")
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return nil, web.Bad("请选择告警，一次最多 500 条")
	}
	e := s.CRUD.Entity("alert")
	var l []model.Alert
	if err := s.CRUD.Query(c, e, c.DB().Model(&model.Alert{}), true).Where("id IN ? AND status IN ?", in.IDs, []string{"open", "recovered", "doing"}).Find(&l).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	ids := make([]int64, 0, len(l))
	for _, x := range l {
		ids = append(ids, x.ID)
	}
	if len(ids) == 0 {
		return map[string]int{"count": 0}, nil
	}
	set := map[string]any{"status": in.Status, "handler": c.User.Name, "handled_at": now, "updated_at": now}
	if in.Result != "" {
		set["result"] = web.Cut(in.Result, 480)
	}
	err := c.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Alert{}).Where("id IN ?", ids).Updates(set).Error; err != nil {
			return err
		}
		for _, x := range l {
			if err := c.Log(tx, "action", "alert", x.ID, "处理告警 "+x.Name, map[string]any{"status": in.Status, "result": in.Result}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, x := range l {
		s.Core.AlertChanged(handled(x, set))
		// Closing does not make the cause go away. Stay quiet until the device has been back to normal once.
		if in.Status != "doing" && x.Status != "recovered" && x.RecoverAt == nil {
			if r := s.rules.Load().byID[x.RuleID]; r != nil && r.trig.Type != "event" {
				s.share(key{x.RuleID, x.DeviceID}, x.ID, true)
			}
		}
	}
	return map[string]int{"count": len(ids)}, nil
}

func (s *Service) alertStats(c *web.Ctx) (any, error) {
	e := s.CRUD.Entity("alert")
	from, ok := c.Time("from")
	if !ok {
		from = time.Now().AddDate(0, 0, -30)
	}
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	levels, status, left := []kv{}, []kv{}, []kv{} // a query without rows leaves them as they are, and a page expects lists
	q := func() *gorm.DB {
		return s.CRUD.Query(c, e, c.DB().Model(&model.Alert{}), false).Where("created_at >= ?", from)
	}
	if err := q().Select("level_ AS k, COUNT(*) AS n").Group("level_").Scan(&levels).Error; err != nil {
		return nil, err
	}
	if err := q().Select("status AS k, COUNT(*) AS n").Group("status").Scan(&status).Error; err != nil {
		return nil, err
	}
	top := []struct {
		K int64 `json:"id"`
		N int64 `json:"n"`
	}{}
	if err := q().Select("device_id AS k, SUM(count_) AS n").Group("device_id").Order("n DESC").Limit(10).Scan(&top).Error; err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, x := range top {
		ids = append(ids, x.K)
	}
	names, err := s.CRUD.Labels(c.DB(), "device", ids)
	if err != nil {
		return nil, err
	}
	// Days are counted here and not in SQL, because every database writes that differently.
	var at []time.Time
	if err := q().Order("id").Limit(100000).Pluck("created_at", &at).Error; err != nil {
		return nil, err
	}
	days := map[string]int{}
	for _, t := range at {
		days[t.Local().Format("2006-01-02")]++
	}
	list := []map[string]any{}
	for t := from; !t.After(time.Now()); t = t.AddDate(0, 0, 1) {
		k := t.Local().Format("2006-01-02")
		list = append(list, map[string]any{"day": k, "count": days[k]})
	}
	// What is still to be done, however old it is.
	if err := s.CRUD.Query(c, e, c.DB().Model(&model.Alert{}), false).Where("status IN ?", []string{"open", "doing", "recovered"}).Select("level_ AS k, COUNT(*) AS n").Group("level_").Scan(&left).Error; err != nil {
		return nil, err
	}
	return map[string]any{"levels": levels, "left": left, "status": status, "devices": top, "names": names, "days": list}, nil
}
