package rule

import (
	"gorm.io/gorm"
	"smartiot/internal/web"
)

// A device override replaces the rule's ordinary recipients. Escalation has a
// separate recipient list. Empty overrides never turn into tenant broadcasts.
func (r *alertRule) compileRecipients() error {
	if r.RepeatLimit < 0 || r.RepeatLimit > 10000 || r.RepeatS < 0 || r.UpgradeS < 0 {
		return web.Bad("请检查提醒间隔和重复次数")
	}
	if r.OpenLimit < 0 || r.OpenLimit > 1000000 {
		return web.Bad("未处理告警阈值应在 0 到 1000000 之间")
	}
	var routes []struct {
		DeviceID int64   `json:"deviceId"`
		Users    []int64 `json:"users"`
	}
	if err := r.DeviceUsers.To(&routes); err != nil || len(routes) > 500 {
		return web.Bad("设备通知人格式有误，每条规则最多指定 500 台")
	}
	r.recipients = make(map[int64][]int64, len(routes))
	all := map[int64]bool{}
	for _, v := range routes {
		if v.DeviceID <= 0 || len(v.Users) == 0 || r.only != nil && !r.only[v.DeviceID] || r.recipients[v.DeviceID] != nil {
			return web.Bad("请为规则范围内的设备指定通知人，设备不能重复")
		}
		seen := map[int64]bool{}
		for _, id := range v.Users {
			if id <= 0 || seen[id] {
				return web.Bad("请检查设备通知人是否重复或无效")
			}
			seen[id], all[id] = true, true
		}
		r.recipients[v.DeviceID] = v.Users
	}
	if len(all) > 500 {
		return web.Bad("每条规则最多指定 500 位设备通知人")
	}
	return nil
}

// Nested references are not covered by the ordinary refs widget checks.
func (s *Service) checkRecipients(c *web.Ctx, tx *gorm.DB, r *alertRule) error {
	if len(r.recipients) == 0 {
		return nil
	}
	devices := make([]int64, 0, len(r.recipients))
	var users []int64
	seen := map[int64]bool{}
	for d, ids := range r.recipients {
		devices = append(devices, d)
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				users = append(users, id)
			}
		}
	}
	for _, ref := range []struct {
		kind string
		ids  []int64
	}{{"device", devices}, {"user", users}} {
		q := s.CRUD.Query(c, s.CRUD.Entity(ref.kind), tx, true).Where("id IN ?", ref.ids)
		if ref.kind == "device" {
			q = q.Where("product_id = ?", r.ProductID)
		} else {
			q = q.Where("enabled = ?", true)
		}
		var n int64
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if int(n) != len(ref.ids) {
			return web.Bad("设备或通知人不在可用范围内")
		}
	}
	return nil
}
