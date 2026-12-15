package service

import (
	"time"

	"org-portal/internal/service/auth"
	"org-portal/internal/service/org"
)

// Views shared with the HTTP layer. Organization and session shapes live with
// the domain that builds them; the platform-wide admin shapes are defined here
// because several root services fill them in.
type (
	SessionView   = auth.SessionView
	OrgView       = org.OrgView
	OrgMemberView = org.OrgMemberView
	UnitView      = org.UnitView
	InviteView    = org.InviteView
)

type ApplicationView struct {
	ID              int64      `json:"id"`
	ApplicantUserID int64      `json:"applicant_user_id"`
	ApplicantName   string     `json:"applicant_name,omitempty"`
	ProposedName    string     `json:"proposed_name"`
	Description     string     `json:"description"`
	Status          string     `json:"status"`
	ReviewerID      *int64     `json:"reviewer_id,omitempty"`
	ReviewNote      string     `json:"review_note,omitempty"`
	OrganizationID  *int64     `json:"organization_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
}

type AdminUserView struct {
	ID                 int64      `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"display_name"`
	Email              *string    `json:"email,omitempty"`
	Role               string     `json:"role"`
	Status             int        `json:"status"`
	MustChangePassword bool       `json:"must_change_password"`
	OrganizationCount  int64      `json:"organization_count"`
	BalanceMicros      int64      `json:"balance_micros"`
	CreatedAt          time.Time  `json:"created_at"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
}

type AdminOrgView struct {
	OrgView
	BalanceMicros int64  `json:"balance_micros"`
	CreatedBy     int64  `json:"created_by"`
	OwnerName     string `json:"owner_name"`
	OwnerUsername string `json:"owner_username"`
}

type AuditView struct {
	ID               int64     `json:"id"`
	ActorUserID      *int64    `json:"actor_user_id,omitempty"`
	ActorUsername    string    `json:"actor_username,omitempty"`
	ActorDisplayName string    `json:"actor_display_name,omitempty"`
	ActorRole        string    `json:"actor_role,omitempty"`
	OrganizationID   *int64    `json:"organization_id,omitempty"`
	OrganizationName string    `json:"organization_name,omitempty"`
	UnitID           *int64    `json:"unit_id,omitempty"`
	UnitName         string    `json:"unit_name,omitempty"`
	Action           string    `json:"action"`
	IP               string    `json:"ip"`
	UserAgent        string    `json:"user_agent"`
	Metadata         string    `json:"metadata,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}
