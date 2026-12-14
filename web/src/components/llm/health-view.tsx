import { Fragment, useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { LineChart } from 'lucide-react'
import { intlLocale } from '@/i18n'
import { formatDateTime } from '@/lib/format'
import type { HealthPoint, HealthStatus, HealthWindow, ModelHealth } from '@/lib/types'
import { Badge, Button } from '@/components/ui'

export const HEALTH_WINDOWS: HealthWindow[] = ['1h', '6h', '24h', '7d']

export const HEALTH_WINDOW_LABELS: Record<HealthWindow, string> = {
  '1h': 'Last hour',
  '6h': 'Last 6 hours',
  '24h': 'Last 24 hours',
  '7d': 'Last 7 days',
}

type StatusTone = 'success' | 'warning' | 'danger' | 'neutral'

export const HEALTH_STATUS_META: Record<HealthStatus, { label: string; tone: StatusTone }> = {
  operational: { label: 'Operational', tone: 'success' },
  degraded: { label: 'Degraded', tone: 'warning' },
  outage: { label: 'Outage', tone: 'danger' },
  unknown: { label: 'Unknown', tone: 'neutral' },
}

export function HealthStatusBadge(props: { status: HealthStatus }) {
  const { t } = useTranslation()
  const meta = HEALTH_STATUS_META[props.status]
  return <Badge tone={meta.tone}>{t(meta.label)}</Badge>
}

export interface HealthNumbers {
  samples: number
  success_samples: number
  success_rate: number
  avg_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
}

export function HealthStatGrid(props: { health: HealthNumbers; language?: string }) {
  const { t } = useTranslation()
  const { health } = props
  const empty = health.samples === 0
  const noSuccess = health.success_samples === 0
  return (
    <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <Stat label={t('Success rate')} value={empty ? '—' : formatPercent(health.success_rate, props.language)} />
      <Stat label={t('Average latency')} value={noSuccess ? '—' : formatMilliseconds(health.avg_latency_ms, props.language)} />
      <Stat label={t('P95 latency')} value={noSuccess ? '—' : formatMilliseconds(health.p95_latency_ms, props.language)} />
      <Stat label={t('P99 latency')} value={noSuccess ? '—' : formatMilliseconds(health.p99_latency_ms, props.language)} />
    </div>
  )
}

function Stat(props: { label: string; value: string }) {
  return (
    <div className="rounded-xl border p-3">
      <p className="text-xs text-muted-foreground">{props.label}</p>
      <p className="mt-1 text-sm font-semibold tabular-nums">{props.value}</p>
    </div>
  )
}

export interface HealthModelRow {
  key: string
  name: string
  displayName: string
  health: ModelHealth
}

// HealthModelTable is the shared per-model breakdown used by the channel
// details dialog and the system monitoring page. Supplying onToggle adds a
// trend column; renderExpanded supplies the charts shown under that row.
export function HealthModelTable(props: {
  rows: HealthModelRow[]
  language?: string
  expandedKey?: string | null
  onToggle?: (key: string) => void
  renderExpanded?: (row: HealthModelRow) => ReactNode
  emptyText?: string
}) {
  const { t, i18n } = useTranslation()
  const language = props.language ?? i18n.language
  const columnCount = 8 + (props.onToggle ? 1 : 0)

  if (props.rows.length === 0) {
    return (
      <p className="rounded-lg border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">
        {props.emptyText ?? t('No models linked to this channel yet.')}
      </p>
    )
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-3 py-2.5 font-medium">{t('Model')}</th>
            <th className="px-3 py-2.5 font-medium">{t('Status')}</th>
            <th className="px-3 py-2.5 font-medium">{t('Success rate')}</th>
            <th className="px-3 py-2.5 font-medium">{t('Average latency')}</th>
            <th className="px-3 py-2.5 font-medium">{t('P95 latency')}</th>
            <th className="px-3 py-2.5 font-medium">{t('P99 latency')}</th>
            <th className="px-3 py-2.5 font-medium">{t('Measurements')}</th>
            <th className="px-3 py-2.5 font-medium">{t('Last checked')}</th>
            {props.onToggle ? <th className="px-3 py-2.5 text-right font-medium">{t('Trend')}</th> : null}
          </tr>
        </thead>
        <tbody className="divide-y">
          {props.rows.map((row) => {
            const empty = row.health.samples === 0
            const noSuccess = row.health.success_samples === 0
            const expanded = props.expandedKey === row.key
            return (
              <Fragment key={row.key}>
                <tr>
                  <td className="px-3 py-2.5">
                    <p className="font-medium">{row.displayName || row.name}</p>
                    <p className="font-mono text-xs text-muted-foreground">{row.name}</p>
                  </td>
                  <td className="px-3 py-2.5">
                    <HealthStatusBadge status={row.health.status} />
                    {row.health.last_error_class ? (
                      <p className="mt-1 font-mono text-[11px] text-danger">{row.health.last_error_class}</p>
                    ) : null}
                  </td>
                  <td className="px-3 py-2.5 tabular-nums">{empty ? '—' : formatPercent(row.health.success_rate, language)}</td>
                  <td className="px-3 py-2.5 tabular-nums">{noSuccess ? '—' : formatMilliseconds(row.health.avg_latency_ms, language)}</td>
                  <td className="px-3 py-2.5 tabular-nums">{noSuccess ? '—' : formatMilliseconds(row.health.p95_latency_ms, language)}</td>
                  <td className="px-3 py-2.5 tabular-nums">{noSuccess ? '—' : formatMilliseconds(row.health.p99_latency_ms, language)}</td>
                  <td className="px-3 py-2.5 tabular-nums">{row.health.samples}</td>
                  <td className="px-3 py-2.5 text-xs text-muted-foreground">
                    {row.health.last_measured_at ? formatDateTime(row.health.last_measured_at, language) : '—'}
                  </td>
                  {props.onToggle ? (
                    <td className="px-3 py-2.5 text-right">
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={t(expanded ? 'Hide trend' : 'View trend')}
                        title={t(expanded ? 'Hide trend' : 'View trend')}
                        onClick={() => props.onToggle?.(row.key)}
                      >
                        <LineChart className="size-4" aria-hidden="true" />
                      </Button>
                    </td>
                  ) : null}
                </tr>
                {expanded && props.renderExpanded ? (
                  <tr>
                    <td colSpan={columnCount} className="bg-muted/20 px-4 py-4">
                      {props.renderExpanded(row)}
                    </td>
                  </tr>
                ) : null}
              </Fragment>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

const CHART_WIDTH = 640
const CHART_HEIGHT = 180
const PAD = { top: 12, right: 12, bottom: 26, left: 48 }
const INNER_WIDTH = CHART_WIDTH - PAD.left - PAD.right
const INNER_HEIGHT = CHART_HEIGHT - PAD.top - PAD.bottom

// HealthTrendCharts renders the success-rate and latency trend for one
// channel or model. The chart ids are scoped with useId so several tables can
// render charts on the same page without sharing gradients.
export function HealthTrendCharts(props: { series: HealthPoint[]; window: HealthWindow; language?: string }) {
  const { t, i18n } = useTranslation()
  const language = props.language ?? i18n.language
  const chartId = `h${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`

  if (props.series.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('No measurements yet')}</p>
  }

  return (
    <div className="space-y-4">
      <section className="space-y-2">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h4 className="text-sm font-medium">{t('Latency over time')}</h4>
          <Legend
            entries={[
              { label: t('Average'), color: 'var(--primary)' },
              { label: t('P95'), color: 'var(--warning)' },
              { label: t('P99'), color: 'var(--danger)', dashed: true },
            ]}
          />
        </div>
        <LatencyChart
          series={props.series}
          window={props.window}
          language={language}
          label={t('Average, P95 and P99 latency over time')}
          gradientId={`health-latency-${chartId}`}
        />
      </section>

      <section className="space-y-2">
        <h4 className="text-sm font-medium">{t('Success rate over time')}</h4>
        <SuccessChart
          series={props.series}
          window={props.window}
          language={language}
          label={t('Successful probe rate over time')}
          gradientId={`health-success-${chartId}`}
        />
      </section>
    </div>
  )
}

function Legend(props: { entries: Array<{ label: string; color: string; dashed?: boolean }> }) {
  return (
    <div className="flex flex-wrap items-center gap-3 text-[11px] text-muted-foreground">
      {props.entries.map((entry) => (
        <span key={entry.label} className="inline-flex items-center gap-1.5">
          <svg className="size-3" viewBox="0 0 12 12" aria-hidden="true">
            <line
              x1="0" y1="6" x2="12" y2="6"
              stroke={entry.color}
              strokeWidth="2"
              strokeDasharray={entry.dashed ? '3 2' : undefined}
            />
          </svg>
          {entry.label}
        </span>
      ))}
    </div>
  )
}

function LatencyChart(props: { series: HealthPoint[]; window: HealthWindow; language: string; label: string; gradientId: string }) {
  const successful = (point: HealthPoint) => point.success_rate > 0
  const max = niceMax(Math.max(...props.series.filter(successful).map((point) => point.p99_latency_ms), 1))
  const values = (pick: (point: HealthPoint) => number) =>
    props.series.map((point) => successful(point) ? pick(point) : null)
  const lines = [
    { values: values((point) => point.avg_latency_ms), color: 'var(--primary)', dashed: false },
    { values: values((point) => point.p95_latency_ms), color: 'var(--warning)', dashed: false },
    { values: values((point) => point.p99_latency_ms), color: 'var(--danger)', dashed: true },
  ]

  return <ChartFrame
    label={props.label}
    series={props.series}
    window={props.window}
    language={props.language}
    yMax={max}
    yTicks={[0, max / 2, max]}
    yLabel={(value) => formatAxisMilliseconds(value, props.language)}
    lines={lines}
    gradientId={props.gradientId}
    gradientColor="var(--primary)"
  />
}

function SuccessChart(props: { series: HealthPoint[]; window: HealthWindow; language: string; label: string; gradientId: string }) {
  return <ChartFrame
    label={props.label}
    series={props.series}
    window={props.window}
    language={props.language}
    yMax={1}
    yTicks={[0, 0.5, 1]}
    yLabel={(value) => formatPercent(value, props.language)}
    lines={[{ values: props.series.map((point) => point.success_rate), color: 'var(--success)', dashed: false }]}
    gradientId={props.gradientId}
    gradientColor="var(--success)"
  />
}

function ChartFrame(props: {
  label: string
  series: HealthPoint[]
  window: HealthWindow
  language: string
  yMax: number
  yTicks: number[]
  yLabel: (value: number) => string
  lines: Array<{ values: Array<number | null>; color: string; dashed: boolean }>
  gradientId: string
  gradientColor: string
}) {
  const count = props.series.length
  const xAt = (index: number) => count <= 1 ? PAD.left + INNER_WIDTH / 2 : PAD.left + (index / (count - 1)) * INNER_WIDTH
  const yAt = (value: number) => PAD.top + (1 - Math.min(value / props.yMax, 1)) * INNER_HEIGHT
  const pathFor = (values: Array<number | null>) => {
    let started = false
    return values.map((value, index) => {
      if (value === null) {
        started = false
        return ''
      }
      const command = started ? 'L' : 'M'
      started = true
      return `${command}${xAt(index).toFixed(1)},${yAt(value).toFixed(1)}`
    }).filter(Boolean).join(' ')
  }
  const primary = props.lines[0]
  const areaPath = count > 1 && primary.values.length > 1 && primary.values.every((value) => value !== null)
    ? `${pathFor(primary.values)} L${xAt(count - 1).toFixed(1)},${yAt(0).toFixed(1)} L${xAt(0).toFixed(1)},${yAt(0).toFixed(1)} Z`
    : ''

  const xTicks = count === 1
    ? [{ index: 0, anchor: 'middle' as const }]
    : [
        { index: 0, anchor: 'start' as const },
        { index: Math.floor((count - 1) / 2), anchor: 'middle' as const },
        { index: count - 1, anchor: 'end' as const },
      ]

  return (
    <div className="overflow-x-auto">
      <svg
        viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`}
        className="h-auto w-full min-w-[480px]"
        role="img"
        aria-label={props.label}
      >
        <title>{props.label}</title>
        <defs>
          <linearGradient id={props.gradientId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={props.gradientColor} stopOpacity="0.18" />
            <stop offset="100%" stopColor={props.gradientColor} stopOpacity="0" />
          </linearGradient>
        </defs>

        {props.yTicks.map((tick) => (
          <g key={tick}>
            <line
              x1={PAD.left} x2={CHART_WIDTH - PAD.right}
              y1={yAt(tick)} y2={yAt(tick)}
              stroke="var(--border)"
              strokeWidth="1"
              vectorEffect="non-scaling-stroke"
            />
            <text
              x={PAD.left - 8} y={yAt(tick) + 3}
              textAnchor="end"
              fontSize="10"
              fill="var(--muted-foreground)"
            >
              {props.yLabel(tick)}
            </text>
          </g>
        ))}

        {areaPath ? <path d={areaPath} fill={`url(#${props.gradientId})`} /> : null}

        {props.lines.map((line, index) => (
          <path
            key={index}
            d={pathFor(line.values)}
            fill="none"
            stroke={line.color}
            strokeWidth="2"
            strokeDasharray={line.dashed ? '4 3' : undefined}
            strokeLinejoin="round"
            strokeLinecap="round"
            vectorEffect="non-scaling-stroke"
          />
        ))}

        {xTicks.map((tick) => (
          <text
            key={tick.index}
            x={xAt(tick.index)} y={CHART_HEIGHT - 6}
            textAnchor={tick.anchor}
            fontSize="10"
            fill="var(--muted-foreground)"
          >
            {formatAxisTime(props.series[tick.index].at, props.window, props.language)}
          </text>
        ))}
      </svg>
    </div>
  )
}

export function formatPercent(value: number, language?: string) {
  return new Intl.NumberFormat(intlLocale(language), {
    style: 'percent',
    maximumFractionDigits: 1,
  }).format(value)
}

export function formatMilliseconds(value: number, language?: string) {
  const formatted = new Intl.NumberFormat(intlLocale(language), {
    maximumFractionDigits: 0,
  }).format(Math.round(value))
  return `${formatted} ms`
}

function formatAxisMilliseconds(value: number, language?: string) {
  return new Intl.NumberFormat(intlLocale(language), {
    notation: value >= 1000 ? 'compact' : 'standard',
    maximumFractionDigits: 1,
  }).format(value)
}

function formatAxisTime(value: string, window: HealthWindow, language?: string) {
  const date = new Date(value)
  const options: Intl.DateTimeFormatOptions = window === '7d'
    ? { month: 'short', day: 'numeric' }
    : { hour: '2-digit', minute: '2-digit' }
  return new Intl.DateTimeFormat(intlLocale(language), options).format(date)
}

function niceMax(value: number) {
  if (value <= 0) return 100
  const magnitude = 10 ** Math.floor(Math.log10(value))
  const normalized = value / magnitude
  const step = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10
  return step * magnitude
}
