package model

import "time"

// TrafficOrg stores the RPM/TPM override for one organization's tenant chain.
// A missing or disabled row means the tenant follows the global tenant default.
// Limit semantics are uniform across the platform: null inherits the limit
// above, zero blocks calls, and a positive value is the cap. Limits live in
// dedicated tables so future traffic-control fields can be added without
// growing the core organization and user tables.
type TrafficOrg struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64     `json:"org_id" gorm:"column:org_id;not null;uniqueIndex"`
	RPM            *int      `json:"rpm" gorm:""`
	TPM            *int      `json:"tpm" gorm:""`
	Enabled        bool      `json:"enabled" gorm:"not null;default:true"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (TrafficOrg) TableName() string {
	return "traffic_orgs"
}

// TrafficUser stores a user-scoped limit. OrganizationID zero identifies the
// platform personal-account limit; a positive OrganizationID identifies the
// member's limit inside that organization. A missing or disabled row inherits
// the limit above it; null inherits, zero blocks, positive caps.
type TrafficUser struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64     `json:"org_id" gorm:"column:org_id;not null;default:0;uniqueIndex:idx_traffic_users_org_user,priority:1"`
	UserID         int64     `json:"user_id" gorm:"not null;uniqueIndex:idx_traffic_users_org_user,priority:2;index"`
	RPM            *int      `json:"rpm" gorm:""`
	TPM            *int      `json:"tpm" gorm:""`
	Enabled        bool      `json:"enabled" gorm:"not null;default:true"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (TrafficUser) TableName() string {
	return "traffic_users"
}

// TrafficToken stores the limit for one API key. Null inherits the limit
// above, zero blocks calls, positive caps. OrganizationID zero means a
// personal key; a positive OrganizationID means a key created inside that
// organization. UserID records the key owner so the table can be queried by
// organization and member without joining api_tokens. TokenID is unique.
type TrafficToken struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64     `json:"org_id" gorm:"column:org_id;not null;default:0;index:idx_traffic_tokens_org_user,priority:1"`
	UserID         int64     `json:"user_id" gorm:"not null;index:idx_traffic_tokens_org_user,priority:2"`
	TokenID        int64     `json:"token_id" gorm:"not null;uniqueIndex"`
	RPM            *int      `json:"rpm" gorm:""`
	TPM            *int      `json:"tpm" gorm:""`
	Enabled        bool      `json:"enabled" gorm:"not null;default:true"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (TrafficToken) TableName() string {
	return "traffic_tokens"
}
