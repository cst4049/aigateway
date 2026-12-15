package common

import "time"

// RequestMeta carries the caller information recorded on audit and usage rows.
type RequestMeta struct {
	IP        string
	UserAgent string
}

// MembershipView is one organization membership shown to its member.
type MembershipView struct {
	OrganizationID int64     `json:"organization_id"`
	Name           string    `json:"name"`
	Role           string    `json:"role"`
	Status         string    `json:"status"`
	UnitID         *int64    `json:"unit_id,omitempty"`
	JoinedAt       time.Time `json:"joined_at"`
}

// Mailer is the subset of the notification service used by account flows that
// send transactional mail. Tests provide a recording implementation.
type Mailer interface {
	SMTPConfigured() bool
	SendMail(to, subject, body string) error
}
