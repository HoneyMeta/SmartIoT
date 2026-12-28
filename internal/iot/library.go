package iot

import (
	"sort"
	"strconv"

	"gorm.io/gorm"

	"smartiot/internal/core"
	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

// Catalog entries are copies. Removing or updating the library never changes
// a deployed product. Only the ordinary versioned TSL save publishes edits.
type item struct {
	Key       string     `json:"key"`
	Source    string     `json:"source,omitempty"`
	Item      model.JSON `json:"item"`
	SavedID   int64      `json:"savedId,omitempty"`
	CanRemove bool       `json:"canRemove,omitempty"`
}

func kindOK(kind string) bool { return kind == "properties" || kind == "services" || kind == "events" }

func (s *Service) catalog(c *web.Ctx, kind string) ([]item, error) {
	if !kindOK(kind) {
		return nil, web.Bad("请选择属性、功能或事件")
	}
	var entries []model.TSLItem
	if err := c.DB().Where("tenant_id = ? AND kind = ?", c.User.TenantID, kind).Order("id desc").Find(&entries).Error; err != nil {
		return nil, err
	}
	rows := make([]item, 0, len(entries))
	for _, x := range entries {
		rows = append(rows, item{Key: "saved:" + strconv.FormatInt(x.ID, 10), SavedID: x.ID, Item: x.Spec, CanRemove: c.User.Super || c.User.UserID == x.OwnerID})
	}
	src := templatesIn(c.Lang)
	keys := make([]string, 0, len(src))
	for name := range src {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, key := range keys {
		doc := map[string][]model.JSON{}
		if err := src[key].TSL.To(&doc); err != nil {
			return nil, err
		}
		for _, v := range doc[kind] {
			var prop struct {
				ID string `json:"id"`
			}
			if err := v.To(&prop); err != nil {
				return nil, err
			}
			rows = append(rows, item{Key: key + ":" + prop.ID, Source: src[key].Name, Item: v})
		}
	}
	return rows, nil
}

func (s *Service) library(c *web.Ctx) (any, error) {
	rows, err := s.catalog(c, c.Q("kind"))
	return map[string]any{"rows": rows}, err
}

func (s *Service) saveItem(c *web.Ctx) (any, error) {
	var in struct {
		Kind string     `json:"kind"`
		Item model.JSON `json:"item"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if !kindOK(in.Kind) || len(in.Item) == 0 || len(in.Item) > 128*1024 {
		return nil, web.Bad("请选择单个物模型条目")
	}
	// Persist only fields from the typed, validated model.
	parsed, err := core.ParseTSL(model.ToJSON(map[string][]model.JSON{in.Kind: {in.Item}}))
	if err != nil {
		return nil, err
	}
	var spec model.JSON
	switch in.Kind {
	case "properties":
		spec = model.ToJSON(parsed.Properties[0])
	case "services":
		spec = model.ToJSON(parsed.Services[0])
	case "events":
		spec = model.ToJSON(parsed.Events[0])
	}
	var ref struct {
		ID string `json:"id"`
	}
	if err := spec.To(&ref); err != nil {
		return nil, err
	}
	entry := model.TSLItem{TenantID: c.User.TenantID, Kind: in.Kind, Ident: ref.ID, OwnerID: c.User.UserID, Spec: spec}
	err = c.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&entry).Error; err != nil {
			if db.IsDuplicate(err) {
				return web.Err(409, "库里已有同类标识，请先更换标识")
			}
			return err
		}
		return c.Log(tx, "create", "tsl_item", entry.ID, entry.Ident, nil)
	})
	return map[string]any{"id": entry.ID}, err
}

func (s *Service) removeItem(c *web.Ctx) (any, error) {
	return nil, c.DB().Transaction(func(tx *gorm.DB) error {
		q := tx.Where("tenant_id = ? AND id = ?", c.User.TenantID, c.ID())
		if !c.User.Super {
			q = q.Where("owner_id = ?", c.User.UserID)
		}
		result := q.Delete(&model.TSLItem{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return web.ErrNotFound
		}
		return c.Log(tx, "delete", "tsl_item", c.ID(), "", nil)
	})
}

// Compose a preview against the editor's current draft, including unsaved
// edits. Resolve every selection from the authenticated tenant's catalog.
func (s *Service) compose(c *web.Ctx) (any, error) {
	var in struct {
		Kind  string     `json:"kind"`
		Keys  []string   `json:"keys"`
		Draft model.JSON `json:"draft"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.Keys) == 0 || len(in.Keys) > 200 {
		return nil, web.Bad("一次选择 1 到 200 个条目")
	}
	rows, err := s.catalog(c, in.Kind)
	if err != nil {
		return nil, err
	}
	options := map[string]model.JSON{}
	for _, r := range rows {
		options[r.Key] = r.Item
	}
	t, err := core.ParseTSL(in.Draft)
	if err != nil {
		return nil, err
	}
	doc := map[string][]model.JSON{}
	if err := model.ToJSON(t).To(&doc); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, list := range doc {
		for _, v := range list {
			var x struct{ ID string }
			if err := v.To(&x); err != nil {
				return nil, err
			}
			seen[x.ID] = true
		}
	}
	for _, key := range in.Keys {
		v, ok := options[key]
		if !ok {
			return nil, web.ErrNotFound
		}
		var x struct{ ID string }
		if err := v.To(&x); err != nil {
			return nil, err
		}
		if seen[x.ID] {
			return nil, web.Err(409, "标识“%s”与当前物模型或其他所选条目冲突", x.ID)
		}
		seen[x.ID] = true
		doc[in.Kind] = append(doc[in.Kind], v)
	}
	next, err := core.ParseTSL(model.ToJSON(doc))
	if err != nil {
		return nil, err
	}
	return map[string]any{"tsl": next}, nil
}
