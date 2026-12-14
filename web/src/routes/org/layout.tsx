import { createContext, useContext } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, Navigate, Outlet, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Building2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import type { OrgView } from '@/lib/types'
import { Badge, EmptyState, PageHeader, Spinner } from '@/components/ui'
import { isOrgManagerRole, orgRoleLabel } from '@/lib/roles'

interface OrgContextValue {
  org: OrgView
  canManage: boolean
}

const OrgContext = createContext<OrgContextValue | null>(null)

export function useOrg() {
  const value = useContext(OrgContext)
  if (!value) throw new Error('useOrg must be used inside an organization route')
  return value
}

export function OrgResourceForbidden() {
  const { t } = useTranslation()
  return (
    <EmptyState
      icon={<Building2 className="size-7" />}
      title={t('Organization')}
      description={t('Only organization owners and admins can manage these settings.')}
      action={<Link to="/organizations" className="text-sm font-medium text-primary hover:underline">{t('Back')}</Link>}
    />
  )
}

export function OrgLayout(props: { orgId: number }) {
  const { t } = useTranslation()
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const org = useQuery({
    queryKey: queryKeys.org(props.orgId),
    queryFn: () => api<OrgView>(`/orgs/${props.orgId}`),
    retry: false,
  })

  if (org.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (org.isError || !org.data) {
    return (
      <EmptyState
        icon={<Building2 className="size-7" />}
        title={t('Organization')}
        description={t('You do not have permission to perform this action')}
        action={<Link to="/organizations" className="text-sm font-medium text-primary hover:underline">{t('Back')}</Link>}
      />
    )
  }

  const canManage = isOrgManagerRole(org.data.my_role)
  const isUnitAdmin = org.data.my_role === 'unit_admin'
  const base = `/orgs/${props.orgId}`
  const defaultPage = isUnitAdmin ? `${base}/department` : `${base}/me`
  // The organization entry point is the administrator overview for managers,
  // the department page for department administrators and the member overview
  // for everyone else.
  if (!canManage && pathname === base) {
    return <Navigate to={defaultPage as never} replace />
  }
  // Organization-wide management pages belong to owners and admins. Department
  // administrators only get their fixed read-only department workspace.
  const managerOnly = ['/members', '/departments', '/invites', '/tokens', '/quota', '/traffic', '/usage']
  const suffix = pathname.slice(base.length)
  if (!canManage && managerOnly.some((page) => suffix === page || suffix.startsWith(`${page}/`))) {
    return <Navigate to={defaultPage as never} replace />
  }
  if (pathname === `${base}/department` && !isUnitAdmin) {
    return <Navigate to={`${base}/me` as never} replace />
  }

  return (
    <OrgContext.Provider value={{ org: org.data, canManage }}>
      <PageHeader
        title={org.data.name}
        description={org.data.description || t('Organization overview')}
        actions={
          <div className="flex items-center gap-2">
            <Badge tone={org.data.my_role === 'owner' ? 'success' : org.data.my_role === 'admin' ? 'accent' : org.data.my_role === 'unit_admin' ? 'warning' : 'neutral'}>
              {t(orgRoleLabel(org.data.my_role))}
            </Badge>
            <Badge>{t('{{count}} members', { count: org.data.member_count })}</Badge>
            <Badge>{t('{{count}} departments', { count: org.data.unit_count })}</Badge>
          </div>
        }
      />
      <Outlet />
    </OrgContext.Provider>
  )
}
