import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Activity, Building2, Coins, Cpu, Layers, UsersRound, Wallet } from 'lucide-react'
import { formatCompactNumber, formatMicros, formatNumber } from '@/lib/format'
import type { Overview, UserUsage } from '@/lib/types'
import { Card, CardBody, CardHeader, EmptyState, Spinner } from '@/components/ui'
import { TrendChart } from '@/components/charts/trend-chart'
import { overviewDateLabel } from '@/components/overview/overview-range-filter'
import { cn } from '@/lib/utils'

type OrgMetric = 'charged' | 'tokens' | 'calls'

interface OrgOverviewPanelProps {
  overview?: Overview
  isPending: boolean
  filter?: ReactNode
  granularityTabs?: ReactNode
  canManageOrg?: boolean
}

export function OrgOverviewPanel({ overview, isPending, filter, granularityTabs, canManageOrg }: OrgOverviewPanelProps) {
  const { t, i18n } = useTranslation()
  const [memberMetric, setMemberMetric] = useState<OrgMetric>('charged')
  const header = <GlobalStatsRow overview={overview} canManageOrg={canManageOrg} />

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

  const num = (value: number) => formatCompactNumber(value, i18n.language)
  const money = (value: number) => formatMicros(value, i18n.language)
  const totalTokens = overview.prompt_tokens + overview.completion_tokens
  const callsPoints = overview.series.map((point) => ({ date: point.date, value: point.calls }))
  const inputPoints = overview.series.map((point) => ({ date: point.date, value: point.prompt_tokens }))
  const outputPoints = overview.series.map((point) => ({ date: point.date, value: point.completion_tokens }))
  const totalTokenPoints = overview.series.map((point) => ({ date: point.date, value: point.prompt_tokens + point.completion_tokens }))
  const spendPoints = overview.series.map((point) => ({ date: point.date, value: point.charged_micros }))
  const topMax = Math.max(1, ...overview.top_models.map((model) => model.calls))
  const memberRows = memberRankingRows(overview, memberMetric)
  const memberDescription = memberMetric === 'charged'
    ? t('Ranked by amount used in this period.')
    : memberMetric === 'tokens'
      ? t('Ranked by token usage in this period.')
      : t('Ranked by call count in this period.')

  return (
    <div className="space-y-6">
      {header}

      {/* One scope box: the range filter and every chart it drives share the
          same surface, so the grouping is obvious at a glance. */}
      <section className="space-y-6 rounded-2xl border bg-muted/30 p-4">
        {filter}

        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          <KpiTile icon={<Activity className="size-5" />} label={t('Calls')} value={num(overview.calls)} />
          <KpiTile
            icon={<Layers className="size-5" />}
            label={t('Tokens')}
            value={num(totalTokens)}
            caption={t('Input {{input}} · Output {{output}}', {
              input: formatNumber(overview.prompt_tokens, i18n.language),
              output: formatNumber(overview.completion_tokens, i18n.language),
            })}
          />
          <KpiTile icon={<Coins className="size-5" />} label={t('Amount used')} value={money(overview.charged_micros)} />
          <KpiTile icon={<Cpu className="size-5" />} label={t('Models used')} value={num(overview.distinct_models)} />
        </div>

        <div className="grid gap-6 xl:grid-cols-3">
          <Card>
            <CardHeader title={t('Calls trend')} actions={granularityTabs} />
            <CardBody>
              <TrendChart
                series={[{ points: callsPoints }]}
                title={t('Calls trend')}
                formatValue={num}
                formatAxis={num}
                formatDateLabel={(value) => overviewDateLabel(value, overview.granularity)}
              />
            </CardBody>
          </Card>

          <Card>
            <CardHeader title={t('Token usage trend')} actions={granularityTabs} />
            <CardBody>
              <TrendChart
                series={[
                  { points: totalTokenPoints, label: t('Total') },
                  { points: inputPoints, label: t('Input') },
                  { points: outputPoints, label: t('Output') },
                ]}
                title={t('Token usage trend')}
                formatValue={num}
                formatAxis={num}
                formatDateLabel={(value) => overviewDateLabel(value, overview.granularity)}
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
                formatDateLabel={(value) => overviewDateLabel(value, overview.granularity)}
              />
            </CardBody>
          </Card>
        </div>

        <Card>
          <CardHeader title={t('Most used models')} description={t('Ranked by call count in this period.')} />
          {overview.top_models.length === 0 ? (
            <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="px-5 py-3 font-medium">{t('Model')}</th>
                    <th className="px-5 py-3 font-medium">{t('Calls')}</th>
                    <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {overview.top_models.map((model) => (
                    <tr key={model.model_name}>
                      <td className="px-5 py-3">
                        <p className="max-w-44 truncate font-mono text-xs" title={model.model_name}>{model.model_name}</p>
                        <p className="text-xs text-muted-foreground">{num(model.tokens)} {t('tokens')}</p>
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-2">
                          <span className="h-1.5 w-16 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                            <span
                              className="block h-full rounded-r-[4px]"
                              style={{ width: `${Math.max(4, (model.calls / topMax) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                            />
                          </span>
                          <span className="tabular-nums">{num(model.calls)}</span>
                        </div>
                      </td>
                      <td className="px-5 py-3 text-right tabular-nums">{money(model.charged_micros)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>

      <Card>
        <CardHeader
          title={t('Top 10 members')}
          description={memberDescription}
          actions={
            <Segmented
              value={memberMetric}
              options={[
                { value: 'charged', label: t('Amount used') },
                { value: 'tokens', label: t('Tokens') },
                { value: 'calls', label: t('Calls') },
              ]}
              onChange={(value) => setMemberMetric(value as OrgMetric)}
            />
          }
        />
        {memberRows.length === 0 ? (
          <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">#</th>
                  <th className="px-5 py-3 font-medium">{t('Member')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Calls')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Tokens')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {memberRows.map((member, index) => {
                  const name = member.display_name || member.username || `#${member.user_id}`
                  return (
                    <tr key={member.user_id}>
                      <td className="px-5 py-3 tabular-nums text-muted-foreground">{index + 1}</td>
                      <td className="px-5 py-3">
                        <p className="max-w-64 truncate font-medium" title={name}>{name}</p>
                        {member.username && member.username !== name ? (
                          <p className="max-w-64 truncate text-xs text-muted-foreground" title={member.username}>
                            {member.username}
                          </p>
                        ) : null}
                      </td>
                      <td className="px-5 py-3 text-right tabular-nums">{num(member.calls)}</td>
                      <td className="px-5 py-3 text-right tabular-nums">{num(member.tokens)}</td>
                      <td className="px-5 py-3 text-right tabular-nums">{money(member.charged_micros)}</td>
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

function GlobalStatsRow({ overview, canManageOrg }: { overview?: Overview; canManageOrg?: boolean }) {
  const { t, i18n } = useTranslation()
  const display = (value?: number) => (overview && value !== undefined ? formatNumber(value, i18n.language) : '—')
  const stats = [
    { key: 'members', icon: <UsersRound className="size-5" />, label: t('Total members'), value: display(overview?.member_count) },
    { key: 'departments', icon: <Building2 className="size-5" />, label: t('Total departments'), value: display(overview?.unit_count) },
    ...(canManageOrg
      ? [{
          key: 'balance',
          icon: <Wallet className="size-5" />,
          label: t('Organization balance'),
          value: overview ? formatMicros(overview.balance_micros ?? 0, i18n.language) : '—',
        }]
      : []),
  ]
  return (
    <div className={cn('grid gap-4 sm:grid-cols-2', canManageOrg ? 'xl:grid-cols-3' : 'xl:grid-cols-2')}>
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

function memberRankingRows(overview: Overview, metric: OrgMetric): UserUsage[] {
  const fallback = [...(overview.top_members ?? [])]
  if (metric === 'charged') {
    return overview.top_members_by_amount ?? fallback.sort((a, b) => b.charged_micros - a.charged_micros)
  }
  if (metric === 'tokens') {
    return overview.top_members_by_tokens ?? fallback.sort((a, b) => b.tokens - a.tokens)
  }
  return overview.top_members_by_calls ?? fallback.sort((a, b) => b.calls - a.calls)
}

function KpiTile(props: { icon: ReactNode; label: string; value: string; caption?: string }) {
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
        </div>
      </CardBody>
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
