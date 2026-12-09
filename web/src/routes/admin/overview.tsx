import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRight, ClipboardList, Network, Settings2, ShieldCheck } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import type { Application, Overview, OverviewWindow } from '@/lib/types'
import { Card, CardBody, PageHeader } from '@/components/ui'
import { OverviewPanel } from '@/components/overview/overview-panel'

export function AdminOverviewPage() {
  const { t } = useTranslation()
  const session = useSession()
  const isOpsAdmin = session.data?.user.role === 'ops_admin'
  const [window, setWindow] = useState<OverviewWindow>('7d')
  const overview = useQuery({
    queryKey: queryKeys.adminOverview(window),
    queryFn: () => api<Overview>(`/admin/overview?window=${window}`),
  })
  const pendingApplications = useQuery({
    queryKey: ['admin', 'applications', 'pending-count'],
    queryFn: () => apiList<Application>('/admin/applications?status=pending&page=1&page_size=1'),
  })

  return (
    <div>
      <PageHeader
        title={t(isOpsAdmin ? 'Operations overview' : 'System overview')}
        description={t(isOpsAdmin ? 'Organization, channel and usage activity at a glance.' : 'Platform-wide calls, spending and inventory at a glance.')}
      />

      {pendingApplications.data && pendingApplications.data.meta.total > 0 ? (
        <Card className="mb-6 border-amber-500/30 bg-amber-500/5">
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
      ) : null}

      <OverviewPanel
        overview={overview.data}
        isPending={overview.isPending}
        window={window}
        onWindowChange={setWindow}
        variant="admin"
      />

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
