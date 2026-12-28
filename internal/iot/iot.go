// Package iot is the device management API: products, thing models, scripts, devices, groups, history and commands.
package iot

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/access"
	"smartiot/internal/codec"
	"smartiot/internal/core"
	"smartiot/internal/crud"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/sys"
	"smartiot/internal/web"
)

const gIoT = "设备接入"

type Service struct {
	App  *web.App
	Core *core.Core
	CRUD *crud.Registry
	Sys  *sys.Service
	Gate *access.Gate
}

func New(c *core.Core, reg *crud.Registry, s *sys.Service, g *access.Gate) *Service {
	x := &Service{App: c.App, Core: c, CRUD: reg, Sys: s, Gate: g}
	x.entities()
	x.routes()
	x.Sys.Jobs.Every("command timeouts", 3*time.Second, c.Expire)
	x.Sys.Jobs.Every("purged device history", time.Minute, x.removeHistory)
	x.Sys.Jobs.Kind("command", x.commandJob)
	s.Extra["devices"] = func() any { return c.Stats() }
	s.Extra["mqttClients"] = func() any { return g.Clients() }
	return x
}

func (s *Service) entities() {
	add := s.CRUD.Add
	add(&crud.Entity{Name: "category", Label: "产品分类", Group: gIoT, Model: &model.Category{}, Order: "sort, id", NoDept: true,
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				return nil
			}
			return sys.NoLoop(tx, "iot_category", row.(*model.Category).ID, row.(*model.Category).ParentID)
		}})
	add(&crud.Entity{Name: "product", Label: "产品", Group: gIoT, Model: &model.Product{}, Shared: true, NoDept: true, Before: s.beforeProduct,
		Commit: func(old, row any) {
			if row != nil {
				s.Core.Changed("product", row.(*model.Product).ID)
			} else {
				s.Core.Changed("product", old.(*model.Product).ID)
			}
		},
		Extra: func(c *web.Ctx, rows []map[string]any) error { return s.countDevices(c, rows, "product_id", "devices") }})
	add(&crud.Entity{Name: "script", Label: "解析脚本", Group: gIoT, Model: &model.Script{}, NoDept: true, Ops: "rcud", Before: s.beforeScript,
		After: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil || !row.(*model.Script).Active {
				return nil
			}
			x := row.(*model.Script)
			return tx.Model(&model.Script{}).Where("product_id = ? AND kind = ? AND id <> ?", x.ProductID, x.Kind, x.ID).Update("active", false).Error
		},
		Commit: func(old, row any) {
			for _, v := range []any{old, row} {
				if x, ok := v.(*model.Script); ok && x != nil {
					s.Core.Changed("product", x.ProductID)
				}
			}
		}})
	add(&crud.Entity{Name: "device_group", Label: "设备分组", Group: gIoT, Model: &model.DeviceGroup{}, Order: "sort, id", Ops: "rcudxi",
		Before: func(c *web.Ctx, tx *gorm.DB, old, row any) error {
			if row == nil {
				return nil
			}
			return sys.NoLoop(tx, "iot_device_group", row.(*model.DeviceGroup).ID, row.(*model.DeviceGroup).ParentID)
		},
		Extra: func(c *web.Ctx, rows []map[string]any) error { return s.countDevices(c, rows, "group_id", "devices") }})
	add(&crud.Entity{Name: "device", Label: "设备", Group: gIoT, Model: &model.Device{}, Before: s.beforeDevice, Filter: s.deviceFilter,
		Commit: func(old, row any) {
			if row == nil {
				id := old.(*model.Device).ID
				s.Core.Changed("device", id)
				s.Gate.Channels().Changed()
				return
			}
			s.Core.Changed("device", row.(*model.Device).ID)
			if old == nil && row.(*model.Device).ChannelID > 0 {
				s.Gate.Channels().Changed()
			}
		}})
	logs := func(c *web.Ctx, q *gorm.DB) *gorm.DB { return c.User.NarrowLog(q) }
	add(&crud.Entity{Name: "device_event", Label: "设备事件", Group: gIoT, Model: &model.DeviceEvent{}, Ops: "rx", Filter: logs})
	add(&crud.Entity{Name: "command", Label: "指令记录", Group: gIoT, Model: &model.Command{}, Ops: "rx", Filter: logs})
	add(&crud.Entity{Name: "channel", Label: "接入通道", Group: gIoT, Model: &model.Channel{}, Ops: "rcud", NoDept: true, Before: s.beforeChannel,
		Commit: func(old, row any) { s.Gate.Channels().Changed() }})
	add(&crud.Entity{Name: "poll_point", Label: "采集点表", Group: gIoT, Model: &model.PollPoint{}, Order: "id", NoDept: true, Before: s.beforePoint,
		Commit: func(old, row any) { s.Gate.Channels().Changed() }})
}

func (s *Service) countDevices(c *web.Ctx, rows []map[string]any, col, as string) error {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, rowID(r["id"]))
	}
	if len(ids) == 0 {
		return nil
	}
	var l []struct {
		K int64
		N int64
		O int64
	}
	q := c.User.Narrow(c.DB().Model(&model.Device{}), "iot_device").Where(col+" IN ?", ids)
	if err := q.Select(col + " AS k, COUNT(*) AS n, SUM(CASE WHEN state = 'online' THEN 1 ELSE 0 END) AS o").Group(col).Scan(&l).Error; err != nil {
		return err
	}
	by := map[int64][2]int64{}
	for _, x := range l {
		by[x.K] = [2]int64{x.N, x.O}
	}
	for _, r := range rows {
		id := rowID(r["id"])
		r[as], r["online"] = by[id][0], by[id][1]
	}
	return nil
}

// ───────────── products ─────────────

func newKey(n int) string { return strings.ToLower(web.NewToken(n)) }

func (s *Service) beforeProduct(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		id := old.(*model.Product).ID
		if err := checkReferencedChild(tx, id); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&model.Device{}).Where("product_id = ?", id).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return web.Err(409, "产品下还有 %d 台设备，不能删除", n)
		}
		for _, m := range []any{&model.Script{}, &model.PollPoint{}} {
			if err := tx.Where("product_id = ?", id).Delete(m).Error; err != nil {
				return err
			}
		}
		return nil
	}
	p := row.(*model.Product)
	if prev, ok := old.(*model.Product); ok && (p.NodeType == "gateway" && prev.NodeType != "gateway" || prev.Shared && !p.Shared) {
		if err := checkReferencedChild(tx, p.ID); err != nil {
			return err
		}
	}
	if err := checkChildProducts(tx, p); err != nil {
		return err
	}
	if old == nil {
		if p.Key = strings.TrimSpace(p.Key); p.Key == "" {
			p.Key = newKey(6)
		}
		if !core.ValidCode(p.Key) {
			return web.Bad("产品标识只能有字母、数字和 - _ .")
		}
		p.Status = "draft"
	}
	if p.Secret == "" {
		p.Secret = secret.Enc(newKey(16))
	}
	if p.Transport == "" {
		p.Transport = "mqtt"
	}
	if p.AuthMode == "none" && p.Transport == "http" {
		return web.Bad("HTTP 设备要有认证，不能选“不认证”")
	}
	return nil
}

func (s *Service) beforeScript(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		return nil
	}
	x := row.(*model.Script)
	if _, err := codec.Compile(string(x.Code)); err != nil {
		if x.Active {
			return web.Bad("脚本有错，不能生效：%s", err.Error())
		}
	}
	return s.own(c, tx, x.ProductID)
}

// own checks that a product belongs to the tenant of the caller; shared products can be used but not changed.
func (s *Service) own(c *web.Ctx, tx *gorm.DB, product int64) error {
	var p model.Product
	if err := tx.Limit(1).Find(&p, product).Error; err != nil {
		return err
	}
	if p.ID == 0 || p.TenantID != c.User.TenantID && !c.User.Platform() {
		return web.Err(403, "这个产品不属于你，不能修改")
	}
	return nil
}

func (s *Service) loadProduct(c *web.Ctx, write bool) (*model.Product, error) {
	v, err := s.CRUD.Load(c, "product", c.ID(), write)
	if err != nil {
		return nil, err
	}
	return v.(*model.Product), nil
}

// saveTSL replaces the thing model.
func (s *Service) saveTSL(c *web.Ctx) (any, error) {
	p, err := s.loadProduct(c, true)
	if err != nil {
		return nil, err
	}
	b, err := c.Body()
	if err != nil {
		return nil, err
	}
	t, err := core.ParseTSL(model.JSON(b))
	if err != nil {
		return nil, err
	}
	// Properties whose type changed keep their old history, which would then mix with the new values.
	was, _ := core.ParseTSL(p.TSL)
	var gone, changed []string
	if was != nil {
		for _, o := range was.Properties {
			n := t.Prop(o.ID)
			if n == nil {
				gone = append(gone, o.ID)
			} else if n.Type != o.Type {
				changed = append(changed, o.ID)
			}
		}
	}
	err = c.DB().Transaction(func(tx *gorm.DB) error {
		if c.Q("version") != "" && c.QInt("version") != int64(p.TSLVer) {
			return web.Err(409, "物模型已更新，请刷新后重试")
		}
		result := tx.Model(&model.Product{}).Where("id = ? AND COALESCE(tsl_ver,0) = ?", p.ID, p.TSLVer).Updates(map[string]any{"tsl": model.ToJSON(t), "tsl_ver": p.TSLVer + 1, "updated_by": c.User.Username})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return web.Err(409, "物模型已更新，请刷新后重试")
		}
		return c.Log(tx, "update", "product", p.ID, p.Name, map[string]any{"thing model": p.TSLVer + 1, "removed": gone, "type changed": changed})
	})
	if err != nil {
		return nil, err
	}
	s.Core.Changed("product", p.ID)
	return map[string]any{"tsl": t, "tslVer": p.TSLVer + 1, "removed": gone, "changed": changed}, nil
}

func (s *Service) release(c *web.Ctx) (any, error) {
	p, err := s.loadProduct(c, true)
	if err != nil {
		return nil, err
	}
	st := "released"
	if p.Status == "released" {
		st = "draft"
	}
	if err := c.DB().Model(&model.Product{}).Where("id = ?", p.ID).Update("status", st).Error; err != nil {
		return nil, err
	}
	s.Core.Changed("product", p.ID)
	return map[string]any{"status": st}, c.Log(nil, "action", "product", p.ID, p.Name, map[string]any{"status": st})
}

// productFile is the exchange format for a whole product: thing model, scripts and point table.
type productFile struct {
	Format  string            `json:"format"`
	Product map[string]any    `json:"product"`
	TSL     model.JSON        `json:"tsl"`
	Scripts []model.Script    `json:"scripts"`
	Points  []model.PollPoint `json:"points"`
}

func (s *Service) exportProduct(c *web.Ctx) (any, error) {
	p, err := s.loadProduct(c, false)
	if err != nil {
		return nil, err
	}
	f := productFile{Format: "smartiot.product.v1", TSL: p.TSL, Product: map[string]any{"name": p.Name, "nodeType": p.NodeType, "transport": p.Transport, "codec": p.Codec,
		"network": p.Network, "authMode": p.AuthMode, "offlineS": p.OfflineS, "vendor": p.Vendor, "model": p.Model, "config": p.Config, "remark": p.Remark}}
	if err := errors.Join(c.DB().Where("product_id = ?", p.ID).Order("id").Find(&f.Scripts).Error,
		c.DB().Where("product_id = ? AND device_id = 0", p.ID).Order("id").Find(&f.Points).Error); err != nil {
		return nil, err
	}
	c.W.Header().Set("Content-Disposition", `attachment; filename="product-`+p.Key+`.json"`)
	return f, nil
}

func (s *Service) importProduct(c *web.Ctx) (any, error) {
	var f productFile
	if err := c.Bind(&f); err != nil {
		return nil, err
	}
	if f.Format != "smartiot.product.v1" {
		return nil, web.Bad("这不是产品导出文件")
	}
	return s.insertProduct(c, &f)
}

// insertProduct creates a product with its thing model, scripts and points.
func (s *Service) insertProduct(c *web.Ctx, f *productFile) (any, error) {
	if _, err := core.ParseTSL(f.TSL); err != nil {
		return nil, err
	}
	in := map[string]json.RawMessage{}
	for k, v := range f.Product {
		b, _ := json.Marshal(v)
		in[k] = b
	}
	v, err := s.CRUD.Insert(c, s.CRUD.Entity("product"), in)
	if err != nil {
		return nil, err
	}
	p := v.(*model.Product)
	err = c.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Product{}).Where("id = ?", p.ID).Updates(map[string]any{"tsl": f.TSL, "tsl_ver": 1}).Error; err != nil {
			return err
		}
		base := model.Base{TenantID: p.TenantID, DeptID: p.DeptID, CreatedBy: c.User.Username, UpdatedBy: c.User.Username}
		for _, x := range f.Scripts {
			x.Base, x.ProductID = base, p.ID
			if err := tx.Create(&x).Error; err != nil {
				return err
			}
		}
		for _, x := range f.Points {
			x.Base, x.ProductID, x.DeviceID = base, p.ID, 0
			if err := tx.Create(&x).Error; err != nil {
				return err
			}
		}
		return nil
	})
	s.Core.Changed("product", p.ID)
	return map[string]any{"id": p.ID}, err
}

// tryScript runs a script against a payload without saving anything.
func (s *Service) tryScript(c *web.Ctx) (any, error) {
	var in struct {
		Code   string         `json:"code"`
		Fn     string         `json:"fn"` // decode | encode | transform
		Data   string         `json:"data"`
		Hex    bool           `json:"hex"`
		Topic  string         `json:"topic"`
		Device string         `json:"device"`
		Props  map[string]any `json:"props"`
		Cmd    codec.Command  `json:"cmd"`
		Msg    any            `json:"msg"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	x, err := codec.Compile(in.Code)
	if err != nil {
		return map[string]any{"error": c.T(err.Error())}, nil
	}
	ctx := codec.Context{Device: in.Device, Topic: in.Topic, Props: in.Props}
	switch in.Fn {
	case "encode":
		b, logs, err := x.Encode(in.Cmd, ctx)
		return map[string]any{"hex": hexText(b), "text": printable(b), "logs": logs, "error": c.T(text(err))}, nil
	case "transform":
		v, err := x.Transform(in.Msg)
		return map[string]any{"result": v, "error": c.T(text(err))}, nil
	}
	b := []byte(in.Data)
	if in.Hex {
		if b, err = access.HexBytes(in.Data); err != nil {
			return nil, err
		}
	}
	t := time.Now()
	r, err := x.Decode(b, ctx)
	out := map[string]any{"us": time.Since(t).Microseconds(), "error": c.T(text(err))}
	if r != nil {
		out["messages"], out["logs"], out["reply"], out["register"] = r.Messages, r.Logs, hexText(r.Reply), r.Register
	}
	return out, nil
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Service) beforeChannel(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		return nil
	}
	x := row.(*model.Channel)
	x.State, x.Error, x.Conns = "stopped", "", 0
	listens := strings.HasSuffix(x.Kind, "_server") || x.Kind == "modbus_dtu"
	var conf access.ChanConf
	if err := x.Config.To(&conf); err != nil {
		return web.Bad("通道参数格式不对：%s", err.Error())
	}
	if listens {
		var n int64
		udp := x.Kind == "udp_server"
		q := tx.Model(&model.Channel{}).Where("addr = ? AND id <> ? AND enabled = ?", x.Addr, x.ID, true)
		if udp {
			q = q.Where("kind = ?", "udp_server")
		} else {
			q = q.Where("kind IN ?", []string{"tcp_server", "modbus_dtu", "modbus_tcp_server"})
		}
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if n > 0 && x.Enabled {
			return web.Err(409, "这个端口已经有通道在用")
		}
	}
	return nil
}

func (s *Service) beforePoint(c *web.Ctx, tx *gorm.DB, old, row any) error {
	if row == nil {
		return nil
	}
	p := row.(*model.PollPoint)
	if p.DeviceID > 0 {
		var d model.Device
		if err := tx.Limit(1).Find(&d, p.DeviceID).Error; err != nil {
			return err
		}
		p.ProductID = d.ProductID
	} else if err := s.own(c, tx, p.ProductID); err != nil {
		return err
	}
	if p.ProductID == 0 {
		return web.Bad("请选择产品或设备")
	}
	var m model.Product
	if err := tx.Limit(1).Find(&m, p.ProductID).Error; err != nil {
		return err
	}
	if t, err := core.ParseTSL(m.TSL); err == nil && t.Prop(p.Ident) == nil {
		return web.Bad("物模型里没有属性 %s", p.Ident)
	}
	if p.PeriodS < 1 {
		p.PeriodS = 1
	}
	return nil
}

func (s *Service) testPoint(c *web.Ctx) (any, error) {
	var in struct {
		Channel int64           `json:"channel"`
		Unit    string          `json:"unit"`
		Point   model.PollPoint `json:"point"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	v, err := s.CRUD.Load(c, "channel", in.Channel, false)
	if err != nil {
		return nil, err
	}
	x, err := s.Gate.Channels().Test(c.Context(), *v.(*model.Channel), in.Unit, in.Point)
	if err != nil {
		return nil, err
	}
	return map[string]any{"value": x}, nil
}
