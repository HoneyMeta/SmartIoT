package crud

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"gorm.io/gorm"
	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

type recyclable interface {
	model.Row
	Bin() *model.Recycle
}

// Take a small inventory before the normal delete hooks run.
// Only identifiers and counts can appear in this list.
func (r *Registry) prepareRecycle(c *web.Ctx, tx *gorm.DB, e *Entity, v any) error {
	item, ok := v.(recyclable)
	if !ok {
		return nil
	}
	id := item.GetBase().ID
	hide := fmt.Sprintf("~retired-%d", id)
	changes := row{"retired_by": c.User.Username}
	links := map[string]int64{}
	var countErr error
	count := func(name string, m any, field string) {
		if countErr != nil {
			return
		}
		var n int64
		countErr = tx.Model(m).Where(field+" = ? AND tenant_id = ?", id, c.User.TenantID).Count(&n).Error
		if n > 0 {
			links[name] = n
		}
	}
	switch x := v.(type) {
	case *model.Product:
		changes["former_code"], changes["key_"], changes["secret"], changes["auto_create"] = x.Key, hide, "", false
		links["category"] = x.CategoryID
		count("scripts", &model.Script{}, "product_id")
		count("points", &model.PollPoint{}, "product_id")
	case *model.Device:
		changes["former_code"], changes["code"], changes["secret"], changes["enabled"] = x.Code, hide, "", false
		changes["desired"], changes["state"], changes["node"] = nil, "offline", ""
		links["product"], links["group"], links["gateway"], links["channel"] = x.ProductID, x.GroupID, x.GatewayID, x.ChannelID
		count("points", &model.PollPoint{}, "device_id")
	case *model.Scene:
		changes["enabled"] = false
		count("runs", &model.SceneLog{}, "scene_id")
	}
	if countErr != nil {
		return countErr
	}
	changes["former_links"] = model.ToJSON(links)
	return tx.Model(e.Model).Where("id = ? AND tenant_id = ?", id, c.User.TenantID).UpdateColumns(changes).Error
}

// Scripts and points are retired only as dependants of their parent.
// Explicit deletion of one such row remains a permanent operation.
func removeRow(tx *gorm.DB, e *Entity, id int64) error {
	q := tx.Where("id = ?", id)
	if _, ok := e.Model.(recyclable); !ok {
		q = q.Unscoped()
	}
	res := q.Delete(reflect.New(e.typ).Interface())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return web.ErrNotFound
	}
	return nil
}

func (r *Registry) binQuery(c *web.Ctx, e *Entity, tx *gorm.DB) (*gorm.DB, error) {
	if _, ok := e.Model.(recyclable); !ok {
		return nil, web.ErrNotFound
	}
	if !c.User.Can(e.Name + ":read") {
		return nil, web.ErrDenied
	}
	q := tx.Unscoped().Model(e.Model).Where("retired_at IS NOT NULL")
	if !e.NoDept {
		return c.User.Narrow(q, ""), nil
	}
	return q.Where("tenant_id = ?", c.User.TenantID), nil
}

type binItem struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	FormerCode  string     `json:"code"`
	RetiredBy   string     `json:"by"`
	RetiredAt   time.Time  `json:"at"`
	WasReused   bool       `json:"reused"`
	FormerLinks model.JSON `json:"links"`
}

func (r *Registry) recycled(c *web.Ctx, e *Entity) (any, error) {
	q, err := r.binQuery(c, e, c.DB())
	if err != nil {
		return nil, err
	}
	if term := c.Q("q"); term != "" {
		pattern := "%" + web.Cut(term, 80) + "%"
		q = q.Where("(name LIKE ? OR former_code LIKE ?)", pattern, pattern)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}
	off, limit := c.Page()
	var list []binItem
	if err := q.Select("id,name,former_code,retired_by,retired_at,was_reused,former_links").Order("retired_at DESC,id DESC").Offset(off).Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return row{"rows": list, "total": total}, nil
}

func (r *Registry) binRow(c *web.Ctx, e *Entity, tx *gorm.DB) (recyclable, error) {
	q, err := r.binQuery(c, e, db.Lock(tx))
	if err != nil {
		return nil, err
	}
	x := reflect.New(e.typ).Interface().(recyclable)
	if err := q.Where("id = ?", c.ID()).Find(x).Error; err != nil {
		return nil, err
	}
	if x.GetBase().ID == 0 {
		return nil, web.ErrNotFound
	}
	return x, nil
}

func (r *Registry) restore(c *web.Ctx, e *Entity) (any, error) {
	if !c.User.Can(e.Name + ":create") {
		return nil, web.ErrDenied
	}
	var saved recyclable
	err := c.DB().Transaction(func(tx *gorm.DB) error {
		x, err := r.binRow(c, e, tx)
		if err != nil {
			return err
		}
		if x.Bin().WasReused {
			return web.Err(409, "原编号已被重新使用，不能恢复旧记录")
		}
		switch v := x.(type) {
		case *model.Product:
			v.Key = v.FormerCode
		case *model.Device:
			v.Code = v.FormerCode
		}
		*x.Bin() = model.Recycle{}
		for _, f := range e.Fields {
			if f.Ref == "" {
				continue
			}
			if err := r.checkRef(c, e, tx, f, reflect.ValueOf(x).Elem().FieldByIndex(f.index)); err != nil {
				return err
			}
		}
		// Recheck validation and gateway membership, and mint fresh
		// credentials via the same hooks as an ordinary creation.
		if e.Before != nil {
			if err := e.Before(c, tx, nil, x); err != nil {
				return err
			}
		}
		x.GetBase().UpdatedBy = c.User.Username
		res := tx.Unscoped().Model(e.Model).Where("id = ? AND tenant_id = ? AND retired_at IS NOT NULL AND was_reused = ?", c.ID(), c.User.TenantID, false).Select("*").Omit("ID").Updates(x)
		if res.Error != nil {
			return dup(e, res.Error)
		}
		if res.RowsAffected != 1 {
			return web.ErrNotFound
		}
		if err := dependants(tx, x, false); err != nil {
			return err
		}
		if e.After != nil {
			if err := e.After(c, tx, nil, x); err != nil {
				return err
			}
		}
		saved = x
		return c.Log(tx, "action", e.Name, c.ID(), fmt.Sprintf("恢复%s：%s", e.Label, r.nameOf(e, x)), nil)
	})
	if err == nil && e.Commit != nil {
		e.Commit(nil, saved)
	}
	return nil, err
}

func dependants(tx *gorm.DB, v recyclable, purge bool) error {
	id, tenant := v.GetBase().ID, v.GetBase().TenantID
	change := func(m any, where string) error {
		q := tx.Unscoped().Model(m).Where("tenant_id = ? AND retired_at IS NOT NULL", tenant).Where(where, id)
		if purge {
			return q.Delete(m).Error
		}
		return q.UpdateColumn("retired_at", nil).Error
	}
	switch v.(type) {
	case *model.Product:
		if err := change(&model.Script{}, "product_id = ?"); err != nil {
			return err
		}
		// A separately retired device owns its private points.
		return change(&model.PollPoint{}, "product_id = ? AND (device_id = 0 OR device_id IS NULL)")
	case *model.Device:
		if err := change(&model.PollPoint{}, "device_id = ?"); err != nil {
			return err
		}
		if purge {
			for _, m := range []any{&model.DeviceEvent{}} {
				if err := tx.Where("device_id = ? AND tenant_id = ?", id, tenant).Delete(m).Error; err != nil {
					return err
				}
			}
			return tx.Create(&model.HistoryRemoval{DeviceID: id}).Error
		}
	case *model.Scene:
		if purge {
			return tx.Where("scene_id = ? AND tenant_id = ?", id, tenant).Delete(&model.SceneLog{}).Error
		}
	}
	return nil
}

func (r *Registry) purge(c *web.Ctx, e *Entity) (any, error) {
	return nil, c.DB().Transaction(func(tx *gorm.DB) error {
		x, err := r.binRow(c, e, tx)
		if err != nil {
			return err
		}
		if err := dependants(tx, x, true); err != nil {
			return err
		}
		res := tx.Unscoped().Where("id = ? AND tenant_id = ? AND retired_at IS NOT NULL", c.ID(), c.User.TenantID).Delete(x)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return web.ErrNotFound
		}
		return c.Log(tx, "delete", e.Name, c.ID(), fmt.Sprintf("彻底删除%s：%s", e.Label, r.nameOf(e, x)), nil)
	})
}

// ExpireRecycled removes for good what was put into the recycle bin before the given time, with everything that hangs on it, and returns how many rows went.
// Scenes and devices go before the products that they need.
func (r *Registry) ExpireRecycled(ctx context.Context, before time.Time) (int64, error) {
	total := int64(0)
	for _, name := range []string{"scene", "device", "product"} {
		e := r.ents[name]
		if e == nil {
			continue
		}
		for last := int64(0); ; {
			var ids []int64
			if err := r.app.DB.WithContext(ctx).Unscoped().Model(e.Model).Where("retired_at IS NOT NULL AND retired_at < ? AND id > ?", before, last).Order("id").Limit(200).Pluck("id", &ids).Error; err != nil {
				return total, err
			}
			if len(ids) == 0 {
				break
			}
			last = ids[len(ids)-1]
			for _, id := range ids {
				gone := false
				if err := r.app.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
					x := reflect.New(e.typ).Interface().(recyclable)
					if err := db.Lock(tx).Unscoped().Where("id = ? AND retired_at IS NOT NULL AND retired_at < ?", id, before).Find(x).Error; err != nil || x.GetBase().ID == 0 {
						return err // restored or removed meanwhile
					}
					if err := dependants(tx, x, true); err != nil {
						return err
					}
					gone = true
					return tx.Unscoped().Where("id = ? AND retired_at IS NOT NULL", id).Delete(x).Error
				}); err != nil {
					return total, err
				}
				if gone {
					total++
				}
			}
		}
	}
	return total, nil
}
