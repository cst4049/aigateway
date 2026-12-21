package model

import "time"

const (
	// BYOKFallbackOnly keeps a BYOK model strictly on the user's own relays.
	BYOKFallbackOnly = "byok_only"
	// BYOKFallbackPlatform allows a failed BYOK call to use the mapped
	// platform model and settle it through normal platform billing.
	BYOKFallbackPlatform = "platform_fallback"
)

// IsBYOKFallbackMode reports whether a user's fallback policy is supported.
func IsBYOKFallbackMode(mode string) bool {
	switch mode {
	case BYOKFallbackOnly, BYOKFallbackPlatform:
		return true
	default:
		return false
	}
}

// BYOKRoute is a personal upstream relay configured by a regular user. It
// carries its own credential so requests to models listed in BYOKModel go
// directly to the user's provider account and are not billed by the platform.
type BYOKRoute struct {
	ID              int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID          int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_route_user_name,priority:1"`
	Name            string    `json:"name" gorm:"size:64;not null"`
	NameKey         string    `json:"-" gorm:"size:64;not null;uniqueIndex:idx_byok_route_user_name,priority:2"`
	Provider        string    `json:"provider" gorm:"size:32;not null"`
	Protocol        string    `json:"protocol" gorm:"size:16;not null;default:'openai'"`
	BaseURL         string    `json:"base_url" gorm:"size:500;not null"`
	APIKeyEncrypted string    `json:"-" gorm:"type:text;not null"`
	APIKeySuffix    string    `json:"api_key_suffix" gorm:"size:8;not null;default:''"`
	Enabled         bool      `json:"enabled" gorm:"not null;default:true"`
	Priority        int       `json:"priority" gorm:"not null;default:100"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (BYOKRoute) TableName() string {
	return "byok_routes"
}

// BYOKModel lists one model name served by a personal BYOK relay. The same
// model may appear on several relays; relay priority decides which is tried
// first.
type BYOKModel struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_model_route_name,priority:1"`
	BYOKID    int64     `json:"byok_id" gorm:"column:byok_id;not null;index;uniqueIndex:idx_byok_model_route_name,priority:2"`
	ModelName string    `json:"model_name" gorm:"size:128;not null"`
	ModelKey  string    `json:"-" gorm:"size:128;not null;uniqueIndex:idx_byok_model_route_name,priority:3"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (BYOKModel) TableName() string {
	return "byok_models"
}

// BYOKSetting stores a personal user's fallback policy. A missing row means
// BYOKFallbackOnly.
type BYOKSetting struct {
	UserID       int64     `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	FallbackMode string    `json:"fallback_mode" gorm:"size:24;not null"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (BYOKSetting) TableName() string {
	return "byok_settings"
}

// BYOKMapping maps a personal BYOK model name to a platform model used only
// when the user allows platform fallback. The mapping is user-level so several
// relays serving the same custom model share one fallback target.
type BYOKMapping struct {
	ID              int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID          int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_mapping_user_model,priority:1"`
	ModelName       string    `json:"model_name" gorm:"size:128;not null"`
	ModelKey        string    `json:"-" gorm:"size:128;not null;uniqueIndex:idx_byok_mapping_user_model,priority:2"`
	FallbackModelID int64     `json:"fallback_model_id" gorm:"not null"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (BYOKMapping) TableName() string {
	return "byok_mappings"
}
