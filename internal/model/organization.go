package model

import "time"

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
	// RPMLimit and TPMLimit cap every member of the tenant across all of their
	// API keys. Zero means the tenant default from the operations settings
	// applies. A member can never be configured above this limit.
	RPMLimit int `json:"rpm" gorm:"column:rpm;not null;default:0"`
	TPMLimit int `json:"tpm" gorm:"column:tpm;not null;default:0"`
	// QuotaCapMicros is the total allowance pool the tenant administrator can
	// distribute to members, in millionths of a CNY. It is an allocation limit,
	// not money: the wallet balance is a separate field and is only debited for
	// actual usage. Zero means no organization-level cap is configured, so only
	// the wallet bounds the member allowances.
	QuotaCapMicros int64 `json:"quota_cap_micros" gorm:"not null;default:0"`
	// QuotaResetMonthly restores every member's consumed allowance at the start
	// of each calendar month, so the configured allowance is available again.
	QuotaResetMonthly bool `json:"quota_reset_monthly" gorm:"not null;default:false"`
	// QuotaResetAt is the month whose reset has already been applied. It is nil
	// until the first reset, and it also anchors the next reset to a calendar
	// month boundary rather than to the first request of the month.
	QuotaResetAt *time.Time `json:"quota_reset_at,omitempty"`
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
	// QuotaMicros is the spending cap the tenant administrator assigns to this
	// member, in millionths of a CNY. Assigning it moves no money; the
	// organization wallet is charged only as the member uses the allowance,
	// and calls are refused once UsedMicros reaches this cap. The total unused
	// allowances of all members can never exceed the organization wallet. Zero
	// means the member has no allowance and cannot use the organization wallet.
	QuotaMicros int64 `json:"quota_micros" gorm:"not null;default:0"`
	// UsedMicros is the part of the member allowance that has actually been
	// consumed and charged to the organization wallet. It never exceeds
	// QuotaMicros because calls are refused once the allowance is used up.
	UsedMicros int64 `json:"used_micros" gorm:"not null;default:0"`
	// RPMLimit and TPMLimit cap this member's calls across every API key that
	// bills to them. Zero means the tenant limit applies; a positive value can
	// never exceed that tenant limit.
	RPMLimit  int       `json:"rpm" gorm:"column:rpm;not null;default:0"`
	TPMLimit  int       `json:"tpm" gorm:"column:tpm;not null;default:0"`
	QuotaNote string    `json:"quota_note" gorm:"size:200"`
	InvitedBy *int64    `json:"invited_by,omitempty"`
	JoinedAt  time.Time `json:"joined_at"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (OrganizationMember) TableName() string {
	return "organization_members"
}

// RemainingMicros is the unused part of the member allowance. It is how much
// the member can still spend from the organization wallet.
func (m *OrganizationMember) RemainingMicros() int64 {
	if m == nil {
		return 0
	}
	remaining := m.QuotaMicros - m.UsedMicros
	if remaining < 0 {
		return 0
	}
	return remaining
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
