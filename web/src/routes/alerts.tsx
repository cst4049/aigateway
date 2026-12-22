import { useState } from 'react'
import type { TFunction } from 'i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellRing, Trash2 } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime, formatMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AlertEntry, AlertMetric, ListResult } from '@/lib/types'
import { Badge, Button, Card, CardHeader, ConfirmDialog, EmptyState, Pagination, Spinner } from '@/components/ui'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 20

function metricLabel(metric: AlertMetric, t: TFunction) {
  switch (metric) {
    case 'balance':
      return t('Personal balance')
    case 'member_quota':
      return t('Member allowance')
    case 'org_balance':
      return t('Organization balance')
    default:
      return metric
  }
}

function alertTitle(alert: AlertEntry, t: TFunction) {
  switch (alert.metric) {
    case 'member_quota':
      return t('Member allowance low')
    case 'org_balance':
      return t('Organization balance low')
    default:
      return t('Balance low')
  }
}

function alertMessage(alert: AlertEntry, t: TFunction, language: string) {
  const value = formatMicros(alert.value_micros, language)
  const threshold = formatMicros(alert.threshold_micros, language)
  const organization = alert.organization_name || `#${alert.organization_id}`
  switch (alert.metric) {
    case 'member_quota':
      return t('Your allowance in {{organization}} is {{value}}, below the {{threshold}} alert threshold.', {
        organization,
        value,
        threshold,
      })
    case 'org_balance':
      return t('The balance of {{organization}} is {{value}}, below the {{threshold}} alert threshold.', {
        organization,
        value,
        threshold,
      })
    default:
      return t('Your balance {{value}} is below the {{threshold}} alert threshold.', { value, threshold })
  }
}

export function AlertsPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()

  const [page, setPage] = useState(1)
  const [deletingAlert, setDeletingAlert] = useState<AlertEntry | null>(null)

  const alerts = useQuery({
    queryKey: queryKeys.alerts(page),
    queryFn: () => apiList<AlertEntry>(`/me/alerts${buildQuery({ page, page_size: PAGE_SIZE })}`),
  })

  const markRead = useMutation({
    mutationFn: () => api<{ updated: number }>('/me/alerts/read', { method: 'POST' }),
    onSuccess: () => {
      queryClient.setQueryData<ListResult<AlertEntry>>(queryKeys.alerts(page), (current) =>
        current ? { ...current, data: current.data.map((alert) => ({ ...alert, read: true })) } : current,
      )
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertUnread })
    },
  })

  const markOneRead = useMutation({
    mutationFn: (alertId: number) => api<{ ok: boolean }>(`/me/alerts/${alertId}/read`, { method: 'POST' }),
    onSuccess: (_data, alertId) => {
      queryClient.setQueryData<ListResult<AlertEntry>>(queryKeys.alerts(page), (current) =>
        current
          ? { ...current, data: current.data.map((alert) => (alert.id === alertId ? { ...alert, read: true } : alert)) }
          : current,
      )
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertUnread })
    },
    onError: (error) => notifyError(error),
  })

  const deleteAlert = useMutation({
    mutationFn: (alertId: number) => api<{ ok: boolean }>(`/me/alerts/${alertId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Notification deleted'))
      setDeletingAlert(null)
      void queryClient.invalidateQueries({ queryKey: ['me', 'alerts'] })
    },
    onError: (error) => notifyError(error),
  })

  const alertRows = alerts.data?.data ?? []

  return (
    <>
      <Card>
        <CardHeader
          title={t('Alert history')}
          description={t('Every threshold crossing is stored here for later review.')}
          actions={
            alertRows.some((alert) => !alert.read) ? (
              <Button variant="outline" size="sm" loading={markRead.isPending} onClick={() => markRead.mutate()}>
                {t('Mark all as read')}
              </Button>
            ) : null
          }
        />
        {alerts.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : alertRows.length === 0 ? (
          <EmptyState
            icon={<BellRing className="size-6" />}
            title={t('No alerts yet')}
            description={t('Alerts appear here when a balance crosses a threshold you configured.')}
          />
        ) : (
          <ul className="divide-y">
            {alertRows.map((alert) => (
              <li
                key={alert.id}
                className={cn('flex flex-wrap items-start gap-3 px-5 py-4 sm:flex-nowrap', !alert.read && 'bg-amber-50/50 dark:bg-amber-500/5')}
              >
                <span className={cn('mt-0.5 rounded-full p-1.5', alert.read ? 'bg-muted text-muted-foreground' : 'bg-amber-500/10 text-amber-600')}>
                  <BellRing className="size-4" aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-semibold">{alertTitle(alert, t)}</p>
                    {!alert.read ? <Badge tone="warning">{t('Unread')}</Badge> : null}
                  </div>
                  <p className="text-sm text-foreground/90">{alertMessage(alert, t, i18n.language)}</p>
                  <p className="text-xs text-muted-foreground">
                    {metricLabel(alert.metric, t)} · {formatDateTime(alert.created_at, i18n.language)}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {!alert.read ? (
                    <Button
                      variant="ghost"
                      size="sm"
                      loading={markOneRead.isPending && markOneRead.variables === alert.id}
                      onClick={() => markOneRead.mutate(alert.id)}
                    >
                      {t('View notification')}
                    </Button>
                  ) : null}
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label={t('Delete notification')}
                    title={t('Delete notification')}
                    onClick={() => setDeletingAlert(alert)}
                  >
                    <Trash2 className="size-4 text-danger" aria-hidden="true" />
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={alerts.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <ConfirmDialog
        open={deletingAlert !== null}
        title={t('Delete notification')}
        description={t('Delete this notification? This cannot be undone.')}
        confirmLabel={t('Delete')}
        destructive
        pending={deleteAlert.isPending}
        onConfirm={() => {
          if (deletingAlert) deleteAlert.mutate(deletingAlert.id)
        }}
        onClose={() => setDeletingAlert(null)}
      />
    </>
  )
}
