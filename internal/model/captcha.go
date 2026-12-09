package model

import "time"

// CaptchaChallenge stores a one-time graphical captcha. Only the hash of the
// answer is kept; the image is rendered once and never persisted.
type CaptchaChallenge struct {
	ID         string     `json:"id" gorm:"primaryKey;size:64"`
	AnswerHash string     `json:"-" gorm:"size:64;not null"`
	Attempts   int        `json:"-" gorm:"not null;default:0"`
	ExpiresAt  time.Time  `json:"expires_at" gorm:"not null;index"`
	UsedAt     *time.Time `json:"used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (CaptchaChallenge) TableName() string {
	return "captcha_challenges"
}
