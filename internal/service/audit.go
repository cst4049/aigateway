package service

import (
	"encoding/json"
	"log"

	"org-portal/internal/model"

	"gorm.io/gorm"
)

type AuditService struct {
	db *gorm.DB
}

func NewAuditService(db *gorm.DB) *AuditService {
	return &AuditService{db: db}
}

func (s *AuditService) Record(actor *model.User, organizationID *int64, action, targetType, targetID string, metadata map[string]any, meta RequestMeta) {
	entry := model.AuditLog{
		OrganizationID: organizationID,
		Action:         action,
		TargetType:     targetType,
		TargetID:       targetID,
		IP:             meta.IP,
		UserAgent:      truncate(meta.UserAgent, 512),
		Metadata:       "{}",
	}
	if actor != nil {
		id := actor.ID
		entry.ActorUserID = &id
		entry.ActorUsername = actor.Username
	}
	if len(metadata) > 0 {
		if raw, err := json.Marshal(metadata); err == nil {
			entry.Metadata = string(raw)
		}
	}
	if err := s.db.Create(&entry).Error; err != nil {
		log.Printf("audit record failed: %v", err)
	}
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
