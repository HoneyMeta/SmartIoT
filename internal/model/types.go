// Package model holds every table. The `ui` struct tag carries the field metadata that the generic API and the web pages use.
package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// JSON is a raw JSON document stored as long text, so it works on every supported database.
type JSON json.RawMessage

func (j JSON) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

func (j *JSON) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append(JSON(nil), x...)
	case string:
		*j = JSON(x)
	default:
		return errors.New("unsupported JSON column value")
	}
	return nil
}

func (j JSON) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return j, nil
}

func (j *JSON) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*j = nil
		return nil
	}
	*j = append(JSON(nil), b...)
	return nil
}

// To decodes the document into v; an empty document leaves v untouched.
func (j JSON) To(v any) error {
	if len(j) == 0 {
		return nil
	}
	return json.Unmarshal(j, v)
}

// ToJSON encodes v. Values that cannot be encoded give an empty document.
func ToJSON(v any) JSON {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return nil
	}
	return b
}

func (JSON) GormDataType() string                          { return "text" }
func (JSON) GormDBDataType(*gorm.DB, *schema.Field) string { return "text" }

// Text is a long string.
type Text string

func (t Text) Value() (driver.Value, error) { return string(t), nil }

func (t *Text) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*t = ""
	case []byte:
		*t = Text(x)
	case string:
		*t = Text(x)
	default:
		return errors.New("unsupported text column value")
	}
	return nil
}

func (Text) GormDataType() string                          { return "text" }
func (Text) GormDBDataType(*gorm.DB, *schema.Field) string { return "text" }

// Base is embedded in every business table.
type Base struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"index;not null;default:0" json:"tenantId"`
	DeptID    int64     `gorm:"index;not null;default:0" json:"deptId"`
	CreatedBy string    `gorm:"size:64" json:"createdBy"`
	UpdatedBy string    `gorm:"size:64" json:"updatedBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (b *Base) GetBase() *Base { return b }

// Row is any table that embeds Base.
type Row interface{ GetBase() *Base }
