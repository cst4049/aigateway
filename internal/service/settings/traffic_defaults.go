package settings

import (
	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

// validateTrafficDefaults keeps the hierarchy intact when a global default is
// lowered. A tenant without its own limit, or a personal key without a limit
// of its own, would otherwise end up below an explicit child limit.
func (s *Service) validateTrafficDefaults(tenantRPM, tenantTPM, userRPM, userTPM int) error {
	checks := []struct {
		field string
		query *gorm.DB
	}{
		{"tenant_default_rpm", s.db.Table("organization_members AS m").
			Joins("JOIN organizations AS o ON o.id = m.organization_id").
			Where("m.status = ? AND o.status <> ? AND o.rpm = 0 AND m.rpm > ?",
				model.MemberStatusActive, model.OrgStatusArchived, tenantRPM)},
		{"tenant_default_tpm", s.db.Table("organization_members AS m").
			Joins("JOIN organizations AS o ON o.id = m.organization_id").
			Where("m.status = ? AND o.status <> ? AND o.tpm = 0 AND m.tpm > ?",
				model.MemberStatusActive, model.OrgStatusArchived, tenantTPM)},
		{"tenant_default_rpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN organizations AS o ON o.id = t.organization_id").
			Where("o.status <> ? AND o.rpm = 0 AND tt.rpm > ?",
				model.OrgStatusArchived, tenantRPM)},
		{"tenant_default_tpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN organizations AS o ON o.id = t.organization_id").
			Where("o.status <> ? AND o.tpm = 0 AND tt.tpm > ?",
				model.OrgStatusArchived, tenantTPM)},
		// A personal user with an explicit limit keeps it when the global
		// default changes, so only keys of users without one are checked.
		{"user_default_rpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN users AS u ON u.id = t.user_id").
			Where("t.organization_id = 0 AND COALESCE(u.rpm, 0) = 0 AND tt.rpm > ?", userRPM)},
		{"user_default_tpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN users AS u ON u.id = t.user_id").
			Where("t.organization_id = 0 AND COALESCE(u.tpm, 0) = 0 AND tt.tpm > ?", userTPM)},
	}
	for _, check := range checks {
		var conflicts int64
		if err := check.query.Count(&conflicts).Error; err != nil {
			return err
		}
		if conflicts > 0 {
			return common.NewFieldError(400, "traffic_defaults_exceed_children",
				"Existing member or API-key limits exceed the new default. Lower them first.",
				map[string]string{check.field: "Lower the existing limits first"})
		}
	}
	return nil
}
