package model

import "time"

const (
	AlertScopeUser = "user"
	AlertScopeOrg  = "org"

	AlertMetricBalance     = "balance"
	AlertMetricMemberQuota = "member_quota"
	AlertMetricOrgBalance  = "org_balance"
)

// AlertRule stores a threshold configured by one user. The rule is armed while
// the watched value is at or above the threshold; when the value drops below
// the threshold one alert is created and the rule stays quiet until the value
// recovers, so a low balance does not create an alert on every request.
type AlertRule struct {
	ID int64 `json:"id" gorm:"primaryKey;autoIncrement"`
	// Scope is "user" for a personal wallet or allowance rule and "org" for an
	// organization balance rule. OwnerID is the user for user rules and the
	// organization for organization rules.
	Scope           string    `json:"scope" gorm:"size:8;not null;uniqueIndex:idx_alert_rule_target,priority:1"`
	OwnerID         int64     `json:"owner_id" gorm:"not null;uniqueIndex:idx_alert_rule_target,priority:2"`
	OrganizationID  int64     `json:"organization_id" gorm:"not null;default:0;uniqueIndex:idx_alert_rule_target,priority:3"`
	Metric          string    `json:"metric" gorm:"size:24;not null;uniqueIndex:idx_alert_rule_target,priority:4"`
	ThresholdMicros int64     `json:"threshold_micros" gorm:"not null;default:0"`
	Enabled         bool      `json:"enabled" gorm:"not null;default:true"`
	Armed           bool      `json:"-" gorm:"not null;default:true"`
	CreatedBy       int64     `json:"created_by" gorm:"not null;default:0"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (AlertRule) TableName() string {
	return "alert_rules"
}

// Alert is one threshold notification delivered to one recipient. Organization
// balance alerts fan out to every active owner and admin of the organization.
type Alert struct {
	ID               int64      `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID           int64      `json:"user_id" gorm:"not null;index"`
	RuleID           int64      `json:"rule_id" gorm:"not null;index"`
	Metric           string     `json:"metric" gorm:"size:24;not null"`
	OrganizationID   int64      `json:"organization_id" gorm:"not null;default:0"`
	OrganizationName string     `json:"organization_name" gorm:"size:128;not null;default:''"`
	ThresholdMicros  int64      `json:"threshold_micros" gorm:"not null;default:0"`
	ValueMicros      int64      `json:"value_micros" gorm:"not null;default:0"`
	ReadAt           *time.Time `json:"-" gorm:"index"`
	CreatedAt        time.Time  `json:"created_at" gorm:"index"`
}

func (Alert) TableName() string {
	return "alerts"
}

const (
	SystemAlertMetricChannelSuccessRate = "channel_success_rate"
	SystemAlertMetricChannelLatency     = "channel_latency"
	SystemAlertMetricDiskUsage          = "disk_usage"
	SystemAlertMetricMemoryUsage        = "memory_usage"
)

// SystemAlert records one platform-health threshold crossing evaluated by the
// server, such as a channel whose probe success rate fell below the configured
// percentage or disk usage above the configured limit. An alert is created
// once when the condition starts and stays open until the condition recovers,
// which stamps ResolvedAt; the page shows open alerts as active.
type SystemAlert struct {
	ID int64 `json:"id" gorm:"primaryKey;autoIncrement"`
	// Metric is one of the SystemAlertMetric* constants. ChannelID is the
	// channel for channel metrics and 0 for host metrics; ChannelName is the
	// display name captured when the alert fired.
	Metric         string     `json:"metric" gorm:"size:32;not null;index"`
	ChannelID      int64      `json:"channel_id" gorm:"not null;default:0;index"`
	ChannelName    string     `json:"channel_name" gorm:"size:255;not null;default:''"`
	ThresholdValue float64    `json:"threshold_value" gorm:"not null;default:0"`
	Value          float64    `json:"value" gorm:"not null;default:0"`
	ResolvedAt     *time.Time `json:"resolved_at" gorm:"index"`
	CreatedAt      time.Time  `json:"created_at" gorm:"index"`
}

func (SystemAlert) TableName() string {
	return "system_alerts"
}
