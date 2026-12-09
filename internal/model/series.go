package model

import "time"

// ModelSeries groups catalog models for display, for example "DeepSeek",
// "GLM" or "GPT". It is a platform-level label only; routing and billing still
// follow each model's channel and prices.
type ModelSeries struct {
	ID          int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	Name        string    `json:"name" gorm:"size:64;not null"`
	NameKey     string    `json:"-" gorm:"size:64;not null;uniqueIndex"`
	Description string    `json:"description" gorm:"size:200"`
	SortOrder   int       `json:"sort_order" gorm:"not null;default:0"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (ModelSeries) TableName() string {
	return "model_series"
}

// SystemSetting stores an administrator-editable global setting. Values are
// kept as text and validated by the settings service on write.
type SystemSetting struct {
	Key       string    `json:"key" gorm:"primaryKey;size:64"`
	Value     string    `json:"value" gorm:"type:text;not null"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (SystemSetting) TableName() string {
	return "system_settings"
}
