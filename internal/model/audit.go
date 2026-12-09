package model

import "time"

type AuditLog struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	ActorUserID    *int64    `json:"actor_user_id,omitempty" gorm:"index"`
	ActorUsername  string    `json:"actor_username" gorm:"size:64;index"`
	OrganizationID *int64    `json:"organization_id,omitempty" gorm:"index"`
	Action         string    `json:"action" gorm:"size:64;not null;index"`
	TargetType     string    `json:"target_type" gorm:"size:32"`
	TargetID       string    `json:"target_id" gorm:"size:64"`
	IP             string    `json:"ip" gorm:"size:64"`
	UserAgent      string    `json:"user_agent" gorm:"size:512"`
	Metadata       string    `json:"metadata,omitempty" gorm:"type:jsonb"`
	CreatedAt      time.Time `json:"created_at" gorm:"index"`
}

func (AuditLog) TableName() string {
	return "audit_logs"
}
