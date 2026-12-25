package llm

import (
	"errors"

	"org-portal/internal/cache"
	"org-portal/internal/model"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Traffic control resolves limits down a fixed chain:
//
//	global tenant default -> tenant limit -> member limit -> API key limit
//	global personal default -> personal user limit -> personal API key limit
//
// Every configured limit uses the platform-wide semantics: null inherits the
// limit above, zero blocks calls outright, and a positive value caps the
// level (still bounded by the levels above it). The global defaults are always
// positive, so a chain without explicit zeroes always resolves to a positive
// limit. CheckCall enforces this chain on the shared limiter; the
// channel-model effective RPM/TPM is enforced per routing attempt by
// AllowChannelModel.

// TenantTrafficView is one tenant row on the platform traffic-control page.
type TenantTrafficView struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	MemberCount int64  `json:"member_count"`
	// RPM and TPM are null when the level inherits the limit above, zero when
	// calls are blocked, and positive for a configured per-minute cap.
	RPM          *int `json:"rpm"`
	TPM          *int `json:"tpm"`
	EffectiveRPM int  `json:"effective_rpm"`
	EffectiveTPM int  `json:"effective_tpm"`
}

// UserTrafficView is one personal-user row on the platform traffic-control
// page. It caps the user's personal API keys across all of them.
type UserTrafficView struct {
	UserID       int64  `json:"user_id"`
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	RPM          *int   `json:"rpm"`
	TPM          *int   `json:"tpm"`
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
	Users    []UserTrafficView   `json:"users"`
}

// TenantTrafficOption is the minimal tenant identity used by the "add tenant
// limit" selector. The traffic-control list returns only configured records, so
// the selector needs its own source for every tenant.
type TenantTrafficOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// UserTrafficOption is the minimal identity used by the "add personal limit"
// selector. Every active regular account is offered, including accounts that
// are also organization members: their personal API keys use the personal
// traffic-control chain even while their organization keys use the tenant chain.
type UserTrafficOption struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// MemberTrafficView is one member row on a tenant's traffic-control page.
type MemberTrafficView struct {
	UserID       int64  `json:"user_id"`
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	RPM          *int   `json:"rpm"`
	TPM          *int   `json:"tpm"`
	EffectiveRPM int    `json:"effective_rpm"`
	EffectiveTPM int    `json:"effective_tpm"`
}

type OrgTrafficView struct {
	OrganizationID int64               `json:"organization_id"`
	Name           string              `json:"name"`
	RPM            *int                `json:"rpm"`
	TPM            *int                `json:"tpm"`
	EffectiveRPM   int                 `json:"effective_rpm"`
	EffectiveTPM   int                 `json:"effective_tpm"`
	CanManage      bool                `json:"can_manage"`
	Members        []MemberTrafficView `json:"members"`
}

// resolveTenantLimits applies the tenant override over the global default. A
// nil override inherits the default; an explicit zero blocks the tenant; a
// positive value replaces the default for that dimension.
func (s *Service) resolveTenantLimits(rpm, tpm *int) (int, int) {
	defaultRPM, defaultTPM := s.settings.TenantDefaultRPM(), s.settings.TenantDefaultTPM()
	if rpm != nil {
		defaultRPM = *rpm
	}
	if tpm != nil {
		defaultTPM = *tpm
	}
	return defaultRPM, defaultTPM
}

// orgTrafficLimits loads the enabled tenant override from traffic_orgs. A
// missing or disabled row resolves to nil, which means inherit.
func orgTrafficLimits(db *gorm.DB, orgID int64) (*int, *int, error) {
	var row model.TrafficOrg
	err := db.Where("org_id = ? AND enabled = ?", orgID, true).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return row.RPM, row.TPM, nil
}

// userTrafficLimits loads one user-scoped override. orgID zero is the personal
// account limit; a positive orgID is that organization's member limit.
func userTrafficLimits(db *gorm.DB, orgID, userID int64) (*int, *int, error) {
	var row model.TrafficUser
	err := db.Where("org_id = ? AND user_id = ? AND enabled = ?", orgID, userID, true).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return row.RPM, row.TPM, nil
}

// setOrgTrafficLimit stores the tenant override. Both limits nil removes the
// row so the global defaults apply; an explicit zero is stored and blocks.
func setOrgTrafficLimit(tx *gorm.DB, orgID int64, rpm, tpm *int) error {
	if rpm == nil && tpm == nil {
		return tx.Where("org_id = ?", orgID).Delete(&model.TrafficOrg{}).Error
	}
	row := model.TrafficOrg{OrganizationID: orgID, RPM: rpm, TPM: tpm, Enabled: true}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "org_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"rpm", "tpm", "enabled", "updated_at"}),
	}).Create(&row).Error
}

// setUserTrafficLimit stores the override. Both limits nil removes the row so
// the level above applies; an explicit zero is stored and blocks.
func setUserTrafficLimit(tx *gorm.DB, orgID, userID int64, rpm, tpm *int) error {
	if rpm == nil && tpm == nil {
		return tx.Where("org_id = ? AND user_id = ?", orgID, userID).Delete(&model.TrafficUser{}).Error
	}
	row := model.TrafficUser{
		OrganizationID: orgID,
		UserID:         userID,
		RPM:            rpm,
		TPM:            tpm,
		Enabled:        true,
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "org_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"rpm", "tpm", "enabled", "updated_at"}),
	}).Create(&row).Error
}

// tenantEffectiveLimitsForID loads one tenant's override through the shared
// cache and resolves it against the global default. A missing tenant is an
// invalid token owner.
func (s *Service) tenantEffectiveLimitsForID(orgID int64) (int, int, error) {
	if limit, ok := s.limitCache.GetOrg(orgID); ok {
		rpm, tpm := s.resolveTenantLimits(limit.RPM, limit.TPM)
		return rpm, tpm, nil
	}
	var org model.Organization
	if err := s.db.Select("id").First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, 0, common.ErrInvalidToken
		}
		return 0, 0, err
	}
	overrideRPM, overrideTPM, err := orgTrafficLimits(s.db, orgID)
	if err != nil {
		return 0, 0, err
	}
	s.limitCache.SetOrg(orgID, cache.TrafficLimit{RPM: overrideRPM, TPM: overrideTPM})
	rpm, tpm := s.resolveTenantLimits(overrideRPM, overrideTPM)
	return rpm, tpm, nil
}

// resolvePersonalLimits applies the account override over the global default.
// A nil override inherits the default; an explicit zero blocks the account; a
// positive value replaces the default for that dimension.
func (s *Service) resolvePersonalLimits(rpm, tpm *int) (int, int) {
	defaultRPM, defaultTPM := s.settings.UserDefaultRPM(), s.settings.UserDefaultTPM()
	if rpm != nil {
		defaultRPM = *rpm
	}
	if tpm != nil {
		defaultTPM = *tpm
	}
	return defaultRPM, defaultTPM
}

// personalEffectiveLimitsForUser loads one user's override through the shared
// cache and resolves the personal account limit. A missing user is an invalid
// token owner.
func (s *Service) personalEffectiveLimitsForUser(userID int64) (int, int, error) {
	if limit, ok := s.limitCache.GetUser(0, userID); ok {
		rpm, tpm := s.resolvePersonalLimits(limit.RPM, limit.TPM)
		return rpm, tpm, nil
	}
	var user model.User
	if err := s.db.Select("id").First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, 0, common.ErrInvalidToken
		}
		return 0, 0, err
	}
	overrideRPM, overrideTPM, err := userTrafficLimits(s.db, 0, userID)
	if err != nil {
		return 0, 0, err
	}
	s.limitCache.SetUser(0, userID, cache.TrafficLimit{RPM: overrideRPM, TPM: overrideTPM})
	rpm, tpm := s.resolvePersonalLimits(overrideRPM, overrideTPM)
	return rpm, tpm, nil
}

// memberEffectiveLimits returns the limits that apply to a member. The member
// value is optional and is capped by the tenant limit: when a platform
// administrator lowers the tenant limit below a stored member limit, the
// smaller tenant limit takes effect.
func memberEffectiveLimits(memberRPM, memberTPM *int, orgRPM, orgTPM int) (int, int) {
	rpm, tpm := orgRPM, orgTPM
	if memberRPM != nil {
		rpm = min(*memberRPM, rpm)
	}
	if memberTPM != nil {
		tpm = min(*memberTPM, tpm)
	}
	return rpm, tpm
}

func validateTrafficLimits(rpm, tpm *int) error {
	if rpm != nil && (*rpm < 0 || *rpm > settingspkg.MaxTrafficRPM) {
		return common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; empty inherits the limit above, zero blocks calls"})
	}
	if tpm != nil && (*tpm < 0 || *tpm > settingspkg.MaxTrafficTPM) {
		return common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; empty inherits the limit above, zero blocks calls"})
	}
	return nil
}

// validateTenantTrafficLimits only rejects negative values. The platform
// administrator may set a tenant limit above the global defaults without an
// upper bound; members still inherit that tenant limit as their ceiling.
func validateTenantTrafficLimits(rpm, tpm *int) error {
	if rpm != nil && *rpm < 0 {
		return common.NewFieldError(400, "invalid_tenant_rpm", "Rate limit cannot be negative", map[string]string{"rpm": "Enter zero or more requests per minute; empty inherits the platform default, zero blocks calls"})
	}
	if tpm != nil && *tpm < 0 {
		return common.NewFieldError(400, "invalid_tenant_tpm", "Token rate limit cannot be negative", map[string]string{"tpm": "Enter zero or more tokens per minute; empty inherits the platform default, zero blocks calls"})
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
	type tenantRow struct {
		ID     int64
		Name   string
		Status string
		RPM    *int
		TPM    *int
	}
	var orgs []tenantRow
	if err := s.db.Table("organizations AS o").
		Select("o.id, o.name, o.status, t.rpm, t.tpm").
		Joins("JOIN traffic_orgs AS t ON t.org_id = o.id").
		Where("o.status <> ? AND t.enabled = ? AND (t.rpm IS NOT NULL OR t.tpm IS NOT NULL)",
			model.OrgStatusArchived, true).
		Order("o.name ASC").Scan(&orgs).Error; err != nil {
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
		rpm, tpm := s.resolveTenantLimits(orgs[i].RPM, orgs[i].TPM)
		tenants = append(tenants, TenantTrafficView{
			ID:           orgs[i].ID,
			Name:         orgs[i].Name,
			Status:       orgs[i].Status,
			MemberCount:  memberCounts[orgs[i].ID],
			RPM:          orgs[i].RPM,
			TPM:          orgs[i].TPM,
			EffectiveRPM: rpm,
			EffectiveTPM: tpm,
		})
	}
	type userRow struct {
		ID          int64
		Username    string
		DisplayName string
		RPM         *int
		TPM         *int
	}
	var users []userRow
	if err := s.db.Table("users AS u").
		Select("u.id, u.username, u.display_name, t.rpm, t.tpm").
		Joins("JOIN traffic_users AS t ON t.user_id = u.id AND t.org_id = 0").
		Where("t.enabled = ? AND (t.rpm IS NOT NULL OR t.tpm IS NOT NULL)", true).
		Order("u.username ASC").Scan(&users).Error; err != nil {
		return nil, err
	}
	userViews := make([]UserTrafficView, 0, len(users))
	for i := range users {
		rpm, tpm := s.resolvePersonalLimits(users[i].RPM, users[i].TPM)
		userViews = append(userViews, UserTrafficView{
			UserID:       users[i].ID,
			Username:     users[i].Username,
			DisplayName:  users[i].DisplayName,
			RPM:          users[i].RPM,
			TPM:          users[i].TPM,
			EffectiveRPM: rpm,
			EffectiveTPM: tpm,
		})
	}
	return &AdminTrafficView{Defaults: trafficDefaultsView(s.settings), Tenants: tenants, Users: userViews}, nil
}

// UserTrafficOptions lists the personal accounts an administrator can
// configure: every active regular user, including organization members. Staff
// accounts do not have personal keys and are not offered. It is separate from
// AdminTraffic so the list response can stay records-only.
func (s *Service) UserTrafficOptions(actor *model.User) ([]UserTrafficOption, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	var users []model.User
	if err := s.db.Select("id", "username", "display_name").
		Where("role = ? AND status = ?", model.RoleNormal, model.UserStatusActive).
		Order("username ASC").Find(&users).Error; err != nil {
		return nil, err
	}
	options := make([]UserTrafficOption, 0, len(users))
	for _, user := range users {
		options = append(options, UserTrafficOption{
			ID:          user.ID,
			Username:    user.Username,
			DisplayName: user.DisplayName,
		})
	}
	return options, nil
}

// SetUserTraffic stores a personal account limit. Both limits nil clears the
// override so the global personal default applies; an explicit zero blocks
// the account. Lowering the limit is allowed at any time: existing API-key
// limits that exceed it stay stored, but the smaller account limit takes
// effect.
func (s *Service) SetUserTraffic(actor *model.User, userID int64, rpm, tpm *int, meta common.RequestMeta) (*UserTrafficView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if err := validateTrafficLimits(rpm, tpm); err != nil {
		return nil, err
	}
	var user model.User
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if user.Role != model.RoleNormal {
			return common.NewFieldError(400, "invalid_traffic_user",
				"Traffic limits can only be set for personal accounts.",
				map[string]string{"user_id": "Choose a personal account"})
		}
		return setUserTrafficLimit(tx, 0, userID, rpm, tpm)
	})
	if err != nil {
		return nil, err
	}
	s.limitCache.InvalidateUser(0, userID)
	effectiveRPM, effectiveTPM := s.resolvePersonalLimits(rpm, tpm)
	s.audit.Record(actor, nil, "traffic.user_set", map[string]any{
		"rpm": rpm, "tpm": tpm, "effective_rpm": effectiveRPM, "effective_tpm": effectiveTPM,
	}, meta)
	return &UserTrafficView{
		UserID:       user.ID,
		Username:     user.Username,
		DisplayName:  user.DisplayName,
		RPM:          rpm,
		TPM:          tpm,
		EffectiveRPM: effectiveRPM,
		EffectiveTPM: effectiveTPM,
	}, nil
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

// SetTenantTraffic stores a tenant limit. Both limits nil clears the override
// so the global tenant default applies; an explicit zero blocks the tenant.
// The platform administrator may lower a limit at any time: existing member or
// API-key limits that exceed it stay stored, but the smaller tenant limit
// takes effect.
func (s *Service) SetTenantTraffic(actor *model.User, orgID int64, rpm, tpm *int, meta common.RequestMeta) (*TenantTrafficView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if err := validateTenantTrafficLimits(rpm, tpm); err != nil {
		return nil, err
	}
	effectiveRPM, effectiveTPM := s.resolveTenantLimits(rpm, tpm)
	var org model.Organization
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		return setOrgTrafficLimit(tx, orgID, rpm, tpm)
	})
	if err != nil {
		return nil, err
	}
	s.limitCache.InvalidateOrg(orgID)
	s.audit.Record(actor, &orgID, "traffic.tenant_set", map[string]any{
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
	if err := s.db.Select("id", "name").First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	overrideRPM, overrideTPM, err := orgTrafficLimits(s.db, orgID)
	if err != nil {
		return nil, err
	}
	canManage := model.OrgRoleRank(actorMember.Role) >= model.OrgRoleRank(model.OrgRoleAdmin)
	onlyUserID := int64(0)
	if !canManage {
		onlyUserID = userID
	}
	rpm, tpm := s.resolveTenantLimits(overrideRPM, overrideTPM)
	members, err := s.memberTrafficViews(orgID, onlyUserID, rpm, tpm, true)
	if err != nil {
		return nil, err
	}
	return &OrgTrafficView{
		OrganizationID: org.ID,
		Name:           org.Name,
		RPM:            overrideRPM,
		TPM:            overrideTPM,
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
		RPM         *int
		TPM         *int
	}
	var rows []row
	query := s.db.Table("organization_members AS m").
		Select("m.user_id, u.username, u.display_name, m.role, t.rpm, t.tpm").
		Joins("JOIN users AS u ON u.id = m.user_id").
		Joins("LEFT JOIN traffic_users AS t ON t.org_id = m.organization_id AND t.user_id = m.user_id AND t.enabled = TRUE").
		Where("m.organization_id = ? AND m.status = ?", orgID, model.MemberStatusActive)
	if configuredOnly {
		query = query.Where("(t.rpm IS NOT NULL OR t.tpm IS NOT NULL)")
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
		rpm, tpm := memberEffectiveLimits(item.RPM, item.TPM, orgRPM, orgTPM)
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

// SetMemberTraffic stores a member limit. Both limits nil clears the override
// so the tenant limit applies; an explicit zero blocks the member. A positive
// value must stay within the tenant limit, but existing API keys that already
// exceed it are capped by the smaller limit rather than blocking the change.
func (s *Service) SetMemberTraffic(actor *model.User, orgID, targetUserID int64, rpm, tpm *int, meta common.RequestMeta) (*MemberTrafficView, error) {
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
		overrideRPM, overrideTPM, err := orgTrafficLimits(tx, orgID)
		if err != nil {
			return err
		}
		limitRPM, limitTPM := s.resolveTenantLimits(overrideRPM, overrideTPM)
		if rpm != nil && *rpm > limitRPM {
			return memberTrafficError()
		}
		if tpm != nil && *tpm > limitTPM {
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
		if err := setUserTrafficLimit(tx, orgID, targetUserID, rpm, tpm); err != nil {
			return err
		}
		orgRPM, orgTPM = limitRPM, limitTPM
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.limitCache.InvalidateUser(orgID, targetUserID)
	s.audit.Record(actor, &orgID, "traffic.member_set", map[string]any{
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
func (s *Service) tokenTrafficCaps(scope string, owner, memberUserID int64) (int, int, error) {
	switch scope {
	case model.ResourceScopeUser:
		rpm, tpm, err := s.personalEffectiveLimitsForUser(owner)
		if err != nil {
			return 0, 0, err
		}
		return rpm, tpm, nil
	case model.ResourceScopeOrg:
		var org model.Organization
		if err := s.db.Select("id").First(&org, owner).Error; err != nil {
			return 0, 0, err
		}
		overrideRPM, overrideTPM, err := orgTrafficLimits(s.db, owner)
		if err != nil {
			return 0, 0, err
		}
		orgRPM, orgTPM := s.resolveTenantLimits(overrideRPM, overrideTPM)
		var member model.OrganizationMember
		if err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?",
			owner, memberUserID, model.MemberStatusActive).First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, 0, common.ErrInvalidBillingUser
			}
			return 0, 0, err
		}
		memberRPM, memberTPM, err := userTrafficLimits(s.db, owner, memberUserID)
		if err != nil {
			return 0, 0, err
		}
		rpm, tpm := memberEffectiveLimits(memberRPM, memberTPM, orgRPM, orgTPM)
		return rpm, tpm, nil
	default:
		return 0, 0, common.ErrInvalidToken
	}
}

// validateTokenTraffic checks an API key's explicit limits against the scope
// that pays for it. Nil inherits and passes; zero blocks but always fits the
// parent; a positive value must stay within the parent cap. A zero parent cap
// means the parent itself is blocked, so the child check is moot.
func (s *Service) validateTokenTraffic(scope string, owner, memberUserID int64, rpm, tpm *int) error {
	capRPM, capTPM, err := s.tokenTrafficCaps(scope, owner, memberUserID)
	if err != nil {
		return err
	}
	if capRPM <= 0 && capTPM <= 0 {
		return nil
	}
	if (rpm != nil && *rpm > 0 && capRPM > 0 && *rpm > capRPM) || (tpm != nil && *tpm > 0 && capTPM > 0 && *tpm > capTPM) {
		return tokenTrafficError()
	}
	return nil
}
