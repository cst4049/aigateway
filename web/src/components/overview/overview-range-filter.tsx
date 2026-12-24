import { useState } from 'react'
import { CalendarDays } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

export type OverviewGranularity = 'auto' | 'minute' | 'hour' | 'day' | 'month' | 'year'

export type OverviewPreset = 'today' | 'month' | 'all' | 'custom'

export interface OverviewRangeValue {
  from: string
  to: string
}

export const MAX_OVERVIEW_BUCKETS = 2000

export function dateTimeInputValue(date: Date) {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  const hour = String(date.getHours()).padStart(2, '0')
  const minute = String(date.getMinutes()).padStart(2, '0')
  return `${year}-${month}-${day}T${hour}:${minute}`
}

export function todayRange(): OverviewRangeValue {
  const today = new Date()
  return {
    from: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), today.getDate(), 0, 0)),
    to: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), today.getDate(), 23, 59)),
  }
}

export function currentMonthRange(): OverviewRangeValue {
  const today = new Date()
  return {
    from: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), 1, 0, 0)),
    to: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), today.getDate(), 23, 59)),
  }
}

function sameValue(left: string, right: string) {
  return Math.abs(new Date(left).getTime() - new Date(right).getTime()) < 60_000
}

// activePreset maps the current range back to the preset buttons; anything
// that matches neither shortcut counts as a custom range.
function activePreset(range: OverviewRangeValue): OverviewPreset {
  if (!range.from && !range.to) return 'all'
  if (!range.from || !range.to) return 'custom'
  const today = todayRange()
  if (sameValue(range.from, today.from) && sameValue(range.to, today.to)) return 'today'
  const month = currentMonthRange()
  if (sameValue(range.from, month.from) && sameValue(range.to, month.to)) return 'month'
  return 'custom'
}

// Mirrors the backend bucket limit so options that would make a query fail are
// disabled before the user picks them: a wide span never offers a granularity
// that would render thousands of points.
export function granularityFits(granularity: OverviewGranularity, from: string, to: string) {
  if (granularity === 'auto' || granularity === 'month' || granularity === 'year') return true
  const start = new Date(from).getTime()
  const end = new Date(to).getTime()
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return true
  const minutes = (end - start) / 60_000 + 1
  if (granularity === 'minute') return minutes <= MAX_OVERVIEW_BUCKETS
  if (granularity === 'hour') return minutes <= MAX_OVERVIEW_BUCKETS * 60
  return minutes <= MAX_OVERVIEW_BUCKETS * 24 * 60
}

export function overviewDateLabel(value: string, granularity?: string) {
  if (granularity === 'minute') return value.length >= 16 ? value.slice(11, 16) : value
  if (granularity === 'hour') return value.length >= 16 ? value.slice(5, 13) : value
  if (granularity === 'month' || granularity === 'year') return value
  return value.length >= 10 ? value.slice(5, 10) : value
}

export function OverviewRangeFilter(props: {
  range: OverviewRangeValue
  granularity: OverviewGranularity
  onRangeChange: (range: OverviewRangeValue) => void
  onGranularityChange: (granularity: OverviewGranularity) => void
}) {
  const { t } = useTranslation()
  const { range, granularity } = props
  // Custom mode is explicit state: the derived preset cannot tell "custom"
  // apart from a range that happens to equal one of the shortcuts.
  const [customMode, setCustomMode] = useState(false)
  const preset: OverviewPreset = customMode ? 'custom' : activePreset(range)

  function applyPreset(next: OverviewPreset) {
    if (next === preset) return
    setCustomMode(next === 'custom')
    if (next === 'today') props.onRangeChange(todayRange())
    else if (next === 'month') props.onRangeChange(currentMonthRange())
    else if (next === 'all') props.onRangeChange({ from: '', to: '' })
    props.onGranularityChange('auto')
  }

  function applyRange(next: OverviewRangeValue) {
    props.onRangeChange(next)
    props.onGranularityChange(granularityFits(granularity, next.from, next.to) ? granularity : 'auto')
  }

  function handleFromChange(value: string) {
    if (!value) {
      props.onRangeChange({ from: '', to: '' })
      props.onGranularityChange('auto')
      return
    }
    if (!range.from && !range.to) {
      applyRange({ from: value, to: value })
      return
    }
    applyRange({ from: value, to: value > range.to ? value : range.to })
  }

  function handleToChange(value: string) {
    if (!value) {
      props.onRangeChange({ from: '', to: '' })
      props.onGranularityChange('auto')
      return
    }
    if (!range.from && !range.to) {
      applyRange({ from: value, to: value })
      return
    }
    applyRange({ to: value, from: value < range.from ? value : range.from })
  }

  return (
    <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-card px-3 py-2">
      <CalendarDays className="size-4 text-muted-foreground" aria-hidden="true" />
      <div className="flex rounded-lg border bg-muted/40 p-0.5">
        {([
          ['today', t('Today')],
          ['month', t('This month')],
          ['all', t('All time')],
          ['custom', t('Custom range')],
        ] as const).map(([value, label]) => (
          <button
            key={value}
            type="button"
            aria-pressed={preset === value}
            onClick={() => applyPreset(value)}
            className={cn(
              'rounded-md px-2.5 py-1 text-xs transition-colors',
              preset === value ? 'bg-card font-medium text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground',
            )}
          >
            {label}
          </button>
        ))}
      </div>
      {preset === 'custom' ? (
        <>
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <span>{t('From')}</span>
            <input
              type="datetime-local"
              step={60}
              value={range.from}
              max={range.to}
              onChange={(event) => handleFromChange(event.target.value)}
              className="h-8 rounded-md border bg-input px-2 text-sm text-foreground"
            />
          </label>
          <span className="text-muted-foreground">–</span>
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <span>{t('To')}</span>
            <input
              type="datetime-local"
              step={60}
              value={range.to}
              min={range.from}
              onChange={(event) => handleToChange(event.target.value)}
              className="h-8 rounded-md border bg-input px-2 text-sm text-foreground"
            />
          </label>
        </>
      ) : null}
    </div>
  )
}

// Buckets each granularity would produce over the span; used to hide options
// that are too coarse (fewer than two points) or too fine (more than
// MAX_OVERVIEW_BUCKETS points) for the selected range.
function granularityBucketCount(granularity: OverviewGranularity, from: string, to: string) {
  const start = new Date(from).getTime()
  const end = new Date(to).getTime()
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return Number.NaN
  const minutes = Math.max((end - start) / 60_000, 1)
  switch (granularity) {
    case 'minute':
      return minutes
    case 'hour':
      return minutes / 60
    case 'day':
      return minutes / 1440
    case 'month':
      return minutes / 43_200
    default:
      return minutes / 525_600
  }
}

const granularityLabels: Record<Exclude<OverviewGranularity, 'auto'>, string> = {
  minute: 'Minute',
  hour: 'Hour',
  day: 'Day',
  month: 'Month',
  year: 'Year',
}

// Chooses the granularities offered for a span: three tabs whenever possible —
// the dimensions closest to the active (default: auto-resolved) one — falling
// back to two only when the span leaves fewer than three under the bucket
// budget. An unknown span (all time before its bounds are known) falls back to
// the coarse dimensions.
function pickGranularities(value: string, from: string, to: string): Exclude<OverviewGranularity, 'auto'>[] {
  const all: Exclude<OverviewGranularity, 'auto'>[] = ['minute', 'hour', 'day', 'month', 'year']
  const start = new Date(from).getTime()
  const end = new Date(to).getTime()
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) {
    return ['day', 'month', 'year']
  }
  const fitting = all.filter((item) => {
    const buckets = granularityBucketCount(item, from, to)
    return Number.isFinite(buckets) && buckets >= 1 && buckets <= MAX_OVERVIEW_BUCKETS
  })
  if (fitting.length >= 3) {
    const active = fitting.indexOf(value as Exclude<OverviewGranularity, 'auto'>)
    const center = active === -1 ? Math.floor(fitting.length / 2) : active
    const windowStart = Math.min(Math.max(0, center - 1), fitting.length - 3)
    return fitting.slice(windowStart, windowStart + 3)
  }
  // Extremely long spans leave fewer than three dimensions under the bucket
  // budget; showing those two beats padding with one the backend would reject.
  return fitting
}

// Per-chart granularity switcher: the span decides which dimensions are
// offered, so a wide range never shows a granularity that would render
// thousands of points. At most three — the ones around the active/default
// dimension — and always at least two to switch between.
export function GranularityTabs(props: {
  value: string
  from: string
  to: string
  onChange: (granularity: OverviewGranularity) => void
}) {
  const { t } = useTranslation()
  const options = pickGranularities(props.value, props.from, props.to)
  if (options.length <= 1) return null
  return (
    <div className="flex rounded-lg border bg-muted/40 p-0.5">
      {options.map((item) => (
        <button
          key={item}
          type="button"
          aria-pressed={props.value === item}
          onClick={() => props.onChange(item)}
          className={cn(
            'rounded-md px-2 py-1 text-xs transition-colors',
            props.value === item ? 'bg-card font-medium text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t(granularityLabels[item])}
        </button>
      ))}
    </div>
  )
}
