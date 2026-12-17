import { CalendarDays } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export type OverviewGranularity = 'auto' | 'minute' | 'hour' | 'day' | 'month'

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

export function currentMonthRange(): OverviewRangeValue {
  const today = new Date()
  return {
    from: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), 1, 0, 0)),
    to: dateTimeInputValue(new Date(today.getFullYear(), today.getMonth(), today.getDate(), 23, 59)),
  }
}

// Mirrors the backend bucket limit so options that would make a query fail are
// disabled before the user picks them.
export function granularityFits(granularity: OverviewGranularity, from: string, to: string) {
  if (granularity === 'auto' || granularity === 'month') return true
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
  if (granularity === 'month') return value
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

  const allTime = !range.from && !range.to
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-card px-3 py-2">
      <CalendarDays className="size-4 text-muted-foreground" aria-hidden="true" />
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
      {allTime ? (
        <span className="rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground">
          {t('All time')}
        </span>
      ) : null}
      <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <span>{t('Aggregation')}</span>
        <select
          value={granularity}
          onChange={(event) => props.onGranularityChange(event.target.value as OverviewGranularity)}
          className="h-8 rounded-md border bg-input px-2 text-sm text-foreground"
        >
          <option value="auto">{t('Auto')}</option>
          <option value="minute" disabled={!granularityFits('minute', range.from, range.to)}>{t('Minute')}</option>
          <option value="hour" disabled={!granularityFits('hour', range.from, range.to)}>{t('Hour')}</option>
          <option value="day" disabled={!granularityFits('day', range.from, range.to)}>{t('Day')}</option>
          <option value="month">{t('Month')}</option>
        </select>
      </label>
    </div>
  )
}
