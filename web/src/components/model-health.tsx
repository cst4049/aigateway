import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { errorText, intlLocale } from '@/i18n'
import { formatDateTime } from '@/lib/format'
import type { HealthPoint, HealthStatus, HealthWindow, ModelHealth } from '@/lib/types'
import { Badge, Card, CardBody, CardHeader, Select, Spinner } from '@/components/ui'

const windows: HealthWindow[] = ['1h', '6h', '24h', '7d']

const windowLabels: Record<HealthWindow, string> = {
  '1h': 'Last hour',
  '6h': 'Last 6 hours',
  '24h': 'Last 24 hours',
  '7d': 'Last 7 days',
}

const statusMeta: Record<HealthStatus, { label: string; tone: 'success' | 'warning' | 'danger' | 'neutral' }> = {
  operational: { label: 'Operational', tone: 'success' },
  degraded: { label: 'Degraded', tone: 'warning' },
  outage: { label: 'Outage', tone: 'danger' },
  unknown: { label: 'Unknown', tone: 'neutral' },
}

const CHART_WIDTH = 640
const CHART_HEIGHT = 180
const PAD = { top: 12, right: 12, bottom: 26, left: 48 }
const INNER_WIDTH = CHART_WIDTH - PAD.left - PAD.right
const INNER_HEIGHT = CHART_HEIGHT - PAD.top - PAD.bottom

export function ModelHealthPanel(props: { modelId: number }) {
  const { t, i18n } = useTranslation()
  const [window, setWindow] = useState<HealthWindow>('24h')
  const health = useQuery({
    queryKey: queryKeys.modelHealth(props.modelId, window),
    queryFn: () => api<ModelHealth>(`/public/models/${props.modelId}/health?window=${window}`),
    refetchInterval: 60_000,
    retry: false,
  })

  return (
    <Card>
      <CardHeader
        title={t('Health and latency')}
        description={t('Checks run every minute and do not use your trial quota.')}
        actions={
          <Select
            className="h-8 w-36 text-xs"
            aria-label={t('Time window')}
            value={window}
            onChange={(event) => setWindow(event.target.value as HealthWindow)}
          >
            {windows.map((value) => (
              <option key={value} value={value}>{t(windowLabels[value])}</option>
            ))}
          </Select>
        }
      />
      <CardBody className="space-y-5">
        {health.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : health.isError || !health.data ? (
          <p className="text-sm text-danger">{health.isError ? errorText(health.error) : t('Health data is unavailable right now.')}</p>
        ) : (
          <HealthBody health={health.data} language={i18n.language} />
        )}
      </CardBody>
    </Card>
  )
}

function HealthBody(props: { health: ModelHealth; language: string | undefined }) {
  const { t, i18n } = useTranslation()
  const { health } = props
  const meta = statusMeta[health.status]

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Badge tone={meta.tone}>{t(meta.label)}</Badge>
        <p className="text-xs text-muted-foreground">
          {health.last_measured_at
            ? t('Last checked {{time}}', { time: formatDateTime(health.last_measured_at, i18n.language) })
            : t('No measurements yet')}
        </p>
      </div>

      {health.samples === 0 ? (
        <div className="flex flex-col items-center gap-1.5 rounded-xl border border-dashed px-4 py-10 text-center">
          <Activity className="size-5 text-muted-foreground" aria-hidden="true" />
          <p className="text-sm font-medium">{t('No measurements yet')}</p>
          <p className="max-w-sm text-xs text-muted-foreground">{t('Health checks run every minute. Check back shortly.')}</p>
        </div>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <Stat label={t('Success rate')} value={formatPercent(health.success_rate, props.language)} />
            <Stat label={t('Average latency')} value={formatMilliseconds(health.avg_latency_ms, props.language)} />
            <Stat label={t('P95 latency')} value={formatMilliseconds(health.p95_latency_ms, props.language)} />
            <Stat label={t('P99 latency')} value={formatMilliseconds(health.p99_latency_ms, props.language)} />
          </div>

          {health.series.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('No measurements yet')}</p>
          ) : (
            <>
              <section className="space-y-2">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <h3 className="text-sm font-medium">{t('Latency over time')}</h3>
                  <Legend
                    entries={[
                      { label: t('Average'), color: 'var(--primary)' },
                      { label: t('P95'), color: 'var(--warning)' },
                      { label: t('P99'), color: 'var(--danger)', dashed: true },
                    ]}
                  />
                </div>
                <LatencyChart
                  series={health.series}
                  window={health.window}
                  language={props.language}
                  label={t('Average, P95 and P99 latency over time')}
                />
              </section>

              <section className="space-y-2">
                <h3 className="text-sm font-medium">{t('Success rate over time')}</h3>
                <SuccessChart
                  series={health.series}
                  window={health.window}
                  language={props.language}
                  label={t('Successful probe rate over time')}
                />
              </section>

              <p className="text-[11px] text-muted-foreground">
                {t('{{count}} measurements in this window', { count: health.samples })}
              </p>
            </>
          )}
        </>
      )}
    </>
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

function LatencyChart(props: { series: HealthPoint[]; window: HealthWindow; language: string | undefined; label: string }) {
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
    gradientId="model-health-latency"
    gradientColor="var(--primary)"
  />
}

function SuccessChart(props: { series: HealthPoint[]; window: HealthWindow; language: string | undefined; label: string }) {
  return <ChartFrame
    label={props.label}
    series={props.series}
    window={props.window}
    language={props.language}
    yMax={1}
    yTicks={[0, 0.5, 1]}
    yLabel={(value) => formatPercent(value, props.language)}
    lines={[{ values: props.series.map((point) => point.success_rate), color: 'var(--success)', dashed: false }]}
    gradientId="model-health-success"
    gradientColor="var(--success)"
  />
}

function ChartFrame(props: {
  label: string
  series: HealthPoint[]
  window: HealthWindow
  language: string | undefined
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

function formatPercent(value: number, language: string | undefined) {
  return new Intl.NumberFormat(intlLocale(language), {
    style: 'percent',
    maximumFractionDigits: 1,
  }).format(value)
}

function formatMilliseconds(value: number, language: string | undefined) {
  const formatted = new Intl.NumberFormat(intlLocale(language), {
    maximumFractionDigits: 0,
  }).format(Math.round(value))
  return `${formatted} ms`
}

function formatAxisMilliseconds(value: number, language: string | undefined) {
  return new Intl.NumberFormat(intlLocale(language), {
    notation: value >= 1000 ? 'compact' : 'standard',
    maximumFractionDigits: 1,
  }).format(value)
}

function formatAxisTime(value: string, window: HealthWindow, language: string | undefined) {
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
