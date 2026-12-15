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
			Where("t.scope = ? AND o.status <> ? AND o.rpm = 0 AND tt.rpm > ?",
				model.TokenScopeOrg, model.OrgStatusArchived, tenantRPM)},
		{"tenant_default_tpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN organizations AS o ON o.id = t.organization_id").
			Where("t.scope = ? AND o.status <> ? AND o.tpm = 0 AND tt.tpm > ?",
				model.TokenScopeOrg, model.OrgStatusArchived, tenantTPM)},
		{"user_default_rpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Where("t.scope = ? AND tt.rpm > ?", model.ResourceScopeUser, userRPM)},
		{"user_default_tpm", s.db.Table("token_traffic AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Where("t.scope = ? AND tt.tpm > ?", model.ResourceScopeUser, userTPM)},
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
