import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Activity, BellRing, Boxes, Building2, Coins, Cpu, Database, HardDrive, Layers, MemoryStick, Network, UsersRound, Wallet } from 'lucide-react'
import { formatBytes, formatCompactNumber, formatMicros, formatNumber } from '@/lib/format'
import type { Overview, OverviewWindow, Settings, SystemResources } from '@/lib/types'
import { Card, CardBody, CardHeader, EmptyState, Spinner } from '@/components/ui'
import { TrendChart } from '@/components/charts/trend-chart'
import { overviewDateLabel } from '@/components/overview/overview-range-filter'
import { cn } from '@/lib/utils'

type Metric = 'calls' | 'tokens' | 'spend'

interface OverviewPanelProps {
  overview?: Overview
  isPending: boolean
  window?: OverviewWindow
  onWindowChange?: (window: OverviewWindow) => void
  variant: 'personal' | 'org' | 'admin'
  filter?: ReactNode
  canManageOrg?: boolean
  overviewRole?: 'administrator' | 'operations'
  systemResources?: SystemResources
  activeAlerts?: { total: number; channel: number; channelComplete: boolean }
  settings?: Settings
  orgMembers?: number
  orgMembersComplete?: boolean
  recharge?: { amountMicros: number; loaded: number; total: number; complete: boolean }
}

const windows: OverviewWindow[] = ['7d', '30d', '90d']
const metrics: Metric[] = ['calls', 'tokens', 'spend']

export function OverviewPanel(props: OverviewPanelProps) {
  const { t, i18n } = useTranslation()
  const [metric, setMetric] = useState<Metric>('calls')
  const overview = props.overview
  const totalTokens = (overview?.prompt_tokens ?? 0) + (overview?.completion_tokens ?? 0)

  if (props.isPending && !overview) {
    return (
      <div className="space-y-6">
        {props.filter}
        <div className="flex justify-center py-20"><Spinner /></div>
      </div>
    )
  }
  if (!overview) {
    return (
      <div className="space-y-6">
        {props.filter}
        <EmptyState icon={<Activity className="size-6" />} title={t('Could not load usage statistics')} />
      </div>
    )
  }

  const formatMetric = (value: number) => {
    if (metric === 'spend') return formatMicros(value, i18n.language)
    return formatCompactNumber(value, i18n.language)
  }
  const formatAxis = (value: number) => {
    if (metric === 'spend') return `¥${formatCompactNumber(value / 1_000_000, i18n.language)}`
    return formatCompactNumber(value, i18n.language)
  }
  const points = overview.series.map((point) => ({
    date: point.date,
    value: metric === 'calls'
      ? point.calls
      : metric === 'tokens'
        ? point.prompt_tokens + point.completion_tokens
        : point.charged_micros,
  }))
  const metricTitle = metric === 'calls'
    ? t('Calls')
    : metric === 'tokens'
      ? t('Tokens')
      : t('Amount used')

  const topMax = Math.max(1, ...overview.top_models.map((model) => model.calls))

  return (
    <div className="space-y-6">
      {props.filter}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiTile icon={<Activity className="size-5" />} label={t('Calls')} value={formatCompactNumber(overview.calls, i18n.language)} />
        <KpiTile
          icon={<Layers className="size-5" />}
          label={t('Tokens')}
          value={formatCompactNumber(totalTokens, i18n.language)}
          caption={t('Input {{input}} · Output {{output}}', {
            input: formatNumber(overview.prompt_tokens, i18n.language),
            output: formatNumber(overview.completion_tokens, i18n.language),
          })}
        />
        <KpiTile icon={<Coins className="size-5" />} label={t('Amount used')} value={formatMicros(overview.charged_micros, i18n.language)} />
        <KpiTile icon={<Cpu className="size-5" />} label={t('Models used')} value={formatCompactNumber(overview.distinct_models, i18n.language)} />
      </div>

      {props.variant === 'org' ? (
        <div className={cn('grid gap-4 sm:grid-cols-2', props.canManageOrg ? 'xl:grid-cols-3' : 'xl:grid-cols-2')}>
          {props.canManageOrg ? (
            <KpiTile icon={<Wallet className="size-5" />} label={t('Organization balance')} value={formatMicros(overview.balance_micros ?? 0, i18n.language)} />
          ) : null}
          <KpiTile icon={<UsersRound className="size-5" />} label={t('Members')} value={formatCompactNumber(overview.member_count ?? 0, i18n.language)} />
          <KpiTile icon={<Building2 className="size-5" />} label={t('Departments')} value={formatCompactNumber(overview.unit_count ?? 0, i18n.language)} />
        </div>
      ) : null}

      {props.variant === 'admin' ? (
        props.overviewRole === 'operations' ? (
          <>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile icon={<Building2 className="size-5" />} label={t('Organization count')} value={formatCompactNumber(overview.org_count ?? 0, i18n.language)} />
              <KpiTile
                icon={<UsersRound className="size-5" />}
                label={t('Organization member count')}
                value={props.orgMembers !== undefined ? formatCompactNumber(props.orgMembers, i18n.language) : '—'}
                caption={props.orgMembersComplete === false ? t('Partial count') : undefined}
              />
              <KpiTile icon={<UsersRound className="size-5" />} label={t('User count')} value={formatCompactNumber(overview.user_count ?? 0, i18n.language)} />
              <KpiTile icon={<Network className="size-5" />} label={t('Channels')} value={formatCompactNumber(overview.channel_count ?? 0, i18n.language)} />
            </div>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile icon={<Boxes className="size-5" />} label={t('Model count')} value={formatCompactNumber(overview.model_count ?? 0, i18n.language)} />
              <KpiTile
                icon={<Coins className="size-5" />}
                label={t('Recharge amount')}
                value={props.recharge ? formatMicros(props.recharge.amountMicros, i18n.language) : '—'}
                caption={props.recharge
                  ? props.recharge.complete
                    ? t('{{count}} top-up records', { count: props.recharge.total })
                    : t('Latest {{loaded}} of {{total}} records', { loaded: props.recharge.loaded, total: props.recharge.total })
                  : undefined}
              />
              <KpiTile
                icon={<BellRing className="size-5" />}
                label={t('Active alerts')}
                value={props.activeAlerts ? formatCompactNumber(props.activeAlerts.total, i18n.language) : '—'}
              />
              <KpiTile
                icon={<Network className="size-5" />}
                label={t('Channel alerts')}
                value={props.activeAlerts ? formatCompactNumber(props.activeAlerts.channel, i18n.language) : '—'}
                caption={props.activeAlerts && !props.activeAlerts.channelComplete ? t('Partial count') : undefined}
              />
            </div>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile
                icon={<Layers className="size-5" />}
                label={t('Default tenant RPM')}
                value={props.settings ? `${formatNumber(props.settings.tenant_default_rpm, i18n.language)} RPM` : '—'}
              />
              <KpiTile
                icon={<Layers className="size-5" />}
                label={t('Default tenant TPM')}
                value={props.settings ? `${formatNumber(props.settings.tenant_default_tpm, i18n.language)} TPM` : '—'}
              />
              <KpiTile
                icon={<Layers className="size-5" />}
                label={t('Default personal RPM')}
                value={props.settings ? `${formatNumber(props.settings.user_default_rpm, i18n.language)} RPM` : '—'}
              />
              <KpiTile
                icon={<Layers className="size-5" />}
                label={t('Default personal TPM')}
                value={props.settings ? `${formatNumber(props.settings.user_default_tpm, i18n.language)} TPM` : '—'}
              />
            </div>
          </>
        ) : (
          <>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile icon={<UsersRound className="size-5" />} label={t('User count')} value={formatCompactNumber(overview.user_count ?? 0, i18n.language)} />
              <KpiTile icon={<Building2 className="size-5" />} label={t('Organization count')} value={formatCompactNumber(overview.org_count ?? 0, i18n.language)} />
              <KpiTile icon={<Network className="size-5" />} label={t('Channels')} value={formatCompactNumber(overview.channel_count ?? 0, i18n.language)} />
              <KpiTile icon={<Boxes className="size-5" />} label={t('Models')} value={formatCompactNumber(overview.model_count ?? 0, i18n.language)} />
            </div>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <KpiTile
                icon={<HardDrive className="size-5" />}
                label={t('Disk usage')}
                value={props.systemResources?.latest ? `${props.systemResources.latest.disk.used_percent.toFixed(1)}%` : '—'}
                caption={props.systemResources?.latest
                  ? t('{{used}} of {{total}} used', {
                      used: formatBytes(props.systemResources.latest.disk.used_bytes),
                      total: formatBytes(props.systemResources.latest.disk.total_bytes),
                    })
                  : undefined}
              />
              <KpiTile
                icon={<MemoryStick className="size-5" />}
                label={t('Memory usage')}
                value={props.systemResources?.latest ? `${props.systemResources.latest.memory.used_percent.toFixed(1)}%` : '—'}
                caption={props.systemResources?.latest
                  ? t('{{used}} of {{total}} used', {
                      used: formatBytes(props.systemResources.latest.memory.used_bytes),
                      total: formatBytes(props.systemResources.latest.memory.total_bytes),
                    })
                  : undefined}
              />
              <KpiTile
                icon={<Database className="size-5" />}
                label={t('Database size')}
                value={props.systemResources?.latest ? formatBytes(props.systemResources.latest.database.size_bytes) : '—'}
              />
              <KpiTile
                icon={<BellRing className="size-5" />}
                label={t('Active alerts')}
                value={props.activeAlerts ? formatCompactNumber(props.activeAlerts.total, i18n.language) : '—'}
              />
            </div>
          </>
        )
      ) : null}

      <div className="grid gap-6 xl:grid-cols-[1.6fr_1fr]">
        <Card>
          <CardHeader
            title={t('Usage trend')}
            description={props.filter ? t('Totals over the selected period.') : t('Daily totals over the selected period.')}
            actions={
              <div className="flex flex-wrap items-center gap-2">
                <Segmented
                  value={metric}
                  options={metrics.map((item) => ({
                    value: item,
                    label: item === 'calls' ? t('Calls') : item === 'tokens' ? t('Tokens') : t('Amount used'),
                  }))}
                  onChange={(value) => setMetric(value as Metric)}
                />
                {props.window && props.onWindowChange ? (
                  <Segmented
                    value={props.window}
                    options={windows.map((item) => ({ value: item, label: t(item === '7d' ? '7 days' : item === '30d' ? '30 days' : '90 days') }))}
                    onChange={(value) => props.onWindowChange?.(value as OverviewWindow)}
                  />
                ) : null}
              </div>
            }
          />
          <CardBody>
            <TrendChart
              points={points}
              title={metricTitle}
              formatValue={formatMetric}
              formatAxis={formatAxis}
              formatDateLabel={overview.granularity ? (value) => overviewDateLabel(value, overview.granularity) : undefined}
            />
          </CardBody>
        </Card>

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
                        <p className="text-xs text-muted-foreground">{formatCompactNumber(model.tokens, i18n.language)} {t('tokens')}</p>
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
      </div>

      {props.variant === 'admin' && props.overviewRole === 'operations' ? (
        <div className="grid gap-6 xl:grid-cols-3">
          <RankedCard
            title={t('Top channels')}
            description={t('Ranked by call count in this period.')}
            empty={overview.top_channels?.length === 0}
            rows={(overview.top_channels ?? []).map((channel) => ({
              key: String(channel.channel_id),
              name: channel.channel_name || `#${channel.channel_id}`,
              sub: [
                channel.channel_provider,
                `${t('Success rate')} ${channel.calls > 0 ? ((channel.success_calls / channel.calls) * 100).toFixed(1) : '0.0'}%`,
                `${formatCompactNumber(channel.tokens, i18n.language)} ${t('tokens')}`,
              ].filter(Boolean).join(' · '),
              calls: channel.calls,
              chargedMicros: channel.charged_micros,
            }))}
            maxCalls={Math.max(1, ...(overview.top_channels ?? []).map((channel) => channel.calls))}
          />
          <RankedCard
            title={t('Top organizations')}
            description={t('Ranked by call count in this period.')}
            empty={overview.top_organizations?.length === 0}
            rows={(overview.top_organizations ?? []).map((org) => ({
              key: String(org.organization_id),
              name: org.organization_name || `#${org.organization_id}`,
              sub: `${formatCompactNumber(org.tokens, i18n.language)} ${t('tokens')}`,
              calls: org.calls,
              chargedMicros: org.charged_micros,
            }))}
            maxCalls={Math.max(1, ...(overview.top_organizations ?? []).map((org) => org.calls))}
          />
          <RankedCard
            title={t('Top users')}
            description={t('Ranked by call count in this period.')}
            empty={overview.top_users?.length === 0}
            rows={(overview.top_users ?? []).map((user) => ({
              key: String(user.user_id),
              name: user.display_name || user.username || `#${user.user_id}`,
              sub: [user.username, `${formatCompactNumber(user.tokens, i18n.language)} ${t('tokens')}`].filter(Boolean).join(' · '),
              calls: user.calls,
              chargedMicros: user.charged_micros,
            }))}
            maxCalls={Math.max(1, ...(overview.top_users ?? []).map((user) => user.calls))}
          />
        </div>
      ) : null}
    </div>
  )
}

interface RankedRow {
  key: string
  name: string
  sub: string
  calls: number
  chargedMicros: number
}

function RankedCard(props: {
  title: string
  description: string
  empty: boolean
  rows: RankedRow[]
  maxCalls: number
}) {
  const { t, i18n } = useTranslation()
  return (
    <Card>
      <CardHeader title={props.title} description={props.description} />
      {props.empty ? (
        <EmptyState title={t('No usage yet')} description={t('Usage appears here after the first request.')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">{t('Name')}</th>
                <th className="px-5 py-3 font-medium">{t('Calls')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {props.rows.map((row) => (
                <tr key={row.key}>
                  <td className="px-5 py-3">
                    <p className="max-w-44 truncate font-medium" title={row.name}>{row.name}</p>
                    <p className="max-w-44 truncate text-xs text-muted-foreground" title={row.sub}>{row.sub}</p>
                  </td>
                  <td className="px-5 py-3">
                    <div className="flex items-center gap-2">
                      <span className="h-1.5 w-14 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <span
                          className="block h-full rounded-r-[4px]"
                          style={{ width: `${Math.max(4, (row.calls / props.maxCalls) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                        />
                      </span>
                      <span className="tabular-nums">{formatCompactNumber(row.calls, i18n.language)}</span>
                    </div>
                  </td>
                  <td className="px-5 py-3 text-right tabular-nums">{formatMicros(row.chargedMicros, i18n.language)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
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
