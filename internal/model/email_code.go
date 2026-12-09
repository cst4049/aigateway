package model

import "time"

// EmailVerificationCode stores a hashed, short-lived, single-use code sent to
// an email address. The plaintext code only exists in the message delivered to
// the user; it is never stored or written to the audit log.
type EmailVerificationCode struct {
	ID        int64      `json:"id" gorm:"primaryKey;autoIncrement"`
	Email     string     `json:"email" gorm:"size:255;not null;index:idx_email_codes_lookup,priority:1"`
	Purpose   string     `json:"purpose" gorm:"size:32;not null;index:idx_email_codes_lookup,priority:2"`
	CodeHash  string     `json:"-" gorm:"size:64;not null"`
	Attempts  int        `json:"-" gorm:"not null;default:0"`
	ExpiresAt time.Time  `json:"expires_at" gorm:"not null;index"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

func (EmailVerificationCode) TableName() string {
	return "email_verification_codes"
}
