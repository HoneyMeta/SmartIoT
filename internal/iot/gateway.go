package iot

import (
	"slices"
	"strings"

	"gorm.io/gorm"

	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

// A blank list preserves installations that already use mixed child models.
func allowedChildren(p *model.Product) ([]int64, error) {
	var ids []int64
	if err := p.ChildProducts.To(&ids); err != nil || len(ids) > 500 {
		return nil, web.Bad("子产品清单格式不正确，最多选择 500 个产品")
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if p.NodeType != "gateway" {
		return nil, web.Bad("只有网关产品可限定子产品")
	}
	slices.Sort(ids)
	if ids[0] <= 0 || slices.Contains(ids, p.ID) || len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return nil, web.Bad("子产品不能重复或指向自身")
	}
	return ids, nil
}

// Existing children must still be valid after changing the product or its type.
// A globally shared gateway may never expose a private product selection.
func checkChildProducts(tx *gorm.DB, p *model.Product) error {
	ids, err := allowedChildren(p)
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		var n int64
		q := tx.Model(&model.Product{}).Where("id IN ? AND node_type <> ?", ids, "gateway")
		if p.Shared {
			q = q.Where("shared = ?", true)
		} else {
			q = q.Where("(tenant_id = ? OR shared = ?)", p.TenantID, true)
		}
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if int(n) != len(ids) {
			return web.Bad("子产品不可用。共享网关只能选择共享产品，不能嵌套网关")
		}
	}
	if p.ID == 0 {
		return nil
	}
	parents := tx.Model(&model.Device{}).Select("id").Where("product_id = ?", p.ID)
	return checkExistingChildren(tx.Model(&model.Device{}).Where("gateway_id IN (?)", parents), p, ids)
}

func checkExistingChildren(q *gorm.DB, p *model.Product, ids []int64) error {
	if p.NodeType == "gateway" {
		if len(ids) == 0 {
			return nil
		}
		q = q.Where("product_id NOT IN ?", ids)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return web.Err(409, "还有 %d 台子设备不符合新的网关范围，请先移走", n)
	}
	return nil
}

// The parent row serializes concurrent assignments. The uplink lookup accepts
// both SubAddr and Code, so neither can collide with either of another child.
func (s *Service) checkGateway(c *web.Ctx, tx *gorm.DB, gateway int64, in []model.Device) error {
	var g model.Device
	if err := s.CRUD.Query(c, s.CRUD.Entity("device"), db.Lock(tx), true).Where("id = ?", gateway).Find(&g).Error; err != nil {
		return err
	}
	if g.ID == 0 {
		return web.ErrNotFound
	}
	if g.GatewayID != 0 {
		return web.Bad("所选网关本身是子设备，不能再挂设备")
	}
	var p model.Product
	if err := db.Lock(tx).Select("id,node_type,child_products").Where("id = ?", g.ProductID).Find(&p).Error; err != nil {
		return err
	}
	if p.NodeType != "gateway" {
		return web.Bad("请选择网关类型的设备")
	}
	ids, err := allowedChildren(&p)
	if err != nil {
		return err
	}
	var existing []model.Device
	if err := tx.Select("id,code,sub_addr").Where("gateway_id = ?", gateway).Find(&existing).Error; err != nil {
		return err
	}
	index := map[string]int64{}
	add := func(d model.Device) error {
		for _, addr := range []string{d.SubAddr, d.Code} {
			if addr == "" {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(addr))
			if id, ok := index[k]; ok && id != d.ID {
				return web.Err(409, "这个网关下已经有地址为 %s 的子设备", addr)
			}
			index[k] = d.ID
		}
		return nil
	}
	for _, d := range existing {
		_ = add(d)
	}
	for _, d := range in {
		if d.ID == g.ID {
			return web.Bad("网关不能挂在自己下面")
		}
		if len(ids) > 0 && !slices.Contains(ids, d.ProductID) {
			return web.Bad("设备 %s 的产品不在该网关允许的子产品中", d.Code)
		}
		if err := add(d); err != nil {
			return err
		}
	}
	return nil
}

// A reference inside a JSON list cannot be guarded by a SQL foreign key.
func checkReferencedChild(tx *gorm.DB, id int64) error {
	var products []model.Product
	if err := tx.Select("id,child_products").Where("node_type = ?", "gateway").Find(&products).Error; err != nil {
		return err
	}
	for _, p := range products {
		var ids []int64
		if err := p.ChildProducts.To(&ids); err != nil {
			return err
		}
		if slices.Contains(ids, id) {
			return web.Err(409, "该产品仍在网关子产品清单内，请先移除引用")
		}
	}
	return nil
}
