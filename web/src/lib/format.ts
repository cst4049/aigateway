import { intlLocale } from '@/i18n'

export function formatDate(value: string | undefined, language: string | undefined) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(intlLocale(language), {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
  }).format(date)
}

export function formatDateTime(value: string | undefined, language: string | undefined) {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return new Intl.DateTimeFormat(intlLocale(language), {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date)
}

export function formatPrice(value: number | undefined, currency: string | undefined, language: string | undefined) {
  const amount = Number.isFinite(value) ? (value as number) : 0
  const fractionDigits = amount > 0 && amount < 1 ? 4 : 2
  return new Intl.NumberFormat(intlLocale(language), {
    style: 'currency',
    currency: currency || 'CNY',
    minimumFractionDigits: 0,
    maximumFractionDigits: fractionDigits,
  }).format(amount)
}

export function formatCompactNumber(value: number, language: string | undefined) {
  return new Intl.NumberFormat(intlLocale(language), {
    notation: 'compact',
    maximumFractionDigits: 1,
  }).format(value)
}

export function formatNumber(value: number, language: string | undefined) {
  return new Intl.NumberFormat(intlLocale(language)).format(Number.isFinite(value) ? Math.trunc(value) : 0)
}

const BYTE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'] as const

// formatBytes renders a byte count with binary units. The system monitor uses
// it for disk, database, memory and network totals so every tile reads on the
// same scale.
export function formatBytes(value: number | undefined) {
  const bytes = Number.isFinite(value) ? Math.max(0, value as number) : 0
  if (bytes < 1024) return `${Math.round(bytes)} ${BYTE_UNITS[0]}`
  let amount = bytes
  let unit = 0
  while (amount >= 1024 && unit < BYTE_UNITS.length - 1) {
    amount /= 1024
    unit++
  }
  const digits = amount >= 100 ? 0 : amount >= 10 ? 1 : 2
  return `${amount.toFixed(digits)} ${BYTE_UNITS[unit]}`
}

export const modelTypeOptions = [
  { value: 1, label: 'Text' },
  { value: 2, label: 'Audio' },
  { value: 3, label: 'Image' },
  { value: 4, label: 'Video' },
  { value: 5, label: 'Other' },
] as const

export function modelTypeLabel(type: number) {
  return modelTypeOptions.find((item) => item.value === type)?.label ?? 'Other'
}

// Billing mode labels are English translation keys; callers render them with t().
export const billingModeOptions = [
  { value: 'token', label: 'Per 1M tokens' },
  { value: 'image', label: 'Per image' },
  { value: 'duration', label: 'Per second' },
] as const

export function billingModeLabel(mode: string | undefined) {
  return billingModeOptions.find((item) => item.value === mode)?.label ?? 'Per 1M tokens'
}

export function defaultBillingMode(type: number): 'token' | 'image' | 'duration' {
  if (type === 3) return 'image'
  if (type === 2 || type === 4) return 'duration'
  return 'token'
}


export const MICROS_PER_CNY = 1_000_000

// Micros below one fen need more fraction digits or they display as ¥0.00.
function microsFractionDigits(micros: number) {
  const abs = Math.abs(micros)
  return abs > 0 && abs < 10_000 ? 6 : 2
}

function formatMicrosWith(value: number, language: string | undefined, maximumFractionDigits: number) {
  const micros = Number.isFinite(value) ? Math.trunc(value) : 0
  return new Intl.NumberFormat(intlLocale(language), {
    style: 'currency',
    currency: 'CNY',
    minimumFractionDigits: 2,
    maximumFractionDigits,
  }).format(micros / MICROS_PER_CNY)
}

export function formatMicros(value: number, language: string | undefined) {
  const micros = Number.isFinite(value) ? Math.trunc(value) : 0
  return formatMicrosWith(micros, language, microsFractionDigits(micros))
}

// formatMicrosExact keeps every stored micro for call logs, where a single
// request can cost less than one fen but many of them add up.
export function formatMicrosExact(value: number, language: string | undefined) {
  const micros = Number.isFinite(value) ? Math.trunc(value) : 0
  const hasSubFen = micros % 10_000 !== 0
  return formatMicrosWith(micros, language, hasSubFen ? 6 : 2)
}

export function microsToInput(value: number) {
  return (value / MICROS_PER_CNY).toFixed(2)
}

export function yuanToMicros(value: number) {
  return Math.round(value * MICROS_PER_CNY)
}
