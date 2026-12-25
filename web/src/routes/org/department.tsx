import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { ReactNode } from 'react'
import { Building2, ClipboardList, UsersRound, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatMicros } from '@/lib/format'
import { orgRoleLabel } from '@/lib/roles'
import type { OrgQuota, OrgUsageOverview } from '@/lib/types'
import { Badge, Card, EmptyState, PageHeader, Spinner } from '@/components/ui'
import { useOrg } from './layout'

// OrgDepartmentPage is the department administrator's read-only workspace. The
// data is already scoped by the server to the administrator's department (or
// its subtree, depending on the organization setting). Management actions are
// intentionally not implemented yet; this page reserves the location for them.
export function OrgDepartmentPage() {
  const { t, i18n } = useTranslation()
  const { org } = useOrg()

  const quota = useQuery({
    queryKey: queryKeys.orgQuota(org.id),
    queryFn: () => api<OrgQuota>(`/orgs/${org.id}/quota`),
  })
  const usage = useQuery({
    queryKey: queryKeys.orgUsageOverview(org.id, '30d'),
    queryFn: () => api<OrgUsageOverview>(`/orgs/${org.id}/usage-overview?window=30d`),
  })

  if (quota.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (quota.isError || !quota.data) {
    return (
      <EmptyState
        icon={<Building2 className="size-7" />}
        title={t('My department')}
        description={t('You do not have permission to perform this action')}
      />
    )
  }

  const members = quota.data.members
  const totalDailyUsed = members.reduce((sum, member) => sum + member.daily_used_micros, 0)
  const totalMonthlyUsed = members.reduce((sum, member) => sum + member.monthly_used_micros, 0)

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('My department')}
        description={t('Read-only view of your department. Management actions will be added later.')}
      />

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
          <div>
            <h2 className="text-base font-semibold">{org.my_unit_name || t('My department')}</h2>
            <p className="mt-1 text-sm text-muted-foreground">
              {org.unit_admin_manage_subtree
                ? t('This view covers your department and all of its sub-departments.')
                : t('This view covers the direct members of your department.')}
            </p>
          </div>
          {org.my_unit_code ? <Badge tone="accent">{org.my_unit_code}</Badge> : null}
        </div>
        <div className="grid gap-4 px-5 py-5 sm:grid-cols-2 lg:grid-cols-4">
          <Stat icon={<UsersRound className="size-5" />} label={t('Members')} value={String(members.length)} />
          <Stat
            icon={<ClipboardList className="size-5" />}
            label={t('Calls in the last 30 days')}
            value={String(usage.data?.calls ?? 0)}
          />
          <Stat
            icon={<Wallet className="size-5" />}
            label={t('Used today')}
            value={formatMicros(totalDailyUsed, i18n.language)}
          />
          <Stat
            icon={<Wallet className="size-5" />}
            label={t('Used this month')}
            value={formatMicros(totalMonthlyUsed, i18n.language)}
          />
        </div>
      </Card>

      <Card>
        <div className="border-b px-5 py-4">
          <h2 className="text-base font-semibold">{t('Department members')}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('Allowances are assigned by organization administrators.')}</p>
        </div>
        {members.length === 0 ? (
          <EmptyState icon={<UsersRound className="size-6" />} title={t('No members in this department yet.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[640px] text-sm">
              <thead className="border-b bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Member')}</th>
                  <th className="px-5 py-3 font-medium">{t('Role')}</th>
                  <th className="px-5 py-3 font-medium">{t('Department code')}</th>
                  <th className="px-5 py-3 font-medium text-right">{t('Daily quota')}</th>
                  <th className="px-5 py-3 font-medium text-right">{t('Monthly quota')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {members.map((member) => (
                  <tr key={member.user_id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{member.display_name}</p>
                      <p className="text-xs text-muted-foreground">{member.username}</p>
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={member.role === 'member' ? 'neutral' : member.role === 'unit_admin' ? 'accent' : 'success'}>
                        {t(orgRoleLabel(member.role))}
                      </Badge>
                    </td>
                    <td className="px-5 py-3 text-muted-foreground">{member.unit_code || '—'}</td>
                    <td className="px-5 py-3 text-right tabular-nums">
                      <QuotaRatio used={member.daily_used_micros} total={member.daily_quota_micros} language={i18n.language} />
                    </td>
                    <td className="px-5 py-3 text-right tabular-nums">
                      <QuotaRatio used={member.monthly_used_micros} total={member.monthly_quota_micros} language={i18n.language} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  )
}

function Stat(props: { icon: ReactNode; label: string; value: string }) {
  return (
    <div className="rounded-xl border bg-card px-4 py-3">
      <div className="flex items-center gap-2 text-muted-foreground">
        {props.icon}
        <span className="text-xs font-medium uppercase tracking-wide">{props.label}</span>
      </div>
      <p className="mt-2 text-lg font-semibold">{props.value}</p>
    </div>
  )
}

// QuotaRatio renders "used / cap" for one period. A null cap is unlimited and
// only shows the consumed amount; a zero cap means no allowance.
function QuotaRatio(props: { used: number; total: number | null; language: string }) {
  const { t } = useTranslation()
  if (props.total == null) {
    return (
      <span className="text-muted-foreground">
        {props.used > 0 ? `${formatMicros(props.used, props.language)} · ` : ''}
        {t('No limit')}
      </span>
    )
  }
  if (props.total === 0) {
    return <span className="text-xs font-medium text-warning">{t('No allowance')}</span>
  }
  return (
    <span className={props.used >= props.total ? 'font-medium text-danger' : undefined}>
      {formatMicros(props.used, props.language)} / {formatMicros(props.total, props.language)}
    </span>
  )
}
