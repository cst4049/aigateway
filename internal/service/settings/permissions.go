package settings

import (
	"encoding/json"
	"log"
	"slices"
	"strconv"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const settingRoleMenus = "role_menu_permissions"
const settingRoleMenusVersion = "role_menu_permissions_version"

// roleMenuVersion 6 retired the personal BYOK relay menu: the relay manager
// moved under the wallet page and its visibility now follows the platform
// byok_enabled operations setting instead of a menu permission.
const roleMenuVersion = 6

// Retired menu keys may still appear in stored permission matrices. Strip them
// while loading rather than failing the whole matrix, and reject them on save.
const (
	legacyMenuAdminModelComparison = "admin.model_comparison"
	// The personal wallet is always available from the account menu for normal
	// users, so it is not a configurable permission anymore.
	legacyMenuPersonalWallet = "personal.wallet"
	// The personal BYOK relay manager lives under the wallet page now and is
	// gated by the byok_enabled operations setting, not by menu permissions.
	legacyMenuPersonalBYOK = "personal.byok"
)

// Menu keys are the stable identifiers shared with the web sidebar. Admin keys
// cover the platform console; personal keys cover the personal workspace that
// regular accounts and organization members use.
const (
	MenuAdminOverview             = "admin.overview"
	MenuAdminBranding             = "admin.branding"
	MenuAdminPermissions          = "admin.permissions"
	MenuAdminModels               = "admin.models"
	MenuAdminChannels             = "admin.channels"
	MenuAdminRoutes               = "admin.routes"
	MenuAdminScheduling           = "admin.scheduling"
	MenuAdminTraffic              = "admin.traffic"
	MenuAdminOrganizations        = "admin.organizations"
	MenuAdminUsers                = "admin.users"
	MenuAdminRecharges            = "admin.recharges"
	MenuAdminAnnouncements        = "admin.announcements"
	MenuAdminAudit                = "admin.audit"
	MenuAdminUsage                = "admin.usage"
	MenuAdminSettings             = "admin.settings"
	MenuAdminOpsSettings          = "admin.ops_settings"
	MenuAdminAnnouncementSettings = "admin.announcement_settings"
	MenuAdminMonitor              = "admin.monitor"
	MenuAdminSystemAlerts         = "admin.system_alerts"

	MenuPersonalOverview      = "personal.overview"
	MenuPersonalTokens        = "personal.tokens"
	MenuPersonalUsage         = "personal.usage"
	MenuPersonalOrganizations = "personal.organizations"
	MenuPersonalAlerts        = "personal.alerts"
	MenuPersonalTrial         = "personal.trial"

	MenuOrgOverview    = "org.overview"
	MenuOrgQuota       = "org.quota"
	MenuOrgTraffic     = "org.traffic"
	MenuOrgUsage       = "org.usage"
	MenuOrgMembers     = "org.members"
	MenuOrgDepartments = "org.departments"
	MenuOrgInvites     = "org.invites"
	MenuOrgTokens      = "org.tokens"
)

// Permission subjects are the roles whose menus administrators can configure.
// The platform administrator always keeps every admin menu and is deliberately
// absent. Organization administrators are identified by their membership role
// rather than by a platform role, so they get their own subject.
const (
	MenuRoleNormal   = "normal"
	MenuRoleOrgAdmin = "org_admin"
	MenuRoleOpsAdmin = "ops_admin"
	MenuRoleAdmin    = "admin"
)

var adminMenuKeys = []string{
	MenuAdminOverview,
	MenuAdminBranding,
	MenuAdminPermissions,
	MenuAdminModels,
	MenuAdminChannels,
	MenuAdminRoutes,
	MenuAdminScheduling,
	MenuAdminTraffic,
	MenuAdminOrganizations,
	MenuAdminUsers,
	MenuAdminRecharges,
	MenuAdminAnnouncements,
	MenuAdminAudit,
	MenuAdminUsage,
	MenuAdminSettings,
	MenuAdminOpsSettings,
	MenuAdminAnnouncementSettings,
	MenuAdminMonitor,
	MenuAdminSystemAlerts,
}

// Operations administrators run the tenant-facing side of the platform. They
// keep the operational screens, branding, audit and alert views, while the
// low-level settings and permission editor stay with the platform
// administrator by default.
var opsAdminMenuKeys = []string{
	MenuAdminOverview,
	MenuAdminModels,
	MenuAdminChannels,
	MenuAdminRoutes,
	MenuAdminScheduling,
	MenuAdminTraffic,
	MenuAdminOrganizations,
	MenuAdminUsers,
	MenuAdminRecharges,
	MenuAdminAnnouncements,
	MenuAdminUsage,
	MenuAdminBranding,
	MenuAdminOpsSettings,
	MenuAdminAudit,
	MenuAdminAnnouncementSettings,
	MenuAdminSystemAlerts,
}

var personalMenuKeys = []string{
	MenuPersonalOverview,
	MenuPersonalTokens,
	MenuPersonalUsage,
	MenuPersonalOrganizations,
	MenuPersonalAlerts,
	MenuPersonalTrial,
}

var orgMenuKeys = []string{
	MenuOrgOverview,
	MenuOrgQuota,
	MenuOrgTraffic,
	MenuOrgUsage,
	MenuOrgMembers,
	MenuOrgDepartments,
	MenuOrgInvites,
	MenuOrgTokens,
}

func defaultRoleMenus() map[string][]string {
	return map[string][]string{
		MenuRoleNormal:   slices.Clone(personalMenuKeys),
		MenuRoleOrgAdmin: slices.Clone(orgMenuKeys),
		MenuRoleOpsAdmin: slices.Clone(opsAdminMenuKeys),
	}
}

func cloneRoleMenus(menus map[string][]string) map[string][]string {
	cloned := make(map[string][]string, len(menus))
	for role, keys := range menus {
		cloned[role] = slices.Clone(keys)
	}
	return cloned
}

// MenuPermissions returns the configured matrix plus the implicit admin entry,
// so the editor can show what the platform administrator always has.
func (s *Service) MenuPermissions() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	view := cloneRoleMenus(s.menus)
	view[MenuRoleAdmin] = slices.Clone(adminMenuKeys)
	return view
}

func (s *Service) MenuPermissionsForRole(role string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch role {
	case model.RoleAdmin:
		return slices.Clone(adminMenuKeys)
	case model.RoleOpsAdmin:
		return slices.Clone(s.menus[MenuRoleOpsAdmin])
	case model.RoleNormal:
		return slices.Clone(s.menus[MenuRoleNormal])
	default:
		return nil
	}
}

// OrgMenuPermissions returns the organization workspace menus granted to owners
// and admins. Members keep the basic organization views regardless.
func (s *Service) OrgMenuPermissions() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.menus[MenuRoleOrgAdmin])
}

// MenuAllowed is the server-side check behind both the sidebar filter and the
// admin API guard.
func (s *Service) MenuAllowed(role, key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch role {
	case model.RoleAdmin:
		return slices.Contains(adminMenuKeys, key)
	case model.RoleOpsAdmin:
		return slices.Contains(s.menus[MenuRoleOpsAdmin], key)
	case model.RoleNormal:
		return slices.Contains(s.menus[MenuRoleNormal], key)
	default:
		return false
	}
}

// UpdateMenuPermissions replaces the whole matrix. Every configurable role must
// be present and may only carry menus from its own area, which keeps a typo or
// a crafted request from granting an admin menu to a regular account.
func (s *Service) UpdateMenuPermissions(actor *model.User, input map[string][]string, meta common.RequestMeta) (map[string][]string, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	menus, err := normalizeRoleMenus(input, true)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(menus)
	if err != nil {
		return nil, err
	}
	row := model.SystemSetting{Key: settingRoleMenus, Value: string(raw)}
	versionRow := model.SystemSetting{Key: settingRoleMenusVersion, Value: strconv.Itoa(roleMenuVersion)}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&versionRow).Error
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.menus = menus
	s.mu.Unlock()
	s.audit.Record(actor, nil, "permissions.update", map[string]any{"roles": menus}, meta)
	return cloneRoleMenus(menus), nil
}

func normalizeRoleMenus(input map[string][]string, strict bool) (map[string][]string, error) {
	allowed := map[string][]string{
		MenuRoleNormal:   personalMenuKeys,
		MenuRoleOrgAdmin: orgMenuKeys,
		MenuRoleOpsAdmin: adminMenuKeys,
	}
	for role := range input {
		if _, ok := allowed[role]; !ok {
			return nil, invalidMenuPermissionError("Unknown role in the permission matrix")
		}
	}
	defaults := defaultRoleMenus()
	normalized := make(map[string][]string, len(allowed))
	for role, catalog := range allowed {
		keys, ok := input[role]
		if !ok {
			if strict {
				return nil, invalidMenuPermissionError("Every role must have a menu selection")
			}
			// A matrix stored before a role was introduced keeps the new role's
			// defaults instead of discarding the administrator's other choices.
			keys = defaults[role]
		}
		seen := make(map[string]struct{}, len(keys))
		for _, key := range keys {
			if !slices.Contains(catalog, key) {
				return nil, invalidMenuPermissionError("Choose only menus available to that role")
			}
			if _, duplicate := seen[key]; duplicate {
				return nil, invalidMenuPermissionError("A menu can only be selected once per role")
			}
			seen[key] = struct{}{}
		}
		ordered := make([]string, 0, len(seen))
		for _, key := range catalog {
			if _, ok := seen[key]; ok {
				ordered = append(ordered, key)
			}
		}
		normalized[role] = ordered
	}
	return normalized, nil
}

func invalidMenuPermissionError(message string) error {
	return common.NewFieldError(400, "invalid_menu_permission", message, map[string]string{"roles": message})
}

// loadRoleMenus accepts only a complete matrix. Anything else falls back to the
// defaults so a malformed database row cannot lock every role out of the site.
func loadRoleMenus(value string, version int) map[string][]string {
	var stored map[string][]string
	if err := json.Unmarshal([]byte(value), &stored); err != nil {
		log.Printf("ignore invalid system setting %s", settingRoleMenus)
		return defaultRoleMenus()
	}
	stored = migrateLegacyMenuRoles(stored)
	if stored != nil && version < roleMenuVersion {
		// Keep the administrator's existing operations selections while adding
		// the menus introduced by this version. Saving the matrix records the
		// current version, so later removals are not undone on restart.
		opsMenus := stored[MenuRoleOpsAdmin]
		for _, key := range []string{
			MenuAdminBranding,
			MenuAdminOpsSettings,
			MenuAdminAudit,
			MenuAdminAnnouncementSettings,
			MenuAdminSystemAlerts,
			MenuAdminScheduling,
			MenuAdminTraffic,
		} {
			if !slices.Contains(opsMenus, key) {
				opsMenus = append(opsMenus, key)
			}
		}
		stored[MenuRoleOpsAdmin] = opsMenus
		// Tenant administrators gain traffic control for their own members.
		orgAdminMenus := stored[MenuRoleOrgAdmin]
		if !slices.Contains(orgAdminMenus, MenuOrgTraffic) {
			orgAdminMenus = append(orgAdminMenus, MenuOrgTraffic)
		}
		stored[MenuRoleOrgAdmin] = orgAdminMenus
	}
	// Retired menus are no longer configurable. Drop their keys from stored
	// matrices so an otherwise valid configuration keeps loading.
	for role, keys := range stored {
		stored[role] = slices.DeleteFunc(keys, func(key string) bool {
			return key == legacyMenuAdminModelComparison || key == legacyMenuPersonalWallet || key == legacyMenuPersonalBYOK
		})
	}
	normalized, err := normalizeRoleMenus(stored, false)
	if err != nil {
		log.Printf("ignore invalid system setting %s", settingRoleMenus)
		return defaultRoleMenus()
	}
	return normalized
}

// migrateLegacyMenuRoles maps the numeric-era permission subjects onto the
// current role names. The old admin entry is dropped because the platform
// administrator is always granted every menu.
func migrateLegacyMenuRoles(stored map[string][]string) map[string][]string {
	if stored == nil {
		return nil
	}
	if _, ok := stored[MenuRoleNormal]; !ok {
		if keys, legacy := stored["user"]; legacy {
			stored[MenuRoleNormal] = keys
		}
	}
	if _, ok := stored[MenuRoleOpsAdmin]; !ok {
		if keys, legacy := stored["operator"]; legacy {
			stored[MenuRoleOpsAdmin] = keys
		}
	}
	delete(stored, "user")
	delete(stored, "operator")
	delete(stored, "root")
	delete(stored, MenuRoleAdmin)
	return stored
}
