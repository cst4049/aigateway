import { QueryClient } from '@tanstack/react-query'
import { Outlet, createRootRouteWithContext, createRoute, createRouter, redirect, Navigate } from '@tanstack/react-router'
import type { SessionResponse } from '@/lib/types'
import { queryKeys, sessionQuery, useSession } from '@/lib/queries'
import { firstAdminPath, firstOrgMenuPath, firstPersonalPath, menuForPath, orgMenuAllowed, orgMenuForPath } from '@/lib/menus'
import { isOrgManagerRole, isStaffRole } from '@/lib/roles'
import { Spinner } from '@/components/ui'
import { BrandDocumentTitle } from '@/components/brand'
import { AppShell } from '@/components/app-shell'
import { PublicShell } from '@/components/public-shell'
import { LoginPage, RegisterPage, ChangePasswordPage } from '@/routes/auth'
import { HomePage } from '@/routes/public/landing'
import { ModelPlazaPage } from '@/routes/public/home'
import { DocsPage } from '@/routes/public/docs'
import { ModelTrialPage } from '@/routes/public/trial'
import { RouteTrialPage } from '@/routes/public/route-trial'
import { PublicModelComparisonPage } from '@/routes/public/compare'
import { DashboardPage } from '@/routes/dashboard'
import { OrganizationsPage } from '@/routes/organizations'
import { ProfilePage } from '@/routes/profile'
import { OrgLayout } from '@/routes/org/layout'
import { OrgOverviewPage } from '@/routes/org/overview'
import { OrgMembersPage } from '@/routes/org/members'
import { OrgDepartmentsPage } from '@/routes/org/departments'
import { OrgDepartmentPage } from '@/routes/org/department'
import { OrgTokensPage } from '@/routes/org/tokens'
import { OrgQuotaPage } from '@/routes/org/quota'
import { OrgTrafficPage } from '@/routes/org/traffic'
import { OrgUsagePage } from '@/routes/org/usage'
import { OrgMemberOverviewPage } from '@/routes/org/me'
import { OrgMemberTrafficPage } from '@/routes/org/me-traffic'
import { OrgMemberTokensPage } from '@/routes/org/me-tokens'
import { OrgMemberChatPage } from '@/routes/org/me-chat'
import { OrgMemberUsagePage } from '@/routes/org/me-usage'
import { PersonalTokensPage } from '@/routes/personal/tokens'
import { PersonalBYOKPage } from '@/routes/personal/byok'
import { PersonalTrafficPage } from '@/routes/personal/traffic'
import { PersonalTrialPage } from '@/routes/personal/trial'
import { PersonalWalletPage } from '@/routes/personal/wallet'
import { PersonalUsagePage } from '@/routes/personal/usage'
import { SystemAnnouncementsPage } from '@/routes/system-announcements'
import { NotificationsPage } from '@/routes/notifications'
import { AdminLayout } from '@/routes/admin/layout'
import { AdminOverviewPage } from '@/routes/admin/overview'
import { AdminUsersPage } from '@/routes/admin/users'
import { AdminOrganizationsPage } from '@/routes/admin/organizations'
import { AdminRechargesPage } from '@/routes/admin/recharges'
import { AdminApplicationsPage } from '@/routes/admin/applications'
import { AdminAnnouncementsPage } from '@/routes/admin/announcements'
import { AdminAuditPage } from '@/routes/admin/audit'
import { AdminChannelsPage } from '@/routes/admin/channels'
import { AdminModelsPage } from '@/routes/admin/models'
import { AdminRoutesPage } from '@/routes/admin/routes'
import { AdminSchedulingPage } from '@/routes/admin/scheduling'
import { AdminTrafficPage } from '@/routes/admin/traffic'
import { AdminBrandingPage } from '@/routes/admin/branding'
import { AdminPermissionsPage } from '@/routes/admin/permissions'
import { AdminSettingsPage } from '@/routes/admin/settings'
import { AdminOpsSettingsPage } from '@/routes/admin/ops-settings'
import { AdminUsagePage } from '@/routes/admin/usage'
import { AdminAnnouncementSettingsPage } from '@/routes/admin/announcement-settings'
import { AdminMonitoringPage } from '@/routes/admin/monitoring'

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
      staleTime: 30_000,
    },
  },
})

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: RootComponent,
  notFoundComponent: NotFound,
})

function RootComponent() {
  return (
    <>
      <BrandDocumentTitle />
      <Outlet />
    </>
  )
}

function NotFound() {
  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-3 px-4 text-center">
      <p className="text-3xl font-semibold">404</p>
      <p className="text-sm text-muted-foreground">This page does not exist.</p>
      <a href="/" className="text-sm font-medium text-primary hover:underline">Go home</a>
    </div>
  )
}

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  component: LoginPage,
})

const registerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/register',
  component: RegisterPage,
})

function PublicLayout() {
  return (
    <PublicShell>
      <Outlet />
    </PublicShell>
  )
}

const publicLayoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: '_public',
  component: PublicLayout,
})

const homeRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/',
  component: HomePage,
})

const modelPlazaRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/models',
  component: ModelPlazaPage,
})

const docsRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/docs',
  component: DocsPage,
})

const modelTrialRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/models/$modelId',
  component: ModelTrialRouteComponent,
})

function ModelTrialRouteComponent() {
  const { modelId } = modelTrialRoute.useParams()
  return <ModelTrialPage modelId={Number(modelId)} />
}

const routeTrialRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/routes/$routeId',
  component: RouteTrialRouteComponent,
})

function RouteTrialRouteComponent() {
  const { routeId } = routeTrialRoute.useParams()
  return <RouteTrialPage routeId={Number(routeId)} />
}

const publicCompareRoute = createRoute({
  getParentRoute: () => publicLayoutRoute,
  path: '/compare',
  component: PublicModelComparisonPage,
})

const sessionLayoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: '_session',
  beforeLoad: async ({ context, location }) => {
    let session: SessionResponse | null = null
    try {
      session = await context.queryClient.ensureQueryData(sessionQuery)
    } catch {
      session = null
    }
    if (!session) {
      throw redirect({ to: '/login' })
    }
    if (session.user.must_change_password && location.pathname !== '/change-password') {
      throw redirect({ to: '/change-password' })
    }
    return { session }
  },
  component: Outlet,
})

const changePasswordRoute = createRoute({
  getParentRoute: () => sessionLayoutRoute,
  path: '/change-password',
  component: ChangePasswordPage,
})

function AppLayout() {
  const session = useSession()
  if (!session.data) {
    return <div className="flex min-h-screen items-center justify-center"><Spinner /></div>
  }
  return (
    <AppShell session={session.data}>
      <Outlet />
    </AppShell>
  )
}

const appLayoutRoute = createRoute({
  getParentRoute: () => sessionLayoutRoute,
  id: '_app',
  beforeLoad: ({ context, location }) => {
    const session = context.queryClient.getQueryData<SessionResponse>(queryKeys.session)
    if (!session) {
      return
    }
    const permissions = session.menu_permissions ?? []
    // Administrators manage the platform only. Profiles stay reachable so they
    // can maintain their own account, but personal wallets and organizations
    // are not part of their workspace.
    if (isStaffRole(session.user.role)) {
      if (
        location.pathname === '/profile' ||
        location.pathname === '/notifications' ||
        location.pathname === '/system-announcements'
      ) {
        return
      }
      if (!location.pathname.startsWith('/admin')) {
        throw redirect({ to: (firstAdminPath(permissions, session.user.role) ?? '/profile') as never })
      }
      const menu = menuForPath(location.pathname)
      if (menu && !permissions.includes(menu)) {
        throw redirect({ to: (firstAdminPath(permissions, session.user.role) ?? '/profile') as never })
      }
      return
    }
    // Owners and admins only see the organization menus their role was
    // granted. Members keep the basic organization views.
    const orgMatch = /^\/orgs\/(\d+)/.exec(location.pathname)
    if (orgMatch) {
      const orgId = Number(orgMatch[1])
      const membership = session.memberships.find((item) => item.organization_id === orgId)
      const menu = orgMenuForPath(location.pathname)
      const orgPermissions = session.org_menu_permissions ?? []
      if (membership && isOrgManagerRole(membership.role) && menu && !orgMenuAllowed(menu, orgPermissions)) {
        throw redirect({ to: (firstOrgMenuPath(orgId, orgPermissions) ?? '/organizations') as never })
      }
    }
    // Regular accounts only see the personal menus their role was granted.
    const menu = menuForPath(location.pathname)
    if (menu && !permissions.includes(menu)) {
      throw redirect({ to: (firstPersonalPath(permissions) ?? '/profile') as never })
    }
  },
  component: AppLayout,
})

const dashboardRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/dashboard',
  component: DashboardPage,
})

const organizationsRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/organizations',
  component: OrganizationsPage,
})

const profileRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/profile',
  component: ProfilePage,
})

const orgLayoutRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/orgs/$orgId',
  component: OrgLayoutComponent,
})

function OrgLayoutComponent() {
  const { orgId } = orgLayoutRoute.useParams()
  return <OrgLayout orgId={Number(orgId)} />
}

const orgOverviewRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: '/',
  component: OrgOverviewPage,
})

function OrgMembersRouteComponent() {
  return <OrgMembersPage initialTab="members" />
}

const orgMembersRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'members',
  component: OrgMembersRouteComponent,
})

const orgDepartmentsRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'departments',
  component: OrgDepartmentsPage,
})

// Department administrators get a fixed read-only workspace for their own
// department. The page reserves the location for future management actions.
const orgDepartmentRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'department',
  component: OrgDepartmentPage,
})

function OrgInvitesRouteComponent() {
  return <OrgMembersPage initialTab="invites" />
}

const orgInvitesRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'invites',
  component: OrgInvitesRouteComponent,
})

const orgTokensRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'tokens',
  component: OrgTokensPage,
})

const orgQuotaRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'quota',
  component: OrgQuotaPage,
})

const orgTrafficRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'traffic',
  component: OrgTrafficPage,
})

const orgUsageRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'usage',
  component: OrgUsagePage,
})

// Member view: the caller's own data inside this organization. These pages
// exist for every member, including owners and admins.
const orgMemberOverviewRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'me',
  component: OrgMemberOverviewPage,
})

const orgMemberTrafficRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'me/traffic',
  component: OrgMemberTrafficPage,
})

const orgMemberTokensRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'me/tokens',
  component: OrgMemberTokensPage,
})

const orgMemberChatRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'me/chat',
  component: OrgMemberChatPage,
})

const orgMemberUsageRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'me/usage',
  component: OrgMemberUsagePage,
})

// Organization announcements stay inside the organization workspace, so
// opening the notice center never drops the caller back into personal space.
const orgAnnouncementsRoute = createRoute({
  getParentRoute: () => orgLayoutRoute,
  path: 'announcements',
  component: SystemAnnouncementsPage,
})

const personalTokensRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/tokens',
  component: PersonalTokensPage,
})

const personalTrafficRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/traffic',
  component: PersonalTrafficPage,
})

const personalTrialRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/trial',
  component: PersonalTrialPage,
})

const personalWalletRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/wallet',
  component: PersonalWalletPage,
})

const personalByokRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/byok',
  component: PersonalBYOKPage,
})

const personalUsageRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/personal/usage',
  component: PersonalUsagePage,
})

function NotificationsRouteComponent(props: { initialTab?: 'personal' | 'announcements' }) {
  return <NotificationsPage initialTab={props.initialTab} />
}

const notificationsRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/notifications',
  component: () => <NotificationsRouteComponent />,
})

const alertsRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/alerts',
  component: () => <NotificationsRouteComponent initialTab="personal" />,
})

const systemAnnouncementsRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/system-announcements',
  component: () => <NotificationsRouteComponent initialTab="announcements" />,
})

const adminLayoutRoute = createRoute({
  getParentRoute: () => appLayoutRoute,
  path: '/admin',
  beforeLoad: ({ context }) => {
    const session = context.queryClient.getQueryData<SessionResponse>(queryKeys.session)
    if (!session || !isStaffRole(session.user.role)) {
      throw redirect({ to: '/dashboard' })
    }
  },
  component: AdminLayout,
})

function AdminHome() {
  const session = useSession()
  const role = session.data?.user.role ?? 'normal'
  const home = firstAdminPath(session.data?.menu_permissions ?? [], role) ?? '/profile'
  return <Navigate to={home as never} replace />
}

const adminHomeRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: '/',
  component: AdminHome,
})

const adminOverviewRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'overview',
  component: AdminOverviewPage,
})

const adminSettingsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'settings',
  component: AdminSettingsPage,
})

const adminBrandingRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'branding',
  component: AdminBrandingPage,
})

const adminPermissionsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'permissions',
  component: AdminPermissionsPage,
})

const adminUsersRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'users',
  component: AdminUsersPage,
})

const adminOrganizationsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'organizations',
  component: AdminOrganizationsPage,
})

const adminRechargesRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'recharges',
  component: AdminRechargesPage,
})

const adminApplicationsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'applications',
  component: AdminApplicationsPage,
})

const adminAnnouncementsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'announcements',
  component: AdminAnnouncementsPage,
})

const adminAuditRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'audit',
  component: AdminAuditPage,
})

const adminChannelsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'channels',
  component: AdminChannelsPage,
})

const adminModelsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'models',
  component: AdminModelsPage,
})

const adminRoutesRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'routes',
  component: AdminRoutesPage,
})

const adminSchedulingRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'scheduling',
  component: AdminSchedulingPage,
})

const adminTrafficRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'traffic',
  component: AdminTrafficPage,
})

function AdminMonitorRouteComponent() {
  return <AdminMonitoringPage initialTab="monitor" />
}

function AdminSystemAlertsRouteComponent() {
  return <AdminMonitoringPage initialTab="alerts" />
}

const adminMonitorRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'monitor',
  component: AdminMonitorRouteComponent,
})

const adminSystemAlertsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'system-alerts',
  component: AdminSystemAlertsRouteComponent,
})

const adminAnnouncementSettingsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'announcement-settings',
  component: AdminAnnouncementSettingsPage,
})

const adminOpsSettingsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'ops-settings',
  component: AdminOpsSettingsPage,
})

const adminUsageRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: 'usage',
  component: AdminUsagePage,
})

const routeTree = rootRoute.addChildren([
  loginRoute,
  registerRoute,
  publicLayoutRoute.addChildren([homeRoute, modelPlazaRoute, docsRoute, modelTrialRoute, routeTrialRoute, publicCompareRoute]),
  sessionLayoutRoute.addChildren([
    changePasswordRoute,
    appLayoutRoute.addChildren([
      dashboardRoute,
      organizationsRoute,
      profileRoute,
      personalTokensRoute,
      personalTrafficRoute,
      personalTrialRoute,
      personalWalletRoute,
      personalByokRoute,
      personalUsageRoute,
      notificationsRoute,
      alertsRoute,
      systemAnnouncementsRoute,
      orgLayoutRoute.addChildren([
        orgOverviewRoute,
        orgMembersRoute,
        orgDepartmentsRoute,
        orgDepartmentRoute,
        orgInvitesRoute,
        orgTokensRoute,
        orgQuotaRoute,
        orgTrafficRoute,
        orgUsageRoute,
        orgMemberOverviewRoute,
        orgMemberTrafficRoute,
        orgMemberTokensRoute,
        orgMemberChatRoute,
        orgMemberUsageRoute,
        orgAnnouncementsRoute,
      ]),
      adminLayoutRoute.addChildren([
        adminHomeRoute,
        adminOverviewRoute,
        adminUsersRoute,
        adminOrganizationsRoute,
        adminRechargesRoute,
        adminApplicationsRoute,
        adminAnnouncementsRoute,
        adminAuditRoute,
        adminChannelsRoute,
        adminModelsRoute,
        adminRoutesRoute,
        adminSchedulingRoute,
        adminTrafficRoute,
        adminMonitorRoute,
        adminSystemAlertsRoute,
        adminAnnouncementSettingsRoute,
        adminOpsSettingsRoute,
        adminSettingsRoute,
        adminBrandingRoute,
        adminPermissionsRoute,
        adminUsageRoute,
      ]),
    ]),
  ]),
])

export const router = createRouter({
  routeTree,
  context: { queryClient },
  // Preloading on hover runs each route's beforeLoad, and the session guard
  // redirects signed-out visitors to /login. That made a mere hover over the
  // top navigation jump away from the page. Load routes on click instead.
  defaultPreload: false,
  scrollRestoration: true,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
