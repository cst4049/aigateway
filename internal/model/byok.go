package model

import "time"

const (
	// BYOKStrategyPriority is the default strategy: relays with the highest
	// priority number are tried first and weight breaks ties.
	BYOKStrategyPriority = ModelRoutingPriority
	// BYOKStrategyWeight picks relays in proportion to their configured weights.
	BYOKStrategyWeight = ModelRoutingWeight
	// BYOKStrategyRoundRobin rotates between relays in name order.
	BYOKStrategyRoundRobin = ModelRoutingRoundRobin
	// BYOKStrategyStability prefers the relay with the best recent success rate.
	BYOKStrategyStability = ModelRoutingStability
	// BYOKStrategyWeighted is accepted as an alias for weight.
	BYOKStrategyWeighted = "weighted"
)

// IsBYOKStrategy reports whether a scheduling strategy is supported.
func IsBYOKStrategy(strategy string) bool {
	switch strategy {
	case BYOKStrategyPriority, BYOKStrategyWeight, BYOKStrategyRoundRobin, BYOKStrategyStability, BYOKStrategyWeighted:
		return true
	default:
		return false
	}
}

// BYOKRoute is one personal BYOK upstream relay (name, provider, base URL,
// credential and enabled state). Its models live in BYOKModel rows.
type BYOKRoute struct {
	ID              int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID          int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_route_user_name,priority:1"`
	Name            string    `json:"name" gorm:"size:128;not null"`
	NameKey         string    `json:"-" gorm:"size:128;not null;uniqueIndex:idx_byok_route_user_name,priority:2"`
	Provider        string    `json:"provider" gorm:"size:32;not null"`
	Protocol        string    `json:"protocol" gorm:"size:16;not null;default:'openai'"`
	BaseURL         string    `json:"base_url" gorm:"size:500;not null"`
	APIKeyEncrypted string    `json:"-" gorm:"type:text;not null"`
	APIKeySuffix    string    `json:"api_key_suffix" gorm:"size:8;not null;default:''"`
	Enabled         bool      `json:"enabled" gorm:"not null;default:true"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (BYOKRoute) TableName() string {
	return "byok_routes"
}

// BYOKModel lists one custom model served by a BYOK relay. FallbackModelID is
// the platform model used when every BYOK route fails or none is available.
// RPM and TPM limit only calls served by this BYOK relay/model; zero means
// unlimited and platform traffic control does not throttle BYOK calls.
// BillingMode, prices and Currency describe the reference cost recorded in
// call logs; BYOK calls never debit the platform balance.
type BYOKModel struct {
	ID              int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID          int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_model_route_name,priority:1"`
	BYOKID          int64     `json:"byok_id" gorm:"column:byok_id;not null;index;uniqueIndex:idx_byok_model_route_name,priority:2"`
	ModelName       string    `json:"model_name" gorm:"size:128;not null"`
	ModelKey        string    `json:"-" gorm:"size:128;not null;uniqueIndex:idx_byok_model_route_name,priority:3"`
	FallbackModelID int64     `json:"fallback_model_id" gorm:"not null;default:0"`
	RPM             int       `json:"rpm" gorm:"not null;default:0"`
	TPM             int       `json:"tpm" gorm:"not null;default:0"`
	BillingMode     string    `json:"billing_mode" gorm:"size:16;not null;default:'token'"`
	InputPrice      float64   `json:"input_price" gorm:"not null;default:0"`
	OutputPrice     float64   `json:"output_price" gorm:"not null;default:0"`
	UnitPrice       float64   `json:"unit_price" gorm:"not null;default:0"`
	Currency        string    `json:"currency" gorm:"size:8;not null;default:'CNY'"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (BYOKModel) TableName() string {
	return "byok_models"
}

// BYOKSetting is the personal user's single BYOK scheduling record. It selects
// how selected relays are ordered, whether BYOK routing is active at all, and
// whether unavailable BYOK calls fall back to the mapped platform model. All
// unavailable calls fall back to the platform by default.
type BYOKSetting struct {
	UserID             int64     `json:"user_id" gorm:"primaryKey;autoIncrement:false"`
	Strategy           string    `json:"strategy" gorm:"size:16;not null;default:'priority'"`
	Enabled            bool      `json:"enabled" gorm:"not null;default:true"`
	FallbackToPlatform bool      `json:"fallback_to_platform" gorm:"not null;default:true"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (BYOKSetting) TableName() string {
	return "byok_settings"
}

// BYOKSettingTarget is one relay selected by a user's BYOK scheduling record.
// Lower Priority is tried first and Weight selects between relays for the
// weighted strategy, mirroring smart route targets.
type BYOKSettingTarget struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    int64     `json:"user_id" gorm:"not null;index;uniqueIndex:idx_byok_setting_target,priority:1"`
	BYOKID    int64     `json:"byok_id" gorm:"column:byok_id;not null;index;uniqueIndex:idx_byok_setting_target,priority:2"`
	Priority  int       `json:"priority" gorm:"not null;default:0"`
	Weight    int       `json:"weight" gorm:"not null;default:100"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (BYOKSettingTarget) TableName() string {
	return "byok_setting_targets"
}

// BYOKMapping is retained for migrating the previous schema's user-level
// fallback map into BYOKModel.FallbackModelID; new code does not write it.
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
