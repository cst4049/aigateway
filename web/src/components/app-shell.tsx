import { useEffect, useState, type ReactNode } from 'react'
import { Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Activity,
  Bell,
  BellRing,
  Boxes,
  Building2,
  ChevronDown,
  ClipboardList,
  FileClock,
  Gauge,
  KeyRound,
  LayoutDashboard,
  Megaphone,
  Menu,
  Monitor,
  Network,
  Palette,
  Route,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Ticket,
  UsersRound,
  Wallet,
  X,
} from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { isStaffRole, isOrgManagerRole, orgRoleLabel } from '@/lib/roles'
import type { Announcement, PlatformRole, SessionResponse } from '@/lib/types'
import { cn } from '@/lib/utils'
import {
  MenuKeys,
  adminMenuTree,
  menuForPath,
  opsAdminMenuTree,
  type MenuDefinition,
  type MenuKey,
} from '@/lib/menus'
import { AccountMenu } from '@/components/account-menu'
import { AnnouncementTicker } from '@/components/announcement-ticker'
import { AppTopBar } from '@/components/top-bar'
import { BrandLogo } from '@/components/brand'
import { Button, Select } from '@/components/ui'
import { dismissAnnouncement, isAnnouncementDismissed } from '@/lib/announcement-dismiss'
import { isAnnouncementPinned } from '@/lib/announcements'

interface NavItem {
  key: MenuKey
  to: string
  label: string
  icon: ReactNode
  match: (pathname: string) => boolean
  // Fixed workspace pages that are not part of the configurable permission
  // matrix stay visible for every role that can open the workspace.
  alwaysVisible?: boolean
}

interface NavSection {
  title: string
  items: NavItem[]
}

const menuIcons: Partial<Record<MenuKey, ReactNode>> = {
  [MenuKeys.adminOverview]: <Activity className="size-4" />,
  [MenuKeys.adminModels]: <Boxes className="size-4" />,
  [MenuKeys.adminChannels]: <Network className="size-4" />,
  [MenuKeys.adminRoutes]: <Route className="size-4" />,
  [MenuKeys.adminScheduling]: <SlidersHorizontal className="size-4" />,
  [MenuKeys.adminTraffic]: <Gauge className="size-4" />,
  [MenuKeys.adminOrganizations]: <Building2 className="size-4" />,
  [MenuKeys.adminUsers]: <UsersRound className="size-4" />,
  [MenuKeys.adminRecharges]: <Wallet className="size-4" />,
  [MenuKeys.adminAnnouncements]: <Megaphone className="size-4" />,
  [MenuKeys.adminUsage]: <ClipboardList className="size-4" />,
  [MenuKeys.adminPermissions]: <ShieldCheck className="size-4" />,
  [MenuKeys.adminSystemAnnouncements]: <Megaphone className="size-4" />,
  [MenuKeys.adminBranding]: <Palette className="size-4" />,
  [MenuKeys.adminSettings]: <Settings2 className="size-4" />,
  [MenuKeys.adminOpsSettings]: <Settings2 className="size-4" />,
  [MenuKeys.adminAnnouncementSettings]: <Megaphone className="size-4" />,
  [MenuKeys.adminAudit]: <FileClock className="size-4" />,
  [MenuKeys.adminMonitor]: <Monitor className="size-4" />,
  [MenuKeys.adminSystemAlerts]: <BellRing className="size-4" />,
}

const groupIcons: Record<string, ReactNode> = {
  'Model management': <Boxes className="size-4" />,
  'Operations management': <ClipboardList className="size-4" />,
  'System settings': <Settings2 className="size-4" />,
  'Platform settings': <Settings2 className="size-4" />,
  'Organization management': <Building2 className="size-4" />,
  Mine: <LayoutDashboard className="size-4" />,
}

// The personal workspace is a flat list: every page is a first-level menu.
const personalNavItems: NavItem[] = [
  { key: MenuKeys.personalOverview, to: '/dashboard', label: 'Personal overview', icon: <LayoutDashboard className="size-4" />, match: (p) => p === '/dashboard' },
  { key: MenuKeys.personalTraffic, to: '/personal/traffic', label: 'Traffic control', icon: <Gauge className="size-4" />, match: (p) => p.startsWith('/personal/traffic'), alwaysVisible: true },
  { key: MenuKeys.personalTokens, to: '/personal/tokens', label: 'API keys', icon: <KeyRound className="size-4" />, match: (p) => p.startsWith('/personal/tokens') },
  { key: MenuKeys.personalTrial, to: '/personal/trial', label: 'Online chat', icon: <Sparkles className="size-4" />, match: (p) => p.startsWith('/personal/trial') },
  { key: MenuKeys.personalUsage, to: '/personal/usage', label: 'Call log', icon: <ClipboardList className="size-4" />, match: (p) => p.startsWith('/personal/usage') },
  // "My organizations" belongs to the personal workspace only; the organization
  // workspace keeps the workspace switcher above the menu instead.
  { key: MenuKeys.personalOrganizations, to: '/organizations', label: 'My organizations', icon: <Building2 className="size-4" />, match: (p) => p.startsWith('/organizations') },
]

interface AppShellProps {
  session: SessionResponse
  children: ReactNode
}

type ViewMode = 'personal' | 'org' | 'admin'

export function AppShell(props: AppShellProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const [menuOpen, setMenuOpen] = useState(false)

  const orgMatch = /^\/orgs\/(\d+)/.exec(pathname)
  const currentOrgId = orgMatch ? Number(orgMatch[1]) : undefined
  const currentOrg = props.session.memberships.find((membership) => membership.organization_id === currentOrgId)
  const isStaff = isStaffRole(props.session.user.role)
  const user = props.session.user
  const permissions = props.session.menu_permissions ?? []
  const canOpen = (key: MenuKey) => permissions.includes(key)

  const mode: ViewMode = isStaff
    ? 'admin'
    : pathname.startsWith('/admin')
      ? 'admin'
      : currentOrg
        ? 'org'
        : 'personal'
  const canManageOrg = currentOrg ? isOrgManagerRole(currentOrg.role) : false
  const isUnitAdmin = currentOrg?.role === 'unit_admin'
  const orgBase = currentOrg ? `/orgs/${currentOrg.organization_id}` : undefined
  const orgPermissions = props.session.org_menu_permissions ?? []
  // Organization menu permissions apply to owners and admins; members keep the
  // basic organization views.
  const orgAllowed = (key: MenuKey) => !canManageOrg || orgPermissions.includes(key)
  // Administrator view: the whole organization. Only owners and admins see it.
  // The parent expands to the organization settings pages plus the
  // organization-wide traffic control and call log.
  const orgAdminSections: NavSection[] = orgBase && canManageOrg
    ? [
        {
          title: 'Organization management',
          items: [
            { key: MenuKeys.orgDepartments, to: `${orgBase}/departments`, label: 'Organization structure', icon: <Building2 className="size-4" />, match: (p) => p.startsWith(`${orgBase}/departments`) },
            { key: MenuKeys.orgMembers, to: `${orgBase}/members`, label: 'Member management', icon: <UsersRound className="size-4" />, match: (p) => p.startsWith(`${orgBase}/members`) },
            { key: MenuKeys.orgQuota, to: `${orgBase}/quota`, label: 'Quota management', icon: <Wallet className="size-4" />, match: (p) => p.startsWith(`${orgBase}/quota`) },
            { key: MenuKeys.orgInvites, to: `${orgBase}/invites`, label: 'Invite codes', icon: <Ticket className="size-4" />, match: (p) => p.startsWith(`${orgBase}/invites`) },
            { key: MenuKeys.orgTraffic, to: `${orgBase}/traffic`, label: 'Traffic control', icon: <Gauge className="size-4" />, match: (p) => p.startsWith(`${orgBase}/traffic`) },
            { key: MenuKeys.orgUsage, to: `${orgBase}/usage`, label: 'Call log', icon: <ClipboardList className="size-4" />, match: (p) => p.startsWith(`${orgBase}/usage`) },
          ],
        },
      ]
    : []
  // Department administrator view: a fixed read-only entry point. The
  // management actions will be added here later.
  const orgUnitAdminSections: NavSection[] = orgBase && isUnitAdmin
    ? [
        {
          title: 'My department',
          items: [
            { key: MenuKeys.orgDepartment, to: `${orgBase}/department`, label: 'My department', icon: <Building2 className="size-4" />, match: (p) => p.startsWith(`${orgBase}/department`), alwaysVisible: true },
          ],
        },
      ]
    : []
  // Member view: the caller's own keys, traffic and calls inside this
  // organization. Every member, including owners and admins, can open it, and
  // its data is always limited to the caller.
  const orgMemberSections: NavSection[] = orgBase
    ? [
        {
          title: 'Mine',
          items: [
            { key: MenuKeys.orgMemberOverview, to: `${orgBase}/me`, label: 'My overview', icon: <LayoutDashboard className="size-4" />, match: (p) => p === `${orgBase}/me`, alwaysVisible: true },
            { key: MenuKeys.orgMemberTraffic, to: `${orgBase}/me/traffic`, label: 'Traffic control', icon: <Gauge className="size-4" />, match: (p) => p.startsWith(`${orgBase}/me/traffic`), alwaysVisible: true },
            { key: MenuKeys.orgMemberTokens, to: `${orgBase}/me/tokens`, label: 'API keys', icon: <KeyRound className="size-4" />, match: (p) => p.startsWith(`${orgBase}/me/tokens`), alwaysVisible: true },
            { key: MenuKeys.orgMemberChat, to: `${orgBase}/me/chat`, label: 'Online chat', icon: <Sparkles className="size-4" />, match: (p) => p.startsWith(`${orgBase}/me/chat`), alwaysVisible: true },
            { key: MenuKeys.orgMemberUsage, to: `${orgBase}/me/usage`, label: 'Call log', icon: <ClipboardList className="size-4" />, match: (p) => p.startsWith(`${orgBase}/me/usage`), alwaysVisible: true },
          ],
        },
      ]
    : []

  useEffect(() => {
    setMenuOpen(false)
  }, [pathname])

  return (
    <div className="min-h-screen">
      <AnnouncementTicker userID={user.id} />
      <AppTopBar
        leading={
          <button
            type="button"
            className="rounded-lg p-2 text-muted-foreground hover:bg-muted lg:hidden"
            aria-label={t('Open menu')}
            onClick={() => setMenuOpen(true)}
          >
            <Menu className="size-5" aria-hidden="true" />
          </button>
        }
        actions={
          <>{!isStaff && canOpen(MenuKeys.personalAlerts) ? <AlertBell /> : null}</>
        }
        account={<AccountMenu user={user} />}
      />

      <div className="lg:grid lg:grid-cols-[260px_minmax(0,1fr)] lg:min-h-[calc(100vh-4rem)]">
      <aside
        className={cn(
          'fixed inset-y-0 left-0 z-40 flex w-[260px] flex-col bg-card text-foreground transition-transform lg:static lg:translate-x-0',
          menuOpen ? 'translate-x-0' : '-translate-x-full',
        )}
      >
        <div className="flex h-16 items-center justify-between border-b border-border px-5 lg:hidden">
          <Link to="/" aria-label={t('Home')} title={t('Home')} className="flex items-center gap-2.5 text-foreground">
            <BrandLogo boxClassName="bg-indigo-500/15 text-indigo-600 dark:text-indigo-300" nameClassName="text-foreground" />
          </Link>
          <button
            type="button"
            className="rounded-lg p-1.5 text-muted-foreground hover:bg-muted lg:hidden"
            aria-label={t('Close menu')}
            onClick={() => setMenuOpen(false)}
          >
            <X className="size-4" aria-hidden="true" />
          </button>
        </div>

        {!isStaff ? (
          <div className="border-b border-border px-5 py-4">
            <p className="text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">
              {t(mode === 'org' ? 'Organization workspace' : 'Personal workspace')}
            </p>
            {props.session.memberships.length > 0 ? (
              <Select
                className="mt-2 h-9"
                aria-label={t('Switch organization')}
                value={mode === 'org' && currentOrg ? String(currentOrg.organization_id) : 'personal'}
                onChange={(event) => {
                  const value = event.target.value
                  if (value === 'personal') {
                    void navigate({ to: '/dashboard' })
                  } else {
                    void navigate({ to: '/orgs/$orgId', params: { orgId: value } })
                  }
                }}
              >
                <option value="personal">{t('Personal space')}</option>
                {props.session.memberships.map((membership) => (
                  <option key={membership.organization_id} value={String(membership.organization_id)}>
                    {membership.name} · {t(orgRoleLabel(membership.role))}
                  </option>
                ))}
              </Select>
            ) : (
              <p className="mt-1 text-xs text-muted-foreground">
                {t('No organizations yet. Join one with an invite code or apply to create one.')}
              </p>
            )}
          </div>
        ) : null}

        <nav className="flex-1 space-y-2 overflow-y-auto px-3 py-5" aria-label={t('Menu')}>
          {mode === 'admin' ? (
            <AdminSidebar role={user.role} allowed={canOpen} pathname={pathname} />
          ) : mode === 'org' && currentOrg && orgBase ? (
            <>
              {canManageOrg ? (
                <>
                  {orgAllowed(MenuKeys.orgOverview) ? (
                    <SidebarLink
                      to={orgBase}
                      label={t('Organization overview')}
                      icon={<LayoutDashboard className="size-4" />}
                      active={pathname === orgBase}
                    />
                  ) : null}
                  <SidebarSections sections={orgAdminSections} allowed={orgAllowed} pathname={pathname} />
                </>
              ) : null}
              {isUnitAdmin ? (
                <SidebarSections sections={orgUnitAdminSections} allowed={orgAllowed} pathname={pathname} />
              ) : null}
              <SidebarSections sections={orgMemberSections} allowed={orgAllowed} pathname={pathname} />
            </>
          ) : (
            personalNavItems
              .filter((item) => item.alwaysVisible || canOpen(item.key))
              .map((item) => (
                <SidebarLink
                  key={item.key}
                  to={item.to}
                  label={t(item.label)}
                  icon={item.icon}
                  active={item.match(pathname)}
                />
              ))
          )}
          {/* The console menu already carries the notice center under Permission
              management. The personal and organization workspaces show it as a
              first-level link, scoped to their own workspace. */}
          {mode === 'admin' ? null : (
            <SidebarLink
              to={mode === 'org' && orgBase ? `${orgBase}/announcements` : '/system-announcements'}
              label={t('System announcements')}
              icon={<Megaphone className="size-4" />}
              active={mode === 'org' && orgBase ? pathname === `${orgBase}/announcements` : pathname === '/system-announcements'}
            />
          )}
        </nav>
      </aside>

      {menuOpen ? (
        <button
          type="button"
          className="fixed inset-0 z-30 bg-slate-950/50 lg:hidden"
          aria-label={t('Close menu')}
          onClick={() => setMenuOpen(false)}
        />
      ) : null}

      <main className="mx-auto w-full max-w-7xl min-w-0 px-4 py-6 lg:px-8">
        <PasswordExpiryBanner expired={props.session.password_expired} />
        <AnnouncementBanner userID={user.id} />
        {props.children}
      </main>
      </div>
    </div>
  )
}

function AlertBell() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const unread = useQuery({
    queryKey: queryKeys.alertUnread,
    queryFn: () => api<{ count: number }>('/me/alerts/unread-count'),
    staleTime: 30_000,
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  })
  const count = unread.data?.count ?? 0
  return (
    <Button
      variant="ghost"
      size="sm"
      className="relative px-2"
      aria-label={count > 0 ? t('Alerts, {{count}} unread', { count }) : t('Alerts')}
      title={t('Alerts')}
      onClick={() => void navigate({ to: '/alerts' })}
    >
      <Bell className="size-4" aria-hidden="true" />
      {count > 0 ? (
        <span className="absolute -right-0.5 -top-0.5 flex min-w-4 items-center justify-center rounded-full bg-danger px-1 text-[10px] font-semibold leading-4 text-danger-foreground">
          {count > 99 ? '99+' : count}
        </span>
      ) : null}
    </Button>
  )
}

function PasswordExpiryBanner(props: { expired: boolean }) {
  const { t } = useTranslation()
  const [dismissed, setDismissed] = useState(false)
  if (!props.expired || dismissed) {
    return null
  }
  return (
    <div role="status" className="mb-6 flex items-start gap-3 rounded-xl border border-amber-300/60 bg-amber-50/60 px-4 py-3 text-sm">
      <KeyRound className="mt-0.5 size-4 shrink-0 text-amber-700" aria-hidden="true" />
      <div className="min-w-0 flex-1">
        <p className="font-medium text-amber-900">{t('Your password is due for a change')}</p>
        <p className="mt-1 text-amber-800">
          {t('The platform recommends changing your password periodically. You can continue using the console; this is only a reminder.')}{' '}
          <Link to="/profile" className="font-medium underline underline-offset-2">{t('Change password')}</Link>
        </p>
      </div>
      <button
        type="button"
        aria-label={t('Dismiss')}
        className="rounded-md p-1 text-amber-700 hover:bg-amber-500/10"
        onClick={() => setDismissed(true)}
      >
        <X className="size-4" aria-hidden="true" />
      </button>
    </div>
  )
}

function AnnouncementBanner(props: { userID: number }) {
  const { t } = useTranslation()
  // Dismissals live in browser storage, so a revision counter re-reads them
  // after the user dismisses a notice.
  const [, setRevision] = useState(0)
  const announcements = useQuery({
    queryKey: ['announcements'],
    queryFn: () => api<Announcement[]>('/announcements'),
    staleTime: 60_000,
  })
  // Pinned notices scroll in the ticker above the top bar instead of repeating
  // here. The API already excludes expired and pending notices.
  const visible = (announcements.data ?? []).filter(
    (item) => !isAnnouncementPinned(item) && !isAnnouncementDismissed(props.userID, item),
  )
  if (visible.length === 0) {
    return null
  }
  return (
    <div className="mb-6 space-y-2">
      {visible.map((item) => (
        <div
          key={item.id}
          role="status"
          className={cn(
            'flex items-start gap-3 rounded-xl border px-4 py-3 text-sm',
            item.level === 'critical'
              ? 'border-danger/30 bg-danger/5'
              : item.level === 'warning'
                ? 'border-amber-300/60 bg-amber-50/60'
                : 'border-primary/20 bg-accent',
          )}
        >
          <Megaphone className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <p className="font-medium">{item.title}</p>
            </div>
            <p className="mt-1 whitespace-pre-wrap text-muted-foreground">{item.body}</p>
          </div>
          <button
            type="button"
            aria-label={t('Dismiss')}
            className="rounded-md p-1 text-muted-foreground hover:bg-black/5"
            onClick={() => {
              dismissAnnouncement(props.userID, item)
              setRevision((current) => current + 1)
            }}
          >
            <X className="size-4" aria-hidden="true" />
          </button>
        </div>
      ))}
    </div>
  )
}

function AdminSidebar(props: {
  role: PlatformRole
  allowed: (key: MenuKey) => boolean
  pathname: string
}) {
  const { t } = useTranslation()
  const entries = props.role === 'ops_admin' ? opsAdminMenuTree : adminMenuTree
  return (
    <div className="space-y-2">
      {entries.map((entry) => {
        if (entry.type === 'group') {
          return (
            <SidebarMenuGroup
              key={entry.label}
              entry={entry}
              allowed={props.allowed}
              pathname={props.pathname}
            />
          )
        }
        if (!entry.alwaysVisible && !props.allowed(entry.key)) return null
        return (
          <SidebarLink
            key={entry.key}
            to={entry.to}
            label={t(entry.label)}
            icon={menuIcons[entry.key] ?? <Settings2 className="size-4" />}
            active={menuForPath(props.pathname) === entry.key || (entry.alwaysVisible === true && props.pathname === entry.to)}
          />
        )
      })}
    </div>
  )
}

function SidebarMenuGroup(props: {
  entry: { label: string; items: MenuDefinition[] }
  allowed: (key: MenuKey) => boolean
  pathname: string
}) {
  const { t } = useTranslation()
  const items = props.entry.items.filter((item) => props.allowed(item.key))
  const active = items.some((item) => menuForPath(props.pathname) === item.key)
  const [open, setOpen] = useState(active)

  useEffect(() => {
    if (active) setOpen(true)
  }, [active])

  if (items.length === 0) return null

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((current) => !current)}
        className={cn(
          'flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors',
          active ? 'bg-muted font-medium text-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
        )}
      >
        <span className={cn(active ? 'text-foreground' : 'text-muted-foreground')}>
          {groupIcons[props.entry.label] ?? <Settings2 className="size-4" />}
        </span>
        <span className="flex-1 truncate text-left">{t(props.entry.label)}</span>
        <ChevronDown
          className={cn('size-4 text-muted-foreground transition-transform', open ? 'rotate-0' : '-rotate-90')}
          aria-hidden="true"
        />
      </button>
      {open ? (
        <div className="ml-4 mt-1 space-y-1 border-l border-border pl-2">
          {items.map((item) => (
            <SidebarLink
              key={item.key}
              to={item.to}
              label={t(item.label)}
              icon={menuIcons[item.key] ?? <Settings2 className="size-4" />}
              active={menuForPath(props.pathname) === item.key}
              nested
            />
          ))}
        </div>
      ) : null}
    </div>
  )
}

// SidebarSections renders each section as a collapsible parent. Only menus
// with children get a disclosure arrow; links stay flat. A parent opens
// automatically when one of its children is the current page, and a section
// disappears entirely when none of its items survive the role filter.
function SidebarSections(props: {
  sections: NavSection[]
  allowed: (key: MenuKey) => boolean
  pathname: string
}) {
  return (
    <>
      {props.sections.map((section) => (
        <SidebarSection key={section.title} section={section} allowed={props.allowed} pathname={props.pathname} />
      ))}
    </>
  )
}

function SidebarSection(props: {
  section: NavSection
  allowed: (key: MenuKey) => boolean
  pathname: string
}) {
  const { t } = useTranslation()
  const items = props.section.items.filter((item) => item.alwaysVisible || props.allowed(item.key))
  const active = items.some((item) => item.match(props.pathname))
  const [open, setOpen] = useState(active)

  useEffect(() => {
    if (active) setOpen(true)
  }, [active])

  if (items.length === 0) return null

  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((current) => !current)}
        className={cn(
          'flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors',
          active ? 'bg-muted font-medium text-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
        )}
      >
        <span className={cn(active ? 'text-foreground' : 'text-muted-foreground')}>
          {groupIcons[props.section.title] ?? <Settings2 className="size-4" />}
        </span>
        <span className="flex-1 truncate text-left">{t(props.section.title)}</span>
        <ChevronDown
          className={cn('size-4 text-muted-foreground transition-transform', open ? 'rotate-0' : '-rotate-90')}
          aria-hidden="true"
        />
      </button>
      {open ? (
        <div className="ml-4 mt-1 space-y-1 border-l border-border pl-2">
          {items.map((item) => (
            <SidebarLink
              key={item.key}
              to={item.to}
              label={t(item.label)}
              icon={item.icon}
              active={item.match(props.pathname)}
              nested
            />
          ))}
        </div>
      ) : null}
    </div>
  )
}

function SidebarLink(props: { to: string; label: string; icon: ReactNode; active: boolean; nested?: boolean }) {
  return (
    <Link
      to={props.to as never}
      aria-current={props.active ? 'page' : undefined}
      className={cn(
        'flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition-colors',
        props.nested && 'px-2.5 py-1.5 text-[13px]',
        props.active ? 'bg-muted font-medium text-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground',
      )}
    >
      <span className={cn(props.active ? 'text-foreground' : 'text-muted-foreground')}>{props.icon}</span>
      <span className="flex-1 truncate">{props.label}</span>
    </Link>
  )
}
