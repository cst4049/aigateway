package model

import "time"

const (
	AnnouncementStatusActive   = "active"
	AnnouncementStatusDisabled = "disabled"

	AnnouncementLevelInfo     = "info"
	AnnouncementLevelWarning  = "warning"
	AnnouncementLevelCritical = "critical"
)

// Announcement is a platform notice published by operations staff. Active
// announcements are shown to every signed-in user; staff manage them from the
// console.
type Announcement struct {
	ID          int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	Title       string    `json:"title" gorm:"size:120;not null"`
	Body        string    `json:"body" gorm:"size:2000;not null"`
	Level       string    `json:"level" gorm:"size:16;not null;default:'info'"`
	Status      string    `json:"status" gorm:"size:16;not null;default:'active';index"`
	Pinned      bool      `json:"pinned" gorm:"not null;default:false"`
	CreatedBy   int64     `json:"created_by" gorm:"not null"`
	PublishedAt time.Time `json:"published_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (Announcement) TableName() string {
	return "announcements"
}
