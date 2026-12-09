import { createContext, useContext } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Building2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { MenuKeys } from '@/lib/menus'
import type { OrgView } from '@/lib/types'
import { Badge, EmptyState, PageHeader, Spinner } from '@/components/ui'
import { cn, capitalize } from '@/lib/utils'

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

  const canManage = org.data.my_role === 'owner' || org.data.my_role === 'admin'

  return (
    <OrgContext.Provider value={{ org: org.data, canManage }}>
      <PageHeader
        title={org.data.name}
        description={org.data.description || t('Organization overview')}
        actions={
          <div className="flex items-center gap-2">
            <Badge tone={org.data.my_role === 'owner' ? 'success' : org.data.my_role === 'admin' ? 'accent' : 'neutral'}>
              {t(capitalize(org.data.my_role))}
            </Badge>
            <Badge>{t('{{count}} members', { count: org.data.member_count })}</Badge>
            <Badge>{t('{{count}} departments', { count: org.data.unit_count })}</Badge>
          </div>
        }
      />
      <OrgTabs orgId={props.orgId} canManage={canManage} />
      <Outlet />
    </OrgContext.Provider>
  )
}

function OrgTabs(props: { orgId: number; canManage: boolean }) {
  const { t } = useTranslation()
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  const session = useSession()
  const orgPermissions = session.data?.org_menu_permissions ?? []
  const base = `/orgs/${props.orgId}`
  const tabs = props.canManage ? [
    { key: MenuKeys.orgOverview, to: base, label: t('Organization overview') },
    { key: MenuKeys.orgMembers, to: `${base}/members`, label: t('Member management') },
    { key: MenuKeys.orgDepartments, to: `${base}/departments`, label: t('Organization structure') },
    { key: MenuKeys.orgInvites, to: `${base}/invites`, label: t('Invite codes') },
    { key: MenuKeys.orgTokens, to: `${base}/tokens`, label: t('API keys') },
    { key: MenuKeys.orgQuota, to: `${base}/quota`, label: t('Quota and usage') },
    { key: MenuKeys.orgUsage, to: `${base}/usage`, label: t('Call log') },
  ].filter((tab) => orgPermissions.includes(tab.key)) : [
    { key: MenuKeys.orgOverview, to: base, label: t('Organization overview') },
    { key: MenuKeys.orgQuota, to: `${base}/quota`, label: t('Quota and usage') },
    { key: MenuKeys.orgUsage, to: `${base}/usage`, label: t('Call log') },
  ]
  return (
    <nav className="mb-6 flex gap-1 overflow-x-auto border-b" aria-label={t('Organization')}>
      {tabs.map((tab) => {
        const active = tab.to === base ? pathname === base : pathname === tab.to
        return (
          <Link
            key={tab.to}
            to={tab.to as never}
            aria-current={active ? 'page' : undefined}
            className={cn(
              '-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              active ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            {tab.label}
          </Link>
        )
      })}
    </nav>
  )
}
