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
		{"tenant_default_rpm", s.db.Table("traffic_users AS tu").
			Joins("JOIN organization_members AS m ON m.organization_id = tu.org_id AND m.user_id = tu.user_id").
			Joins("JOIN organizations AS o ON o.id = tu.org_id").
			Where("tu.org_id > 0 AND tu.enabled = ? AND m.status = ? AND o.status <> ? AND tu.rpm > ?",
				true, model.MemberStatusActive, model.OrgStatusArchived, tenantRPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_orgs AS tro
				WHERE tro.org_id = o.id AND tro.enabled = ? AND tro.rpm > 0)`, true)},
		{"tenant_default_tpm", s.db.Table("traffic_users AS tu").
			Joins("JOIN organization_members AS m ON m.organization_id = tu.org_id AND m.user_id = tu.user_id").
			Joins("JOIN organizations AS o ON o.id = tu.org_id").
			Where("tu.org_id > 0 AND tu.enabled = ? AND m.status = ? AND o.status <> ? AND tu.tpm > ?",
				true, model.MemberStatusActive, model.OrgStatusArchived, tenantTPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_orgs AS tro
				WHERE tro.org_id = o.id AND tro.enabled = ? AND tro.tpm > 0)`, true)},
		{"tenant_default_rpm", s.db.Table("traffic_tokens AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN organizations AS o ON o.id = t.organization_id").
			Where("tt.enabled = ? AND o.status <> ? AND tt.rpm > ?",
				true, model.OrgStatusArchived, tenantRPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_orgs AS tro
				WHERE tro.org_id = o.id AND tro.enabled = ? AND tro.rpm > 0)`, true)},
		{"tenant_default_tpm", s.db.Table("traffic_tokens AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN organizations AS o ON o.id = t.organization_id").
			Where("tt.enabled = ? AND o.status <> ? AND tt.tpm > ?",
				true, model.OrgStatusArchived, tenantTPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_orgs AS tro
				WHERE tro.org_id = o.id AND tro.enabled = ? AND tro.tpm > 0)`, true)},
		// A personal user with an explicit limit keeps it when the global
		// default changes, so only keys of users without one are checked.
		{"user_default_rpm", s.db.Table("traffic_tokens AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN users AS u ON u.id = t.user_id").
			Where("t.organization_id = 0 AND tt.enabled = ? AND tt.rpm > ?", true, userRPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_users AS tu
				WHERE tu.org_id = 0 AND tu.user_id = t.user_id AND tu.enabled = ? AND tu.rpm > 0)`, true)},
		{"user_default_tpm", s.db.Table("traffic_tokens AS tt").
			Joins("JOIN api_tokens AS t ON t.id = tt.token_id").
			Joins("JOIN users AS u ON u.id = t.user_id").
			Where("t.organization_id = 0 AND tt.enabled = ? AND tt.tpm > ?", true, userTPM).
			Where(`NOT EXISTS (
				SELECT 1 FROM traffic_users AS tu
				WHERE tu.org_id = 0 AND tu.user_id = t.user_id AND tu.enabled = ? AND tu.tpm > 0)`, true)},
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
