import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRight, Building2, ClipboardList, CreditCard, KeyRound, Plus, Ticket } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { formatDate, formatMicros } from '@/lib/format'
import { notifyInfo } from '@/lib/notify'
import type { Application, Overview, Wallet as WalletView } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, PageHeader, Spinner, statusTone } from '@/components/ui'
import { OverviewPanel } from '@/components/overview/overview-panel'
import { GranularityTabs, OverviewRangeFilter, todayRange, type OverviewGranularity, type OverviewRangeValue } from '@/components/overview/overview-range-filter'
import { capitalize } from '@/lib/utils'

export function DashboardPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const session = useSession()
  const [range, setRange] = useState<OverviewRangeValue>(todayRange)
  const [granularity, setGranularity] = useState<OverviewGranularity>('auto')

  const overview = useQuery({
    queryKey: queryKeys.personalOverview(`${range.from}:${range.to}:${granularity}`),
    queryFn: () => {
      const params = new URLSearchParams({ from: range.from, to: range.to })
      if (granularity !== 'auto') params.set('granularity', granularity)
      return api<Overview>(`/me/overview?${params.toString()}`)
    },
    placeholderData: (previous) => previous,
  })
  const wallet = useQuery({
    queryKey: queryKeys.wallet,
    queryFn: () => api<WalletView>('/me/wallet'),
  })
  const applications = useQuery({
    queryKey: ['applications'],
    queryFn: () => api<Application[]>('/me/applications'),
  })

  if (!session.data) return <Spinner />

  const memberships = session.data.memberships
  const pendingApplications = applications.data?.filter((application) => application.status === 'pending') ?? []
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

  return (
    <div>
      <PageHeader
        title={t('My overview')}
        description={t('Calls, spending and models used by your personal API keys. Organization usage is shown separately.')}
        actions={
          <Button onClick={() => void navigate({ to: '/organizations' })}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Join or create an organization')}
          </Button>
        }
      />

      <OverviewPanel
        overview={overview.data}
        isPending={overview.isPending}
        variant="personal"
        granularityTabs={granularityTabs}
        filter={
          <OverviewRangeFilter
            range={range}
            granularity={granularity}
            onRangeChange={setRange}
            onGranularityChange={setGranularity}
          />
        }
      />

      <div className="mt-6 grid gap-6 xl:grid-cols-3">
        <Card>
          <CardHeader title={t('Wallet')} />
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Available balance')}</p>
            <p className="mt-2 text-3xl font-semibold">
              {wallet.data ? formatMicros(wallet.data.balance_micros, i18n.language) : '—'}
            </p>
            <div className="mt-4 flex flex-wrap gap-2">
              <Button size="sm" onClick={() => notifyInfo(t('Recharge is not available yet'))}>
                <CreditCard className="size-4" aria-hidden="true" />
                {t('Recharge')}
              </Button>
              <Button variant="outline" size="sm" onClick={() => void navigate({ to: '/personal/usage' })}>
                {t('View call log')}
              </Button>
            </div>
            <p className="mt-3 text-xs text-muted-foreground">{t('Contact an administrator to top up your balance.')}</p>
          </CardBody>
        </Card>

        <Card>
          <CardHeader
            title={t('My organizations')}
            actions={<Link to="/organizations" className="text-sm font-medium text-primary hover:underline">{t('View all')}</Link>}
          />
          {memberships.length === 0 ? (
            <EmptyState
              icon={<Building2 className="size-6" />}
              title={t('No organizations yet')}
              description={t('Join with an invite code or apply to create one.')}
              action={
                <Button size="sm" onClick={() => void navigate({ to: '/organizations' })}>
                  <Ticket className="size-4" aria-hidden="true" />
                  {t('Join an organization')}
                </Button>
              }
            />
          ) : (
            <ul className="divide-y">
              {memberships.slice(0, 4).map((membership) => (
                <li key={membership.organization_id}>
                  <Link
                    to="/orgs/$orgId"
                    params={{ orgId: String(membership.organization_id) }}
                    className="flex items-center gap-3 px-5 py-3 transition-colors hover:bg-muted/60"
                  >
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-accent text-sm font-semibold text-accent-foreground">
                      {membership.name.slice(0, 1).toUpperCase()}
                    </span>
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium">{membership.name}</p>
                      <p className="text-xs text-muted-foreground">{t('Member since')} {formatDate(membership.joined_at, i18n.language)}</p>
                    </div>
                    <Badge tone={membership.role === 'owner' ? 'success' : membership.role === 'admin' ? 'accent' : 'neutral'}>
                      {t(capitalize(membership.role))}
                    </Badge>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card>
          <CardHeader
            title={t('Recent applications')}
            actions={<Link to="/organizations" className="text-sm font-medium text-primary hover:underline">{t('View all')}</Link>}
          />
          {pendingApplications.length > 0 ? (
            <p className="border-b bg-amber-500/10 px-5 py-2 text-xs text-amber-700 dark:text-amber-400">
              {t('{{count}} application(s) awaiting review', { count: pendingApplications.length })}
            </p>
          ) : null}
          {applications.isPending ? (
            <div className="flex justify-center py-8"><Spinner /></div>
          ) : (applications.data?.length ?? 0) === 0 ? (
            <EmptyState
              icon={<ClipboardList className="size-6" />}
              title={t('No applications yet')}
              action={
                <Button size="sm" variant="outline" onClick={() => void navigate({ to: '/organizations' })}>
                  {t('Apply to create an organization')}
                </Button>
              }
            />
          ) : (
            <ul className="divide-y">
              {applications.data?.slice(0, 4).map((application) => (
                <li key={application.id} className="flex items-center justify-between gap-3 px-5 py-3">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium">{application.proposed_name}</p>
                    <p className="text-xs text-muted-foreground">{formatDate(application.created_at, i18n.language)}</p>
                  </div>
                  <Badge tone={statusTone(application.status)}>{t(capitalize(application.status))}</Badge>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>

      <div className="mt-6 grid gap-4 sm:grid-cols-3">
        <QuickAction
          icon={<KeyRound className="size-5" />}
          title={t('API keys')}
          description={t('Create and manage personal keys for the OpenAI-compatible API.')}
          to="/personal/tokens"
        />
        <QuickAction
          icon={<ClipboardList className="size-5" />}
          title={t('Billing details')}
          description={t('Every personal request, its tokens and its cost.')}
          to="/personal/usage"
        />
        <QuickAction
          icon={<Ticket className="size-5" />}
          title={t('Organization management')}
          description={t('Join an organization, apply to create one or review your memberships.')}
          to="/organizations"
        />
      </div>
    </div>
  )
}

function QuickAction(props: { icon: ReactNode; title: string; description: string; to: string }) {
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
