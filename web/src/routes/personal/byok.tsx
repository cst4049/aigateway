import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useFieldArray, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRight, Pencil, Plus, Power, PowerOff, Route as RouteIcon, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { channelProviderOption, channelProviderOptions } from '@/lib/channel-providers'
import { billingModeLabel, billingModeOptions, formatPrice } from '@/lib/format'
import { errorText } from '@/i18n'
import type { BYOKRoute, BYOKView, CatalogModel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import {
  Badge,
  Button,
  Card,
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
  // An empty RPM/TPM field stores null: a BYOK relay has no level above, so
  // null means no limit and an explicit zero blocks the model.
  rpm: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-1000000').max(1000000, 'Use 0-1000000').nullable(),
  tpm: z.number({ message: 'Enter a number' }).int('Enter a whole number').min(0, 'Use 0-1000000000').max(1000000000, 'Use 0-1000000000').nullable(),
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
  rpm: null,
  tpm: null,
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

// limitNumber maps an empty field to null so the model keeps no limit; an
// explicit zero blocks the model.
const limitNumber = (value: unknown) => (value === '' || value === null ? null : Number(value))

// PersonalBYOKPage is the standalone BYOK console linked from the account
// menu. The operations-side byok_enabled setting decides whether the page is
// available at all.
export function PersonalBYOKPage() {
  const { t } = useTranslation()
  const byok = useQuery({
    queryKey: queryKeys.byok,
    queryFn: () => api<BYOKView>('/me/byok'),
  })

  return (
    <div>
      <PageHeader title={t('BYOK')} />
      {byok.isPending ? (
        <div className="flex justify-center py-20"><Spinner /></div>
      ) : byok.isError || !byok.data?.platform_enabled ? (
        <Card>
          <EmptyState
            icon={<RouteIcon className="size-6" />}
            title={t('BYOK is not available')}
            description={t('Custom relays are turned off for this platform. Contact an operations administrator if you need them.')}
          />
        </Card>
      ) : (
        <BYOKManager />
      )}
    </div>
  )
}

// BYOKManager renders the relay console itself. There is no scheduling
// strategy to pick: relays are tried top to bottom in creation order and the
// mapped platform model is always the last resort.
export function BYOKManager() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<BYOKRoute | null>(null)
  const [deleting, setDeleting] = useState<BYOKRoute | null>(null)
  const [serverError, setServerError] = useState<string | null>(null)

  const form = useForm<BYOKFormValues>({
    resolver: zodResolver(byokFormSchema),
    defaultValues: emptyBYOKForm(),
  })
  const modelsArray = useFieldArray({ control: form.control, name: 'models' })
  const byok = useQuery({
    queryKey: queryKeys.byok,
    queryFn: () => api<BYOKView>('/me/byok'),
  })
  const catalog = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/models'),
    enabled: formOpen,
  })

  const platformModels = useMemo(
    () => (catalog.data ?? []).filter((item) => item.scope === 'platform' && item.type === 1),
    [catalog.data],
  )
  const provider = form.watch('provider')
  const providerOption = channelProviderOption(provider)
  const watchedModels = form.watch('models')

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: queryKeys.byok })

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

  const routes = byok.data?.routes ?? []
  const modelsError = form.formState.errors.models as
    | { message?: string; root?: { message?: string } }
    | undefined

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-3xl text-sm text-muted-foreground">
          {t('Send requests for your own models through your provider keys. Relays are tried top to bottom in the order they were created; when none can serve the request, the mapped platform model answers and may be billed. Calls served by a custom relay are recorded in your call log at no platform charge.')}
        </p>
        <Button onClick={openCreate}>
          <Plus className="size-4" aria-hidden="true" />
          {t('New relay')}
        </Button>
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
      ) : (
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
                              {model.rpm != null && model.rpm > 0 ? <span>RPM {model.rpm}</span> : null}
                              {model.tpm != null && model.tpm > 0 ? <span>TPM {model.tpm}</span> : null}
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
      )}

      <Modal
        open={formOpen}
        extraWide
        title={editing ? t('Edit custom relay') : t('New custom relay')}
        description={t('Requests for the listed models use this relay before platform models. Relays are tried in the order they were created, and the mapped platform model takes over when every relay fails.')}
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
                      hint={t('Leave empty for no limit; zero blocks calls.')}
                      error={rowErrors?.rpm?.message ? t(rowErrors.rpm.message) : undefined}
                    >
                      <Input
                        id={`byok-rpm-${index}`}
                        type="number"
                        min={0}
                        max={1000000}
                        {...form.register(`models.${index}.rpm`, { setValueAs: limitNumber })}
                      />
                    </Field>
                    <Field
                      label={t('TPM (BYOK only)')}
                      htmlFor={`byok-tpm-${index}`}
                      hint={t('Leave empty for no limit; zero blocks calls.')}
                      error={rowErrors?.tpm?.message ? t(rowErrors.tpm.message) : undefined}
                    >
                      <Input
                        id={`byok-tpm-${index}`}
                        type="number"
                        min={0}
                        max={1000000000}
                        {...form.register(`models.${index}.tpm`, { setValueAs: limitNumber })}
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
