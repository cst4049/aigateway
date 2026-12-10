package model

import "time"

const (
	// AnnouncementStatusPending is the default: the notice is a draft until an
	// operator publishes it or its scheduled publish time arrives.
	AnnouncementStatusPending = "pending"
	// AnnouncementStatusPublished is live to users until it expires.
	AnnouncementStatusPublished = "published"
	// AnnouncementStatusHidden was taken down by an operator and only a manual
	// publish brings it back.
	AnnouncementStatusHidden = "hidden"

	AnnouncementLevelInfo     = "info"
	AnnouncementLevelWarning  = "warning"
	AnnouncementLevelCritical = "critical"

	// AnnouncementDismissNever hides a dismissed notice for good.
	AnnouncementDismissNever = "never"
	// AnnouncementDismissDaily hides a dismissed notice until the next day.
	AnnouncementDismissDaily = "daily"
)

// Announcement is a platform notice published by operations staff.
//
// Status is the stored state: pending, published or hidden. A pending notice
// whose PublishedAt has arrived is treated as published at read time, so
// scheduled publishing needs no background job. Pinned moves a published notice
// into the ticker above the top bar until an operator unpins it.
type Announcement struct {
	ID          int64      `json:"id" gorm:"primaryKey;autoIncrement"`
	Title       string     `json:"title" gorm:"size:120;not null"`
	Body        string     `json:"body" gorm:"size:4000;not null"`
	Level       string     `json:"level" gorm:"size:16;not null;default:'info'"`
	DismissRule string     `json:"dismiss_rule" gorm:"size:16;not null;default:'never'"`
	Status      string     `json:"status" gorm:"size:16;not null;default:'pending';index"`
	Pinned      bool       `json:"pinned" gorm:"not null;default:false"`
	PublishedAt *time.Time `json:"published_at" gorm:"index"`
	CreatedBy   int64      `json:"created_by" gorm:"not null"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (Announcement) TableName() string {
	return "announcements"
}
