// Menu keys are shared with the server's role permission matrix and with the
// session payload (`session.menu_permissions`). Keep the strings in sync with
// internal/service/permissions.go.

import type { PlatformRole } from './types'

export const MenuKeys = {
  adminOverview: 'admin.overview',
  adminBranding: 'admin.branding',
  adminPermissions: 'admin.permissions',
  adminSystemAnnouncements: 'admin.system_announcements',
  adminModels: 'admin.models',
  adminChannels: 'admin.channels',
  adminRoutes: 'admin.routes',
  adminScheduling: 'admin.scheduling',
  adminTraffic: 'admin.traffic',
  adminOrganizations: 'admin.organizations',
  adminUsers: 'admin.users',
  adminRecharges: 'admin.recharges',
  adminAnnouncements: 'admin.announcements',
  adminAudit: 'admin.audit',
  adminUsage: 'admin.usage',
  adminSettings: 'admin.settings',
  adminOpsSettings: 'admin.ops_settings',
  adminAnnouncementSettings: 'admin.announcement_settings',
  adminMonitor: 'admin.monitor',
  adminSystemAlerts: 'admin.system_alerts',

  personalOverview: 'personal.overview',
  personalTokens: 'personal.tokens',
  personalUsage: 'personal.usage',
  personalOrganizations: 'personal.organizations',
  personalAlerts: 'personal.alerts',
  personalTrial: 'personal.trial',
  personalWallet: 'personal.wallet',
  personalByok: 'personal.byok',
  // personal.traffic is a fixed workspace page rather than a configurable
  // permission, so it is not part of the server's menu matrix.
  personalTraffic: 'personal.traffic',

  orgOverview: 'org.overview',
  orgQuota: 'org.quota',
  orgTraffic: 'org.traffic',
  orgUsage: 'org.usage',
  orgMembers: 'org.members',
  orgDepartments: 'org.departments',
  orgInvites: 'org.invites',
  orgTokens: 'org.tokens',
  // The department administrator's read-only department page. It is a fixed
  // workspace page rather than a configurable permission.
  orgDepartment: 'org.department',
  // Member-view keys are fixed pages visible to every organization member.
  // They are not configurable permissions in the server menu matrix.
  orgMemberOverview: 'org.member_overview',
  orgMemberTraffic: 'org.member_traffic',
  orgMemberTokens: 'org.member_tokens',
  orgMemberChat: 'org.member_chat',
  orgMemberUsage: 'org.member_usage',
} as const

export type MenuKey = (typeof MenuKeys)[keyof typeof MenuKeys]

export interface MenuDefinition {
  key: MenuKey
  label: string
  to: string
  // activeKeys lets one navigation entry highlight across several routes, such
  // as the monitoring and alerts tabs that share one sidebar entry.
  activeKeys?: MenuKey[]
}

export interface MenuSection {
  title: string
  items: MenuDefinition[]
}

export interface AdminMenuLink {
  type: 'link'
  key: MenuKey
  label: string
  to: string
  // activeKeys lets one navigation entry highlight across several routes, such
  // as the monitoring and alerts tabs that share one sidebar entry.
  activeKeys?: MenuKey[]
  // alwaysVisible links stay in the sidebar for every console role instead of
  // being filtered by the menu permission matrix. The read-only notice center
  // uses this because it is not a configurable admin menu.
  alwaysVisible?: boolean
}

export interface AdminMenuGroup {
  type: 'group'
  label: string
  items: MenuDefinition[]
}

export type AdminMenuEntry = AdminMenuLink | AdminMenuGroup

const modelMenuItems: MenuDefinition[] = [
  { key: MenuKeys.adminModels, label: 'Model management', to: '/admin/models' },
  { key: MenuKeys.adminChannels, label: 'Channel management', to: '/admin/channels' },
  { key: MenuKeys.adminRoutes, label: 'Smart routes', to: '/admin/routes' },
  { key: MenuKeys.adminScheduling, label: 'Smart scheduling', to: '/admin/scheduling' },
  { key: MenuKeys.adminTraffic, label: 'Traffic control', to: '/admin/traffic' },
]

const operationsMenuItems: MenuDefinition[] = [
  { key: MenuKeys.adminOrganizations, label: 'Organization management', to: '/admin/organizations' },
  { key: MenuKeys.adminRecharges, label: 'Recharge management', to: '/admin/recharges' },
  { key: MenuKeys.adminUsage, label: 'Call log', to: '/admin/usage' },
  { key: MenuKeys.adminOpsSettings, label: 'Operations settings', to: '/admin/ops-settings' },
]

const adminSystemMenuItems: MenuDefinition[] = [
  { key: MenuKeys.adminUsers, label: 'User management', to: '/admin/users' },
  { key: MenuKeys.adminPermissions, label: 'Permission management', to: '/admin/permissions' },
  { key: MenuKeys.adminAnnouncements, label: 'Announcement management', to: '/admin/announcements' },
  { key: MenuKeys.adminSettings, label: 'System settings', to: '/admin/settings' },
  {
    key: MenuKeys.adminMonitor,
    label: 'Monitoring & alerts',
    to: '/admin/monitor',
    activeKeys: [MenuKeys.adminMonitor, MenuKeys.adminSystemAlerts],
  },
]

const opsSystemMenuItems: MenuDefinition[] = [
  { key: MenuKeys.adminUsers, label: 'User management', to: '/admin/users' },
  { key: MenuKeys.adminAnnouncements, label: 'Announcement management', to: '/admin/announcements' },
  {
    key: MenuKeys.adminSystemAlerts,
    label: 'Monitoring & alerts',
    to: '/admin/system-alerts',
    activeKeys: [MenuKeys.adminMonitor, MenuKeys.adminSystemAlerts],
  },
]

export const adminMenuTree: AdminMenuEntry[] = [
  { type: 'link', key: MenuKeys.adminOverview, label: 'System overview', to: '/admin/overview' },
  { type: 'group', label: 'Relay management', items: modelMenuItems },
  { type: 'group', label: 'Operations center', items: operationsMenuItems },
  { type: 'group', label: 'System management', items: adminSystemMenuItems },
]

export const opsAdminMenuTree: AdminMenuEntry[] = [
  { type: 'link', key: MenuKeys.adminOverview, label: 'Operations overview', to: '/admin/overview' },
  { type: 'group', label: 'Relay management', items: modelMenuItems },
  { type: 'group', label: 'Operations center', items: operationsMenuItems },
  { type: 'group', label: 'System management', items: opsSystemMenuItems },
]

export function flattenAdminMenus(entries: AdminMenuEntry[]): MenuDefinition[] {
  return entries.flatMap((entry) =>
    entry.type === 'group'
      ? entry.items
      : [{ key: entry.key, label: entry.label, to: entry.to }],
  )
}

export const adminMenus = flattenAdminMenus(adminMenuTree)
export const opsAdminMenus = flattenAdminMenus(opsAdminMenuTree)

export function adminMenusForRole(role: PlatformRole): MenuDefinition[] {
  return role === 'ops_admin' ? opsAdminMenus : adminMenus
}

// The permission editor lists every admin menu, including menu keys that are
// only reachable through a settings tab or another role's navigation.
export const adminMenuSections: MenuSection[] = [
  {
    title: 'Overview',
    items: [{ key: MenuKeys.adminOverview, label: 'System overview', to: '/admin/overview' }],
  },
  {
    title: 'Relay management',
    items: modelMenuItems,
  },
  {
    title: 'Operations center',
    items: operationsMenuItems,
  },
  {
    title: 'System management',
    items: [
      { key: MenuKeys.adminUsers, label: 'User management', to: '/admin/users' },
      { key: MenuKeys.adminPermissions, label: 'Permission management', to: '/admin/permissions' },
      { key: MenuKeys.adminAnnouncements, label: 'Announcement management', to: '/admin/announcements' },
      { key: MenuKeys.adminSettings, label: 'System settings', to: '/admin/settings' },
      { key: MenuKeys.adminBranding, label: 'Brand settings', to: '/admin/branding' },
      { key: MenuKeys.adminAnnouncementSettings, label: 'Announcement settings', to: '/admin/announcement-settings' },
      { key: MenuKeys.adminAudit, label: 'Operation log', to: '/admin/audit' },
      { key: MenuKeys.adminMonitor, label: 'System monitoring', to: '/admin/monitor' },
      { key: MenuKeys.adminSystemAlerts, label: 'System alerts', to: '/admin/system-alerts' },
    ],
  },
]

export const personalMenuSections: MenuSection[] = [
  {
    title: 'Personal',
    items: [
      { key: MenuKeys.personalOverview, label: 'My overview', to: '/dashboard' },
      { key: MenuKeys.personalTokens, label: 'API keys', to: '/personal/tokens' },
      { key: MenuKeys.personalUsage, label: 'Call log', to: '/personal/usage' },
      { key: MenuKeys.personalOrganizations, label: 'My organizations', to: '/organizations' },
    ],
  },
  {
    title: 'Model services',
    items: [
      { key: MenuKeys.personalTrial, label: 'Online chat', to: '/personal/trial' },
      { key: MenuKeys.personalByok, label: 'Custom relay', to: '/personal/byok' },
      { key: MenuKeys.personalWallet, label: 'Wallet', to: '/personal/wallet' },
    ],
  },
  {
    title: 'Alerts',
    items: [{ key: MenuKeys.personalAlerts, label: 'Alerts', to: '/alerts' }],
  },
]

export const personalMenus: MenuDefinition[] = personalMenuSections.flatMap((section) => section.items)

// Organization menu paths are relative to /orgs/{id}, so they are stored as
// suffixes and expanded per organization.
export interface OrgMenuDefinition {
  key: MenuKey
  label: string
  path: string
}

export const orgMenuSections: { title: string; items: OrgMenuDefinition[] }[] = [
  {
    title: 'Organization',
    items: [{ key: MenuKeys.orgOverview, label: 'Organization overview', path: '' }],
  },
  {
    title: 'Organization management',
    items: [
      { key: MenuKeys.orgDepartments, label: 'Organization structure', path: '/departments' },
      { key: MenuKeys.orgMembers, label: 'Organization members', path: '/members' },
      { key: MenuKeys.orgInvites, label: 'Invite codes', path: '/invites' },
      { key: MenuKeys.orgQuota, label: 'Quota management', path: '/quota' },
      { key: MenuKeys.orgTraffic, label: 'Traffic control', path: '/traffic' },
      { key: MenuKeys.orgUsage, label: 'Call log', path: '/usage' },
      // The organization-wide key page is kept addressable for compatibility;
      // the sidebar exposes each member's own keys under the member workspace.
      { key: MenuKeys.orgTokens, label: 'API keys', path: '/tokens' },
    ],
  },
]

export const orgMenus: OrgMenuDefinition[] = orgMenuSections.flatMap((section) => section.items)

const orgRouteMenus: { path: string; menu: MenuKey }[] = [
  { path: '', menu: MenuKeys.orgOverview },
  { path: '/quota', menu: MenuKeys.orgQuota },
  { path: '/traffic', menu: MenuKeys.orgTraffic },
  { path: '/usage', menu: MenuKeys.orgUsage },
  { path: '/members', menu: MenuKeys.orgMembers },
  { path: '/departments', menu: MenuKeys.orgDepartments },
  { path: '/invites', menu: MenuKeys.orgInvites },
  { path: '/tokens', menu: MenuKeys.orgTokens },
  { path: '/department', menu: MenuKeys.orgDepartment },
]

// orgMenuForPath returns the organization menu that owns a route. It accepts
// both /orgs/1 and /orgs/1/members style paths.
export function orgMenuForPath(pathname: string): MenuKey | null {
  const match = /^\/orgs\/\d+(\/[^/]+)?\/?$/.exec(pathname)
  if (!match) return null
  const suffix = match[1] ?? ''
  return orgRouteMenus.find((item) => item.path === suffix)?.menu ?? null
}

export function firstOrgMenuPath(orgId: number, permissions: string[]): string | null {
  const allowed = orgMenus.find((item) => orgMenuAllowed(item.key, permissions))
  return allowed ? `/orgs/${orgId}${allowed.path}` : null
}

// Members and invite codes share one tabbed page, so either permission grants
// access to that page. The page itself hides the tab the caller cannot use.
export function orgMenuAllowed(menu: MenuKey, permissions: string[]): boolean {
  if (permissions.includes(menu)) return true
  const sharedMembersPage = menu === MenuKeys.orgMembers || menu === MenuKeys.orgInvites
  return sharedMembersPage && (permissions.includes(MenuKeys.orgMembers) || permissions.includes(MenuKeys.orgInvites))
}

const routeMenus: { prefix: string; menu: MenuKey }[] = [
  { prefix: '/admin/overview', menu: MenuKeys.adminOverview },
  { prefix: '/admin/branding', menu: MenuKeys.adminBranding },
  { prefix: '/admin/permissions', menu: MenuKeys.adminPermissions },
  { prefix: '/admin/models', menu: MenuKeys.adminModels },
  { prefix: '/admin/model-series', menu: MenuKeys.adminModels },
  { prefix: '/admin/channels', menu: MenuKeys.adminChannels },
  { prefix: '/admin/routes', menu: MenuKeys.adminRoutes },
  { prefix: '/admin/scheduling', menu: MenuKeys.adminScheduling },
  { prefix: '/admin/traffic', menu: MenuKeys.adminTraffic },
  { prefix: '/admin/organizations', menu: MenuKeys.adminOrganizations },
  { prefix: '/admin/applications', menu: MenuKeys.adminOrganizations },
  { prefix: '/admin/users', menu: MenuKeys.adminUsers },
  { prefix: '/admin/recharges', menu: MenuKeys.adminRecharges },
  { prefix: '/admin/announcements', menu: MenuKeys.adminAnnouncements },
  { prefix: '/admin/audit', menu: MenuKeys.adminAudit },
  { prefix: '/admin/usage', menu: MenuKeys.adminUsage },
  { prefix: '/admin/settings', menu: MenuKeys.adminSettings },
  { prefix: '/admin/ops-settings', menu: MenuKeys.adminOpsSettings },
  { prefix: '/admin/announcement-settings', menu: MenuKeys.adminAnnouncementSettings },
  { prefix: '/admin/monitor', menu: MenuKeys.adminMonitor },
  { prefix: '/admin/system-alerts', menu: MenuKeys.adminSystemAlerts },
  { prefix: '/dashboard', menu: MenuKeys.personalOverview },
  { prefix: '/personal/tokens', menu: MenuKeys.personalTokens },
  { prefix: '/personal/usage', menu: MenuKeys.personalUsage },
  { prefix: '/personal/trial', menu: MenuKeys.personalTrial },
  { prefix: '/personal/wallet', menu: MenuKeys.personalWallet },
  { prefix: '/personal/byok', menu: MenuKeys.personalByok },
  { prefix: '/organizations', menu: MenuKeys.personalOrganizations },
  { prefix: '/alerts', menu: MenuKeys.personalAlerts },
]

function matchesPrefix(pathname: string, prefix: string) {
  return pathname === prefix || pathname.startsWith(`${prefix}/`)
}

// menuForPath returns the menu that owns a route, or null for routes that are
// not part of the configurable navigation (profile, organization workspaces).
export function menuForPath(pathname: string): MenuKey | null {
  for (const item of routeMenus) {
    if (matchesPrefix(pathname, item.prefix)) return item.menu
  }
  return null
}

export function firstMenuPath(permissions: string[], menus: MenuDefinition[]): string | null {
  const allowed = menus.find((item) => permissions.includes(item.key))
  return allowed?.to ?? null
}

export function firstAdminPath(permissions: string[], role: PlatformRole): string | null {
  return firstMenuPath(permissions, adminMenusForRole(role))
}

export function firstPersonalPath(permissions: string[]): string | null {
  return firstMenuPath(permissions, personalMenus)
}
