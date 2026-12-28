package iot

import (
	"context"
	"errors"
	"smartiot/internal/model"
)

// Drop history only after permanent deletion commits. A failed or interrupted drop is safe to repeat.
func (s *Service) removeHistory(ctx context.Context) error {
	q := s.Core.DB.WithContext(ctx)
	var list []model.HistoryRemoval
	if err := q.Order("device_id").Limit(100).Find(&list).Error; err != nil {
		return err
	}
	var result error
	for _, x := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.Core.TS.DropDevice(x.DeviceID); err != nil {
			result = errors.Join(result, err)
			continue
		}
		if err := q.Delete(&x).Error; err != nil {
			return err
		}
	}
	return result
}
