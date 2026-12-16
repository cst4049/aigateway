import { useState } from 'react'
import type { TFunction } from 'i18next'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellRing, Search } from 'lucide-react'
import { apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import type { SystemAlertEntry, SystemAlertMetric } from '@/lib/types'
import { Badge, Button, Card, EmptyState, Input, PageHeader, Pagination, Select, Spinner } from '@/components/ui'

const PAGE_SIZE = 20

const STATUS_OPTIONS = [
  { value: 'all', label: 'All alerts' },
  { value: 'active', label: 'Active' },
  { value: 'resolved', label: 'Resolved' },
] as const

function metricLabel(metric: SystemAlertMetric, t: TFunction) {
  switch (metric) {
    case 'channel_success_rate':
      return t('Channel success rate')
    case 'channel_latency':
      return t('Channel latency')
    case 'disk_usage':
      return t('Disk usage')
    case 'memory_usage':
      return t('Memory usage')
    default:
      return metric
  }
}

// formatLatency renders a millisecond reading with a second-based unit once it
// grows past a minute-scale value, matching how the monitoring page reports
// probe latency.
function formatLatency(value: number) {
  if (!Number.isFinite(value)) return '—'
  if (value >= 1000) return `${(value / 1000).toFixed(value >= 10_000 ? 0 : 1)} s`
  return `${Math.round(value)} ms`
}

function formatValue(metric: SystemAlertMetric, value: number) {
  if (metric === 'channel_latency') return formatLatency(value)
  return `${value.toFixed(1)}%`
}

// alertMessage describes one recorded crossing: what was watched, the observed
// value and the threshold it crossed.
function alertMessage(alert: SystemAlertEntry, t: TFunction) {
  const channel = alert.channel_name || `#${alert.channel_id}`
  const value = formatValue(alert.metric, alert.value)
  const threshold = formatValue(alert.metric, alert.threshold_value)
  switch (alert.metric) {
    case 'channel_success_rate':
      return t('Channel {{name}}: success rate {{value}} dropped below the {{threshold}} alert threshold.', {
        name: channel, value, threshold,
      })
    case 'channel_latency':
      return t('Channel {{name}}: average latency {{value}} exceeded the {{alertThreshold}} alert threshold.', {
        name: channel, value, alertThreshold: threshold,
      })
    case 'memory_usage':
      return t('Memory usage {{value}} exceeded the {{threshold}} alert threshold.', { value, threshold })
    default:
      return t('Disk usage {{value}} exceeded the {{threshold}} alert threshold.', { value, threshold })
  }
}

export function AdminSystemAlertsPage() {
  const { t } = useTranslation()
  return (
    <div>
      <PageHeader
        title={t('System alerts')}
        description={t('Threshold crossings for channel health, disk and memory. Configure the thresholds under operations settings.')}
      />
      <AdminSystemAlertsPanel />
    </div>
  )
}

// AdminSystemAlertsPanel is embedded in the combined Monitoring & alerts page.
export function AdminSystemAlertsPanel() {
  const { t, i18n } = useTranslation()
  const [status, setStatus] = useState<string>('all')
  const [search, setSearch] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [page, setPage] = useState(1)

  // The search box narrows by channel name on the server.
  const alerts = useQuery({
    queryKey: queryKeys.systemAlerts(status, appliedSearch, page),
    queryFn: () => apiList<SystemAlertEntry>(`/admin/system-alerts${buildQuery({
      status: status === 'all' ? '' : status,
      q: appliedSearch,
      page,
      page_size: PAGE_SIZE,
    })}`),
    refetchInterval: 60_000,
  })

  const rows = alerts.data?.data ?? []

  return (
    <div>
      <Card>
        <div className="flex flex-wrap items-center gap-2 border-b px-5 py-4">
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              setAppliedSearch(search.trim())
              setPage(1)
            }}
          >
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
              <Input
                className="w-72 pl-9"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder={t('Search channel or type')}
                aria-label={t('Search')}
              />
            </div>
            <Button type="submit" variant="outline">{t('Search')}</Button>
          </form>
          <Select
            className="ml-auto w-40"
            value={status}
            aria-label={t('Status')}
            onChange={(event) => {
              setStatus(event.target.value)
              setPage(1)
            }}
          >
            {STATUS_OPTIONS.map((option) => (
              <option key={option.value} value={option.value}>{t(option.label)}</option>
            ))}
          </Select>
        </div>

        {alerts.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : rows.length === 0 ? (
          <EmptyState
            icon={<BellRing className="size-6" />}
            title={t('No system alerts')}
            description={t('Alerts appear here when a channel, disk or memory threshold is crossed.')}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Alert')}</th>
                  <th className="px-5 py-3 font-medium">{t('Type')}</th>
                  <th className="px-5 py-3 font-medium">{t('Threshold')}</th>
                  <th className="px-5 py-3 font-medium">{t('Observed value')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Time')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {rows.map((alert) => (
                  <tr key={alert.id}>
                    <td className="max-w-md px-5 py-3">{alertMessage(alert, t)}</td>
                    <td className="px-5 py-3 text-muted-foreground">{metricLabel(alert.metric, t)}</td>
                    <td className="px-5 py-3 tabular-nums">{formatValue(alert.metric, alert.threshold_value)}</td>
                    <td className="px-5 py-3 tabular-nums">{formatValue(alert.metric, alert.value)}</td>
                    <td className="px-5 py-3">
                      {alert.resolved ? (
                        <Badge tone="neutral">{t('Resolved')}</Badge>
                      ) : (
                        <Badge tone="warning">{t('Active')}</Badge>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-5 py-3 text-muted-foreground">
                      <div>{formatDateTime(alert.created_at, i18n.language)}</div>
                      {alert.resolved_at ? (
                        <div className="mt-0.5 text-xs">{t('Resolved {{time}}', { time: formatDateTime(alert.resolved_at, i18n.language) })}</div>
                      ) : null}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={alerts.data?.meta.total ?? 0} onPage={setPage} />
      </Card>
    </div>
  )
}
