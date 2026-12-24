import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRight, ClipboardList, Network, Settings2, ShieldCheck } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import type {
  Application,
  Overview,
  SystemAlertEntry,
  SystemResources,
} from '@/lib/types'
import { MenuKeys } from '@/lib/menus'
import { Card, CardBody, PageHeader } from '@/components/ui'
import { OverviewPanel } from '@/components/overview/overview-panel'
import { OpsOverviewPanel } from '@/components/overview/ops-overview-panel'
import { GranularityTabs, OverviewRangeFilter, todayRange, type OverviewGranularity, type OverviewRangeValue } from '@/components/overview/overview-range-filter'

export function AdminOverviewPage() {
  const { t } = useTranslation()
  const session = useSession()
  const isOpsAdmin = session.data?.user.role === 'ops_admin'
  const permissions = session.data?.menu_permissions ?? []
  const [range, setRange] = useState<OverviewRangeValue>(todayRange)
  const [granularity, setGranularity] = useState<OverviewGranularity>('auto')
  const overview = useQuery({
    queryKey: queryKeys.adminOverview(`${range.from}:${range.to}:${granularity}`),
    queryFn: () => {
      const params = new URLSearchParams({ from: range.from, to: range.to })
      if (granularity !== 'auto') params.set('granularity', granularity)
      return api<Overview>(`/admin/overview?${params.toString()}`)
    },
    placeholderData: (previous) => previous,
  })
  const pendingApplications = useQuery({
    queryKey: ['admin', 'applications', 'pending-count'],
    queryFn: () => apiList<Application>('/admin/applications?status=pending&page=1&page_size=1'),
  })
  const systemResources = useQuery({
    queryKey: queryKeys.monitorSystem('7d'),
    queryFn: () => api<SystemResources>('/admin/monitor/system?window=7d'),
    enabled: !isOpsAdmin && permissions.includes(MenuKeys.adminMonitor),
    refetchInterval: 60_000,
    retry: false,
  })
  const activeAlerts = useQuery({
    queryKey: ['admin', 'overview', 'active-alerts'],
    queryFn: () => apiList<SystemAlertEntry>('/admin/system-alerts?status=active&page=1&page_size=100'),
    enabled: !isOpsAdmin && permissions.includes(MenuKeys.adminSystemAlerts),
    refetchInterval: 60_000,
  })
  const activeAlertRows = activeAlerts.data?.data ?? []
  const alertSummary = activeAlerts.data
    ? {
        total: activeAlerts.data.meta.total,
        channel: activeAlertRows.filter((alert) => alert.metric.startsWith('channel_')).length,
        channelComplete: activeAlertRows.length >= activeAlerts.data.meta.total,
      }
    : undefined

  const rangeFilter = (
    <OverviewRangeFilter
      range={range}
      granularity={granularity}
      onRangeChange={setRange}
      onGranularityChange={setGranularity}
    />
  )
  // All-time spans have empty inputs; the loaded overview's actual bounds
  // decide which granularities are offered.
  const granularityTabs = (
    <GranularityTabs
      value={overview.data?.granularity ?? granularity}
      from={range.from || overview.data?.range_start || ''}
      to={range.to || overview.data?.range_end || ''}
      onChange={setGranularity}
    />
  )

  const pendingApplicationsCard = pendingApplications.data && pendingApplications.data.meta.total > 0 ? (
    <Card className={isOpsAdmin ? 'mt-6 border-amber-500/30 bg-amber-500/5' : 'mb-6 border-amber-500/30 bg-amber-500/5'}>
      <CardBody className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-xl bg-amber-500/15 text-amber-600 dark:text-amber-400">
            <ClipboardList className="size-5" aria-hidden="true" />
          </span>
          <div>
            <p className="text-sm font-medium">{t('Organization applications waiting for review')}</p>
            <p className="text-xs text-muted-foreground">
              {t('{{count}} pending', { count: pendingApplications.data.meta.total })}
            </p>
          </div>
        </div>
        <Link
          to="/admin/organizations"
          hash="applications"
          className="flex items-center gap-1 text-sm font-medium text-primary hover:underline"
        >
          {t('Review applications')}
          <ArrowRight className="size-4" aria-hidden="true" />
        </Link>
      </CardBody>
    </Card>
  ) : null

  return (
    <div>
      <PageHeader
        title={t(isOpsAdmin ? 'Operations overview' : 'System overview')}
        description={t(isOpsAdmin ? 'Organization, channel and usage activity in the selected period.' : 'Platform-wide calls, spending and inventory at a glance.')}
      />

      {!isOpsAdmin ? pendingApplicationsCard : null}

      {isOpsAdmin ? (
        <OpsOverviewPanel overview={overview.data} isPending={overview.isPending} filter={rangeFilter} granularityTabs={granularityTabs} />
      ) : (
        <OverviewPanel
          overview={overview.data}
          isPending={overview.isPending}
          filter={rangeFilter}
          granularityTabs={granularityTabs}
          variant="admin"
          overviewRole="administrator"
          systemResources={systemResources.data}
          activeAlerts={alertSummary}
        />
      )}

      {isOpsAdmin ? pendingApplicationsCard : null}

      <div className="mt-6 grid gap-4 sm:grid-cols-3">
        <AdminShortcut
          icon={<ShieldCheck className="size-5" />}
          title={t('User management')}
          description={t('Accounts, roles and balances.')}
          to="/admin/users"
        />
        {isOpsAdmin ? (
          <AdminShortcut
            icon={<Network className="size-5" />}
            title={t('Channel management')}
            description={t('Upstream channels, availability and routing inputs.')}
            to="/admin/channels"
          />
        ) : (
          <AdminShortcut
            icon={<Settings2 className="size-5" />}
            title={t('System settings')}
            description={t('Security, registration, notifications and license settings.')}
            to="/admin/settings"
          />
        )}
        <AdminShortcut
          icon={<ClipboardList className="size-5" />}
          title={t('Organization management')}
          description={t('Organizations, members and applications.')}
          to="/admin/organizations"
        />
      </div>
    </div>
  )
}

function AdminShortcut(props: { icon: ReactNode; title: string; description: string; to: string }) {
  return (
    <Link
      to={props.to as never}
      className="group flex items-start gap-3 rounded-2xl border bg-card p-4 transition-colors hover:border-primary/40 hover:bg-accent/40"
    >
      <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-foreground" aria-hidden="true">
        {props.icon}
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1 text-sm font-medium">
          {props.title}
          <ArrowRight className="size-3.5 text-muted-foreground transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
        </span>
        <span className="mt-0.5 block text-xs text-muted-foreground">{props.description}</span>
      </span>
    </Link>
  )
}
