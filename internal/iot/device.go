package iot

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"smartiot/internal/core"
	"smartiot/internal/crud"
	"smartiot/internal/db"
	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/tsdb"
	"smartiot/internal/web"
)

func hexText(b []byte) string { return hex.EncodeToString(b) }

func printable(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return ""
}

// device returns a device that the caller may see (control: may also command).
func (s *Service) device(c *web.Ctx, id int64, control bool) (*core.Device, error) {
	d, err := s.Core.ByID(id)
	if err != nil {
		return nil, web.ErrNotFound
	}
	if !s.Core.CanSee(c.User, d) {
		return nil, web.ErrNotFound
	}
	if control && !s.Core.CanControl(c.User, d) {
		return nil, web.ErrDenied
	}
	return d, nil
}

// deviceFilter adds the filters that are not plain columns: groups with their sub-groups.
func (s *Service) deviceFilter(c *web.Ctx, q *gorm.DB) *gorm.DB {
	if g := c.QInt("group"); g > 0 {
		q = q.Where("group_id IN ?", s.groupTree(c.User.TenantID, g))
	}
	if c.Q("top") == "1" {
		q = q.Where("gateway_id = 0")
	}
	return q
}

// groupTree returns a group and everything below it.
func (s *Service) groupTree(tenant, id int64) []int64 {
	var l []model.DeviceGroup
	if s.App.DB.Select("id, parent_id").Where("tenant_id = ?", tenant).Find(&l).Error != nil {
		return []int64{id}
	}
	out, seen := []int64{id}, map[int64]bool{id: true}
	for i := 0; i < len(out); i++ {
		for _, g := range l {
			if g.ParentID == out[i] && !seen[g.ID] {
				seen[g.ID] = true
				out = append(out, g.ID)
			}
		}
	}
	return out
}

func (s *Service) beforeDevice(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		id := old.(*model.Device).ID
		var n int64
		if err := tx.Model(&model.Device{}).Where("gateway_id = ?", id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return web.Err(409, "网关下还有 %d 台子设备，请先移走或删除", n)
		}
		// What only makes sense together with the device goes with it. Alerts and logs stay as records.
		for _, m := range []any{&model.PollPoint{}, &model.Command{}, &model.RawLog{}} {
			if err := tx.Where("device_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		return nil
	}
	d := row.(*model.Device)
	if !validCoordinates(d.Lng, d.Lat) {
		return web.Bad("请填写有效的经纬度")
	}
	var p model.Product
	if err := tx.Limit(1).Find(&p, d.ProductID).Error; err != nil {
		return err
	}
	if old == nil {
		if d.Code == "" {
			d.Code = strings.ToUpper(newKey(8))
		}
		if !core.ValidCode(d.Code) {
			return web.Bad("设备编号只能有字母、数字和 - _ . :，最多 64 位")
		}
		d.Secret, d.State = secret.Enc(newKey(16)), "never"
	}
	if old != nil && old.(*model.Device).ProductID != d.ProductID {
		ids, err := allowedChildren(&p)
		if err != nil {
			return err
		}
		if err := checkExistingChildren(tx.Model(&model.Device{}).Where("gateway_id = ?", d.ID), &p, ids); err != nil {
			return err
		}
	}
	if d.GatewayID > 0 {
		if d.ID > 0 {
			var n int64
			if err := tx.Model(&model.Device{}).Where("gateway_id = ?", d.ID).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return web.Bad("选中的设备里有带子设备的网关，不能挂到别的网关下")
			}
		}
		return s.checkGateway(c, tx, d.GatewayID, []model.Device{*d})
	}
	return nil
}

func (s *Service) routes() {
	h := s.App.Handle
	s.App.Perm(gIoT, "device:control", "控制设备")
	s.App.Perm(gIoT, "device:debug", "查看密钥和报文、模拟上报")

	h("PUT /api/product/{id}/tsl", "product:update", s.saveTSL)
	h("GET /api/tsl/library", "product:read", s.library)
	h("POST /api/tsl/library", "product:update", s.saveItem)
	h("DELETE /api/tsl/library/{id}", "product:update", s.removeItem)
	h("POST /api/tsl/compose", "product:update", s.compose)
	h("POST /api/product/{id}/release", "product:update", s.release)
	h("GET /api/product/{id}/export", "product:read", s.exportProduct)
	h("POST /api/product/import", "product:create", s.importProduct)
	h("GET /api/product_template", web.Login, s.listTemplates)
	h("GET /api/product_template/{key}", web.Login, s.getTemplate)
	h("POST /api/product_template/{key}", "product:create", s.useTemplate)
	h("GET /api/product/{id}/secret", "device:debug", s.productSecret)
	h("GET /api/product/{id}/access", "product:read", s.accessInfo)
	h("POST /api/script/try", "script:create|script:update", s.tryScript)
	h("POST /api/channel/test", "channel:read", s.testPoint)
	h("GET /api/access/strangers", "product:read|channel:read", func(c *web.Ctx) (any, error) {
		l := s.Gate.Strangers(c.User.TenantID, int64(c.QInt("channel")), c.Q("product"))
		for i := range l {
			l[i].Error = c.T(l[i].Error)
		}
		return l, nil
	})

	h("GET /api/device/{id}", web.Login, s.detail)
	h("GET /api/device/{id}/history", web.Login, s.history)
	h("GET /api/device/{id}/history/export", web.Login, s.historyExport)
	h("POST /api/device/{id}/command", web.Login, s.command)
	h("POST /api/device/command", web.Login, s.commandMany)
	h("GET /api/device/{id}/raw", "device:debug", s.rawLog)
	h("POST /api/device/{id}/trace", "device:debug", s.trace)
	h("GET /api/device/{id}/secret", "device:debug", s.secret)
	h("POST /api/device/{id}/secret", "device:debug", s.resetSecret)
	h("POST /api/device/{id}/simulate", "device:debug", s.simulate)
	h("POST /api/device/batch", "device:update", s.batch)
	h("POST /api/device/generate", "device:create", s.generate)
	h("GET /api/device/states", web.Login, s.states)
	h("GET /api/device/board", web.Login, s.board)
	h("GET /api/home", web.Login, s.home)
	h("GET /ws", web.Login, s.Core.Hub.Serve)
}

func (s *Service) productSecret(c *web.Ctx) (any, error) {
	p, err := s.loadProduct(c, true)
	if err != nil {
		return nil, err
	}
	return map[string]string{"key": p.Key, "secret": secret.Must(p.Secret)}, c.Log(nil, "action", "product", p.ID, "查看产品密钥 "+p.Name, nil)
}

// accessInfo tells the developer of a device where and how to connect.
func (s *Service) accessInfo(c *web.Ctx) (any, error) {
	p, err := s.loadProduct(c, false)
	if err != nil {
		return nil, err
	}
	base := s.Sys.BaseURL(c.R)
	host := c.R.Host
	if u, err := url.Parse(base); err == nil {
		host = u.Hostname()
	}
	conf := s.App.Conf
	port := func(a string) string { return a[strings.LastIndex(a, ":")+1:] }
	t := "iot/" + p.Key + "/{device}"
	out := map[string]any{"host": host, "http": base + "/d/" + p.Key + "/{device}/{kind}",
		"mqtt": map[string]any{"enabled": conf.MQTT.Enabled, "port": port(conf.MQTT.Listen), "tls": port(conf.MQTT.TLS), "ws": port(conf.MQTT.WS),
			"up": t + "/up/{kind}", "down": t + "/down/#"}}
	var l []model.Channel
	if err := c.DB().Where("tenant_id = ? AND enabled = ?", c.User.TenantID, true).Order("id").Find(&l).Error; err != nil {
		return nil, err
	}
	ch := []map[string]any{}
	for _, x := range l {
		ch = append(ch, map[string]any{"id": x.ID, "name": x.Name, "kind": x.Kind, "addr": x.Addr, "productId": x.ProductID, "state": x.State})
	}
	out["channels"] = ch
	return out, nil
}

func (s *Service) detail(c *web.Ctx) (any, error) {
	d, access, err := s.grants(c, c.ID())
	if err != nil {
		return nil, err
	}
	var m model.Device
	if err := c.DB().First(&m, d.ID).Error; err != nil {
		return nil, err
	}
	m.Secret, m.Reported, m.Desired = secret.Mask, nil, nil
	p := d.P()
	if !c.User.Sees(d.Base()) {
		m.Config = nil
	}
	if !access.FullRead {
		m = model.Device{Base: model.Base{ID: m.ID}, Code: m.Code, Name: m.Name, Enabled: m.Enabled, ProductID: m.ProductID, State: m.State, LastSeen: m.LastSeen, StateAt: m.StateAt, Image: m.Image}
	}
	refs := map[string]string{}
	for _, x := range []struct {
		ref string
		id  int64
	}{{"device_group", m.GroupID}, {"device", m.GatewayID}, {"dept", m.DeptID}, {"channel", m.ChannelID}} {
		if x.id > 0 {
			l, err := s.CRUD.Labels(c.DB(), x.ref, []int64{x.id})
			if err != nil {
				return nil, err
			}
			refs[x.ref] = l[strconv.FormatInt(x.id, 10)]
		}
	}
	var subs int64
	if access.FullRead && p.NodeType == "gateway" {
		if err := c.DB().Model(&model.Device{}).Where("gateway_id = ?", d.ID).Count(&subs).Error; err != nil {
			return nil, err
		}
	}
	return map[string]any{"device": m, "refs": refs, "subs": subs, "state": d.State(), "reported": access.KeepValues(d.Reported()), "desired": access.KeepValues(d.Desired()), "partial": !access.FullRead, "traceUntil": d.TraceUntil(),
		"control": access.Control(), "own": c.User.Sees(d.Base()),
		"product": map[string]any{"id": p.ID, "key": p.Key, "name": p.Name, "nodeType": p.NodeType, "authMode": p.AuthMode, "transport": p.Transport, "codec": p.Codec, "image": p.Image,
			"tsl": access.Model(p.TSL), "vendor": p.Vendor, "model": p.Model}}, nil
}

// span reads from and to; the default is the last 24 hours.
func span(c *web.Ctx) (from, to int64, err error) {
	b, ok := c.Time("to")
	if !ok {
		b = time.Now()
	}
	a, ok := c.Time("from")
	if !ok {
		a = b.Add(-24 * time.Hour)
	}
	if a.After(b) {
		return 0, 0, web.Bad("开始时间比结束时间晚")
	}
	return a.UnixMilli(), b.UnixMilli(), nil
}

// history returns raw values (paged) or aggregates when step (seconds, or "auto") is given. Several properties can be asked for at once.
func (s *Service) history(c *web.Ctx) (any, error) {
	d, access, err := s.grants(c, c.ID())
	if err != nil {
		return nil, err
	}
	from, to, err := span(c)
	if err != nil {
		return nil, err
	}
	ids := strings.Split(c.Q("ident"), ",")
	for _, id := range ids {
		if !access.CanRead(id) {
			return nil, web.ErrDenied
		}
	}
	if len(ids) > 20 {
		return nil, web.Bad("一次最多查 20 个属性")
	}
	for _, id := range ids {
		if d.P().TSL.Prop(id) == nil {
			return nil, web.Bad("物模型里没有属性 %s", id)
		}
	}
	if st := c.Q("step"); st != "" {
		step := c.Int64(st) * 1000
		if st == "auto" {
			step = tsdb.AutoStep(to - from)
		}
		if step < 1000 {
			return nil, web.Bad("统计间隔不对")
		}
		if (to-from)/step > 5000 {
			return nil, web.Bad("统计间隔太小，点数太多")
		}
		out := map[string][]tsdb.Bucket{}
		for _, id := range ids {
			l, err := s.Core.Buckets(d, id, from, to, step)
			if err != nil {
				return nil, err
			}
			if l == nil {
				l = []tsdb.Bucket{}
			}
			out[id] = l
		}
		return map[string]any{"step": step / 1000, "series": out}, nil
	}
	off, lim := c.Page()
	n, err := s.Core.Count(d, ids[0], from, to)
	if err != nil {
		return nil, err
	}
	l, err := s.Core.Range(d, ids[0], from, to, c.Q("asc") != "1", off, lim)
	if l == nil {
		l = []tsdb.Row{}
	}
	return map[string]any{"total": n, "rows": l}, err
}

func (s *Service) historyExport(c *web.Ctx) (any, error) {
	d, access, err := s.grants(c, c.ID())
	if err != nil {
		return nil, err
	}
	from, to, err := span(c)
	if err != nil {
		return nil, err
	}
	const most = 100000
	head, cells := []any{"时间"}, map[int64][]any{}
	ids := strings.Split(c.Q("ident"), ",")
	for _, id := range ids {
		if !access.CanRead(id) {
			return nil, web.ErrDenied
		}
	}
	if len(ids) > 20 {
		return nil, web.Bad("一次最多查 20 个属性")
	}
	var order []int64
	for i, id := range ids {
		p := d.P().TSL.Prop(id)
		if p == nil {
			return nil, web.Bad("物模型里没有属性 %s", id)
		}
		name := p.Name
		if p.Unit != "" {
			name += "（" + p.Unit + "）"
		}
		head = append(head, name)
		l, err := s.Core.Range(d, id, from, to, false, 0, most+1)
		if err != nil {
			return nil, err
		}
		if len(l) > most {
			return nil, web.Bad("数据超过 %d 条，请缩短时间范围", most)
		}
		for _, r := range l {
			x := cells[r.TS]
			if x == nil {
				x = make([]any, len(ids)+1)
				x[0] = time.UnixMilli(r.TS).Format("2006-01-02 15:04:05.000")
				cells[r.TS] = x
				order = append(order, r.TS)
			}
			if r.Num != nil {
				x[i+1] = *r.Num
			} else if r.Str != nil {
				x[i+1] = *r.Str
			}
		}
	}
	slices.Sort(order)
	rows := make([][]any, len(order))
	for i, t := range order {
		rows[i] = cells[t]
	}
	return crud.SendXLSX(c, d.Name()+"_history", head, rows)
}

type cmdIn struct {
	Kind    string         `json:"kind"`
	Ident   string         `json:"ident"`
	Params  map[string]any `json:"params"`
	Wait    bool           `json:"wait"`
	Queue   bool           `json:"queue"`
	Timeout int            `json:"timeout"`
	IDs     []int64        `json:"ids"`
	Ref     string         `json:"ref"`
}

func (in *cmdIn) request(c *web.Ctx, id int64) core.Request {
	src := "web"
	if c.User.UserID == 0 {
		src = "api"
	}
	p := map[string]any{}
	for k, v := range in.Params {
		p[k] = v
	}
	return core.Request{Device: id, Kind: in.Kind, Ident: in.Ident, Params: p, Source: src, Username: c.User.Username, TimeoutS: min(in.Timeout, 300), Queue: in.Queue, Ref: in.Ref}
}

func (s *Service) command(c *web.Ctx) (any, error) {
	var in cmdIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	d, access, err := s.grants(c, c.ID())
	if err != nil {
		return nil, err
	}
	if !access.Allows(in.Kind, in.Ident, in.Params) || in.Kind == "raw" && (!c.User.Can("device:debug") || !c.User.Sees(d.Base())) {
		return nil, web.ErrDenied
	}
	var result *model.Command
	if in.Wait {
		result, err = s.Core.CommandWait(c.Context(), in.request(c, d.ID))
	} else {
		result, err = s.Core.Command(c.Context(), in.request(c, d.ID))
	}
	if !access.FullRead && result != nil {
		// A device reply can contain unrelated telemetry. Return only the command receipt.
		receipt := *result
		receipt.Result = nil
		receipt.Error = ""
		return &receipt, err
	}
	return result, err
}

func (s *Service) commandMany(c *web.Ctx) (any, error) {
	var in cmdIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return nil, web.Bad("一次选 1 到 1000 台设备")
	}
	if in.Kind == "raw" && !c.User.Can("device:debug") {
		return nil, web.ErrDenied
	}
	n, fails := 0, []map[string]any{}
	for _, id := range in.IDs {
		d, a, err := s.grants(c, id)
		if err == nil && (!a.Allows(in.Kind, in.Ident, in.Params) || in.Kind == "raw" && !c.User.Sees(d.Base())) {
			err = web.ErrDenied
		}
		if err == nil {
			_, err = s.Core.Command(c.Context(), in.request(c, id))
		}
		if err != nil {
			f := map[string]any{"id": id, "error": c.ErrText(err)}
			if d != nil {
				f["name"] = d.Name()
			}
			fails = append(fails, f)
			continue
		}
		n++
	}
	return map[string]any{"sent": n, "failed": fails}, nil
}

func (s *Service) rawLog(c *web.Ctx) (any, error) {
	d, err := s.device(c, c.ID(), false)
	if err != nil {
		return nil, err
	}
	l := []model.RawLog{}
	q := c.DB().Where("device_id = ?", d.ID)
	if b := c.QInt("before"); b > 0 {
		q = q.Where("id < ?", b)
	}
	err = q.Order("id desc").Limit(100).Find(&l).Error
	return map[string]any{"rows": l, "until": d.TraceUntil()}, err
}

func (s *Service) trace(c *web.Ctx) (any, error) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	d, err := s.device(c, c.ID(), false)
	if err != nil {
		return nil, err
	}
	if in.Minutes < 0 || in.Minutes > 1440 {
		return nil, web.Bad("最多跟踪 24 小时")
	}
	s.Core.TraceOn(d.ID, time.Duration(in.Minutes)*time.Minute)
	return map[string]any{"until": time.Now().Add(time.Duration(in.Minutes) * time.Minute).Unix()}, nil
}

func (s *Service) secret(c *web.Ctx) (any, error) {
	v, err := s.CRUD.Load(c, "device", c.ID(), true)
	if err != nil {
		return nil, err
	}
	m := v.(*model.Device)
	p, err := s.Core.Product(m.ProductID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"code": m.Code, "secret": secret.Must(m.Secret), "productKey": p.Key, "username": p.Key + "/" + m.Code},
		c.Log(nil, "action", "device", m.ID, "查看设备密钥 "+m.Name, nil)
}

func (s *Service) resetSecret(c *web.Ctx) (any, error) {
	v, err := s.CRUD.Load(c, "device", c.ID(), true)
	if err != nil {
		return nil, err
	}
	m, k := v.(*model.Device), newKey(16)
	if err := c.DB().Model(&model.Device{}).Where("id = ?", m.ID).Update("secret", secret.Enc(k)).Error; err != nil {
		return nil, err
	}
	s.Core.Changed("device", m.ID)
	return map[string]string{"secret": k}, c.Log(nil, "action", "device", m.ID, "重置设备密钥 "+m.Name, nil)
}

// simulate feeds a message into the platform as if the device had sent it.
func (s *Service) simulate(c *web.Ctx) (any, error) {
	var in struct {
		Props map[string]any `json:"props"`
		Event string         `json:"event"`
		Data  map[string]any `json:"data"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	v, err := s.CRUD.Load(c, "device", c.ID(), true)
	if err != nil {
		return nil, err
	}
	d, err := s.Core.ByID(v.(*model.Device).ID)
	if err != nil {
		return nil, err
	}
	if in.Event != "" {
		if d.P().TSL.Event(in.Event) == nil {
			return nil, web.Bad("物模型里没有事件 %s", in.Event)
		}
		s.Core.Submit(&core.Uplink{Dev: d, Kind: core.UpEvent, Event: in.Event, Data: in.Data})
	}
	for k := range in.Props {
		if d.P().TSL.Prop(k) == nil {
			return nil, web.Bad("物模型里没有属性 %s", k)
		}
	}
	if len(in.Props) > 0 {
		s.Core.Submit(&core.Uplink{Dev: d, Kind: core.UpProps, Props: in.Props})
	}
	return nil, c.Log(nil, "action", "device", d.ID, "模拟上报 "+d.Name(), in)
}

// ───────────── batches ─────────────

func (s *Service) batch(c *web.Ctx) (any, error) {
	var in struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"` // enable disable group dept gateway
		Value  int64   `json:"value"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return nil, web.Bad("一次选 1 到 1000 台设备")
	}
	var set map[string]any
	check := func(m any) error {
		if in.Value == 0 {
			return nil
		}
		var n int64
		if err := c.DB().Model(m).Where("id = ? AND tenant_id = ?", in.Value, c.User.TenantID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return web.ErrNotFound
		}
		return nil
	}
	var err error
	switch in.Action {
	case "enable", "disable":
		set = map[string]any{"enabled": in.Action == "enable"}
	case "group":
		set, err = map[string]any{"group_id": in.Value}, check(&model.DeviceGroup{})
	case "dept":
		set, err = map[string]any{"dept_id": in.Value}, check(&model.Dept{})
		if err == nil && !c.User.Sees(&model.Base{TenantID: c.User.TenantID, DeptID: in.Value, CreatedBy: c.User.Username}) {
			err = web.Err(403, "不能放到你看不到的部门")
		}
	case "gateway":
		set, err = map[string]any{"gateway_id": in.Value}, check(&model.Device{})
	default:
		err = web.Bad("操作不对")
	}
	if err != nil {
		return nil, err
	}
	set["updated_by"] = c.User.Username
	var done int64
	err = c.DB().Transaction(func(tx *gorm.DB) error {
		q := s.CRUD.Query(c, s.CRUD.Entity("device"), tx, true).Where("id IN ?", in.IDs)
		if in.Action == "gateway" && in.Value > 0 {
			var n int64
			if err := tx.Model(&model.Device{}).Where("gateway_id IN ?", in.IDs).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return web.Bad("选中的设备里有带子设备的网关，不能挂到别的网关下")
			}
			var selected []model.Device
			if err := q.Session(&gorm.Session{}).Select("id,code,product_id,sub_addr").Find(&selected).Error; err != nil {
				return err
			}
			if len(selected) != len(in.IDs) {
				return web.ErrNotFound
			}
			if err := s.checkGateway(c, tx, in.Value, selected); err != nil {
				return err
			}
		}
		r := q.Updates(set)
		if done = r.RowsAffected; r.Error != nil {
			return r.Error
		}
		return c.Log(tx, "update", "device", 0, fmt.Sprintf("批量操作 %d 台设备：%s", done, in.Action), in)
	})
	if err != nil {
		return nil, err
	}
	for _, id := range in.IDs {
		s.Core.Changed("device", id)
	}
	return map[string]any{"done": done}, nil
}

// generate creates many devices at once and returns their codes and secrets as a spreadsheet for production.
func (s *Service) generate(c *web.Ctx) (any, error) {
	var in struct {
		ProductID int64  `json:"productId"`
		Count     int    `json:"count"`
		Prefix    string `json:"prefix"`
		Start     int    `json:"start"`
		Digits    int    `json:"digits"`
		Name      string `json:"name"`
		GroupID   int64  `json:"groupId"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Count < 1 || in.Count > 10000 {
		return nil, web.Bad("一次生成 1 到 10000 台")
	}
	v, err := s.CRUD.Load(c, "product", in.ProductID, false)
	if err != nil {
		return nil, err
	}
	p := v.(*model.Product)
	if in.GroupID > 0 {
		if _, err := s.CRUD.Load(c, "device_group", in.GroupID, false); err != nil {
			return nil, err
		}
	}
	var l []model.Device
	rows := make([][]any, 0, in.Count)
	for i := range in.Count {
		code := in.Prefix + strings.ToUpper(newKey(6))
		if in.Digits > 0 {
			code = in.Prefix + fmt.Sprintf("%0*d", min(in.Digits, 20), in.Start+i)
		}
		if !core.ValidCode(code) {
			return nil, web.Bad("设备编号只能有字母、数字和 - _ . :，最多 64 位")
		}
		k := newKey(16)
		name := in.Name
		if name == "" {
			name = p.Name
		}
		l = append(l, model.Device{Base: model.Base{TenantID: c.User.TenantID, DeptID: c.User.DeptID, CreatedBy: c.User.Username, UpdatedBy: c.User.Username},
			Code: code, Name: web.Cut(name+" "+code, 128), ProductID: p.ID, GroupID: in.GroupID, Secret: secret.Enc(k), State: "never", Enabled: true})
		rows = append(rows, []any{code, k, p.Key, p.Key + "/" + code})
	}
	err = c.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.CreateInBatches(l, 100).Error; err != nil {
			return err
		}
		return c.Log(tx, "create", "device", 0, fmt.Sprintf("批量生成 %d 台设备，产品 %s", in.Count, p.Name), nil)
	})
	if err != nil {
		if db.IsDuplicate(err) {
			return nil, web.Err(409, "设备编号重复，请换起始号或前缀")
		}
		return nil, err
	}
	return crud.SendXLSX(c, "devices", []any{"设备编号", "设备密钥", "产品标识", "MQTT 用户名"}, rows)
}

// ───────────── overview ─────────────

// states returns the live values of several devices for lists and pictures.
func (s *Service) states(c *web.Ctx) (any, error) {
	var ids []int64
	for _, x := range strings.Split(c.Q("ids"), ",") {
		if n := c.Int64(x); n > 0 {
			ids = append(ids, n)
		}
	}
	if len(ids) > 500 {
		return nil, web.Bad("一次最多查 500 台设备")
	}
	out := map[string]any{}
	for _, id := range ids {
		d, a, err := s.grants(c, id)
		if err != nil {
			continue
		}
		x := map[string]any{"name": d.Name(), "state": d.State()}
		if n := c.QInt("show"); n > 0 { // the few values that a card in a list has room for
			x["show"] = glance(c.Lang, d, int(min(n, 6)), a)
		} else {
			x["values"] = a.KeepValues(d.Reported())
		}
		out[strconv.FormatInt(id, 10)] = x
	}
	return out, nil
}

type shown struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
	Unit string `json:"unit,omitempty"`
}

// glance picks the values that say most about a device: what is marked as shown first, else the first ones.
func glance(lang string, d *core.Device, n int, a core.DeviceAccess) []shown {
	p := d.P()
	var l []*core.Prop
	for _, first := range []bool{true, false} {
		for i := range p.TSL.Properties {
			if q := &p.TSL.Properties[i]; (q.Monitor || q.Chart) == first {
				l = append(l, q)
			}
		}
	}
	now, out := a.KeepValues(d.Reported()), []shown{}
	for _, q := range l {
		v, ok := now[q.ID]
		if !ok || q.Type == "object" || q.Type == "array" || q.Type == "time" {
			continue
		}
		label := i18n.T(lang, q.Name)
		if lang == "en-US" && strings.TrimSpace(q.NameEn) != "" {
			label = strings.TrimSpace(q.NameEn)
		}
		if out = append(out, shown{q.ID, label, i18n.T(lang, q.Show(v.V)), q.Unit}); len(out) == n {
			break
		}
	}
	return out
}

// board lists the devices for the picture on the home page: those with open alarms first, then the ones that are away.
func (s *Service) board(c *web.Ctx) (any, error) {
	const max = 1200
	type cell struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		State string `json:"state"`
		Alarm bool   `json:"alarm" gorm:"-"`
	}
	dev := func() *gorm.DB { return s.CRUD.Query(c, s.CRUD.Entity("device"), nil, false) }
	open := func() *gorm.DB {
		return c.DB().Model(&model.Alert{}).Select("device_id").Where("tenant_id = ? AND status IN ? AND device_id > 0", c.User.TenantID, []string{"open", "doing"})
	}
	var n int64
	if err := dev().Count(&n).Error; err != nil {
		return nil, err
	}
	bad, rest := []cell{}, []cell{}
	if err := dev().Where("id IN (?)", open()).Select("id, name, state").Order("id").Limit(max).Scan(&bad).Error; err != nil {
		return nil, err
	}
	for i := range bad {
		bad[i].Alarm = true
	}
	if left := max - len(bad); left > 0 {
		q := dev().Where("id NOT IN (?)", open()).Select("id, name, state")
		if err := q.Order("CASE state WHEN 'offline' THEN 0 WHEN 'online' THEN 1 ELSE 2 END, id").Limit(left).Scan(&rest).Error; err != nil {
			return nil, err
		}
	}
	return map[string]any{"total": n, "rows": append(bad, rest...)}, nil
}

func (s *Service) home(c *web.Ctx) (any, error) {
	dev := func() *gorm.DB { return s.CRUD.Query(c, s.CRUD.Entity("device"), nil, false) }
	type kv struct {
		K string `json:"k"`
		N int64  `json:"n"`
	}
	states := []kv{} // a query without rows leaves the list as it is, and a page expects a list
	if err := dev().Select("state AS k, COUNT(*) AS n").Group("state").Scan(&states).Error; err != nil {
		return nil, err
	}
	products := []struct {
		K int64 `json:"id"`
		N int64 `json:"n"`
		O int64 `json:"online"`
	}{}
	if err := dev().Select("product_id AS k, COUNT(*) AS n, SUM(CASE WHEN state = 'online' THEN 1 ELSE 0 END) AS o").Group("product_id").Order("n desc").Limit(10).Scan(&products).Error; err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, p := range products {
		ids = append(ids, p.K)
	}
	names, err := s.CRUD.Labels(c.DB(), "product", ids)
	if err != nil {
		return nil, err
	}
	var nProducts, nAlerts, nAlerts7, nCmds int64
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if err := s.CRUD.Query(c, s.CRUD.Entity("product"), nil, false).Count(&nProducts).Error; err != nil {
		return nil, err
	}
	mine := func(m any) *gorm.DB { return c.User.NarrowLog(c.DB().Model(m)) }
	if err := mine(&model.Alert{}).Where("status IN ?", []string{"open", "doing"}).Count(&nAlerts).Error; err != nil {
		return nil, err
	}
	if err := mine(&model.Alert{}).Where("created_at >= ?", today.AddDate(0, 0, -6)).Count(&nAlerts7).Error; err != nil {
		return nil, err
	}
	if err := mine(&model.Command{}).Where("created_at >= ?", today).Count(&nCmds).Error; err != nil {
		return nil, err
	}
	// Alerts and events per day of the last week, counted day by day so that it works the same on every database.
	trend := []map[string]any{}
	for i := 6; i >= 0; i-- {
		a := today.AddDate(0, 0, -i)
		var na, ne int64
		if err := mine(&model.Alert{}).Where("created_at >= ? AND created_at < ?", a, a.AddDate(0, 0, 1)).Count(&na).Error; err != nil {
			return nil, err
		}
		if err := mine(&model.DeviceEvent{}).Where("created_at >= ? AND created_at < ?", a, a.AddDate(0, 0, 1)).Count(&ne).Error; err != nil {
			return nil, err
		}
		trend = append(trend, map[string]any{"day": a.Format("01-02"), "alerts": na, "events": ne})
	}
	out := map[string]any{"states": states, "products": products, "productNames": names, "productCount": nProducts, "openAlerts": nAlerts, "alerts7": nAlerts7,
		"commandsToday": nCmds, "trend": trend}
	if c.User.Platform() {
		out["runtime"] = s.Core.Stats()
	}
	return out, nil
}

// commandJob sends a command on schedule: {"devices":[1,2],"kind":"property","ident":"","params":{…}}.
func (s *Service) commandJob(ctx context.Context, j *model.Job) (string, error) {
	var p struct {
		Devices []int64        `json:"devices"`
		Kind    string         `json:"kind"`
		Ident   string         `json:"ident"`
		Params  map[string]any `json:"params"`
	}
	if err := j.Params.To(&p); err != nil || len(p.Devices) == 0 {
		return "", web.Bad("任务参数里没有选设备")
	}
	n, last := 0, error(nil)
	for _, id := range p.Devices {
		d, err := s.Core.ByID(id)
		if err == nil && d.TenantID != j.TenantID {
			err = core.ErrUnknownDevice
		}
		if err == nil {
			x := map[string]any{}
			for k, v := range p.Params {
				x[k] = v
			}
			_, err = s.Core.Command(ctx, core.Request{Device: id, Kind: p.Kind, Ident: p.Ident, Params: x, Source: "rule", Username: j.CreatedBy, Queue: true})
		}
		if err != nil {
			last = err
			continue
		}
		n++
	}
	if n == 0 && last != nil {
		return "", last
	}
	return fmt.Sprintf("已向 %d / %d 台设备下发", n, len(p.Devices)), nil
}

func rowID(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, _ := x.Int64()
		return n
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}

func (s *Service) grants(c *web.Ctx, id int64) (*core.Device, core.DeviceAccess, error) {
	d, err := s.Core.ByID(id)
	if err != nil {
		return nil, core.DeviceAccess{}, web.ErrNotFound
	}
	a := s.Core.Access(c.User, d)
	if !a.Visible {
		return nil, a, web.ErrNotFound
	}
	return d, a, nil
}

func validCoordinates(lng, lat float64) bool {
	return math.Abs(lng) <= 180 && math.Abs(lat) <= 90
}
