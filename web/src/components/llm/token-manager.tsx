import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { KeyRound, Pencil, Plus, Power, PowerOff, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatDate } from '@/lib/format'
import type { APIToken, CatalogModel, CatalogRoute, TokenCreated } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, ConfirmDialog, CopyButton, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, statusTone } from '@/components/ui'
import { cn } from '@/lib/utils'

const tokenSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  rpm: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-6000 requests per minute').max(6000, 'Use 0-6000 requests per minute'),
  daily_limit: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-1000000 requests per day').max(1000000, 'Use 0-1000000 requests per day'),
  free: z.boolean(),
  trial: z.boolean(),
  expires_days: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-365 days').max(365, 'Use 0-365 days'),
  allowed_models: z.array(z.string()),
  routing_strategy: z.enum(['priority', 'price', 'latency', 'stability', 'throughput', 'auto', 'round_robin']),
})

type TokenValues = z.infer<typeof tokenSchema>

// Routing strategies are shown in the order users are expected to pick them.
const routingStrategies = [
  { value: 'auto', label: 'Automatic (recommended)' },
  { value: 'price', label: 'Lowest price first' },
  { value: 'latency', label: 'Lowest latency first' },
  { value: 'stability', label: 'Most stable first' },
  { value: 'throughput', label: 'Highest throughput first' },
  { value: 'round_robin', label: 'Round robin' },
  { value: 'priority', label: 'Priority first' },
] as const

function routingStrategyLabel(strategy: string): string {
  return routingStrategies.find((option) => option.value === strategy)?.label ?? 'Automatic (recommended)'
}

function tokenStatusLabel(status: APIToken['status']): string {
  if (status === 'disabled') return 'Disabled'
  if (status === 'revoked') return 'Revoked'
  return 'Active'
}

const emptyToken: TokenValues = {
  name: '',
  rpm: 0,
  daily_limit: 0,
  free: false,
  trial: false,
  expires_days: 0,
  allowed_models: [],
  routing_strategy: 'auto',
}

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

function isTokenCreated(value: APIToken | TokenCreated): value is TokenCreated {
  return 'key' in value && 'token' in value
}

export function TokenManager(props: { apiBase: string; orgId?: number; platform?: boolean; personal?: boolean }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<APIToken | null>(null)
  const [deleting, setDeleting] = useState<APIToken | null>(null)
  const [created, setCreated] = useState<TokenCreated | null>(null)

  const form = useForm<TokenValues>({
    resolver: zodResolver(tokenSchema),
    defaultValues: emptyToken,
  })

  const tokens = useQuery({
    queryKey: queryKeys.tokens(props.apiBase),
    queryFn: () => api<APIToken[]>(`${props.apiBase}/tokens`),
  })
  const catalog = useQuery({
    queryKey: ['llm', 'catalog-options'],
    queryFn: () => api<CatalogModel[]>('/models'),
    enabled: formOpen,
  })
  const catalogRoutes = useQuery({
    queryKey: queryKeys.catalogRoutes,
    queryFn: () => api<CatalogRoute[]>('/routes'),
    enabled: formOpen,
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['llm', 'tokens'] })

  const save = useMutation<APIToken | TokenCreated, Error, TokenValues>({
    mutationFn: (values: TokenValues) => {
      const body = {
        name: values.name,
        rpm: values.rpm,
        daily_limit: values.daily_limit,
        free: values.free,
        trial: props.platform ? values.trial : false,
        allowed_models: values.allowed_models,
        routing_strategy: values.routing_strategy,
        expires_days: values.expires_days,
      }
      if (editing) {
        return api<APIToken>(`${props.apiBase}/tokens/${editing.id}`, { method: 'PATCH', body })
      }
      return api<TokenCreated>(`${props.apiBase}/tokens`, { method: 'POST', body })
    },
    onSuccess: (result) => {
      if (!editing && isTokenCreated(result)) {
        setCreated(result)
        notifySuccess(t('API token created'))
      } else {
        notifySuccess(t('API token updated'))
      }
      setFormOpen(false)
      setEditing(null)
      form.reset(emptyToken)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in emptyToken) form.setError(field as keyof TokenValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const remove = useMutation({
    mutationFn: (token: APIToken) => api<{ ok: boolean }>(`${props.apiBase}/tokens/${token.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('API token deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  const setStatus = useMutation({
    mutationFn: (token: APIToken) =>
      api<APIToken>(`${props.apiBase}/tokens/${token.id}/status`, {
        method: 'PATCH',
        body: { status: token.status === 'disabled' ? 'active' : 'disabled' },
      }),
    onSuccess: (_result, token) => {
      notifySuccess(token.status === 'disabled' ? t('API token enabled') : t('API token disabled'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  function openCreate() {
    setEditing(null)
    form.reset(emptyToken)
    setFormOpen(true)
  }

  function openEdit(token: APIToken) {
    setEditing(token)
    form.reset({
      name: token.name,
      rpm: token.rpm,
      daily_limit: token.daily_limit,
      free: token.free,
      trial: token.trial,
      expires_days: 0,
      allowed_models: token.allowed_models,
      routing_strategy: token.routing_strategy,
    })
    setFormOpen(true)
  }

  function toggleAllowedModel(name: string) {
    const current = form.getValues('allowed_models')
    form.setValue(
      'allowed_models',
      current.includes(name) ? current.filter((value) => value !== name) : [...current, name],
      { shouldValidate: true },
    )
  }

  const submit = form.handleSubmit((values) => save.mutate(values))
  const allowed = form.watch('allowed_models')
  const trialToken = form.watch('trial')
  const options = [
    ...(catalog.data ?? [])
      .filter((option) => {
        if (props.platform) return option.organization_id === 0
        if (props.orgId) return option.scope === 'platform' || option.organization_id === props.orgId
        return option.scope === 'platform' || option.scope === 'user'
      })
      .map((option) => ({ key: `model-${option.id}`, name: option.name, display_name: option.display_name, route: false })),
    // Smart routes are platform-wide aliases; every token may be granted one.
    ...(catalogRoutes.data ?? []).map((route) => ({
      key: `route-${route.id}`,
      name: route.name,
      display_name: route.display_name || route.name,
      route: true,
    })),
  ]

  return (
    <div>
      <PageHeader
        title={t('API tokens')}
        description={props.platform
          ? t('Create sk- tokens for the platform. Mark one token as the trial token to set the limits used by the model trial page.')
          : props.personal
            ? t('Create personal sk- tokens. Requests to your own models are free; platform models are charged to your wallet.')
            : t('Create sk- tokens for this organization. Call /v1/chat/completions with a Bearer token; limits are enforced per token.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New token')}
          </Button>
        }
      />

      <Card>
        {tokens.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (tokens.data?.length ?? 0) === 0 ? (
          <EmptyState
            icon={<KeyRound className="size-6" />}
            title={t('No API tokens yet')}
            description={t('Create a token to let applications call platform models with OpenAI-compatible requests.')}
            action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New token')}</Button>}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Token')}</th>
                  <th className="px-5 py-3 font-medium">{t('Limits')}</th>
                  <th className="px-5 py-3 font-medium">{t('Allowed models')}</th>
                  <th className="px-5 py-3 font-medium">{t('Routing')}</th>
                  <th className="px-5 py-3 font-medium">{t('Expires')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {tokens.data?.map((token) => (
                  <tr key={token.id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{token.name}</p>
                      <p className="font-mono text-xs text-muted-foreground">{token.key_prefix}…</p>
                      <span className="mt-1 flex flex-wrap gap-1">
                        {token.trial ? <Badge tone="accent">{t('Trial token')}</Badge> : null}
                        {token.free ? <Badge tone="success">{t('Free')}</Badge> : null}
                      </span>
                      {props.orgId ? (
                        <p className="mt-1 text-xs text-muted-foreground">
                          {t('Created by {{name}}', { name: token.user_display_name || token.user_name || `#${token.user_id}` })}
                          {token.unit_name ? ` · ${token.unit_name}` : ''}
                        </p>
                      ) : null}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      <p>{token.rpm > 0 ? t('{{count}} RPM', { count: token.rpm }) : t('No rate limit')}</p>
                      <p>
                        {token.daily_limit > 0
                          ? t('{{used}} / {{limit}} today', { used: token.daily_used_count, limit: token.daily_limit })
                          : t('Unlimited daily requests')}
                      </p>
                    </td>
                    <td className="px-5 py-3">
                      {token.allowed_models.length === 0 ? (
                        <span className="text-xs text-muted-foreground">{t('All available models')}</span>
                      ) : (
                        <span className="text-xs text-muted-foreground">{token.allowed_models.join(', ')}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {t(routingStrategyLabel(token.routing_strategy))}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {token.expires_at ? formatDate(token.expires_at, i18n.language) : t('Never')}
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={statusTone(token.status)}>{t(tokenStatusLabel(token.status))}</Badge>
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" disabled={token.status === 'revoked'} onClick={() => openEdit(token)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={token.status === 'revoked' || setStatus.isPending}
                          onClick={() => setStatus.mutate(token)}
                          aria-label={token.status === 'disabled' ? t('Enable') : t('Disable')}
                        >
                          {token.status === 'disabled'
                            ? <Power className="size-4 text-success" aria-hidden="true" />
                            : <PowerOff className="size-4 text-warning" aria-hidden="true" />}
                        </Button>
                        <Button variant="ghost" size="sm" disabled={remove.isPending} onClick={() => setDeleting(token)} aria-label={t('Delete')}>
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
        open={formOpen}
        wide
        title={editing ? t('Edit token') : t('New token')}
        description={t('Limits apply to every request made with this token.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{editing ? t('Save changes') : t('Create')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          <Field label={t('Name')} htmlFor="token-name" error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
            <Input id="token-name" {...form.register('name')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Rate limit (RPM)')} htmlFor="token-rpm" hint={t('0 means no rate limit')} error={form.formState.errors.rpm?.message ? t(form.formState.errors.rpm.message) : undefined}>
              <Input id="token-rpm" type="number" min={0} max={6000} {...form.register('rpm', { setValueAs: number })} />
            </Field>
            <Field label={t('Daily request limit')} htmlFor="token-daily-limit" hint={t('0 means unlimited')} error={form.formState.errors.daily_limit?.message ? t(form.formState.errors.daily_limit.message) : undefined}>
              <Input id="token-daily-limit" type="number" min={0} max={1000000} {...form.register('daily_limit', { setValueAs: number })} />
            </Field>
          </div>
          {!editing ? (
            <Field label={t('Expires in (days)')} htmlFor="token-expiry" hint={t('0 means never expires')} error={form.formState.errors.expires_days?.message ? t(form.formState.errors.expires_days.message) : undefined}>
              <Input id="token-expiry" type="number" min={0} max={365} {...form.register('expires_days', { setValueAs: number })} />
            </Field>
          ) : null}
          {props.platform ? (
            <div className="rounded-xl border p-4">
              <label className="flex items-center gap-2 text-sm font-medium">
                <input type="checkbox" className="size-4 rounded border" {...form.register('free')} />
                {t('Free token')}
              </label>
              <p className="mt-1 text-xs text-muted-foreground">{t('Marks requests made with this token as free of charge.')}</p>
            </div>
          ) : null}
          <Field label={t('Channel routing')} htmlFor="token-routing" hint={t('Choose how the channel is picked when several channels serve the same model.')}>
            <Select id="token-routing" {...form.register('routing_strategy')}>
              {routingStrategies.map((option) => (
                <option key={option.value} value={option.value}>{t(option.label)}</option>
              ))}
            </Select>
          </Field>
          {props.platform ? (
            <div className="rounded-xl border p-4">
              <label className="flex items-center gap-2 text-sm font-medium">
                <input type="checkbox" className="size-4 rounded border" {...form.register('trial')} />
                {t('Use as trial token')}
              </label>
              <p className="mt-1 text-xs text-muted-foreground">
                {t('The model trial page uses this token’s rate limit, daily limit and free setting. Only one token can be the trial token; selecting a new one replaces the previous choice. Trial calls can use every model visible to the visitor.')}
              </p>
            </div>
          ) : null}
          {trialToken ? (
            <p className="rounded-xl border border-dashed p-4 text-xs text-muted-foreground">
              {t('Allowed model selection does not apply to the trial token.')}
            </p>
          ) : (
            <div>
              <p className="mb-1.5 text-sm font-medium">{t('Allowed models')}</p>
              <p className="mb-2 text-xs text-muted-foreground">{t('Leave all unselected to allow every model available to this token.')}</p>
              {catalog.isPending || catalogRoutes.isPending ? (
                <div className="flex justify-center py-4"><Spinner /></div>
              ) : options.length === 0 ? (
                <p className="text-xs text-muted-foreground">{t('No models available yet')}</p>
              ) : (
                <div className="flex flex-wrap gap-2">
                  {options.map((option) => {
                    const selected = allowed.includes(option.name)
                    return (
                      <button
                        key={option.key}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => toggleAllowedModel(option.name)}
                        className={cn(
                          'rounded-full border px-3 py-1 text-xs transition-colors',
                          selected ? 'border-primary bg-accent font-medium text-accent-foreground' : 'text-muted-foreground hover:bg-muted',
                        )}
                      >
                        {option.display_name}
                        {option.route ? <span className="ml-1 opacity-60">· {t('Smart route')}</span> : null}
                      </button>
                    )
                  })}
                </div>
              )}
            </div>
          )}
        </form>
      </Modal>

      <Modal
        open={created !== null}
        title={t('API token created')}
        description={t('Copy this key now. It will not be shown again.')}
        onClose={() => setCreated(null)}
        footer={<Button onClick={() => setCreated(null)}>{t('Done')}</Button>}
      >
        <div className="rounded-xl border bg-muted/40 p-4">
          <p className="break-all font-mono text-sm">{created?.key}</p>
        </div>
        <div className="mt-3 flex justify-end">
          {created ? <CopyButton value={created.key} label={t('Copy key')} /> : null}
        </div>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete token')}
        description={deleting ? t('Delete {{name}}? This cannot be undone. Requests using this key will fail immediately.', { name: deleting.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
