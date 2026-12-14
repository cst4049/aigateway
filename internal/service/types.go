package service

import "time"

type RequestMeta struct {
	IP        string
	UserAgent string
}

type MembershipView struct {
	OrganizationID int64     `json:"organization_id"`
	Name           string    `json:"name"`
	Role           string    `json:"role"`
	Status         string    `json:"status"`
	UnitID         *int64    `json:"unit_id,omitempty"`
	JoinedAt       time.Time `json:"joined_at"`
}

type SessionView struct {
	ID         string    `json:"id"`
	Current    bool      `json:"current"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type OrgView struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	OwnerUserID int64  `json:"owner_user_id"`
	MyRole      string `json:"my_role"`
	MyUnitID    *int64 `json:"my_unit_id,omitempty"`
	MyUnitCode  string `json:"my_unit_code,omitempty"`
	MyUnitName  string `json:"my_unit_name,omitempty"`
	// UnitAdminManageSubtree reports the organization-wide setting that decides
	// whether a department administrator sees its whole subtree or only its
	// direct members.
	UnitAdminManageSubtree bool  `json:"unit_admin_manage_subtree"`
	MemberCount            int64 `json:"member_count"`
	UnitCount              int64 `json:"unit_count"`
	// My allowance in this organization, so the member view can show what is
	// assigned to the caller without exposing other members' allocations.
	QuotaMicros     int64     `json:"quota_micros"`
	UsedMicros      int64     `json:"used_micros"`
	RemainingMicros int64     `json:"remaining_micros"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type OrgMemberView struct {
	UserID      int64     `json:"user_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	Email       *string   `json:"email,omitempty"`
	Role        string    `json:"role"`
	UnitID      *int64    `json:"unit_id,omitempty"`
	UnitCode    string    `json:"unit_code,omitempty"`
	UnitName    string    `json:"unit_name,omitempty"`
	Status      string    `json:"status"`
	JoinedAt    time.Time `json:"joined_at"`
	InvitedBy   *int64    `json:"invited_by,omitempty"`
}

type UnitView struct {
	ID        int64     `json:"id"`
	ParentID  int64     `json:"parent_id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Depth     int       `json:"depth"`
	CreatedAt time.Time `json:"created_at"`
}

type InviteView struct {
	ID         int64     `json:"id"`
	CodePrefix string    `json:"code_prefix"`
	UnitID     *int64    `json:"unit_id,omitempty"`
	MaxUses    int       `json:"max_uses"`
	UsedCount  int       `json:"used_count"`
	ExpiresAt  time.Time `json:"expires_at"`
	Status     string    `json:"status"`
	CreatedBy  int64     `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
}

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
	ID             int64     `json:"id"`
	ActorUserID    *int64    `json:"actor_user_id,omitempty"`
	ActorUsername  string    `json:"actor_username,omitempty"`
	OrganizationID *int64    `json:"organization_id,omitempty"`
	Action         string    `json:"action"`
	TargetType     string    `json:"target_type"`
	TargetID       string    `json:"target_id"`
	IP             string    `json:"ip"`
	UserAgent      string    `json:"user_agent"`
	Metadata       string    `json:"metadata,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}
