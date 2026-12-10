import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Gauge, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { errorText } from '@/i18n'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AdminTraffic, TenantTraffic, TenantTrafficOption } from '@/lib/types'
import { Badge, Button, Card, CardBody, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, statusTone } from '@/components/ui'

interface TrafficDraft {
  tenant: TenantTraffic | null
  tenantId: string
  rpm: string
  tpm: string
}

// AdminTrafficPage is the platform traffic-control page. It manages the upper
// bound every member of a tenant must stay within; a blank value means the
// global tenant default applies.
export function AdminTrafficPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<TrafficDraft | null>(null)
  const [clearing, setClearing] = useState<TenantTraffic | null>(null)
  const [search, setSearch] = useState('')
  const [formError, setFormError] = useState('')

  const traffic = useQuery({
    queryKey: ['admin', 'traffic'],
    queryFn: () => api<AdminTraffic>('/admin/traffic'),
  })

  // /admin/traffic only returns tenants that already have a record. The Add
  // dialog needs the full tenant list, so load it separately.
  const tenantList = useQuery({
    queryKey: ['admin', 'traffic-tenants'],
    queryFn: () => api<TenantTrafficOption[]>('/admin/traffic/tenants'),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'traffic'] })
    void queryClient.invalidateQueries({ queryKey: ['org', 'traffic'] })
    void queryClient.invalidateQueries({ queryKey: ['org', 'quota'] })
  }

  const save = useMutation({
    mutationFn: (values: TrafficDraft) => {
      const tenantId = values.tenant?.id ?? Number(values.tenantId)
      return api<TenantTraffic>(`/admin/traffic/organizations/${tenantId}`, {
        method: 'PATCH',
        body: {
          rpm: Number(values.rpm || 0),
          tpm: Number(values.tpm || 0),
        },
      })
    },
    onSuccess: (_result, values) => {
      notifySuccess(values.tenant ? t('Traffic limits updated') : t('Traffic limits created'))
      setDraft(null)
      setFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const clear = useMutation({
    mutationFn: (tenant: TenantTraffic) =>
      api<TenantTraffic>(`/admin/traffic/organizations/${tenant.id}`, {
        method: 'PATCH',
        body: { rpm: 0, tpm: 0 },
      }),
    onSuccess: () => {
      notifySuccess(t('Traffic limits removed'))
      setClearing(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setClearing(null)
    },
  })

  function openCreate() {
    setFormError('')
    setDraft({
      tenant: null,
      tenantId: '',
      rpm: '',
      tpm: '',
    })
  }

  function openEditor(tenant: TenantTraffic) {
    setFormError('')
    setDraft({
      tenant,
      tenantId: String(tenant.id),
      rpm: tenant.rpm > 0 ? String(tenant.rpm) : '',
      tpm: tenant.tpm > 0 ? String(tenant.tpm) : '',
    })
  }

  function submit() {
    if (!draft) {
      return
    }
    if (!draft.tenant && !draft.tenantId) {
      setFormError(t('Select a tenant'))
      return
    }
    if (!draft.tenant && Number(draft.rpm || 0) === 0 && Number(draft.tpm || 0) === 0) {
      setFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    setFormError('')
    save.mutate(draft)
  }

  if (traffic.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (traffic.isError || !traffic.data) {
    return (
      <Card>
        <EmptyState icon={<Gauge className="size-6" />} title={t('Traffic control')} description={errorText(traffic.error)} />
      </Card>
    )
  }

  const defaults = traffic.data.defaults
  const term = search.trim().toLowerCase()
  // A configured limit is marked against the operations default: above it is
  // yellow, below it is green, equal stays unmarked.
  const limitMark = (value: number, base: number): { className?: string; title?: string } => {
    if (value <= 0 || value === base) {
      return {}
    }
    if (value > base) {
      return { className: 'font-medium text-amber-600 dark:text-amber-400', title: t('Above the platform default') }
    }
    return { className: 'font-medium text-emerald-600 dark:text-emerald-400', title: t('Below the platform default') }
  }
  // The table is the list of traffic-control records. A tenant without an
  // explicit limit has no record and is only offered when adding one.
  const allTenants = tenantList.data ?? []
  const recordIDs = new Set(traffic.data.tenants.map((tenant) => tenant.id))
  const availableTenants = allTenants.filter((tenant) => !recordIDs.has(tenant.id))
  const visibleTenants = term
    ? traffic.data.tenants.filter((tenant) => tenant.name.toLowerCase().includes(term))
    : traffic.data.tenants

  return (
    <div>
      <PageHeader
        title={t('Traffic control')}
        description={t('Set the request and token limits each tenant must stay within. Tenant administrators can then set member limits below their tenant limit, and members can cap their own API keys.')}
        actions={
          availableTenants.length > 0 ? (
            <Button onClick={openCreate}>
              <Plus className="size-4" aria-hidden="true" />
              {t('Add tenant limit')}
            </Button>
          ) : undefined
        }
      />

      <div className="mb-6 grid gap-4 sm:grid-cols-2">
        <Card>
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Default tenant limits')}</p>
            <p className="mt-2 text-2xl font-semibold tabular-nums">{defaults.tenant_rpm.toLocaleString()} RPM</p>
            <p className="mt-1 text-sm text-muted-foreground">{defaults.tenant_tpm.toLocaleString()} TPM</p>
            <p className="mt-2 text-xs text-muted-foreground">{t('Applied to a tenant that has no limit of its own.')}</p>
          </CardBody>
        </Card>
        <Card>
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Default personal limits')}</p>
            <p className="mt-2 text-2xl font-semibold tabular-nums">{defaults.user_rpm.toLocaleString()} RPM</p>
            <p className="mt-1 text-sm text-muted-foreground">{defaults.user_tpm.toLocaleString()} TPM</p>
            <p className="mt-2 text-xs text-muted-foreground">{t('Applied to personal API keys that have no limit of their own.')}</p>
          </CardBody>
        </Card>
      </div>

      <div className="mb-3 w-full max-w-xs">
        <Input
          type="search"
          value={search}
          placeholder={t('Search tenants')}
          aria-label={t('Search tenants')}
          onChange={(event) => setSearch(event.target.value)}
        />
      </div>

      <Card>
        {tenantList.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : traffic.data.tenants.length === 0 ? (
          allTenants.length === 0 ? (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No tenants yet')} description={t('Tenant limits can be configured after the first organization is created.')} />
          ) : (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No traffic limits yet')} description={t('Add a tenant limit to create a traffic-control record. Tenants without a record follow the platform defaults.')} />
          )
        ) : visibleTenants.length === 0 ? (
          <EmptyState icon={<Gauge className="size-6" />} title={t('No matching tenants')} description={t('Try a different search term.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Tenant')}</th>
                  <th className="px-5 py-3 font-medium">{t('Members')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured RPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured TPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Effective limits')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {visibleTenants.map((tenant) => (
                  <tr key={tenant.id}>
                    <td className="px-5 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{tenant.name}</span>
                        <Badge tone={statusTone(tenant.status)}>{t(capitalize(tenant.status))}</Badge>
                      </div>
                    </td>
                    <td className="px-5 py-3 tabular-nums text-muted-foreground">{tenant.member_count}</td>
                    <td className="px-5 py-3 tabular-nums">
                      {tenant.rpm > 0 ? (
                        <span {...limitMark(tenant.rpm, defaults.tenant_rpm)}>{tenant.rpm.toLocaleString()}</span>
                      ) : (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      )}
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {tenant.tpm > 0 ? (
                        <span {...limitMark(tenant.tpm, defaults.tenant_tpm)}>{tenant.tpm.toLocaleString()}</span>
                      ) : (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {tenant.effective_rpm.toLocaleString()} RPM · {tenant.effective_tpm.toLocaleString()} TPM
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => openEditor(tenant)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setClearing(tenant)}
                          aria-label={t('Clear limit')}
                        >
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

      <Modal
        open={draft !== null}
        title={draft?.tenant ? t('Set tenant traffic limits') : t('Add tenant limit')}
        description={draft?.tenant
          ? t('Limits for {{name}}. Leave a field empty to use the platform default.', { name: draft.tenant.name })
          : t('Choose a tenant and set its request and token limits. Leave a field empty to use the platform default.')}
        onClose={() => setDraft(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDraft(null)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{draft?.tenant ? t('Save') : t('Create')}</Button>
          </>
        }
      >
        {draft ? (
          <div className="space-y-4">
            {draft.tenant ? null : (
              <Field label={t('Tenant')} htmlFor="tenant-traffic-select">
                <Select
                  id="tenant-traffic-select"
                  value={draft.tenantId}
                  onChange={(event) => setDraft({ ...draft, tenantId: event.target.value })}
                >
                  <option value="">{t('Select a tenant')}</option>
                  {availableTenants.map((tenant) => (
                    <option key={tenant.id} value={tenant.id}>{tenant.name}</option>
                  ))}
                </Select>
              </Field>
            )}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Requests per minute (RPM)')} htmlFor="tenant-rpm" hint={t('Leave empty to use the tenant default.')}>
                <Input id="tenant-rpm" type="number" min={0} step="1" value={draft.rpm} onChange={(event) => setDraft({ ...draft, rpm: event.target.value })} />
              </Field>
              <Field label={t('Tokens per minute (TPM)')} htmlFor="tenant-tpm" hint={t('Leave empty to use the tenant default.')}>
                <Input id="tenant-tpm" type="number" min={0} step="1" value={draft.tpm} onChange={(event) => setDraft({ ...draft, tpm: event.target.value })} />
              </Field>
            </div>
            <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
              {t('Lowering the tenant limit is allowed at any time. Members and API keys configured above it keep their values but are marked red, and the tenant limit takes effect.')}
            </p>
            {formError ? <p className="text-sm text-danger">{formError}</p> : null}
          </div>
        ) : null}
      </Modal>

      <ConfirmDialog
        open={clearing !== null}
        title={t('Remove tenant traffic limits')}
        description={clearing ? t('Remove the traffic limits for {{name}}? The tenant falls back to the platform default.', { name: clearing.name }) : undefined}
        confirmLabel={t('Remove')}
        destructive
        pending={clear.isPending}
        onClose={() => setClearing(null)}
        onConfirm={() => { if (clearing) clear.mutate(clearing) }}
      />
    </div>
  )
}

function capitalize(value: string): string {
  return value ? value[0].toUpperCase() + value.slice(1) : value
}
