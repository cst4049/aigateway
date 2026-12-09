package model

import "time"

// Platform roles are a closed enum. They are stored by name and must never be
// ordered or compared with greater-than/less-than checks.
const (
	RoleNormal   = "normal"
	RoleOpsAdmin = "ops_admin"
	RoleAdmin    = "admin"

	UserStatusActive   = 1
	UserStatusDisabled = 2
)

type User struct {
	ID           int64   `json:"id" gorm:"primaryKey;autoIncrement"`
	Username     string  `json:"username" gorm:"size:64;uniqueIndex;not null"`
	PasswordHash string  `json:"-" gorm:"size:255;not null"`
	DisplayName  string  `json:"display_name" gorm:"size:64;not null"`
	Email        *string `json:"email,omitempty" gorm:"size:255;uniqueIndex"`
	Role         string  `json:"role" gorm:"size:16;not null;default:'normal'"`
	Status       int     `json:"status" gorm:"not null;default:1"`
	// BalanceMicros is the personal wallet balance in millionths of a CNY.
	BalanceMicros      int64      `json:"balance_micros" gorm:"not null;default:0"`
	MustChangePassword bool       `json:"must_change_password" gorm:"not null;default:false"`
	AuthVersion        int64      `json:"-" gorm:"not null;default:1"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	// PasswordChangedAt starts the advisory password-rotation interval. It is
	// nil for accounts created before rotation tracking existed, so those
	// accounts are never reported as expired until they next change it.
	PasswordChangedAt *time.Time `json:"password_changed_at,omitempty"`
	// MFAEnabled reports whether TOTP two-factor authentication is active for
	// this account. MFASecret is the sealed TOTP secret; it is written while
	// enrollment is pending and cleared when MFA is disabled. Recovery hashes
	// hold the SHA-256 hashes of unused single-use recovery codes, one per line.
	MFAEnabled        bool   `json:"-" gorm:"not null;default:false"`
	MFASecret         string `json:"-" gorm:"type:text;not null;default:''"`
	MFARecoveryHashes string `json:"-" gorm:"type:text;not null;default:''"`
	// MFALastUsedStep is the last accepted TOTP time step, so a code cannot be
	// replayed within its validity window.
	MFALastUsedStep int64 `json:"-" gorm:"not null;default:0"`
}

func (User) TableName() string {
	return "users"
}

func ValidPlatformRole(role string) bool {
	switch role {
	case RoleNormal, RoleOpsAdmin, RoleAdmin:
		return true
	default:
		return false
	}
}

func IsStaffRole(role string) bool {
	return role == RoleAdmin || role == RoleOpsAdmin
}

func (u *User) IsStaff() bool {
	return u != nil && IsStaffRole(u.Role)
}

func (u *User) IsAdmin() bool {
	return u != nil && u.Role == RoleAdmin
}

func (u *User) IsOpsAdmin() bool {
	return u != nil && u.Role == RoleOpsAdmin
}

// CanManageUser reports whether the actor may change the target's platform
// account. Administrators manage every other account; operations
// administrators manage only regular accounts.
func (u *User) CanManageUser(target *User) bool {
	if u == nil || target == nil || u.ID == target.ID {
		return false
	}
	if u.IsAdmin() {
		return true
	}
	return u.IsOpsAdmin() && target.Role == RoleNormal
}
