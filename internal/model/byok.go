package model

import "time"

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
