import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useFieldArray, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRight, Pencil, Plus, Power, PowerOff, Route as RouteIcon, Settings2, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { channelProviderOption, channelProviderOptions } from '@/lib/channel-providers'
import { modelRoutingStrategyLabelKey } from '@/lib/routing'
import { billingModeLabel, billingModeOptions, formatPrice } from '@/lib/format'
import { errorText } from '@/i18n'
import type { BYOKRoute, BYOKStrategy, BYOKView, CatalogModel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { cn } from '@/lib/utils'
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
} from '@/components/ui'

const modelNamePattern = /^[A-Za-z0-9._:/@+-]{1,128}$/

const modelRowSchema = z.object({
  name: z
    .string()
    .trim()
    .min(1, 'Enter a model name')
    .regex(modelNamePattern, 'Model names may use letters, numbers or . _ : / @ + -'),
  fallback_model_id: z.number({ message: 'Choose a platform model' }).int().positive('Choose a platform model'),
  rpm: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-1000000').max(1000000, 'Use 0-1000000'),
  tpm: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-1000000000').max(1000000000, 'Use 0-1000000000'),
  billing_mode: z.enum(['token', 'image', 'duration']),
  input_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  output_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  unit_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  currency: z.enum(['CNY', 'USD']),
})

const byokFormSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  provider: z.string().min(1),
  base_url: z.string().trim().min(1, 'Enter the provider base URL').max(500, 'Use at most 500 characters'),
  api_key: z.string().max(4096, 'API key is too long'),
  enabled: z.boolean(),
  models: z.array(modelRowSchema).min(1, 'Add at least one model').max(100, 'Use at most 100 models'),
})

type BYOKFormValues = z.infer<typeof byokFormSchema>

const emptyModelRow = (): BYOKFormValues['models'][number] => ({
  name: '',
  fallback_model_id: 0,
  rpm: 0,
  tpm: 0,
  billing_mode: 'token',
  input_price: 0,
  output_price: 0,
  unit_price: 0,
  currency: 'CNY',
})

const emptyBYOKForm = (): BYOKFormValues => ({
  name: '',
  provider: channelProviderOptions[0].value,
  base_url: channelProviderOptions[0].baseUrl,
  api_key: '',
  enabled: true,
  models: [emptyModelRow()],
})

const number = (value: unknown) => (value === '' || value === null || value === undefined ? 0 : Number(value))

type Tab = 'routes' | 'strategy'

const byokStrategies: BYOKStrategy[] = ['priority', 'round_robin', 'weight', 'stability']

const byokStrategyHintKey: Record<BYOKStrategy, string> = {
  priority: 'Priority tries relays from the highest priority down; weight breaks ties.',
  round_robin: 'Round robin rotates through the selected relays in name order.',
  weight: 'Weighted picks the first relay at random in proportion to the configured weights.',
  stability: 'Most stable first prefers the relay with the best recent call success rate.',
}

const byokStrategyRelayHintKey: Record<BYOKStrategy, string> = {
  priority: 'Checked relays are tried from the highest priority down. The highest priority relay is used until it fails.',
  round_robin: 'Checked relays take turns in name order. No per-relay settings are needed.',
  weight: 'Checked relays are picked at random in proportion to their weights.',
  stability: 'Checked relays are tried from the best recent call success rate first.',
}

const strategyTargetSchema = z.object({
  byok_id: z.number({ message: 'Choose a relay' }).int().min(1, 'Choose a relay'),
  selected: z.boolean(),
  priority: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-10000').max(10000, 'Use 0-10000'),
  weight: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(1, 'Use 1-10000').max(10000, 'Use 1-10000'),
})

const strategyFormSchema = z.object({
  strategy: z.enum(byokStrategies),
  enabled: z.boolean(),
  fallback_to_platform: z.boolean(),
  targets: z.array(strategyTargetSchema).max(20, 'You can configure at most 20 BYOK relays'),
})

type StrategyFormValues = z.infer<typeof strategyFormSchema>

const emptyStrategyForm = (): StrategyFormValues => ({
  strategy: 'priority',
  enabled: true,
  fallback_to_platform: true,
  targets: [],
})

export function PersonalBYOKPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<Tab>('routes')
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<BYOKRoute | null>(null)
  const [deleting, setDeleting] = useState<BYOKRoute | null>(null)
  const [serverError, setServerError] = useState<string | null>(null)
  const [strategyError, setStrategyError] = useState<string | null>(null)

  const form = useForm<BYOKFormValues>({
    resolver: zodResolver(byokFormSchema),
    defaultValues: emptyBYOKForm(),
  })
  const modelsArray = useFieldArray({ control: form.control, name: 'models' })
  const strategyForm = useForm<StrategyFormValues>({
    resolver: zodResolver(strategyFormSchema),
    defaultValues: emptyStrategyForm(),
  })
  const byok = useQuery({
    queryKey: queryKeys.byok,
    queryFn: () => api<BYOKView>('/me/byok'),
  })
  const catalog = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/models'),
    enabled: formOpen,
  })

  useEffect(() => {
    if (!byok.data) return
    const targetByID = new Map(byok.data.targets.map((target) => [target.byok_id, target]))
    const selectedRoutes = byok.data.routes
      .filter((route) => targetByID.has(route.id))
      .sort((a, b) => {
        const left = targetByID.get(a.id)!
        const right = targetByID.get(b.id)!
        return right.priority - left.priority || right.weight - left.weight || a.id - b.id
      })
    const minPriority = selectedRoutes.length > 0
      ? Math.min(...selectedRoutes.map((route) => targetByID.get(route.id)!.priority))
      : 100
    const unselectedRoutes = byok.data.routes.filter((route) => !targetByID.has(route.id))
    strategyForm.reset({
      strategy: byok.data.strategy,
      enabled: byok.data.enabled,
      fallback_to_platform: byok.data.fallback_to_platform,
      targets: [
        ...selectedRoutes.map((route) => {
          const target = targetByID.get(route.id)!
          return { byok_id: route.id, selected: true, priority: target.priority, weight: target.weight }
        }),
        ...unselectedRoutes.map((route, index) => ({
          byok_id: route.id,
          selected: false,
          priority: Math.max(0, minPriority - 1 - index),
          weight: 100,
        })),
      ],
    })
  }, [byok.data, strategyForm])

  const platformModels = useMemo(
    () => (catalog.data ?? []).filter((item) => item.scope === 'platform' && item.type === 1),
    [catalog.data],
  )
  const provider = form.watch('provider')
  const providerOption = channelProviderOption(provider)
  const watchedModels = form.watch('models')

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: queryKeys.byok })

  const updateSettings = useMutation<
    BYOKView,
    Error,
    {
      strategy: BYOKStrategy
      enabled: boolean
      fallback_to_platform: boolean
      targets: { byok_id: number; priority: number; weight: number }[]
    }
  >({
    mutationFn: (body) => api<BYOKView>('/me/byok/settings', { method: 'PATCH', body }),
    onSuccess: (view) => {
      queryClient.setQueryData(queryKeys.byok, view)
      setStrategyError(null)
      notifySuccess(t('Scheduling strategy saved'))
    },
    onError: (error) => {
      setStrategyError(errorText(error))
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
          if (field === 'name' || field === 'provider' || field === 'base_url' || field === 'api_key') {
            form.setError(field, { message: t(message) })
          }
        }
      }
      setServerError(errorText(error))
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
    setServerError(null)
    form.reset(emptyBYOKForm())
    setFormOpen(true)
  }

  function openEdit(route: BYOKRoute) {
    setEditing(route)
    setServerError(null)
    form.reset({
      name: route.name,
      provider: route.provider,
      base_url: route.base_url,
      api_key: '',
      enabled: route.enabled,
      models:
        route.models.length > 0
          ? route.models.map((model) => ({
              name: model.name,
              fallback_model_id: model.fallback_model_id,
              rpm: model.rpm,
              tpm: model.tpm,
              billing_mode: model.billing_mode ?? 'token',
              input_price: model.input_price ?? 0,
              output_price: model.output_price ?? 0,
              unit_price: model.unit_price ?? 0,
              currency: model.currency ?? 'CNY',
            }))
          : [emptyModelRow()],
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
    setServerError(null)
    if (!editing && !values.api_key.trim()) {
      form.setError('api_key', { message: t('Enter the provider API key') })
      return
    }
    const body = {
      name: values.name.trim(),
      provider: values.provider,
      base_url: values.base_url.trim(),
      api_key: values.api_key.trim(),
      enabled: values.enabled,
      models: values.models.map((item) => ({
        name: item.name.trim(),
        fallback_model_id: item.fallback_model_id,
        rpm: item.rpm,
        tpm: item.tpm,
        billing_mode: item.billing_mode,
        input_price: item.input_price,
        output_price: item.output_price,
        unit_price: item.unit_price,
        currency: item.currency,
      })),
    }
    save.mutate({ id: editing ? editing.id : null, body })
  })

  const submitStrategy = strategyForm.handleSubmit((values) => {
    setStrategyError(null)
    updateSettings.mutate({
      strategy: values.strategy,
      enabled: values.enabled,
      fallback_to_platform: values.fallback_to_platform,
      targets: values.targets
        .filter((target) => target.selected)
        .map((target) => ({
          byok_id: target.byok_id,
          priority: target.priority,
          weight: target.weight,
        })),
    })
  })

  function toggleStrategyTarget(index: number) {
    strategyForm.setValue(`targets.${index}.selected`, !strategyForm.getValues(`targets.${index}.selected`), {
      shouldValidate: strategyForm.formState.isSubmitted,
    })
  }

  const routes = byok.data?.routes ?? []
  const watchedStrategy = strategyForm.watch('strategy')
  const watchedTargets = strategyForm.watch('targets') ?? []
  const showPriority = watchedStrategy === 'priority'
  const showWeight = watchedStrategy === 'weight'
  const orderedTargets = watchedTargets.map((target, index) => ({ target, index }))
  if (watchedStrategy === 'round_robin') {
    const nameOf = (byokID: number) => routes.find((route) => route.id === byokID)?.name ?? ''
    orderedTargets.sort((a, b) => nameOf(a.target.byok_id).localeCompare(nameOf(b.target.byok_id)) || a.target.byok_id - b.target.byok_id)
  }
  const strategyTargetsError = strategyForm.formState.errors.targets as
    | { message?: string; root?: { message?: string } }
    | undefined
  const modelsError = form.formState.errors.models as
    | { message?: string; root?: { message?: string } }
    | undefined

  return (
    <div>
      <PageHeader
        title={t('Custom relay')}
        description={t('Send requests for your own models through your provider keys. Calls served by a custom relay are recorded in your call log at no platform charge.')}
        actions={
          tab === 'routes' ? (
            <Button onClick={openCreate}>
              <Plus className="size-4" aria-hidden="true" />
              {t('New relay')}
            </Button>
          ) : undefined
        }
      />

      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Custom relay')}>
        {[
          { value: 'routes' as const, label: t('Relay configuration'), icon: RouteIcon },
          { value: 'strategy' as const, label: t('Scheduling strategy'), icon: Settings2 },
        ].map((item) => (
          <button
            key={item.value}
            id={`byok-tab-${item.value}`}
            type="button"
            role="tab"
            aria-selected={tab === item.value}
            aria-controls={`byok-panel-${item.value}`}
            onClick={() => setTab(item.value)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              tab === item.value
                ? 'border-primary font-medium text-foreground'
                : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <item.icon className="size-4" aria-hidden="true" />
            {item.label}
          </button>
        ))}
      </div>

      {byok.isError ? (
        <Card>
          <EmptyState
            icon={<RouteIcon className="size-6" />}
            title={t('Unable to load custom relays')}
            description={errorText(byok.error)}
            action={<Button variant="outline" size="sm" onClick={() => void byok.refetch()}>{t('Retry')}</Button>}
          />
        </Card>
      ) : tab === 'routes' ? (
        <div id="byok-panel-routes" role="tabpanel" aria-labelledby="byok-tab-routes">
          <Card>
            {byok.isPending ? (
              <div className="flex justify-center py-12"><Spinner /></div>
            ) : routes.length === 0 ? (
              <EmptyState
                icon={<RouteIcon className="size-6" />}
                title={t('No custom relays yet')}
                description={t('Add a relay with your provider base URL, API key and model mappings. Requests for those models will use it first.')}
                action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New relay')}</Button>}
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                    <tr>
                      <th className="px-5 py-3 font-medium">{t('Relay')}</th>
                      <th className="px-5 py-3 font-medium">{t('Models')}</th>
                      <th className="px-5 py-3 font-medium">{t('Status')}</th>
                      <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y">
                    {routes.map((route) => (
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
                          <div className="flex max-w-xl flex-wrap gap-1.5">
                            {route.models.map((model) => (
                              <Badge key={model.name} tone="neutral">
                                <span className="font-mono">{model.name}</span>
                                <span className="inline-flex items-center gap-1">
                                  <ArrowLeftRight className="size-3" aria-hidden="true" />
                                  {model.fallback_model_display_name || model.fallback_model_name || `#${model.fallback_model_id}`}
                                </span>
                                <span>{t(billingModeLabel(model.billing_mode))}</span>
                                {model.billing_mode === 'token' ? (
                                  <span>
                                    {t('In')} {formatPrice(model.input_price, model.currency, i18n.language)} / {t('Out')} {formatPrice(model.output_price, model.currency, i18n.language)}
                                  </span>
                                ) : (
                                  <span>{formatPrice(model.unit_price, model.currency, i18n.language)}</span>
                                )}
                                {model.rpm > 0 ? <span>RPM {model.rpm}</span> : null}
                                {model.tpm > 0 ? <span>TPM {model.tpm}</span> : null}
                              </Badge>
                            ))}
                          </div>
                        </td>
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
      ) : (
        <div id="byok-panel-strategy" role="tabpanel" aria-labelledby="byok-tab-strategy">
          <Card>
            <CardBody>
              {byok.isPending ? (
                <div className="py-6"><Spinner /></div>
              ) : (
                <form className="max-w-3xl space-y-5" onSubmit={submitStrategy} noValidate>
                  <div>
                    <h2 className="text-base font-semibold">{t('BYOK scheduling strategy')}</h2>
                    <p className="mt-1 text-sm text-muted-foreground">
                      {t('The gateway only uses the checked relays. Each strategy has its own options. Unavailable BYOK calls fall back to the mapped platform model when fallback is allowed.')}
                    </p>
                  </div>
                  {strategyError ? <FieldError message={strategyError} /> : null}
                  <Field
                    label={t('Scheduling strategy')}
                    htmlFor="byok-strategy"
                    hint={t(byokStrategyHintKey[watchedStrategy])}
                  >
                    <Select id="byok-strategy" {...strategyForm.register('strategy')}>
                      {byokStrategies.map((option) => (
                        <option key={option} value={option}>{t(modelRoutingStrategyLabelKey[option])}</option>
                      ))}
                    </Select>
                  </Field>
                  <div className="rounded-lg border bg-muted/30 p-3">
                    <label className="flex items-start gap-3 text-sm">
                      <input type="checkbox" className="mt-0.5 size-4 rounded border accent-foreground" {...strategyForm.register('enabled')} />
                      <span>
                        <span className="font-medium">{t('Enabled')}</span>
                        <span className="mt-1 block text-xs text-muted-foreground">
                          {t('A disabled strategy keeps its strategy and relay selection, but skips BYOK relays until it is enabled again.')}
                        </span>
                      </span>
                    </label>
                  </div>

                  <div className="space-y-2">
                    <div>
                      <p className="text-sm font-medium">{t('Relays')}</p>
                      <p className="text-xs text-muted-foreground">{t(byokStrategyRelayHintKey[watchedStrategy])}</p>
                    </div>
                    {strategyTargetsError?.root?.message || strategyTargetsError?.message ? (
                      <FieldError message={t(String(strategyTargetsError.root?.message ?? strategyTargetsError.message))} />
                    ) : null}
                    {routes.length === 0 ? (
                      <p className="rounded-lg border border-dashed px-3 py-4 text-xs text-muted-foreground">
                        {t('Add a relay in the first tab before choosing scheduling targets.')}
                      </p>
                    ) : (
                      <div className="space-y-2">
                        {orderedTargets.map(({ target, index }) => {
                          const route = routes.find((item) => item.id === target.byok_id)
                          if (!route) return null
                          const rowErrors = strategyForm.formState.errors.targets?.[index]
                          return (
                            <div
                              key={target.byok_id}
                              className={cn(
                                'grid items-center gap-3 rounded-xl border p-3',
                                showPriority || showWeight ? 'sm:grid-cols-[auto_minmax(0,1fr)_120px]' : 'sm:grid-cols-[auto_minmax(0,1fr)]',
                                !target.selected && 'opacity-60',
                              )}
                            >
                              <input
                                type="checkbox"
                                className="size-4 accent-foreground"
                                checked={target.selected}
                                onChange={() => toggleStrategyTarget(index)}
                                aria-label={route.name}
                              />
                              <div className="min-w-0">
                                <p className="truncate text-sm font-medium">{route.name}</p>
                                <p className="truncate font-mono text-xs text-muted-foreground">{route.base_url}</p>
                                {!route.enabled ? (
                                  <Badge tone="warning">{t('Disabled')}</Badge>
                                ) : null}
                              </div>
                              {showPriority ? (
                                <Field
                                  label={t('Priority')}
                                  htmlFor={`byok-target-priority-${index}`}
                                  error={rowErrors?.priority?.message ? t(rowErrors.priority.message) : undefined}
                                >
                                  <Input
                                    id={`byok-target-priority-${index}`}
                                    type="number"
                                    step="1"
                                    min={0}
                                    max={10000}
                                    disabled={!target.selected}
                                    {...strategyForm.register(`targets.${index}.priority`, { setValueAs: number })}
                                  />
                                </Field>
                              ) : null}
                              {showWeight ? (
                                <Field
                                  label={t('Weight')}
                                  htmlFor={`byok-target-weight-${index}`}
                                  error={rowErrors?.weight?.message ? t(rowErrors.weight.message) : undefined}
                                >
                                  <Input
                                    id={`byok-target-weight-${index}`}
                                    type="number"
                                    step="1"
                                    min={1}
                                    max={10000}
                                    disabled={!target.selected}
                                    {...strategyForm.register(`targets.${index}.weight`, { setValueAs: number })}
                                  />
                                </Field>
                              ) : null}
                            </div>
                          )
                        })}
                      </div>
                    )}
                  </div>

                  <label className="flex cursor-pointer items-start gap-3 rounded-xl border p-3 text-sm">
                    <input
                      type="checkbox"
                      className="mt-0.5 size-4 accent-primary"
                      {...strategyForm.register('fallback_to_platform')}
                    />
                    <span>
                      <span className="block font-medium">{t('Fallback to platform')}</span>
                      <span className="mt-0.5 block text-xs text-muted-foreground">
                        {strategyForm.watch('fallback_to_platform')
                          ? t('When every BYOK relay is unavailable or fails, the mapped platform model is called and billed normally.')
                          : t('When disabled, requests fail if no BYOK relay can serve them and no platform fallback is attempted.')}
                      </span>
                    </span>
                  </label>
                  <div className="flex justify-end">
                    <Button type="submit" loading={updateSettings.isPending} disabled={byok.isPending}>
                      {t('Save changes')}
                    </Button>
                  </div>
                </form>
              )}
            </CardBody>
          </Card>
        </div>
      )}

      <Modal
        open={formOpen}
        extraWide
        title={editing ? t('Edit custom relay') : t('New custom relay')}
        description={t('Requests for the listed models use this relay before platform models. Choose relay priority and weight in the scheduling strategy tab.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{editing ? t('Save changes') : t('Create')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          {serverError ? <FieldError message={serverError} /> : null}
          <Field label={t('Name')} htmlFor="byok-name" error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
            <Input id="byok-name" {...form.register('name')} />
          </Field>
          <Field label={t('Provider')} htmlFor="byok-provider">
            <Select id="byok-provider" value={provider} onChange={(event) => handleProviderChange(event.target.value)}>
              {channelProviderOptions.map((option) => (
                <option key={option.value} value={option.value}>{option.label}</option>
              ))}
            </Select>
          </Field>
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

          <div className="space-y-3 rounded-xl border bg-muted/30 p-3">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <p className="text-sm font-medium">{t('Models and platform mappings')}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t('Each custom model maps to a platform model for fallback. RPM and TPM limit only calls served by this BYOK relay; platform traffic control does not throttle BYOK calls.')}
                </p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t('The BYOK price is recorded as the reference cost in call logs. BYOK calls never deduct from the platform balance.')}
                </p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => modelsArray.append(emptyModelRow())}
                disabled={watchedModels.length >= 100}
              >
                <Plus className="size-4" aria-hidden="true" />
                {t('Add model')}
              </Button>
            </div>
            {modelsArray.fields.map((field, index) => {
              const selectedId = watchedModels[index]?.fallback_model_id ?? 0
              const existing = editing?.models.find((model) => model.fallback_model_id === selectedId)
              const stale = selectedId > 0 && !platformModels.some((model) => model.id === selectedId)
              const rowErrors = form.formState.errors.models?.[index]
              const rowBillingMode = watchedModels[index]?.billing_mode ?? 'token'
              return (
                <div key={field.id} className="space-y-2 rounded-lg border bg-card p-3">
                  <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
                    <Field
                      label={t('Custom model name')}
                      htmlFor={`byok-model-name-${index}`}
                      error={rowErrors?.name?.message ? t(rowErrors.name.message) : undefined}
                    >
                      <Input
                        id={`byok-model-name-${index}`}
                        placeholder="gpt-4o"
                        {...form.register(`models.${index}.name`)}
                      />
                    </Field>
                    <Field
                      label={t('Mapped platform model')}
                      htmlFor={`byok-fallback-${index}`}
                      error={rowErrors?.fallback_model_id?.message ? t(rowErrors.fallback_model_id.message) : undefined}
                    >
                      <Select
                        id={`byok-fallback-${index}`}
                        {...form.register(`models.${index}.fallback_model_id`, { setValueAs: number })}
                      >
                        <option value="0">{t('Choose a platform model')}</option>
                        {stale ? (
                          <option value={String(selectedId)}>
                            {existing?.fallback_model_display_name || existing?.fallback_model_name || `#${selectedId}`}
                          </option>
                        ) : null}
                        {platformModels.map((model) => (
                          <option key={model.id} value={String(model.id)}>
                            {model.display_name || model.name} ({model.name})
                          </option>
                        ))}
                      </Select>
                    </Field>
                  </div>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field
                      label={t('Billing mode')}
                      htmlFor={`byok-billing-mode-${index}`}
                      error={rowErrors?.billing_mode?.message ? t(rowErrors.billing_mode.message) : undefined}
                    >
                      <Select
                        id={`byok-billing-mode-${index}`}
                        {...form.register(`models.${index}.billing_mode`)}
                      >
                        {billingModeOptions.map((option) => (
                          <option key={option.value} value={option.value}>{t(option.label)}</option>
                        ))}
                      </Select>
                    </Field>
                    <Field
                      label={t('Currency')}
                      htmlFor={`byok-currency-${index}`}
                      error={rowErrors?.currency?.message ? t(rowErrors.currency.message) : undefined}
                    >
                      <Select
                        id={`byok-currency-${index}`}
                        {...form.register(`models.${index}.currency`)}
                      >
                        <option value="CNY">CNY</option>
                        <option value="USD">USD</option>
                      </Select>
                    </Field>
                  </div>
                  {rowBillingMode === 'token' ? (
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field
                        label={t('Input price')}
                        htmlFor={`byok-input-price-${index}`}
                        hint={t('Per 1M tokens')}
                        error={rowErrors?.input_price?.message ? t(rowErrors.input_price.message) : undefined}
                      >
                        <Input
                          id={`byok-input-price-${index}`}
                          type="number"
                          step="0.0001"
                          min={0}
                          {...form.register(`models.${index}.input_price`, { setValueAs: number })}
                        />
                      </Field>
                      <Field
                        label={t('Output price')}
                        htmlFor={`byok-output-price-${index}`}
                        hint={t('Per 1M tokens')}
                        error={rowErrors?.output_price?.message ? t(rowErrors.output_price.message) : undefined}
                      >
                        <Input
                          id={`byok-output-price-${index}`}
                          type="number"
                          step="0.0001"
                          min={0}
                          {...form.register(`models.${index}.output_price`, { setValueAs: number })}
                        />
                      </Field>
                    </div>
                  ) : (
                    <Field
                      label={t('Unit price')}
                      htmlFor={`byok-unit-price-${index}`}
                      hint={rowBillingMode === 'image' ? t('Price per generated image') : t('Price per second of audio or video')}
                      error={rowErrors?.unit_price?.message ? t(rowErrors.unit_price.message) : undefined}
                    >
                      <Input
                        id={`byok-unit-price-${index}`}
                        type="number"
                        step="0.0001"
                        min={0}
                        {...form.register(`models.${index}.unit_price`, { setValueAs: number })}
                      />
                    </Field>
                  )}
                  <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] sm:items-end">
                    <Field
                      label={t('RPM (BYOK only)')}
                      htmlFor={`byok-rpm-${index}`}
                      error={rowErrors?.rpm?.message ? t(rowErrors.rpm.message) : undefined}
                    >
                      <Input
                        id={`byok-rpm-${index}`}
                        type="number"
                        min={0}
                        max={1000000}
                        placeholder="0"
                        {...form.register(`models.${index}.rpm`, { setValueAs: number })}
                      />
                    </Field>
                    <Field
                      label={t('TPM (BYOK only)')}
                      htmlFor={`byok-tpm-${index}`}
                      error={rowErrors?.tpm?.message ? t(rowErrors.tpm.message) : undefined}
                    >
                      <Input
                        id={`byok-tpm-${index}`}
                        type="number"
                        min={0}
                        max={1000000000}
                        placeholder="0"
                        {...form.register(`models.${index}.tpm`, { setValueAs: number })}
                      />
                    </Field>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="text-danger"
                      disabled={modelsArray.fields.length <= 1}
                      onClick={() => modelsArray.remove(index)}
                      aria-label={t('Remove model')}
                    >
                      <Trash2 className="size-4" aria-hidden="true" />
                    </Button>
                  </div>
                </div>
              )
            })}
            {modelsError?.root?.message || modelsError?.message ? (
              <FieldError message={t(String(modelsError.root?.message ?? modelsError.message))} />
            ) : null}
          </div>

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
