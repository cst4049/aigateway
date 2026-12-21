import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRight, Pencil, Plus, Power, PowerOff, Route as RouteIcon, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { channelProviderOption, channelProviderOptions } from '@/lib/channel-providers'
import { errorText } from '@/i18n'
import type { BYOKFallbackMode, BYOKRoute, BYOKView, CatalogModel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import {
  Badge,
  Button,
  Card,
  CardBody,
  ConfirmDialog,
  EmptyState,
  Field,
  FieldError,
  Input,
  Modal,
  PageHeader,
  Select,
  Spinner,
  Textarea,
} from '@/components/ui'

const modelNamePattern = /^[A-Za-z0-9._:/@+-]{1,128}$/

const byokFormSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  provider: z.string().min(1),
  base_url: z.string().trim().min(1, 'Enter the provider base URL').max(500, 'Use at most 500 characters'),
  api_key: z.string().max(4096, 'API key is too long'),
  priority: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-10000').max(10000, 'Use 0-10000'),
  enabled: z.boolean(),
  models_text: z.string().trim().min(1, 'Enter one or more model names separated by spaces'),
})

type BYOKFormValues = z.infer<typeof byokFormSchema>

const emptyBYOKForm: BYOKFormValues = {
  name: '',
  provider: channelProviderOptions[0].value,
  base_url: channelProviderOptions[0].baseUrl,
  api_key: '',
  priority: 100,
  enabled: true,
  models_text: '',
}

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

function parseModelNames(text: string): string[] {
  const seen = new Set<string>()
  const names: string[] = []
  for (const part of text.split(/[\s,]+/)) {
    const name = part.trim()
    if (!name) continue
    const key = name.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    names.push(name)
  }
  return names
}

export function PersonalBYOKPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<BYOKRoute | null>(null)
  const [deleting, setDeleting] = useState<BYOKRoute | null>(null)
  const [fallbackMap, setFallbackMap] = useState<Record<string, number>>({})
  const [fallbackError, setFallbackError] = useState<string | null>(null)
  const [policyError, setPolicyError] = useState<string | null>(null)

  const form = useForm<BYOKFormValues>({
    resolver: zodResolver(byokFormSchema),
    defaultValues: emptyBYOKForm,
  })

  const byok = useQuery({
    queryKey: queryKeys.byok,
    queryFn: () => api<BYOKView>('/me/byok'),
  })
  const mode = byok.data?.fallback_mode ?? 'byok_only'
  const catalog = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/models'),
    enabled: formOpen || mode === 'platform_fallback',
  })

  const platformModels = useMemo(
    () => (catalog.data ?? []).filter((item) => item.scope === 'platform' && item.type === 1),
    [catalog.data],
  )
  const modelsText = form.watch('models_text')
  const parsedModels = useMemo(() => parseModelNames(modelsText), [modelsText])
  const provider = form.watch('provider')
  const providerOption = channelProviderOption(provider)

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: queryKeys.byok })

  const updateMode = useMutation<BYOKView, Error, BYOKFallbackMode>({
    mutationFn: (fallback_mode) => api<BYOKView>('/me/byok/settings', { method: 'PATCH', body: { fallback_mode } }),
    onSuccess: (view) => {
      setPolicyError(null)
      queryClient.setQueryData(queryKeys.byok, view)
      notifySuccess(t('Fallback policy updated'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields?.fallback_models) {
        setPolicyError(t(error.fields.fallback_models))
      } else {
        setPolicyError(null)
      }
      notifyError(error)
    },
  })

  const save = useMutation<BYOKRoute, Error, { id: number | null; body: Record<string, unknown> }>({
    mutationFn: ({ id, body }) =>
      id
        ? api<BYOKRoute>(`/me/byok/routes/${id}`, { method: 'PATCH', body })
        : api<BYOKRoute>('/me/byok/routes', { method: 'POST', body }),
    onSuccess: () => {
      notifySuccess(editing ? t('Custom relay updated') : t('Custom relay created'))
      setFormOpen(false)
      setEditing(null)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'models') {
            form.setError('models_text', { message })
          } else if (field === 'fallback_models') {
            setFallbackError(t(message))
          } else if (field in emptyBYOKForm) {
            form.setError(field as keyof BYOKFormValues, { message })
          }
        }
      }
      notifyError(error)
    },
  })

  const remove = useMutation({
    mutationFn: (route: BYOKRoute) => api<{ ok: boolean }>(`/me/byok/routes/${route.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Custom relay deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  const setStatus = useMutation({
    mutationFn: (route: BYOKRoute) =>
      api<BYOKRoute>(`/me/byok/routes/${route.id}/status`, { method: 'PATCH', body: { enabled: !route.enabled } }),
    onSuccess: (_result, route) => {
      notifySuccess(route.enabled ? t('Custom relay disabled') : t('Custom relay enabled'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  function openCreate() {
    setEditing(null)
    setFallbackMap({})
    setFallbackError(null)
    form.reset(emptyBYOKForm)
    setFormOpen(true)
  }

  function openEdit(route: BYOKRoute) {
    const mappings: Record<string, number> = {}
    for (const model of route.models) {
      if (model.fallback_model_id) {
        mappings[model.name.toLowerCase()] = model.fallback_model_id
      }
    }
    setEditing(route)
    setFallbackMap(mappings)
    setFallbackError(null)
    form.reset({
      name: route.name,
      provider: route.provider,
      base_url: route.base_url,
      api_key: '',
      priority: route.priority,
      enabled: route.enabled,
      models_text: route.models.map((model) => model.name).join(' '),
    })
    setFormOpen(true)
  }

  function handleProviderChange(next: string) {
    const currentBase = form.getValues('base_url').trim()
    const previousDefault = channelProviderOption(form.getValues('provider')).baseUrl
    form.setValue('provider', next)
    if (!currentBase || currentBase === previousDefault) {
      form.setValue('base_url', channelProviderOption(next).baseUrl)
    }
  }

  const submit = form.handleSubmit((values) => {
    setFallbackError(null)
    const models = parseModelNames(values.models_text)
    if (models.length === 0) {
      form.setError('models_text', { message: 'Enter one or more model names separated by spaces' })
      return
    }
    if (models.length > 100) {
      form.setError('models_text', { message: 'Use at most 100 models' })
      return
    }
    if (models.some((name) => !modelNamePattern.test(name))) {
      form.setError('models_text', { message: 'One model name is invalid' })
      return
    }
    if (!editing && !values.api_key.trim()) {
      form.setError('api_key', { message: 'Enter the provider API key' })
      return
    }
    const fallback_models: Record<string, number> = {}
    if (mode === 'platform_fallback') {
      for (const name of models) {
        const id = fallbackMap[name.toLowerCase()]
        if (id) fallback_models[name.toLowerCase()] = id
      }
      if (models.some((name) => !fallback_models[name.toLowerCase()])) {
        setFallbackError(t('Choose a platform model for every model'))
        return
      }
    }
    const body = {
      name: values.name.trim(),
      provider: values.provider,
      base_url: values.base_url.trim(),
      api_key: values.api_key.trim(),
      enabled: values.enabled,
      priority: values.priority,
      models,
      fallback_models,
    }
    save.mutate({ id: editing ? editing.id : null, body })
  })

  return (
    <div>
      <PageHeader
        title={t('Custom relay')}
        description={t('Send requests for your own models through your provider keys. Calls served by a custom relay are recorded in your call log at no platform charge.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New relay')}
          </Button>
        }
      />

      {byok.isError ? (
        <Card>
          <EmptyState
            icon={<RouteIcon className="size-6" />}
            title={t('Unable to load custom relays')}
            description={errorText(byok.error)}
            action={<Button variant="outline" size="sm" onClick={() => void byok.refetch()}>{t('Retry')}</Button>}
          />
        </Card>
      ) : (
        <div className="space-y-6">
          <Card>
            <CardBody className="space-y-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <h2 className="text-base font-semibold">{t('Fallback policy')}</h2>
                  <p className="mt-1 text-sm text-muted-foreground">
                    {t('The gateway tries your enabled relays first, in priority order. Choose what happens when every matching relay fails.')}
                  </p>
                </div>
                <Select
                  className="w-full sm:w-64"
                  aria-label={t('Fallback policy')}
                  value={mode}
                  disabled={byok.isPending || updateMode.isPending}
                  onChange={(event) => updateMode.mutate(event.target.value as BYOKFallbackMode)}
                >
                  <option value="byok_only">{t('BYOK only')}</option>
                  <option value="platform_fallback">{t('Fallback to platform')}</option>
                </Select>
              </div>
              <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
                {mode === 'platform_fallback'
                  ? t('Requires a platform model mapping for every custom model. Fallback calls are billed to your wallet like normal platform calls.')
                  : t('Requests only use your custom relays. If every relay fails, the request fails without platform charges.')}
              </p>
              {policyError ? <p className="text-xs text-danger">{policyError}</p> : null}
            </CardBody>
          </Card>

          <Card>
            {byok.isPending ? (
              <div className="flex justify-center py-12"><Spinner /></div>
            ) : (byok.data?.routes.length ?? 0) === 0 ? (
              <EmptyState
                icon={<RouteIcon className="size-6" />}
                title={t('No custom relays yet')}
                description={t('Add a relay with your provider base URL, API key and model names. Requests for those models will use it first.')}
                action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New relay')}</Button>}
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                    <tr>
                      <th className="px-5 py-3 font-medium">{t('Relay')}</th>
                      <th className="px-5 py-3 font-medium">{t('Models')}</th>
                      <th className="px-5 py-3 font-medium">{t('Priority')}</th>
                      <th className="px-5 py-3 font-medium">{t('Status')}</th>
                      <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y">
                    {byok.data?.routes.map((route) => (
                      <tr key={route.id}>
                        <td className="px-5 py-3">
                          <p className="font-medium">{route.name}</p>
                          <p className="mt-0.5 text-xs text-muted-foreground">
                            {channelProviderOption(route.provider).label} · {route.protocol}
                          </p>
                          <p className="mt-0.5 max-w-xs truncate font-mono text-xs text-muted-foreground" title={route.base_url}>{route.base_url}</p>
                          <p className="mt-0.5 font-mono text-xs text-muted-foreground">…{route.api_key_suffix}</p>
                        </td>
                        <td className="px-5 py-3">
                          <div className="flex max-w-md flex-wrap gap-1.5">
                            {route.models.map((model) => (
                              <Badge key={model.name} tone="neutral">
                                <span className="font-mono">{model.name}</span>
                                {model.fallback_model_id ? (
                                  <span className="inline-flex items-center gap-1">
                                    <ArrowLeftRight className="size-3" aria-hidden="true" />
                                    {model.fallback_model_display_name || model.fallback_model_name || `#${model.fallback_model_id}`}
                                  </span>
                                ) : null}
                              </Badge>
                            ))}
                          </div>
                        </td>
                        <td className="px-5 py-3 font-mono text-xs">{route.priority}</td>
                        <td className="px-5 py-3">
                          <Badge tone={route.enabled ? 'success' : 'neutral'}>{route.enabled ? t('Enabled') : t('Disabled')}</Badge>
                        </td>
                        <td className="px-5 py-3">
                          <div className="flex justify-end gap-1">
                            <Button variant="ghost" size="sm" onClick={() => openEdit(route)} aria-label={t('Edit')}>
                              <Pencil className="size-4" aria-hidden="true" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={setStatus.isPending}
                              onClick={() => setStatus.mutate(route)}
                              aria-label={route.enabled ? t('Disable') : t('Enable')}
                            >
                              {route.enabled
                                ? <PowerOff className="size-4 text-warning" aria-hidden="true" />
                                : <Power className="size-4 text-success" aria-hidden="true" />}
                            </Button>
                            <Button variant="ghost" size="sm" disabled={remove.isPending} onClick={() => setDeleting(route)} aria-label={t('Delete')}>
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
        </div>
      )}

      <Modal
        open={formOpen}
        wide
        title={editing ? t('Edit custom relay') : t('New custom relay')}
        description={t('Requests for the listed models use this relay before platform models. Lower priority numbers run first.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{editing ? t('Save changes') : t('Create')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          <Field label={t('Name')} htmlFor="byok-name" error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
            <Input id="byok-name" {...form.register('name')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Provider')} htmlFor="byok-provider">
              <Select id="byok-provider" value={provider} onChange={(event) => handleProviderChange(event.target.value)}>
                {channelProviderOptions.map((option) => (
                  <option key={option.value} value={option.value}>{option.label}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('Priority')} htmlFor="byok-priority" hint={t('Lower numbers run first')} error={form.formState.errors.priority?.message ? t(form.formState.errors.priority.message) : undefined}>
              <Input id="byok-priority" type="number" min={0} max={10000} {...form.register('priority', { setValueAs: number })} />
            </Field>
          </div>
          <Field
            label={t('Base URL')}
            htmlFor="byok-base-url"
            hint={t('Default for {{provider}}: {{url}}', { provider: providerOption.label, url: providerOption.baseUrl })}
            error={form.formState.errors.base_url?.message ? t(form.formState.errors.base_url.message) : undefined}
          >
            <Input id="byok-base-url" placeholder={providerOption.baseUrl} {...form.register('base_url')} />
          </Field>
          <Field
            label={t('API key')}
            htmlFor="byok-api-key"
            hint={editing ? t('Stored key ends in …{{suffix}}. Leave empty to keep it.', { suffix: editing.api_key_suffix }) : undefined}
            error={form.formState.errors.api_key?.message ? t(form.formState.errors.api_key.message) : undefined}
          >
            <Input id="byok-api-key" type="password" autoComplete="off" {...form.register('api_key')} />
          </Field>
          <Field
            label={t('Available models')}
            htmlFor="byok-models"
            hint={t('Enter one or more model names separated by spaces or commas.')}
            error={form.formState.errors.models_text?.message ? t(form.formState.errors.models_text.message) : undefined}
          >
            <Textarea id="byok-models" rows={3} placeholder="gpt-4o claude-3-5-sonnet" {...form.register('models_text')} />
          </Field>
          {mode === 'platform_fallback' ? (
            <div className="space-y-3 rounded-xl border bg-muted/30 p-3">
              <div>
                <p className="text-sm font-medium">{t('Platform fallback mapping')}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t('Choose the platform model to call when a custom model fails on your relay.')}
                </p>
              </div>
              {parsedModels.length === 0 ? (
                <p className="text-xs text-muted-foreground">{t('Enter the custom model names above to configure their fallback.')}</p>
              ) : (
                <div className="space-y-2">
                  {parsedModels.map((name) => {
                    const key = name.toLowerCase()
                    const currentId = fallbackMap[key]
                    const existing = editing?.models.find((model) => model.name.toLowerCase() === key)
                    const stale = currentId && !platformModels.some((model) => model.id === currentId)
                    return (
                      <div key={key} className="grid items-center gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
                        <span className="truncate font-mono text-xs">{name}</span>
                        <Select
                          aria-label={t('Fallback model for {{name}}', { name })}
                          value={currentId ? String(currentId) : ''}
                          onChange={(event) => {
                            const value = Number(event.target.value)
                            setFallbackMap((current) => {
                              const next = { ...current }
                              if (value > 0) next[key] = value
                              else delete next[key]
                              return next
                            })
                            setFallbackError(null)
                          }}
                        >
                          <option value="">{t('Choose a platform model')}</option>
                          {stale && currentId ? (
                            <option value={String(currentId)}>
                              {existing?.fallback_model_display_name || existing?.fallback_model_name || `#${currentId}`}
                            </option>
                          ) : null}
                          {platformModels.map((model) => (
                            <option key={model.id} value={String(model.id)}>
                              {model.display_name || model.name} ({model.name})
                            </option>
                          ))}
                        </Select>
                      </div>
                    )
                  })}
                </div>
              )}
              {fallbackError ? <FieldError message={fallbackError} /> : null}
            </div>
          ) : null}
          <label className="flex cursor-pointer select-none items-center gap-2 text-sm">
            <input type="checkbox" className="size-4 accent-primary" {...form.register('enabled')} />
            {t('Enabled')}
          </label>
        </form>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete custom relay')}
        description={deleting ? t('Delete {{name}}? Requests for its models will stop using it immediately.', { name: deleting.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
