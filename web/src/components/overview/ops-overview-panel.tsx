import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Activity,
  ArrowDownRight,
  ArrowUpRight,
  Boxes,
  Building2,
  Coins,
  Layers,
  Minus,
  Network,
  Percent,
  UsersRound,
  Wallet,
} from 'lucide-react'
import { formatCompactNumber, formatMicros, formatNumber } from '@/lib/format'
import type { OrganizationUsage, Overview, UserUsage } from '@/lib/types'
import { Card, CardBody, CardHeader, EmptyState, Spinner } from '@/components/ui'
import { TrendChart } from '@/components/charts/trend-chart'
import { overviewDateLabel } from '@/components/overview/overview-range-filter'
import { cn } from '@/lib/utils'

type OrgMetric = 'charged' | 'tokens' | 'calls'

interface OpsOverviewPanelProps {
  overview?: Overview
  isPending: boolean
  filter?: ReactNode
  granularityTabs?: ReactNode
}

export function OpsOverviewPanel({ overview, isPending, filter, granularityTabs }: OpsOverviewPanelProps) {
  const { t, i18n } = useTranslation()
  const [orgMetric, setOrgMetric] = useState<OrgMetric>('charged')
  const [userMetric, setUserMetric] = useState<OrgMetric>('charged')
  const header = <GlobalStatsRow overview={overview} />

  if (isPending && !overview) {
    return (
      <div className="space-y-6">
        {header}
        {filter}
        <div className="flex justify-center py-20"><Spinner /></div>
      </div>
    )
  }
  if (!overview) {
    return (
      <div className="space-y-6">
        {header}
        {filter}
        <EmptyState icon={<Activity className="size-6" />} title={t('Could not load usage statistics')} />
      </div>
    )
  }

  const previous = overview.previous
  const totalTokens = overview.prompt_tokens + overview.completion_tokens
  const previousTokens = previous ? previous.prompt_tokens + previous.completion_tokens : 0
  const num = (value: number) => formatCompactNumber(value, i18n.language)
  const money = (value: number) => formatMicros(value, i18n.language)

  const callsPoints = overview.series.map((point) => ({ date: point.date, value: point.calls }))
  const inputPoints = overview.series.map((point) => ({ date: point.date, value: point.prompt_tokens }))
  const outputPoints = overview.series.map((point) => ({ date: point.date, value: point.completion_tokens }))
  const totalPoints = overview.series.map((point) => ({ date: point.date, value: point.prompt_tokens + point.completion_tokens }))
  const spendPoints = overview.series.map((point) => ({ date: point.date, value: point.charged_micros }))
  const latencyPoints = overview.series.map((point) => ({ date: point.date, value: point.avg_latency_millis ?? 0 }))
  const formatDateLabel = (value: string) => overviewDateLabel(value, overview.granularity)
  const ms = (value: number) => `${num(value)} ms`

  const modelSpendRows = overview.top_models_by_amount
    ?? [...overview.top_models].sort((a, b) => b.charged_micros - a.charged_micros)
  const channelSpendRows = overview.top_channels_by_amount
    ?? [...(overview.top_channels ?? [])].sort((a, b) => b.charged_micros - a.charged_micros)

  const orgRows = organizationRows(overview, orgMetric)
  const userRows = userRankingRows(overview, userMetric)
  const metricDescription = (metric: OrgMetric) => metric === 'charged'
    ? t('Ranked by amount used in this period.')
    : metric === 'tokens'
      ? t('Ranked by token usage in this period.')
      : t('Ranked by call count in this period.')
  const orgDescription = metricDescription(orgMetric)
  const userDescription = `${metricDescription(userMetric)} ${t('Personal calls only; organization calls are excluded.')}`

  return (
    <div className="space-y-6">
      {header}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiStat
          icon={<Wallet className="size-5" />}
          label={t('Recharge amount')}
          value={money(overview.recharge_amount_micros ?? 0)}
          caption={t('{{count}} top-up records', { count: overview.recharge_count ?? 0 })}
          current={overview.recharge_amount_micros ?? 0}
          previous={previous?.recharge_amount_micros ?? 0}
        />
        <KpiStat
          icon={<Activity className="size-5" />}
          label={t('Calls')}
          value={num(overview.calls)}
          current={overview.calls}
          previous={previous?.calls ?? 0}
        />
        <KpiStat
          icon={<Layers className="size-5" />}
          label={t('Tokens')}
          value={num(totalTokens)}
          caption={t('Input {{input}} · Output {{output}}', {
            input: formatNumber(overview.prompt_tokens, i18n.language),
            output: formatNumber(overview.completion_tokens, i18n.language),
          })}
          current={totalTokens}
          previous={previousTokens}
        />
        <KpiStat
          icon={<Coins className="size-5" />}
          label={t('Amount used')}
          value={money(overview.charged_micros)}
          current={overview.charged_micros}
          previous={previous?.charged_micros ?? 0}
        />
      </div>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-5">
        <KpiStat
          icon={<Building2 className="size-5" />}
          label={t('Active organizations')}
          value={num(overview.active_org_count ?? 0)}
          current={overview.active_org_count ?? 0}
          previous={previous?.active_org_count ?? 0}
        />
        <KpiStat
          icon={<UsersRound className="size-5" />}
          label={t('Active users')}
          value={num(overview.active_user_count ?? 0)}
          current={overview.active_user_count ?? 0}
          previous={previous?.active_user_count ?? 0}
        />
        <KpiStat
          icon={<Network className="size-5" />}
          label={t('Active channels')}
          value={num(overview.active_channel_count ?? 0)}
          current={overview.active_channel_count ?? 0}
          previous={previous?.active_channel_count ?? 0}
        />
        <KpiStat
          icon={<Boxes className="size-5" />}
          label={t('Active models')}
          value={num(overview.active_model_count ?? 0)}
          current={overview.active_model_count ?? 0}
          previous={previous?.active_model_count ?? 0}
        />
        <KpiStat
          icon={<Percent className="size-5" />}
          label={t('Success rate')}
          value={`${((overview.success_rate ?? 0) * 100).toFixed(1)}%`}
          caption={t('{{success}} of {{total}} calls', {
            success: formatNumber(overview.success_calls ?? 0, i18n.language),
            total: formatNumber(overview.calls, i18n.language),
          })}
          current={overview.success_rate ?? 0}
          previous={previous?.success_rate ?? 0}
          points
        />
      </div>

      {/* One scope box: the range filter and every chart it drives share the
          same surface, so the grouping is obvious at a glance. */}
      <section className="space-y-6 rounded-2xl border bg-muted/30 p-4">
        {filter}

        <div className="grid gap-6 xl:grid-cols-3">
          <Card>
            <CardHeader title={t('Calls trend')} actions={granularityTabs} />
            <CardBody>
              <TrendChart
                series={[{ points: callsPoints }]}
                title={t('Calls trend')}
                formatValue={num}
                formatAxis={num}
                formatDateLabel={formatDateLabel}
                width={420}
              />
            </CardBody>
          </Card>
        <Card>
          <CardHeader title={t('Token usage trend')} actions={granularityTabs} />
          <CardBody>
            <TrendChart
              series={[
                { points: inputPoints, label: t('Input') },
                { points: outputPoints, label: t('Output') },
                { points: totalPoints, label: t('Total') },
              ]}
              title={t('Token usage trend')}
              formatValue={num}
              formatAxis={num}
              formatDateLabel={formatDateLabel}
              width={420}
            />
          </CardBody>
        </Card>
        <Card>
          <CardHeader title={t('Spend trend')} actions={granularityTabs} />
          <CardBody>
            <TrendChart
              series={[{ points: spendPoints }]}
              title={t('Spend trend')}
              formatValue={money}
              formatAxis={(value) => `¥${formatCompactNumber(value / 1_000_000, i18n.language)}`}
              formatDateLabel={formatDateLabel}
              width={420}
            />
          </CardBody>
        </Card>
      </div>

      <div className="grid gap-6 xl:grid-cols-[1.4fr_1fr_1fr]">
        <Card>
          <CardHeader title={t('Channel latency trend')} actions={granularityTabs} />
          <CardBody>
            <TrendChart
              series={[{ points: latencyPoints, label: t('Avg latency') }]}
              title={t('Channel latency trend')}
              formatValue={ms}
              formatAxis={num}
              formatDateLabel={formatDateLabel}
              width={420}
            />
          </CardBody>
        </Card>
        <SpendTopCard
          title={t('Top 10 models by spend')}
          rows={modelSpendRows.map((model) => ({
            key: model.model_name,
            name: model.model_name,
            sub: `${formatCompactNumber(model.tokens, i18n.language)} ${t('tokens')} · ${t('{{count}} calls', { count: model.calls })}`,
            chargedMicros: model.charged_micros,
          }))}
        />
        <SpendTopCard
          title={t('Top 10 channels by spend')}
          rows={channelSpendRows.map((channel) => ({
            key: String(channel.channel_id),
            name: channel.channel_name || `#${channel.channel_id}`,
            sub: [channel.channel_provider, `${formatCompactNumber(channel.tokens, i18n.language)} ${t('tokens')}`].filter(Boolean).join(' · '),
            chargedMicros: channel.charged_micros,
          }))}
        />
      </div>

      <div className="grid gap-6 xl:grid-cols-[0.8fr_1.2fr]">
        <ChannelHealthCard overview={overview} />
        <ModelTopCard overview={overview} />
      </div>

      <LatencyTopCard
        title={t('Top 10 channel-model latency')}
        rows={(overview.top_channel_model_latency ?? []).map((item) => ({
          key: `${item.channel_id}-${item.model_id}`,
          name: item.channel_name,
          sub: item.model_name,
          avgLatencyMS: item.avg_latency_ms,
        }))}
      />

      <Card>
        <CardHeader
          title={t('Top 10 organizations')}
          description={orgDescription}
          actions={
            <Segmented
              value={orgMetric}
              options={[
                { value: 'charged', label: t('Amount used') },
                { value: 'tokens', label: t('Tokens') },
                { value: 'calls', label: t('Calls') },
              ]}
              onChange={(value) => setOrgMetric(value as OrgMetric)}
            />
          }
        />
        {orgRows.length === 0 ? (
          <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">#</th>
                  <th className="px-5 py-3 font-medium">{t('Organization')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Calls')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Tokens')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {orgRows.map((org, index) => (
                  <tr key={org.organization_id}>
                    <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                    <td className="px-5 py-3">
                      <p className="max-w-64 truncate font-medium" title={org.organization_name}>
                        {org.organization_name || `#${org.organization_id}`}
                      </p>
                    </td>
                    <td className="px-5 py-3 text-right tabular-nums">{num(org.calls)}</td>
                    <td className="px-5 py-3 text-right tabular-nums">{num(org.tokens)}</td>
                    <td className="px-5 py-3 text-right tabular-nums">{money(org.charged_micros)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Card>
        <CardHeader
          title={t('Top 10 users')}
          description={userDescription}
          actions={
            <Segmented
              value={userMetric}
              options={[
                { value: 'charged', label: t('Amount used') },
                { value: 'tokens', label: t('Tokens') },
                { value: 'calls', label: t('Calls') },
              ]}
              onChange={(value) => setUserMetric(value as OrgMetric)}
            />
          }
        />
        {userRows.length === 0 ? (
          <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">#</th>
                  <th className="px-5 py-3 font-medium">{t('User')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Calls')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Tokens')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {userRows.map((user, index) => {
                  const name = user.display_name || user.username || `#${user.user_id}`
                  return (
                    <tr key={user.user_id}>
                      <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                      <td className="px-5 py-3">
                        <p className="max-w-64 truncate font-medium" title={name}>{name}</p>
                        {user.username && user.username !== name ? (
                          <p className="max-w-64 truncate text-xs text-muted-foreground" title={user.username}>
                            {user.username}
                          </p>
                        ) : null}
                      </td>
                      <td className="px-5 py-3 text-right tabular-nums">{num(user.calls)}</td>
                      <td className="px-5 py-3 text-right tabular-nums">{num(user.tokens)}</td>
                      <td className="px-5 py-3 text-right tabular-nums">{money(user.charged_micros)}</td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>
      </section>
    </div>
  )
}

function GlobalStatsRow({ overview }: { overview?: Overview }) {
  const { t, i18n } = useTranslation()
  const display = (value?: number) => (overview && value !== undefined ? formatNumber(value, i18n.language) : '—')
  const stats = [
    { key: 'orgs', icon: <Building2 className="size-5" />, label: t('Organization count'), value: display(overview?.org_count) },
    { key: 'users', icon: <UsersRound className="size-5" />, label: t('User count'), value: display(overview?.user_count) },
    { key: 'channels', icon: <Network className="size-5" />, label: t('Total channels'), value: display(overview?.channel_count) },
    { key: 'models', icon: <Boxes className="size-5" />, label: t('Total models'), value: display(overview?.model_count) },
  ]
  return (
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
      {stats.map((stat) => (
        <Card key={stat.key}>
          <CardBody className="flex items-center gap-3">
            <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-foreground" aria-hidden="true">
              {stat.icon}
            </span>
            <div className="min-w-0">
              <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{stat.label}</p>
              <p className="mt-0.5 truncate text-2xl font-semibold tabular-nums">{stat.value}</p>
            </div>
          </CardBody>
        </Card>
      ))}
    </div>
  )
}

function userRankingRows(overview: Overview, metric: OrgMetric): UserUsage[] {
  const fallback = [...(overview.top_users ?? [])]
  if (metric === 'charged') {
    return overview.top_users_by_amount ?? fallback.sort((a, b) => b.charged_micros - a.charged_micros)
  }
  if (metric === 'tokens') {
    return overview.top_users_by_tokens ?? fallback.sort((a, b) => b.tokens - a.tokens)
  }
  return overview.top_users_by_calls ?? fallback.sort((a, b) => b.calls - a.calls)
}

function organizationRows(overview: Overview, metric: OrgMetric): OrganizationUsage[] {
  const fallback = [...(overview.top_organizations ?? [])]
  if (metric === 'charged') {
    return overview.top_organizations_by_amount ?? fallback.sort((a, b) => b.charged_micros - a.charged_micros)
  }
  if (metric === 'tokens') {
    return overview.top_organizations_by_tokens ?? fallback.sort((a, b) => b.tokens - a.tokens)
  }
  return overview.top_organizations_by_calls ?? fallback.sort((a, b) => b.calls - a.calls)
}

function KpiStat(props: {
  icon: ReactNode
  label: string
  value: string
  caption?: string
  current: number
  previous: number
  points?: boolean
}) {
  const { t } = useTranslation()
  const delta = comparison(props.current, props.previous, Boolean(props.points), t)
  return (
    <Card>
      <CardBody className="flex items-center gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-foreground" aria-hidden="true">
          {props.icon}
        </span>
        <div className="min-w-0">
          <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{props.label}</p>
          <p className="mt-0.5 truncate text-xl font-semibold">{props.value}</p>
          {props.caption ? <p className="mt-0.5 truncate text-[11px] text-muted-foreground">{props.caption}</p> : null}
          <p className="mt-0.5 flex items-center gap-1 text-[11px]">
            <span
              className={cn(
                'inline-flex items-center gap-0.5 font-medium tabular-nums',
                delta.direction === 'up'
                  ? 'text-[var(--success)]'
                  : delta.direction === 'down'
                    ? 'text-[var(--danger)]'
                    : 'text-muted-foreground',
              )}
            >
              {delta.direction === 'up' ? (
                <ArrowUpRight className="size-3" aria-hidden="true" />
              ) : delta.direction === 'down' ? (
                <ArrowDownRight className="size-3" aria-hidden="true" />
              ) : (
                <Minus className="size-3" aria-hidden="true" />
              )}
              {delta.text}
            </span>
            <span className="text-muted-foreground">{t('vs. last month')}</span>
          </p>
        </div>
      </CardBody>
    </Card>
  )
}

function comparison(
  current: number,
  previous: number,
  points: boolean,
  t: (key: string) => string,
): { direction: 'up' | 'down' | 'flat'; text: string } {
  if (points) {
    const diff = (current - previous) * 100
    const direction = diff > 0.05 ? 'up' : diff < -0.05 ? 'down' : 'flat'
    return {
      direction,
      text: `${diff > 0 ? '+' : ''}${diff.toFixed(1)} pp`,
    }
  }
  if (previous === 0) {
    if (current === 0) return { direction: 'flat', text: '0.0%' }
    return { direction: 'up', text: t('New') }
  }
  const change = ((current - previous) / previous) * 100
  const direction = change > 0.05 ? 'up' : change < -0.05 ? 'down' : 'flat'
  return {
    direction,
    text: `${change > 0 ? '+' : ''}${change.toFixed(1)}%`,
  }
}

function SpendTopCard(props: {
  title: string
  rows: { key: string; name: string; sub: string; chargedMicros: number }[]
}) {
  const { t, i18n } = useTranslation()
  const maxSpend = Math.max(1, ...props.rows.map((row) => row.chargedMicros))
  return (
    <Card>
      <CardHeader title={props.title} description={t('Ranked by amount used in this period.')} />
      {props.rows.length === 0 ? (
        <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">#</th>
                <th className="px-5 py-3 font-medium">{t('Name')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {props.rows.map((row, index) => (
                <tr key={row.key}>
                  <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                  <td className="px-5 py-3">
                    <p className="max-w-44 truncate font-medium" title={row.name}>{row.name}</p>
                    <p className="max-w-44 truncate text-xs text-muted-foreground" title={row.sub}>{row.sub}</p>
                  </td>
                  <td className="px-5 py-3 text-right">
                    <div className="flex items-center justify-end gap-2">
                      <span className="h-1.5 w-14 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <span
                          className="block h-full rounded-r-[4px]"
                          style={{ width: `${Math.max(4, (row.chargedMicros / maxSpend) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                        />
                      </span>
                      <span className="tabular-nums">{formatMicros(row.chargedMicros, i18n.language)}</span>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}

function LatencyTopCard(props: {
  title: string
  rows: { key: string; name: string; sub: string; avgLatencyMS: number }[]
}) {
  const { t, i18n } = useTranslation()
  const maxLatency = Math.max(1, ...props.rows.map((row) => row.avgLatencyMS))
  return (
    <Card>
      <CardHeader title={props.title} description={t('Ranked by average probe latency in this period.')} />
      {props.rows.length === 0 ? (
        <EmptyState title={t('No probe data yet')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">#</th>
                <th className="px-5 py-3 font-medium">{t('Name')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Avg latency')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {props.rows.map((row, index) => (
                <tr key={row.key}>
                  <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                  <td className="px-5 py-3">
                    <p className="max-w-44 truncate font-medium" title={row.name}>{row.name}</p>
                    <p className="max-w-44 truncate text-xs text-muted-foreground" title={row.sub}>{row.sub}</p>
                  </td>
                  <td className="px-5 py-3 text-right">
                    <div className="flex items-center justify-end gap-2">
                      <span className="h-1.5 w-14 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <span
                          className="block h-full rounded-r-[4px]"
                          style={{ width: `${Math.max(4, (row.avgLatencyMS / maxLatency) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                        />
                      </span>
                      <span className="tabular-nums">{formatCompactNumber(Math.round(row.avgLatencyMS), i18n.language)} ms</span>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}

function ChannelHealthCard({ overview }: { overview: Overview }) {  const { t, i18n } = useTranslation()
  const health = overview.channel_health
  const segments = [
    { key: 'operational', label: t('Operational'), value: health?.operational ?? 0, color: 'var(--success)' },
    { key: 'degraded', label: t('Degraded'), value: health?.degraded ?? 0, color: 'var(--warning)' },
    { key: 'outage', label: t('Outage'), value: health?.outage ?? 0, color: 'var(--danger)' },
    { key: 'unknown', label: t('Unknown'), value: health?.unknown ?? 0, color: 'var(--chart-axis)' },
  ]
  const total = health?.total ?? segments.reduce((sum, item) => sum + item.value, 0)
  const radius = 44
  const circumference = 2 * Math.PI * radius
  let accumulated = 0

  return (
    <Card>
      <CardHeader
        title={t('Channel health')}
        description={t('Live channel probe status over the last 24 hours.')}
      />
      {total === 0 ? (
        <EmptyState title={t('No channels yet')} />
      ) : (
        <CardBody className="flex flex-col items-center gap-6 sm:flex-row sm:items-start">
          <div className="relative size-40 shrink-0">
            <svg viewBox="0 0 120 120" className="size-full" style={{ transform: 'rotate(-90deg)' }} role="img" aria-label={t('Channel health')}>
              <circle cx="60" cy="60" r={radius} fill="none" stroke="var(--muted)" strokeWidth="14" />
              {segments.map((segment) => {
                if (segment.value <= 0) return null
                const length = (segment.value / total) * circumference
                const offset = accumulated
                accumulated += length
                return (
                  <circle
                    key={segment.key}
                    cx="60"
                    cy="60"
                    r={radius}
                    fill="none"
                    stroke={segment.color}
                    strokeWidth="14"
                    strokeDasharray={`${length} ${circumference - length}`}
                    strokeDashoffset={-offset}
                  >
                    <title>{`${segment.label}: ${segment.value}`}</title>
                  </circle>
                )
              })}
            </svg>
            <div className="absolute inset-0 flex flex-col items-center justify-center">
              <span className="text-2xl font-semibold tabular-nums">{formatNumber(total, i18n.language)}</span>
              <span className="text-xs text-muted-foreground">{t('Channels')}</span>
            </div>
          </div>
          <ul className="w-full space-y-2">
            {segments.map((segment) => (
              <li key={segment.key} className="flex items-center justify-between gap-3 text-sm">
                <span className="flex items-center gap-2">
                  <span className="size-2.5 rounded-full" style={{ backgroundColor: segment.color }} aria-hidden="true" />
                  {segment.label}
                </span>
                <span className="flex items-center gap-2 tabular-nums">
                  <span className="font-medium">{formatNumber(segment.value, i18n.language)}</span>
                  <span className="w-12 text-right text-xs text-muted-foreground">
                    {total > 0 ? `${((segment.value / total) * 100).toFixed(1)}%` : '0.0%'}
                  </span>
                </span>
              </li>
            ))}
          </ul>
        </CardBody>
      )}
    </Card>
  )
}

function ModelTopCard({ overview }: { overview: Overview }) {
  const { t, i18n } = useTranslation()
  const models = overview.top_models.slice(0, 10)
  const topMax = Math.max(1, ...models.map((model) => model.calls))
  return (
    <Card>
      <CardHeader title={t('Top 10 models by calls')} description={t('Ranked by call count in this period.')} />
      {models.length === 0 ? (
        <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">#</th>
                <th className="px-5 py-3 font-medium">{t('Model')}</th>
                <th className="px-5 py-3 font-medium">{t('Calls')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {models.map((model, index) => (
                <tr key={model.model_name}>
                  <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                  <td className="px-5 py-3">
                    <p className="max-w-56 truncate font-mono text-xs" title={model.model_name}>{model.model_name}</p>
                    <p className="text-xs text-muted-foreground">
                      {formatCompactNumber(model.tokens, i18n.language)} {t('tokens')}
                    </p>
                  </td>
                  <td className="px-5 py-3">
                    <div className="flex items-center gap-2">
                      <span className="h-1.5 w-16 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <span
                          className="block h-full rounded-r-[4px]"
                          style={{ width: `${Math.max(4, (model.calls / topMax) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                        />
                      </span>
                      <span className="tabular-nums">{formatCompactNumber(model.calls, i18n.language)}</span>
                    </div>
                  </td>
                  <td className="px-5 py-3 text-right tabular-nums">{formatMicros(model.charged_micros, i18n.language)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}

function Segmented(props: {
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}) {
  return (
    <div className="flex rounded-lg border bg-muted/40 p-0.5">
      {props.options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={props.value === option.value}
          onClick={() => props.onChange(option.value)}
          className={cn(
            'rounded-md px-2 py-1 text-xs transition-colors',
            props.value === option.value ? 'bg-card font-medium text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {option.label}
        </button>
      ))}
    </div>
  )
}
