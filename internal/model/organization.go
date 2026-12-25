package model

import (
	"math"
	"time"
)

// QuotaDayLayout and QuotaMonthLayout format the period labels stored next to
// the member usage counters. A counter whose label no longer matches the
// current period belongs to a finished day or month and reads as zero.
const (
	QuotaDayLayout   = "2006-01-02"
	QuotaMonthLayout = "2006-01"
)

const (
	OrgStatusActive    = "active"
	OrgStatusSuspended = "suspended"
	OrgStatusArchived  = "archived"

	OrgRoleOwner     = "owner"
	OrgRoleAdmin     = "admin"
	OrgRoleUnitAdmin = "unit_admin"
	OrgRoleMember    = "member"

	MemberStatusActive  = "active"
	MemberStatusRemoved = "removed"

	InviteStatusActive  = "active"
	InviteStatusRevoked = "revoked"

	ApplicationStatusPending  = "pending"
	ApplicationStatusApproved = "approved"
	ApplicationStatusRejected = "rejected"
	ApplicationStatusCanceled = "cancelled"
)

type Organization struct {
	ID          int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	Name        string `json:"name" gorm:"size:64;not null"`
	NameKey     string `json:"-" gorm:"size:64;uniqueIndex;not null"`
	Description string `json:"description" gorm:"size:500"`
	Status      string `json:"status" gorm:"size:16;not null;default:'active'"`
	// BalanceMicros is the money in the organization wallet, in millionths of
	// a CNY. It always shows the total funded amount minus what members have
	// actually consumed. Assigning a member allowance moves no money.
	BalanceMicros int64 `json:"balance_micros" gorm:"not null;default:0"`
	// UnitAdminManageSubtree controls whether a department administrator can
	// read the department and all of its descendants (true) or only the direct
	// members of its own department (false).
	UnitAdminManageSubtree bool `json:"unit_admin_manage_subtree" gorm:"not null;default:false"`
	// NextUnitRootSeq allocates top-level department codes. Codes are immutable
	// and never reused, so the counter only grows.
	NextUnitRootSeq int       `json:"-" gorm:"not null;default:0"`
	OwnerUserID     int64     `json:"owner_user_id" gorm:"index;not null"`
	CreatedBy       int64     `json:"created_by" gorm:"index;not null"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (Organization) TableName() string {
	return "organizations"
}

type OrganizationMember struct {
	ID             int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64  `json:"organization_id" gorm:"not null;uniqueIndex:idx_org_member,priority:1"`
	UserID         int64  `json:"user_id" gorm:"not null;index;uniqueIndex:idx_org_member,priority:2"`
	Role           string `json:"role" gorm:"size:16;not null;default:'member'"`
	UnitID         *int64 `json:"unit_id,omitempty" gorm:"index"`
	Status         string `json:"status" gorm:"size:16;not null;default:'active';index"`
	// DailyQuotaMicros caps what the member can spend per calendar day, in
	// millionths of a CNY. It bounds damage from a stolen key instead of only
	// being noticed at the end of the month. Zero means no daily allowance
	// (calls are blocked); nil means unlimited. New members default to zero,
	// so they have no allowance until an administrator assigns one.
	DailyQuotaMicros *int64 `json:"daily_quota_micros" gorm:"default:0"`
	// MonthlyQuotaMicros caps what the member can spend per calendar month.
	// Zero means no monthly allowance (calls are blocked); nil means
	// unlimited. New members default to zero as well.
	MonthlyQuotaMicros *int64 `json:"monthly_quota_micros" gorm:"default:0"`
	// DailyUsedMicros is what the member consumed on the day named by
	// DailyUsedDate. Settlement refuses to take more than the unused daily
	// quota, so the counter never exceeds it.
	DailyUsedMicros int64 `json:"daily_used_micros" gorm:"not null;default:0"`
	// MonthlyUsedMicros is what the member consumed in the month named by
	// MonthlyUsedMonth.
	MonthlyUsedMicros int64 `json:"monthly_used_micros" gorm:"not null;default:0"`
	// DailyUsedDate is the calendar day (QuotaDayLayout) the daily counter
	// belongs to. A stale label means the counter already rolled over.
	DailyUsedDate string `json:"-" gorm:"size:10;not null;default:''"`
	// MonthlyUsedMonth is the calendar month (QuotaMonthLayout) the monthly
	// counter belongs to.
	MonthlyUsedMonth string    `json:"-" gorm:"size:7;not null;default:''"`
	QuotaNote        string    `json:"quota_note" gorm:"size:200"`
	InvitedBy        *int64    `json:"invited_by,omitempty"`
	JoinedAt         time.Time `json:"joined_at"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (OrganizationMember) TableName() string {
	return "organization_members"
}

// HasAllowance reports whether the member may spend the organization wallet at
// all. Quotas default to zero, which means no allowance; an administrator must
// assign one. Nil means unlimited on that dimension, while an explicit zero on
// either dimension blocks the member.
func (m *OrganizationMember) HasAllowance() bool {
	if m == nil {
		return false
	}
	if m.DailyQuotaMicros != nil && *m.DailyQuotaMicros == 0 {
		return false
	}
	if m.MonthlyQuotaMicros != nil && *m.MonthlyQuotaMicros == 0 {
		return false
	}
	return true
}

// EffectiveDailyUsed is the daily consumption that still counts now: a counter
// stamped with an earlier day already rolled over and reads as zero.
func (m *OrganizationMember) EffectiveDailyUsed(now time.Time) int64 {
	if m == nil || m.DailyUsedDate != now.Format(QuotaDayLayout) {
		return 0
	}
	return m.DailyUsedMicros
}

// EffectiveMonthlyUsed is the monthly consumption that still counts now.
func (m *OrganizationMember) EffectiveMonthlyUsed(now time.Time) int64 {
	if m == nil || m.MonthlyUsedMonth != now.Format(QuotaMonthLayout) {
		return 0
	}
	return m.MonthlyUsedMicros
}

// DailyRemainingMicros is how much of the daily quota the member can still
// spend today. An unconfigured (nil) quota is unlimited and reads as
// MaxInt64; an explicit zero means no allowance.
func (m *OrganizationMember) DailyRemainingMicros(now time.Time) int64 {
	if m == nil {
		return 0
	}
	if m.DailyQuotaMicros == nil {
		return math.MaxInt64
	}
	return max(*m.DailyQuotaMicros-m.EffectiveDailyUsed(now), 0)
}

// MonthlyRemainingMicros is how much of the monthly quota the member can still
// spend this month. An unconfigured (nil) quota is unlimited.
func (m *OrganizationMember) MonthlyRemainingMicros(now time.Time) int64 {
	if m == nil {
		return 0
	}
	if m.MonthlyQuotaMicros == nil {
		return math.MaxInt64
	}
	return max(*m.MonthlyQuotaMicros-m.EffectiveMonthlyUsed(now), 0)
}

type OrganizationUnit struct {
	ID             int64 `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64 `json:"organization_id" gorm:"not null;uniqueIndex:idx_org_unit_name,priority:1"`
	ParentID       int64 `json:"parent_id" gorm:"not null;default:0;uniqueIndex:idx_org_unit_name,priority:2"`
	// Code is the hierarchical department identifier. Two Base36 characters per
	// level make the prefix encode ancestry, so usage can be aggregated at any
	// level with a prefix match. (organization_id, code) is unique.
	Code string `json:"code" gorm:"size:16;not null;default:''"`
	// NextChildSeq allocates child department codes under this department.
	NextChildSeq int       `json:"-" gorm:"not null;default:0"`
	Name         string    `json:"name" gorm:"size:64;not null"`
	NameKey      string    `json:"-" gorm:"size:64;not null;uniqueIndex:idx_org_unit_name,priority:3"`
	Path         string    `json:"path" gorm:"size:255;not null"`
	Depth        int       `json:"depth" gorm:"not null;default:0"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (OrganizationUnit) TableName() string {
	return "organization_units"
}

type OrganizationInvite struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64     `json:"organization_id" gorm:"not null;index"`
	CodeHash       string    `json:"-" gorm:"size:64;uniqueIndex;not null"`
	CodePrefix     string    `json:"code_prefix" gorm:"size:16;not null"`
	CreatedBy      int64     `json:"created_by" gorm:"not null"`
	UnitID         *int64    `json:"unit_id,omitempty"`
	MaxUses        int       `json:"max_uses" gorm:"not null;default:1"`
	UsedCount      int       `json:"used_count" gorm:"not null;default:0"`
	ExpiresAt      time.Time `json:"expires_at"`
	Status         string    `json:"status" gorm:"size:16;not null;default:'active'"`
	CreatedAt      time.Time `json:"created_at"`
}

func (OrganizationInvite) TableName() string {
	return "organization_invites"
}

type OrganizationApplication struct {
	ID              int64      `json:"id" gorm:"primaryKey;autoIncrement"`
	ApplicantUserID int64      `json:"applicant_user_id" gorm:"not null;index"`
	ProposedName    string     `json:"proposed_name" gorm:"size:64;not null"`
	ProposedNameKey string     `json:"-" gorm:"size:64;not null"`
	Description     string     `json:"description" gorm:"size:500"`
	Status          string     `json:"status" gorm:"size:16;not null;default:'pending';index"`
	ReviewerID      *int64     `json:"reviewer_id,omitempty"`
	ReviewNote      string     `json:"review_note" gorm:"size:500"`
	OrganizationID  *int64     `json:"organization_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
}

func (OrganizationApplication) TableName() string {
	return "organization_applications"
}

func OrgRoleRank(role string) int {
	switch role {
	case OrgRoleOwner:
		return 4
	case OrgRoleAdmin:
		return 3
	case OrgRoleUnitAdmin:
		return 2
	case OrgRoleMember:
		return 1
	default:
		return 0
	}
}

// IsOrgManager reports whether a role manages the whole organization. A
// department administrator is intentionally not a manager: it only reads its
// own department.
func IsOrgManager(role string) bool {
	return role == OrgRoleOwner || role == OrgRoleAdmin
}

// ValidOrgMemberRole reports whether a role may be assigned to an organization
// member. The owner role is transferred, never assigned directly.
func ValidOrgMemberRole(role string) bool {
	return role == OrgRoleAdmin || role == OrgRoleUnitAdmin || role == OrgRoleMember
}
