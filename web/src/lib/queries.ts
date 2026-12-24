import { queryOptions, useQuery, type QueryClient } from '@tanstack/react-query'
import { api, setCSRFToken } from './api'
import type { AuthConfig, Branding, PublicSession, SessionResponse } from './types'

export const queryKeys = {
  session: ['session'] as const,
  publicSession: ['public', 'session'] as const,
  branding: ['public', 'branding'] as const,
  authConfig: ['public', 'auth-config'] as const,
  catalog: ['public', 'models'] as const,
  publicModelSeries: ['public', 'model-series'] as const,
  publicModelFilterOptions: ['public', 'model-filter-options'] as const,
  catalogRoutes: ['public', 'routes'] as const,
  catalogModel: (modelId: number) => ['public', 'models', modelId] as const,
  catalogRoute: (routeId: number) => ['public', 'routes', routeId] as const,
  modelHealth: (modelId: number, window: string) => ['public', 'models', modelId, 'health', window] as const,
  channelHealth: (channelId: number, window: string) => ['admin', 'channels', channelId, 'health', window] as const,
  monitorHealth: (window: string) => ['admin', 'monitor', 'health', window] as const,
  monitorSystem: (window: string) => ['admin', 'monitor', 'system', window] as const,
  systemAlerts: (status: string, search: string, page: number) => ['admin', 'system-alerts', status, search, page] as const,
  channels: (apiBase: string) => ['llm', 'channels', apiBase] as const,
  managedModels: (apiBase: string) => ['llm', 'models', apiBase] as const,
  smartRoutes: ['llm', 'routes'] as const,
  scheduling: ['llm', 'scheduling'] as const,
  modelSeries: ['llm', 'series'] as const,
  tokens: (apiBase: string) => ['llm', 'tokens', apiBase] as const,
  wallet: ['me', 'wallet'] as const,
  byok: ['me', 'byok'] as const,
  alertRules: ['me', 'alert-rules'] as const,
  alerts: (page: number) => ['me', 'alerts', page] as const,
  alertUnread: ['me', 'alerts', 'unread'] as const,
  trialModels: ['me', 'trial', 'models'] as const,
  personalOverview: (window: string) => ['me', 'overview', window] as const,
  personalUsage: (model: string, page: number) => ['me', 'usage', model, page] as const,
  personalUsageChain: (usageId: number) => ['me', 'usage', usageId, 'chain'] as const,
  personalUsagePayload: (usageId: number) => ['me', 'usage', usageId, 'payload'] as const,
  orgOverview: (orgId: number, window: string) => ['org', orgId, 'overview', window] as const,
  orgUsage: (orgId: number, model: string, page: number) => ['org', orgId, 'usage', model, page] as const,
  // Member-view keys always describe the caller's own data inside one
  // organization; they are never shared with the manager overview.
  orgMemberOverview: (orgId: number, window: string) => ['org', orgId, 'me', 'overview', window] as const,
  orgMemberUsage: (orgId: number, model: string, page: number) => ['org', orgId, 'me', 'usage', model, page] as const,
  adminOverview: (window: string) => ['admin', 'overview', window] as const,
  adminUsage: (model: string, page: number) => ['admin', 'usage', model, page] as const,
  adminUsageChain: (usageId: number) => ['admin', 'usage', usageId, 'chain'] as const,
  adminUsagePayload: (usageId: number) => ['admin', 'usage', usageId, 'payload'] as const,
  settings: ['admin', 'settings'] as const,
  securitySettings: ['admin', 'security'] as const,
  passwordPolicy: ['admin', 'password-policy'] as const,
  registrationSettings: ['admin', 'registration-settings'] as const,
  notificationSettings: ['admin', 'notification-settings'] as const,
  license: ['admin', 'license'] as const,
  menuPermissions: ['admin', 'permissions'] as const,
  orgQuota: (orgId: number) => ['org', orgId, 'quota'] as const,
  orgUsageOverview: (orgId: number, window: string) => ['org', orgId, 'usage-overview', window] as const,
  memberships: ['memberships'] as const,
  applications: ['applications'] as const,
  org: (orgId: number) => ['org', orgId] as const,
  orgMembers: (orgId: number) => ['org', orgId, 'members'] as const,
  orgUnits: (orgId: number) => ['org', orgId, 'units'] as const,
  orgInvites: (orgId: number) => ['org', orgId, 'invites'] as const,
  sessions: ['sessions'] as const,
  adminUsers: (search: string, page: number) => ['admin', 'users', search, page] as const,
  adminUser: (userId: number) => ['admin', 'user', userId] as const,
  adminOrgs: (search: string, status: string, page: number) => ['admin', 'orgs', search, status, page] as const,
  adminApplications: (status: string, page: number) => ['admin', 'applications', status, page] as const,
  adminAudit: (search: string, orgId: string, page: number) => ['admin', 'audit', search, orgId, page] as const,
  adminRecharges: (search: string, ownerType: string, kind: string, page: number) =>
    ['admin', 'recharges', 'list', search, ownerType, kind, page] as const,
}

export const alertUnreadQuery = queryOptions<{ count: number }>({
  queryKey: queryKeys.alertUnread,
  queryFn: () => api<{ count: number }>('/me/alerts/unread-count'),
  staleTime: 30_000,
  refetchInterval: 60_000,
  refetchOnWindowFocus: true,
})

export const sessionQuery = queryOptions<SessionResponse>({
  queryKey: queryKeys.session,
  queryFn: async ({ client }) => {
    const session = await api<SessionResponse>('/auth/session')
    setCSRFToken(session.csrf_token)
    // The public header reads the public session; echoing the console session
    // here means the first trip from the console back to the home page renders
    // the signed-in header immediately instead of a loading placeholder.
    cachePublicSession(client, session)
    return session
  },
  retry: false,
  staleTime: 60_000,
})

export function useSession() {
  return useQuery(sessionQuery)
}

export const publicSessionQuery = queryOptions<PublicSession>({
  queryKey: queryKeys.publicSession,
  queryFn: async () => {
    const session = await api<PublicSession>('/public/session')
    if (session.authenticated && session.csrf_token) {
      setCSRFToken(session.csrf_token)
    }
    return session
  },
  retry: false,
  staleTime: 0,
})

export function usePublicSession() {
  return useQuery(publicSessionQuery)
}

// rememberSession stores a freshly issued session under both keys. The public
// header reads the public session, so without this a sign-in from the landing
// page would keep rendering the signed-out header until the next refetch.
export function rememberSession(client: QueryClient, session: SessionResponse) {
  client.setQueryData(queryKeys.session, session)
  cachePublicSession(client, session)
}

// cachePublicSession mirrors the console session into the public session shape
// the shared header uses outside the console.
export function cachePublicSession(client: QueryClient, session: SessionResponse) {
  client.setQueryData<PublicSession>(queryKeys.publicSession, {
    authenticated: true,
    user: session.user,
    memberships: session.memberships,
    csrf_token: session.csrf_token,
  })
}

// Branding is public display data shared by the public site, the sign-in page
// and the console. The admin editor writes to the same cache key.
export function useBranding() {
  return useQuery({
    queryKey: queryKeys.branding,
    queryFn: () => api<Branding>('/public/branding'),
    staleTime: 5 * 60_000,
  })
}

// Auth config tells the sign-in and registration pages which optional
// challenges and entry points to render. It contains no secrets.
export function useAuthConfig() {
  return useQuery({
    queryKey: queryKeys.authConfig,
    queryFn: () => api<AuthConfig>('/public/auth-config'),
    staleTime: 30_000,
  })
}

export function buildQuery(params: Record<string, string | number | undefined>) {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, String(value))
  }
  const query = search.toString()
  return query ? `?${query}` : ''
}
