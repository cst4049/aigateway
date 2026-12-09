package model

import "time"

// MFAChallenge is a short-lived single-use token issued after a correct
// password when the account has two-factor authentication enabled. The raw
// token is only sent to the client; this row stores its hash.
type MFAChallenge struct {
	ID        string     `json:"-" gorm:"size:36;primaryKey"`
	UserID    int64      `json:"-" gorm:"index;not null"`
	TokenHash string     `json:"-" gorm:"size:64;uniqueIndex;not null"`
	ExpiresAt time.Time  `json:"-" gorm:"not null"`
	Attempts  int        `json:"-" gorm:"not null;default:0"`
	UsedAt    *time.Time `json:"-"`
	CreatedAt time.Time  `json:"-"`
}

func (MFAChallenge) TableName() string {
	return "mfa_challenges"
}
