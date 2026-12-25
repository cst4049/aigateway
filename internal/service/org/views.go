package org

import "time"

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
	// My daily and monthly quotas in this organization, so the member view can
	// show what is assigned to the caller without exposing other members'
	// allocations.
	DailyQuotaMicros   *int64    `json:"daily_quota_micros"`
	DailyUsedMicros    int64     `json:"daily_used_micros"`
	MonthlyQuotaMicros *int64    `json:"monthly_quota_micros"`
	MonthlyUsedMicros  int64     `json:"monthly_used_micros"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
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
