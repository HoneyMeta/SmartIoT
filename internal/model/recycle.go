package model

import "gorm.io/gorm"

// Recycle stays on the original row so the identity and tenant survive recovery.
// No second copy of a device configuration, script or credential is created.
type Recycle struct {
	RetiredAt   gorm.DeletedAt `gorm:"index" json:"-"`
	RetiredBy   string         `gorm:"size:64" json:"-"`
	FormerCode  string         `gorm:"size:64;index" json:"-"`
	WasReused   bool           `gorm:"not null;default:false" json:"-"`
	FormerLinks JSON           `json:"-"`
}

type RetiredTime = gorm.DeletedAt

func (b *Recycle) Bin() *Recycle { return b }

// A newly registered code permanently invalidates older entries, including if
// it is provisioned automatically, transferred or subsequently purged.
func (d *Device) AfterCreate(tx *gorm.DB) error {
	if d.Code == "" || d.RetiredAt.Valid {
		return nil
	}
	return markReused(tx, &Device{}, d.Code)
}
func (p *Product) AfterCreate(tx *gorm.DB) error {
	if p.Key == "" || p.RetiredAt.Valid {
		return nil
	}
	return markReused(tx, &Product{}, p.Key)
}

func markReused(tx *gorm.DB, m any, code string) error {
	return tx.Unscoped().Model(m).Where("former_code = ? AND retired_at IS NOT NULL AND was_reused = ?", code, false).UpdateColumn("was_reused", true).Error
}

// Keep a durable cleanup request if the time series server is unavailable.
type HistoryRemoval struct {
	DeviceID int64 `gorm:"primaryKey;autoIncrement:false"`
}

func (HistoryRemoval) TableName() string { return "iot_history_removal" }
