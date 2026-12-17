import { useState } from 'react'
import type { TFunction } from 'i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bell, BellRing, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, apiList, ApiError } from '@/lib/api'
import { buildQuery, queryKeys, useSession } from '@/lib/queries'
import { formatDateTime, formatMicros, MICROS_PER_CNY, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { isOrgManagerRole, isStaffRole } from '@/lib/roles'
import type { AlertEntry, AlertMetric, AlertRule, ListResult, Membership } from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardHeader,
  ConfirmDialog,
  EmptyState,
  Field,
  Input,
  Modal,
  PageHeader,
  Pagination,
  Select,
  Spinner,
} from '@/components/ui'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 20

interface RuleForm {
  metric: AlertMetric
  organizationId: number
  threshold: string
  enabled: boolean
}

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

function activeMemberships(memberships: Membership[]) {
  return memberships.filter((membership) => membership.status === 'active')
}

export function AlertsPage(props: { embedded?: boolean }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const session = useSession()

  const [page, setPage] = useState(1)
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<AlertRule | null>(null)
  const [form, setForm] = useState<RuleForm>({ metric: 'balance', organizationId: 0, threshold: '', enabled: true })
  const [formError, setFormError] = useState('')
  const [deleting, setDeleting] = useState<AlertRule | null>(null)
  const [deletingAlert, setDeletingAlert] = useState<AlertEntry | null>(null)

  const rules = useQuery({
    queryKey: queryKeys.alertRules,
    queryFn: () => api<AlertRule[]>('/me/alert-rules'),
  })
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

  const saveRule = useMutation({
    mutationFn: () => {
      const body = {
        threshold_micros: yuanToMicros(Number(form.threshold)),
        enabled: form.enabled,
      }
      if (editing) {
        return api<AlertRule>(`/me/alert-rules/${editing.id}`, { method: 'PATCH', body })
      }
      return api<AlertRule>('/me/alert-rules', {
        method: 'POST',
        body: {
          ...body,
          scope: form.metric === 'org_balance' ? 'org' : 'user',
          organization_id: form.metric === 'balance' ? 0 : form.organizationId,
          metric: form.metric,
        },
      })
    },
    onSuccess: () => {
      notifySuccess(t('Alert rule saved'))
      setFormOpen(false)
      setEditing(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertRules })
      void queryClient.invalidateQueries({ queryKey: ['me', 'alerts'] })
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertUnread })
    },
    onError: (error) => {
      if (error instanceof ApiError && (error.fields?.threshold || error.fields?.threshold_micros)) {
        setFormError(t(error.fields.threshold || error.fields.threshold_micros || ''))
        return
      }
      notifyError(error)
    },
  })

  const deleteRule = useMutation({
    mutationFn: (ruleId: number) => api<{ ok: boolean }>(`/me/alert-rules/${ruleId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Alert rule deleted'))
      setDeleting(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertRules })
    },
    onError: (error) => notifyError(error),
  })

  const memberships = activeMemberships(session.data?.memberships ?? [])
  const memberOrgs = memberships
  const managedOrgs = memberships.filter((membership) => isOrgManagerRole(membership.role))
  const canPersonal = session.data ? !isStaffRole(session.data.user.role) : false
  const metricOptions: { value: AlertMetric; label: string }[] = [
    ...(canPersonal ? [{ value: 'balance' as const, label: t('Personal balance') }] : []),
    ...(memberOrgs.length > 0 ? [{ value: 'member_quota' as const, label: t('Member allowance') }] : []),
    ...(managedOrgs.length > 0 ? [{ value: 'org_balance' as const, label: t('Organization balance') }] : []),
  ]
  const orgOptions = form.metric === 'org_balance' ? managedOrgs : form.metric === 'member_quota' ? memberOrgs : []

  function openCreate() {
    const metric = metricOptions[0]?.value ?? 'balance'
    const organizations = metric === 'org_balance' ? managedOrgs : metric === 'member_quota' ? memberOrgs : []
    setEditing(null)
    setFormError('')
    setForm({ metric, organizationId: organizations[0]?.organization_id ?? 0, threshold: '', enabled: true })
    setFormOpen(true)
  }

  function openEdit(rule: AlertRule) {
    setEditing(rule)
    setFormError('')
    setForm({
      metric: rule.metric,
      organizationId: rule.organization_id,
      threshold: String(rule.threshold_micros / MICROS_PER_CNY),
      enabled: rule.enabled,
    })
    setFormOpen(true)
  }

  function changeMetric(metric: AlertMetric) {
    const organizations = metric === 'org_balance' ? managedOrgs : metric === 'member_quota' ? memberOrgs : []
    setForm((current) => ({ ...current, metric, organizationId: organizations[0]?.organization_id ?? 0 }))
  }

  function submitRule() {
    const amount = Number(form.threshold)
    if (!Number.isFinite(amount) || amount <= 0) {
      setFormError(t('Choose an amount greater than zero'))
      return
    }
    if (form.metric !== 'balance' && !form.organizationId) {
      setFormError(t('Choose an organization'))
      return
    }
    setFormError('')
    saveRule.mutate()
  }

  const ruleRows = rules.data ?? []
  const alertRows = alerts.data?.data ?? []

  return (
    <div>
      {props.embedded ? (
        metricOptions.length > 0 ? (
          <div className="mb-4 flex justify-end">
            <Button onClick={openCreate}>
              <Plus className="size-4" aria-hidden="true" />
              {t('New alert rule')}
            </Button>
          </div>
        ) : null
      ) : (
        <PageHeader
          title={t('Alerts')}
          description={t('Get notified before a wallet or organization balance runs out.')}
          actions={
            metricOptions.length > 0 ? (
              <Button onClick={openCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('New alert rule')}
              </Button>
            ) : null
          }
        />
      )}

      <div className="space-y-6">
        <Card>
          <CardHeader
            title={t('Alert rules')}
            description={t('Choose a threshold for your balance, your member allowance or an organization you manage.')}
          />
          {rules.isPending ? (
            <div className="flex justify-center py-12"><Spinner /></div>
          ) : ruleRows.length === 0 ? (
            <EmptyState
              icon={<Bell className="size-6" />}
              title={t('No alert rules yet')}
              description={t('Add a threshold to be notified when a balance gets low.')}
              action={
                metricOptions.length > 0 ? (
                  <Button variant="outline" onClick={openCreate}>
                    <Plus className="size-4" aria-hidden="true" />
                    {t('New alert rule')}
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="px-5 py-3 font-medium">{t('Rule')}</th>
                    <th className="px-5 py-3 font-medium">{t('Organization')}</th>
                    <th className="px-5 py-3 font-medium">{t('Threshold')}</th>
                    <th className="px-5 py-3 font-medium">{t('Status')}</th>
                    <th className="px-5 py-3 font-medium">{t('Actions')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {ruleRows.map((rule) => (
                    <tr key={rule.id}>
                      <td className="px-5 py-3 font-medium">{metricLabel(rule.metric, t)}</td>
                      <td className="px-5 py-3 text-xs">
                        {rule.organization_id > 0
                          ? rule.organization_name || `#${rule.organization_id}`
                          : '—'}
                      </td>
                      <td className="px-5 py-3 tabular-nums">{formatMicros(rule.threshold_micros, i18n.language)}</td>
                      <td className="px-5 py-3">
                        <Badge tone={rule.enabled ? 'success' : 'neutral'}>{rule.enabled ? t('Enabled') : t('Disabled')}</Badge>
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-1">
                          <Button variant="ghost" size="sm" aria-label={t('Edit')} title={t('Edit')} onClick={() => openEdit(rule)}>
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button variant="ghost" size="sm" aria-label={t('Delete')} title={t('Delete')} onClick={() => setDeleting(rule)}>
                            <Trash2 className="size-4 text-danger" aria-hidden="true" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>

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
      </div>

      <Modal
        open={formOpen}
        title={editing ? t('Edit alert rule') : t('New alert rule')}
        description={t('The alert fires once when the value drops below the threshold and re-arms after it recovers.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={saveRule.isPending} onClick={submitRule}>{t('Save rule')}</Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('Alert type')} htmlFor="alert-metric">
            <Select
              id="alert-metric"
              value={form.metric}
              disabled={editing !== null}
              onChange={(event) => changeMetric(event.target.value as AlertMetric)}
            >
              {metricOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
              {editing && !metricOptions.some((option) => option.value === form.metric) ? (
                <option value={form.metric}>{metricLabel(form.metric, t)}</option>
              ) : null}
            </Select>
          </Field>

          {form.metric !== 'balance' ? (
            <Field label={t('Organization')} htmlFor="alert-organization">
              <Select
                id="alert-organization"
                value={form.organizationId}
                disabled={editing !== null}
                onChange={(event) => setForm((current) => ({ ...current, organizationId: Number(event.target.value) }))}
              >
                <option value={0}>{t('Choose an organization')}</option>
                {orgOptions.map((membership) => (
                  <option key={membership.organization_id} value={membership.organization_id}>{membership.name}</option>
                ))}
              </Select>
            </Field>
          ) : null}

          <Field
            label={t('Threshold (CNY)')}
            htmlFor="alert-threshold"
            hint={
              form.metric === 'org_balance'
                ? t('Every owner and admin of the organization is notified.')
                : form.metric === 'member_quota'
                  ? t('Only your own member allowance is watched.')
                  : t('Only your own wallet balance is watched.')
            }
            error={formError || undefined}
          >
            <Input
              id="alert-threshold"
              type="number"
              min="0.000001"
              step="0.000001"
              inputMode="decimal"
              value={form.threshold}
              onChange={(event) => setForm((current) => ({ ...current, threshold: event.target.value }))}
            />
          </Field>

          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4 rounded border"
              checked={form.enabled}
              onChange={(event) => setForm((current) => ({ ...current, enabled: event.target.checked }))}
            />
            {t('Rule enabled')}
          </label>
        </div>
      </Modal>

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

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete alert rule')}
        description={t('Delete this alert rule? Existing alerts are kept.')}
        confirmLabel={t('Delete')}
        destructive
        pending={deleteRule.isPending}
        onConfirm={() => {
          if (deleting) deleteRule.mutate(deleting.id)
        }}
        onClose={() => setDeleting(null)}
      />
    </div>
  )
}
