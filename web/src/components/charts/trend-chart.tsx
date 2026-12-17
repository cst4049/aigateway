import { useId, useState, type PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'

export interface TrendPoint {
  date: string
  value: number
}

interface TrendChartProps {
  points: TrendPoint[]
  title: string
  formatValue: (value: number) => string
  formatAxis?: (value: number) => string
  formatDateLabel?: (value: string) => string
  width?: number
}

const WIDTH = 720
const HEIGHT = 240
const PADDING = { top: 16, right: 18, bottom: 30, left: 58 }

function niceMax(value: number) {
  if (!Number.isFinite(value) || value <= 0) return 1
  const exponent = Math.floor(Math.log10(value))
  const fraction = value / 10 ** exponent
  const nice = fraction <= 1 ? 1 : fraction <= 2 ? 2 : fraction <= 2.5 ? 2.5 : fraction <= 5 ? 5 : 10
  return nice * 10 ** exponent
}

function shortDate(value: string) {
  return value.length >= 10 ? value.slice(5, 10) : value
}

export function TrendChart(props: TrendChartProps) {
  const { t } = useTranslation()
  const gradientId = useId().replace(/:/g, '')
  const [hover, setHover] = useState<number | null>(null)
  const points = props.points
  const formatAxis = props.formatAxis ?? props.formatValue
  const width = props.width ?? WIDTH

  const innerWidth = width - PADDING.left - PADDING.right
  const innerHeight = HEIGHT - PADDING.top - PADDING.bottom
  const maximum = niceMax(Math.max(0, ...points.map((point) => point.value)))
  const step = points.length > 1 ? innerWidth / (points.length - 1) : 0
  const x = (index: number) => PADDING.left + (points.length > 1 ? index * step : innerWidth / 2)
  const y = (value: number) => PADDING.top + innerHeight - (value / maximum) * innerHeight

  const linePath = points.length === 0
    ? ''
    : points.map((point, index) => `${index === 0 ? 'M' : 'L'} ${x(index).toFixed(2)} ${y(point.value).toFixed(2)}`).join(' ')
  const areaPath = points.length === 0
    ? ''
    : `${linePath} L ${x(points.length - 1).toFixed(2)} ${(PADDING.top + innerHeight).toFixed(2)} L ${x(0).toFixed(2)} ${(PADDING.top + innerHeight).toFixed(2)} Z`

  const ticks = [0, 1, 2, 3, 4].map((index) => (maximum / 4) * index)
  const labelEvery = Math.max(1, Math.ceil(points.length / 6))
  const active = hover !== null && points[hover] ? hover : null
  const activePoint = active !== null ? points[active] : null

  function handlePointerMove(event: PointerEvent<SVGRectElement>) {
    if (points.length === 0) return
    const svg = event.currentTarget.ownerSVGElement
    if (!svg) return
    const rect = svg.getBoundingClientRect()
    const localX = ((event.clientX - rect.left) / rect.width) * width
    const rawIndex = points.length > 1 ? Math.round((localX - PADDING.left) / step) : 0
    setHover(Math.min(Math.max(rawIndex, 0), points.length - 1))
  }

  return (
    <div className="relative">
      <svg
        viewBox={`0 0 ${width} ${HEIGHT}`}
        className="h-auto w-full"
        role="img"
        aria-label={props.title}
      >
        <title>{props.title}</title>
        <defs>
          <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" style={{ stopColor: 'var(--chart-series-1)', stopOpacity: 0.18 }} />
            <stop offset="100%" style={{ stopColor: 'var(--chart-series-1)', stopOpacity: 0.02 }} />
          </linearGradient>
        </defs>

        {ticks.map((tick) => (
          <g key={tick}>
            <line
              x1={PADDING.left}
              x2={width - PADDING.right}
              y1={y(tick)}
              y2={y(tick)}
              style={{ stroke: tick === 0 ? 'var(--chart-axis)' : 'var(--chart-grid)' }}
              strokeWidth={1}
            />
            <text
              x={PADDING.left - 10}
              y={y(tick) + 4}
              textAnchor="end"
              className="fill-muted-foreground text-[11px] tabular-nums"
            >
              {formatAxis(tick)}
            </text>
          </g>
        ))}

        {points.map((point, index) =>
          index % labelEvery === 0 || index === points.length - 1 ? (
            <text
              key={point.date}
              x={x(index)}
              y={HEIGHT - 8}
              textAnchor={index === 0 ? 'start' : index === points.length - 1 ? 'end' : 'middle'}
              className="fill-muted-foreground text-[11px]"
            >
              {(props.formatDateLabel ?? shortDate)(point.date)}
            </text>
          ) : null,
        )}

        <path d={areaPath} fill={`url(#${gradientId})`} stroke="none" />
        <path
          d={linePath}
          fill="none"
          strokeWidth={2}
          strokeLinejoin="round"
          strokeLinecap="round"
          style={{ stroke: 'var(--chart-series-1)' }}
        />

        {points.length > 0 ? (
          <circle
            cx={x(points.length - 1)}
            cy={y(points[points.length - 1].value)}
            r={4}
            strokeWidth={2}
            style={{ fill: 'var(--chart-series-1)', stroke: 'var(--chart-surface)' }}
          />
        ) : null}

        {active !== null && activePoint ? (
          <g>
            <line
              x1={x(active)}
              x2={x(active)}
              y1={PADDING.top}
              y2={PADDING.top + innerHeight}
              strokeWidth={1}
              style={{ stroke: 'var(--chart-axis)' }}
            />
            <circle
              cx={x(active)}
              cy={y(activePoint.value)}
              r={4}
              strokeWidth={2}
              style={{ fill: 'var(--chart-series-1)', stroke: 'var(--chart-surface)' }}
            />
          </g>
        ) : null}

        <rect
          x={PADDING.left}
          y={PADDING.top}
          width={innerWidth}
          height={innerHeight}
          fill="transparent"
          onPointerMove={handlePointerMove}
          onPointerLeave={() => setHover(null)}
        />
      </svg>

      {active !== null && activePoint ? (
        <div
          className="pointer-events-none absolute z-10 -translate-x-1/2 -translate-y-[calc(100%+10px)] whitespace-nowrap rounded-lg border bg-popover px-2.5 py-1.5 text-xs text-popover-foreground shadow-lg"
          style={{
            left: `${Math.min(92, Math.max(8, (x(active) / width) * 100))}%`,
            top: `${(y(activePoint.value) / HEIGHT) * 100}%`,
          }}
        >
          <p className="text-muted-foreground">{activePoint.date}</p>
          <p className="font-medium tabular-nums">{props.formatValue(activePoint.value)}</p>
        </div>
      ) : null}

      <details className="mt-2">
        <summary className="cursor-pointer text-xs text-muted-foreground hover:text-foreground">
          {t('View data table')}
        </summary>
        <div className="mt-2 max-h-56 overflow-auto rounded-lg border">
          <table className="w-full text-left text-xs">
            <thead className="sticky top-0 border-b bg-muted/60 text-muted-foreground">
              <tr>
                <th className="px-3 py-1.5 font-medium">{t('Date')}</th>
                <th className="px-3 py-1.5 text-right font-medium">{props.title}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {points.map((point) => (
                <tr key={point.date}>
                  <td className="px-3 py-1.5 text-muted-foreground">{point.date}</td>
                  <td className="px-3 py-1.5 text-right tabular-nums">{props.formatValue(point.value)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  )
}
