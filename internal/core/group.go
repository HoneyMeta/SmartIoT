package core

import (
	"time"

	"smartiot/internal/model"
)

type groupCache struct {
	ids map[int64]bool
	at  time.Time
}

// InGroup reports whether a device is in a group or below it. The answer may be a minute old.
func (c *Core) InGroup(dev, group int64) bool {
	if v, ok := c.groups.Load(group); ok && time.Since(v.(groupCache).at) < time.Minute {
		return v.(groupCache).ids[dev]
	}
	ids, err := c.GroupDevices(group)
	if err != nil {
		return false
	}
	x := groupCache{map[int64]bool{}, time.Now()}
	for _, id := range ids {
		x.ids[id] = true
	}
	c.groups.Store(group, x)
	return x.ids[dev]
}

// GroupTree lists a group and the groups below it.
func (c *Core) GroupTree(group int64) ([]int64, error) {
	all, todo := []int64{group}, []int64{group}
	for len(todo) > 0 && len(all) < 5000 {
		var next []int64
		if err := c.DB.Model(&model.DeviceGroup{}).Where("parent_id IN ?", todo).Pluck("id", &next).Error; err != nil {
			return nil, err
		}
		all, todo = append(all, next...), next
	}
	return all, nil
}

// GroupDevices lists the devices of a group and of the groups below it.
func (c *Core) GroupDevices(group int64) ([]int64, error) {
	all, err := c.GroupTree(group)
	if err != nil {
		return nil, err
	}
	var ids []int64
	err = c.DB.Model(&model.Device{}).Where("group_id IN ?", all).Order("id").Pluck("id", &ids).Error
	return ids, err
}

// ForgetGroups makes changed groups count right away.
func (c *Core) ForgetGroups() { c.groups.Clear() }
