package common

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
		UserAgent:      TruncateBytes(meta.UserAgent, 512),
		Metadata:       "{}",
	}
	if actor != nil {
		id := actor.ID
		entry.ActorUserID = &id
		entry.ActorUsername = actor.Username
		entry.ActorDisplayName = actor.DisplayName
		if entry.ActorDisplayName == "" {
			entry.ActorDisplayName = actor.Username
		}
		entry.ActorRole = actor.Role
	}
	s.fillActorContext(&entry)
	if len(metadata) > 0 {
		if raw, err := json.Marshal(metadata); err == nil {
			entry.Metadata = string(raw)
		}
	}
	if err := s.db.Create(&entry).Error; err != nil {
		log.Printf("audit record failed: %v", err)
	}
}

// fillActorContext denormalizes the organization, department and role that
// describe who performed the action. The IDs remain the authoritative
// reference; the stored names keep the entry readable after a rename or
// deletion. An operation only has an organization context when the actor is a
// member of that organization, that is, when it was performed inside the
// organization space. Platform-level operations leave organization and
// department empty.
func (s *AuditService) fillActorContext(entry *model.AuditLog) {
	if entry.OrganizationID == nil || entry.ActorUserID == nil {
		return
	}
	var member model.OrganizationMember
	if err := s.db.Select("role", "unit_id").
		Where("organization_id = ? AND user_id = ?", *entry.OrganizationID, *entry.ActorUserID).
		Take(&member).Error; err != nil {
		// The actor is not a member of the organization, so this was a
		// platform-level operation on it rather than an operation in the
		// organization space.
		entry.OrganizationID = nil
		return
	}
	entry.OrganizationName = s.nameOf("organizations", "name", *entry.OrganizationID)
	entry.ActorRole = member.Role
	if member.UnitID == nil || *member.UnitID == 0 {
		return
	}
	entry.UnitID = member.UnitID
	entry.UnitName = s.nameOf("organization_units", "path", *member.UnitID)
}

func (s *AuditService) nameOf(table, column string, id int64) string {
	var name string
	if err := s.db.Table(table).Where("id = ?", id).Pluck(column, &name).Error; err != nil {
		return ""
	}
	return name
}
