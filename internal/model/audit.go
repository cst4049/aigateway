package model

import "time"

type AuditLog struct {
	ID int64 `json:"id" gorm:"primaryKey;autoIncrement"`
	// ActorUserID is the platform account that performed the action.
	// ActorUsername and ActorDisplayName are denormalized copies so the entry
	// stays readable after the account is renamed or deleted.
	ActorUserID      *int64 `json:"actor_user_id,omitempty" gorm:"index"`
	ActorUsername    string `json:"actor_username" gorm:"size:64;index"`
	ActorDisplayName string `json:"actor_display_name" gorm:"size:64"`
	// ActorRole is the role the actor held for this action: the organization
	// role when the action was performed in an organization space, otherwise
	// the platform role.
	ActorRole string `json:"actor_role" gorm:"size:32"`
	// OrganizationID, OrganizationName and UnitID/UnitName describe the actor's
	// organization context: they are recorded only when the action was performed
	// inside an organization space, and stay empty for platform-level actions.
	// The name is a denormalized snapshot for the same reason as the actor
	// fields.
	OrganizationID   *int64 `json:"organization_id,omitempty" gorm:"index"`
	OrganizationName string `json:"organization_name" gorm:"size:64"`
	// UnitID is the acting member's department in that organization, and
	// UnitName snapshots its full path.
	UnitID   *int64 `json:"unit_id,omitempty" gorm:"index"`
	UnitName string `json:"unit_name" gorm:"size:255"`
	Action   string `json:"action" gorm:"size:64;not null;index"`
	// TargetType and TargetID predate the actor-focused log format. They stay
	// for existing rows but new entries do not need to populate them.
	TargetType string    `json:"target_type" gorm:"size:32"`
	TargetID   string    `json:"target_id" gorm:"size:64"`
	IP         string    `json:"ip" gorm:"size:64"`
	UserAgent  string    `json:"user_agent" gorm:"size:512"`
	Metadata   string    `json:"metadata,omitempty" gorm:"type:jsonb"`
	CreatedAt  time.Time `json:"created_at" gorm:"index"`
}

func (AuditLog) TableName() string {
	return "audit_logs"
}
