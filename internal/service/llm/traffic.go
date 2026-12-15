package llm

import (
	"errors"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Traffic control resolves limits down a fixed chain:
//
//	global tenant default -> tenant limit -> member limit -> API key limit
//	global personal default -> personal API key limit
//
// A zero value means "inherit the next limit up the chain", never "unlimited".
// The global defaults are always positive, so every call has a limit. CheckCall
// enforces this chain on the shared limiter; the channel-model effective
// RPM/TPM is enforced per routing attempt by AllowChannelModel.

// TenantTrafficView is one tenant row on the platform traffic-control page.
type TenantTrafficView struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	MemberCount  int64  `json:"member_count"`
	RPM          int    `json:"rpm"`
	TPM          int    `json:"tpm"`
	EffectiveRPM int    `json:"effective_rpm"`
	EffectiveTPM int    `json:"effective_tpm"`
}

// TrafficDefaultsView is the global fallback shown to administrators.
type TrafficDefaultsView struct {
	TenantRPM int `json:"tenant_rpm"`
	TenantTPM int `json:"tenant_tpm"`
	UserRPM   int `json:"user_rpm"`
	UserTPM   int `json:"user_tpm"`
}

type AdminTrafficView struct {
	Defaults TrafficDefaultsView `json:"defaults"`
	Tenants  []TenantTrafficView `json:"tenants"`
}

// TenantTrafficOption is the minimal tenant identity used by the "add tenant
// limit" selector. The traffic-control list returns only configured records, so
// the selector needs its own source for every tenant.
type TenantTrafficOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// MemberTrafficView is one member row on a tenant's traffic-control page.
type MemberTrafficView struct {
	UserID       int64  `json:"user_id"`
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	RPM          int    `json:"rpm"`
	TPM          int    `json:"tpm"`
	EffectiveRPM int    `json:"effective_rpm"`
	EffectiveTPM int    `json:"effective_tpm"`
}

type OrgTrafficView struct {
	OrganizationID int64               `json:"organization_id"`
	Name           string              `json:"name"`
	RPM            int                 `json:"rpm"`
	TPM            int                 `json:"tpm"`
	EffectiveRPM   int                 `json:"effective_rpm"`
	EffectiveTPM   int                 `json:"effective_tpm"`
	CanManage      bool                `json:"can_manage"`
	Members        []MemberTrafficView `json:"members"`
}

// tenantEffectiveLimits returns the limits that apply to a tenant. The stored
// tenant value wins when set; otherwise the global tenant default applies.
func (s *Service) tenantEffectiveLimits(org *model.Organization) (int, int) {
	rpm, tpm := s.settings.TenantDefaultRPM(), s.settings.TenantDefaultTPM()
	if org != nil {
		if org.RPMLimit > 0 {
			rpm = org.RPMLimit
		}
		if org.TPMLimit > 0 {
			tpm = org.TPMLimit
		}
	}
	return rpm, tpm
}

// memberEffectiveLimits returns the limits that apply to a member. The member
// value is optional and is capped by the tenant limit: when a platform
// administrator lowers the tenant limit below a stored member limit, the
// smaller tenant limit takes effect.
func memberEffectiveLimits(member *model.OrganizationMember, orgRPM, orgTPM int) (int, int) {
	rpm, tpm := orgRPM, orgTPM
	if member != nil {
		if member.RPMLimit > 0 && member.RPMLimit < rpm {
			rpm = member.RPMLimit
		}
		if member.TPMLimit > 0 && member.TPMLimit < tpm {
			tpm = member.TPMLimit
		}
	}
	return rpm, tpm
}

func validateTrafficLimits(rpm, tpm int) error {
	if rpm < 0 || rpm > settingspkg.MaxTrafficRPM {
		return common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; 0 inherits the limit above"})
	}
	if tpm < 0 || tpm > settingspkg.MaxTrafficTPM {
		return common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; 0 inherits the limit above"})
	}
	return nil
}

// validateTenantTrafficLimits only rejects negative values. The platform
// administrator may set a tenant limit above the global defaults without an
// upper bound; members still inherit that tenant limit as their ceiling.
func validateTenantTrafficLimits(rpm, tpm int) error {
	if rpm < 0 {
		return common.NewFieldError(400, "invalid_tenant_rpm", "Rate limit cannot be negative", map[string]string{"rpm": "Enter zero or more requests per minute; 0 inherits the platform default"})
	}
	if tpm < 0 {
		return common.NewFieldError(400, "invalid_tenant_tpm", "Token rate limit cannot be negative", map[string]string{"tpm": "Enter zero or more tokens per minute; 0 inherits the platform default"})
	}
	return nil
}

func memberTrafficError() error {
	return common.NewFieldError(400, "member_limits_exceed_tenant", "Member limits cannot exceed the tenant limits.",
		map[string]string{"rpm": "Choose a limit within the tenant limit", "tpm": "Choose a limit within the tenant limit"})
}

func tokenTrafficError() error {
	return common.NewFieldError(400, "token_limits_exceed_parent", "API key limits cannot exceed the limits of the member or account that bills for them.",
		map[string]string{"rpm": "Choose a limit within the parent limit", "tpm": "Choose a limit within the parent limit"})
}

func trafficDefaultsView(s *settingspkg.Service) TrafficDefaultsView {
	return TrafficDefaultsView{
		TenantRPM: s.TenantDefaultRPM(),
		TenantTPM: s.TenantDefaultTPM(),
		UserRPM:   s.UserDefaultRPM(),
		UserTPM:   s.UserDefaultTPM(),
	}
}

// AdminTraffic lists the explicitly configured tenant limits. A tenant without
// a record follows the global defaults and is not returned: the defaults are
// the fallback, and a record exists only after an administrator creates one.
func (s *Service) AdminTraffic(actor *model.User) (*AdminTrafficView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	var orgs []model.Organization
	if err := s.db.Select("id", "name", "status", "rpm", "tpm").
		Where("status <> ?", model.OrgStatusArchived).
		Where("(rpm > 0 OR tpm > 0)").
		Order("name ASC").Find(&orgs).Error; err != nil {
		return nil, err
	}
	type countRow struct {
		OrganizationID int64
		Count          int64
	}
	var counts []countRow
	if err := s.db.Table("organization_members").
		Select("organization_id, COUNT(*) AS count").
		Where("status = ?", model.MemberStatusActive).
		Group("organization_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	memberCounts := make(map[int64]int64, len(counts))
	for _, row := range counts {
		memberCounts[row.OrganizationID] = row.Count
	}
	tenants := make([]TenantTrafficView, 0, len(orgs))
	for i := range orgs {
		rpm, tpm := s.tenantEffectiveLimits(&orgs[i])
		tenants = append(tenants, TenantTrafficView{
			ID:           orgs[i].ID,
			Name:         orgs[i].Name,
			Status:       orgs[i].Status,
			MemberCount:  memberCounts[orgs[i].ID],
			RPM:          orgs[i].RPMLimit,
			TPM:          orgs[i].TPMLimit,
			EffectiveRPM: rpm,
			EffectiveTPM: tpm,
		})
	}
	return &AdminTrafficView{Defaults: trafficDefaultsView(s.settings), Tenants: tenants}, nil
}

// TenantTrafficOptions lists every tenant an administrator can configure. It is
// separate from AdminTraffic so the list response can stay records-only.
func (s *Service) TenantTrafficOptions(actor *model.User) ([]TenantTrafficOption, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	var orgs []model.Organization
	if err := s.db.Select("id", "name").
		Where("status <> ?", model.OrgStatusArchived).
		Order("name ASC").Find(&orgs).Error; err != nil {
		return nil, err
	}
	options := make([]TenantTrafficOption, 0, len(orgs))
	for _, org := range orgs {
		options = append(options, TenantTrafficOption{ID: org.ID, Name: org.Name})
	}
	return options, nil
}

// SetTenantTraffic stores a tenant limit. Zero clears the override so the
// global tenant default applies. The platform administrator may lower a limit
// at any time: existing member or API-key limits that exceed it stay stored,
// but the smaller tenant limit takes effect.
func (s *Service) SetTenantTraffic(actor *model.User, orgID int64, rpm, tpm int, meta common.RequestMeta) (*TenantTrafficView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if err := validateTenantTrafficLimits(rpm, tpm); err != nil {
		return nil, err
	}
	effectiveRPM, effectiveTPM := rpm, tpm
	if effectiveRPM == 0 {
		effectiveRPM = s.settings.TenantDefaultRPM()
	}
	if effectiveTPM == 0 {
		effectiveTPM = s.settings.TenantDefaultTPM()
	}
	var org model.Organization
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		return tx.Model(&org).Updates(map[string]any{"rpm": rpm, "tpm": tpm}).Error
	})
	if err != nil {
		return nil, err
	}
	org.RPMLimit, org.TPMLimit = rpm, tpm
	s.audit.Record(actor, &orgID, "traffic.tenant_set", "organization", common.Itoa(orgID), map[string]any{
		"rpm": rpm, "tpm": tpm, "effective_rpm": effectiveRPM, "effective_tpm": effectiveTPM,
	}, meta)
	var memberCount int64
	if err := s.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", orgID, model.MemberStatusActive).
		Count(&memberCount).Error; err != nil {
		return nil, err
	}
	return &TenantTrafficView{
		ID:           org.ID,
		Name:         org.Name,
		Status:       org.Status,
		MemberCount:  memberCount,
		RPM:          rpm,
		TPM:          tpm,
		EffectiveRPM: effectiveRPM,
		EffectiveTPM: effectiveTPM,
	}, nil
}

// OrgTraffic lists the tenant limits and the explicitly configured member
// limits. Members without a record follow the tenant limit and are not
// returned. Members who cannot manage the tenant only see their own record.
func (s *Service) OrgTraffic(userID, orgID int64) (*OrgTrafficView, error) {
	_, actorMember, err := s.orgs.AccessMember(userID, orgID)
	if err != nil {
		return nil, err
	}
	var org model.Organization
	if err := s.db.Select("id", "name", "rpm", "tpm").First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	canManage := model.OrgRoleRank(actorMember.Role) >= model.OrgRoleRank(model.OrgRoleAdmin)
	onlyUserID := int64(0)
	if !canManage {
		onlyUserID = userID
	}
	rpm, tpm := s.tenantEffectiveLimits(&org)
	members, err := s.memberTrafficViews(orgID, onlyUserID, rpm, tpm, true)
	if err != nil {
		return nil, err
	}
	return &OrgTrafficView{
		OrganizationID: org.ID,
		Name:           org.Name,
		RPM:            org.RPMLimit,
		TPM:            org.TPMLimit,
		EffectiveRPM:   rpm,
		EffectiveTPM:   tpm,
		CanManage:      canManage,
		Members:        members,
	}, nil
}

func (s *Service) memberTrafficViews(orgID, onlyUserID int64, orgRPM, orgTPM int, configuredOnly bool) ([]MemberTrafficView, error) {
	type row struct {
		UserID      int64
		Username    string
		DisplayName string
		Role        string
		RPM         int
		TPM         int
	}
	var rows []row
	query := s.db.Table("organization_members AS m").
		Select("m.user_id, u.username, u.display_name, m.role, m.rpm, m.tpm").
		Joins("JOIN users AS u ON u.id = m.user_id").
		Where("m.organization_id = ? AND m.status = ?", orgID, model.MemberStatusActive)
	if configuredOnly {
		query = query.Where("(m.rpm > 0 OR m.tpm > 0)")
	}
	if onlyUserID > 0 {
		query = query.Where("m.user_id = ?", onlyUserID)
	}
	if err := query.Order("CASE m.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, m.joined_at ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]MemberTrafficView, 0, len(rows))
	for _, item := range rows {
		rpm, tpm := orgRPM, orgTPM
		if item.RPM > 0 && item.RPM < rpm {
			rpm = item.RPM
		}
		if item.TPM > 0 && item.TPM < tpm {
			tpm = item.TPM
		}
		views = append(views, MemberTrafficView{
			UserID:       item.UserID,
			Username:     item.Username,
			DisplayName:  item.DisplayName,
			Role:         item.Role,
			RPM:          item.RPM,
			TPM:          item.TPM,
			EffectiveRPM: rpm,
			EffectiveTPM: tpm,
		})
	}
	return views, nil
}

// SetMemberTraffic stores a member limit. Zero clears the override so the
// tenant limit applies. A positive value must stay within the tenant limit,
// but existing API keys that already exceed it are capped by the smaller limit
// rather than blocking the change.
func (s *Service) SetMemberTraffic(actor *model.User, orgID, targetUserID int64, rpm, tpm int, meta common.RequestMeta) (*MemberTrafficView, error) {
	_, actorMember, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(actorMember.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	if err := validateTrafficLimits(rpm, tpm); err != nil {
		return nil, err
	}
	var orgRPM, orgTPM int
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		// Recompute the tenant limit inside the transaction so a concurrent
		// tenant update cannot slip past the member check.
		limitRPM, limitTPM := s.settings.TenantDefaultRPM(), s.settings.TenantDefaultTPM()
		if org.RPMLimit > 0 {
			limitRPM = org.RPMLimit
		}
		if org.TPMLimit > 0 {
			limitTPM = org.TPMLimit
		}
		if rpm > limitRPM || tpm > limitTPM {
			return memberTrafficError()
		}
		var member model.OrganizationMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND user_id = ? AND status = ?", orgID, targetUserID, model.MemberStatusActive).
			First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrInvalidBillingUser
			}
			return err
		}
		if err := tx.Model(&member).Updates(map[string]any{"rpm": rpm, "tpm": tpm}).Error; err != nil {
			return err
		}
		orgRPM, orgTPM = limitRPM, limitTPM
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &orgID, "traffic.member_set", "user", common.Itoa(targetUserID), map[string]any{
		"rpm": rpm, "tpm": tpm,
	}, meta)
	views, err := s.memberTrafficViews(orgID, targetUserID, orgRPM, orgTPM, false)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, common.ErrInvalidBillingUser
	}
	return &views[0], nil
}

// tokenTrafficCaps returns the highest RPM and TPM an API key may configure for
// its scope. It enforces child <= parent for every layer above the key.
func (s *Service) tokenTrafficCaps(scope string, owner, billingUserID int64) (int, int, error) {
	switch scope {
	case model.ResourceScopeUser:
		return s.settings.UserDefaultRPM(), s.settings.UserDefaultTPM(), nil
	case model.ResourceScopeOrg:
		var org model.Organization
		if err := s.db.Select("id", "rpm", "tpm").First(&org, owner).Error; err != nil {
			return 0, 0, err
		}
		orgRPM, orgTPM := s.tenantEffectiveLimits(&org)
		var member model.OrganizationMember
		if err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?",
			owner, billingUserID, model.MemberStatusActive).First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, 0, common.ErrInvalidBillingUser
			}
			return 0, 0, err
		}
		rpm, tpm := memberEffectiveLimits(&member, orgRPM, orgTPM)
		return rpm, tpm, nil
	default:
		// Platform tokens are created by administrators and carry no parent.
		return 0, 0, nil
	}
}

// validateTokenTraffic checks an API key's explicit limits against the scope
// that pays for it. Zero always inherits and passes.
func (s *Service) validateTokenTraffic(scope string, owner, billingUserID int64, rpm, tpm int) error {
	capRPM, capTPM, err := s.tokenTrafficCaps(scope, owner, billingUserID)
	if err != nil {
		return err
	}
	if capRPM == 0 && capTPM == 0 {
		return nil
	}
	if (rpm > 0 && capRPM > 0 && rpm > capRPM) || (tpm > 0 && capTPM > 0 && tpm > capTPM) {
		return tokenTrafficError()
	}
	return nil
}
