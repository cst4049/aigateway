package model

import "time"

type Session struct {
	ID              string     `json:"id" gorm:"size:36;primaryKey"`
	UserID          int64      `json:"user_id" gorm:"index;not null"`
	TokenHash       string     `json:"-" gorm:"size:64;uniqueIndex;not null"`
	UserAuthVersion int64      `json:"-" gorm:"not null"`
	IP              string     `json:"ip" gorm:"size:64"`
	UserAgent       string     `json:"user_agent" gorm:"size:512"`
	CreatedAt       time.Time  `json:"created_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
}

func (Session) TableName() string {
	return "sessions"
}

func (s *Session) Active(now time.Time) bool {
	return s != nil && s.RevokedAt == nil && now.Before(s.ExpiresAt)
}
