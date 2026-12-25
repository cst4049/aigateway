import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { ArrowDownCircle, ArrowUpCircle, Pencil, Plus, Tags, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { billingModeLabel, billingModeOptions, defaultBillingMode, formatCompactNumber, formatPrice, modelTypeLabel, modelTypeOptions } from '@/lib/format'
import type { ManagedModel, ModelSeries } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, CardHeader, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, statusTone } from '@/components/ui'
import { cn } from '@/lib/utils'

const modelSchema = z.object({
  type: z.number({ message: 'Choose a supported model type' }).int().min(1, 'Choose a supported model type').max(5, 'Choose a supported model type'),
  series_id: z.number({ message: 'Choose a series' }).int().min(0, 'Choose a series'),
  labels: z.string().max(256, 'Use at most 256 characters'),
  name: z
    .string()
    .trim()
    .regex(/^[A-Za-z0-9._:/@+-]{1,128}$/, 'Use the upstream model identifier'),
  display_name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  description: z.string().max(500, 'Use at most 500 characters'),
  billing_mode: z.enum(['token', 'image', 'duration']),
  input_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  output_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  unit_price: z.number({ message: 'Enter a number' }).min(0, 'Use a price between 0 and 10000000').max(10000000, 'Use a price between 0 and 10000000'),
  currency: z.enum(['CNY', 'USD']),
  context_length: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-10000000').max(10000000, 'Use 0-10000000'),
  max_output: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-10000000').max(10000000, 'Use 0-10000000'),
  // An empty RPM/TPM field stores null so the model has no model-specific
  // limit; an explicit zero blocks calls to it.
  rpm: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-1000000').max(1000000, 'Use 0-1000000').nullable(),
  tpm: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-1000000000').max(1000000000, 'Use 0-1000000000').nullable(),
  status: z.enum(['active', 'disabled']),
})

type ModelValues = z.infer<typeof modelSchema>

const emptyModel: ModelValues = {
  type: 1,
  series_id: 0,
  labels: '',
  name: '',
  display_name: '',
  description: '',
  billing_mode: 'token',
  input_price: 0,
  output_price: 0,
  unit_price: 0,
  currency: 'CNY',
  context_length: 0,
  max_output: 0,
  rpm: null,
  tpm: null,
  status: 'active',
}

const modelTypes = modelTypeOptions.map((item) => ({ value: item.value as ModelValues['type'], label: item.label }))

const seriesSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  description: z.string().max(200, 'Use at most 200 characters'),
  sort_order: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-10000').max(10000, 'Use 0-10000'),
})

type SeriesValues = z.infer<typeof seriesSchema>

const emptySeries: SeriesValues = { name: '', description: '', sort_order: 0 }

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

// limitNumber maps an empty field to null so the model keeps no limit; an
// explicit zero blocks calls.
const limitNumber = (value: unknown) => (value === '' || value === null ? null : Number(value))

type SeriesFilter = 'all' | 'ungrouped' | number

// valuesFromModel hydrates the edit form and the list/unlist shortcut.
function valuesFromModel(model: ManagedModel): ModelValues {
  return {
    type: model.type,
    series_id: model.series_id,
    labels: model.labels,
    name: model.name,
    display_name: model.display_name,
    description: model.description,
    billing_mode: model.billing_mode ?? defaultBillingMode(model.type),
    input_price: model.input_price,
    output_price: model.output_price,
    unit_price: model.unit_price ?? 0,
    currency: model.currency,
    context_length: model.context_length,
    max_output: model.max_output,
    rpm: model.rpm,
    tpm: model.tpm,
    status: model.status,
  }
}

export function ModelManager(props: { apiBase: string }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<ManagedModel | null>(null)
  const [deleting, setDeleting] = useState<ManagedModel | null>(null)
  const [filter, setFilter] = useState<SeriesFilter>('all')
  const [seriesFormOpen, setSeriesFormOpen] = useState(false)
  const [editingSeries, setEditingSeries] = useState<ModelSeries | null>(null)
  const [deletingSeries, setDeletingSeries] = useState<ModelSeries | null>(null)

  const form = useForm<ModelValues>({
    resolver: zodResolver(modelSchema),
    defaultValues: emptyModel,
  })

  const seriesForm = useForm<SeriesValues>({
    resolver: zodResolver(seriesSchema),
    defaultValues: emptySeries,
  })

  const models = useQuery({
    queryKey: queryKeys.managedModels(props.apiBase),
    queryFn: () => api<ManagedModel[]>(`${props.apiBase}/models`),
  })
  const series = useQuery({
    queryKey: queryKeys.modelSeries,
    queryFn: () => api<ModelSeries[]>(`${props.apiBase}/model-series`),
  })

  const seriesExists = (id: number) => (series.data ?? []).some((item) => item.id === id)
  useEffect(() => {
    if (typeof filter === 'number' && series.data && !seriesExists(filter)) {
      setFilter('all')
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [series.data, filter])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['llm'] })
    void queryClient.invalidateQueries({ queryKey: ['public'] })
  }

  const save = useMutation({
    mutationFn: (values: ModelValues) => {
      const body = { ...values }
      if (editing) {
        return api<ManagedModel>(`${props.apiBase}/models/${editing.id}`, { method: 'PATCH', body })
      }
      return api<ManagedModel>(`${props.apiBase}/models`, { method: 'POST', body })
    },
    onSuccess: () => {
      notifySuccess(editing ? t('Model updated') : t('Model created'))
      setFormOpen(false)
      setEditing(null)
      form.reset(emptyModel)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in emptyModel) form.setError(field as keyof ModelValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const toggleStatus = useMutation({
    mutationFn: (item: ManagedModel) => api<ManagedModel>(`${props.apiBase}/models/${item.id}`, {
      method: 'PATCH',
      body: { ...valuesFromModel(item), status: item.status === 'active' ? 'disabled' : 'active' },
    }),
    onSuccess: (_result, item) => {
      notifySuccess(item.status === 'active' ? t('Model unlisted') : t('Model listed'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (model: ManagedModel) => api<{ ok: boolean }>(`${props.apiBase}/models/${model.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Model deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  const saveSeries = useMutation({
    mutationFn: (values: SeriesValues) => {
      if (editingSeries) {
        return api<ModelSeries>(`${props.apiBase}/model-series/${editingSeries.id}`, { method: 'PATCH', body: values })
      }
      return api<ModelSeries>(`${props.apiBase}/model-series`, { method: 'POST', body: values })
    },
    onSuccess: () => {
      notifySuccess(editingSeries ? t('Model series updated') : t('Model series created'))
      setSeriesFormOpen(false)
      setEditingSeries(null)
      seriesForm.reset(emptySeries)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in emptySeries) seriesForm.setError(field as keyof SeriesValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const removeSeries = useMutation({
    mutationFn: (item: ModelSeries) => api<{ ok: boolean }>(`${props.apiBase}/model-series/${item.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Model series deleted'))
      setDeletingSeries(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeletingSeries(null)
    },
  })

  function openCreate() {
    setEditing(null)
    form.reset({
      ...emptyModel,
      series_id: typeof filter === 'number' ? filter : 0,
    })
    setFormOpen(true)
  }

  function openEdit(model: ManagedModel) {
    setEditing(model)
    form.reset(valuesFromModel(model))
    setFormOpen(true)
  }

  function openCreateSeries() {
    setEditingSeries(null)
    seriesForm.reset(emptySeries)
    setSeriesFormOpen(true)
  }

  function openEditSeries(item: ModelSeries) {
    setEditingSeries(item)
    seriesForm.reset({ name: item.name, description: item.description, sort_order: item.sort_order })
    setSeriesFormOpen(true)
  }

  const submit = form.handleSubmit((values) => save.mutate(values))
  const billingMode = form.watch('billing_mode')
  const watchedType = form.watch('type')
  useEffect(() => {
    // Follow the model family only after the user changes the type, so an
    // explicitly chosen billing mode survives editing.
    if (!form.formState.dirtyFields.type) return
    form.setValue('billing_mode', defaultBillingMode(watchedType), { shouldValidate: form.formState.isSubmitted })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [watchedType])
  const allModels = models.data ?? []
  const ungroupedCount = allModels.filter((model) => model.series_id === 0).length
  const visibleModels = allModels.filter((model) => {
    if (filter === 'all') return true
    if (filter === 'ungrouped') return model.series_id === 0
    return model.series_id === filter
  })
  const selectedSeries = typeof filter === 'number' ? series.data?.find((item) => item.id === filter) : undefined
  const filterLabel = filter === 'all'
    ? t('All models')
    : filter === 'ungrouped'
      ? t('Ungrouped')
      : selectedSeries?.name ?? t('All models')

  return (
    <div>
      <PageHeader
        title={t('Model management')}
        description={t('Manage the model catalog. Each model records its own pricing and billing unit; channels choose which models they serve.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New model')}
          </Button>
        }
      />

      <div className="grid gap-6 xl:grid-cols-[280px_minmax(0,1fr)]">
        <Card className="self-start">
          <CardHeader
            title={t('Model series')}
            description={t('Used to group models in the catalog.')}
            actions={
              <Button variant="outline" size="sm" onClick={openCreateSeries} aria-label={t('New series')}>
                <Plus className="size-4" aria-hidden="true" />
                {t('New series')}
              </Button>
            }
          />
          <div className="space-y-1 p-3">
            <SeriesRow
              label={t('All models')}
              count={allModels.length}
              active={filter === 'all'}
              onClick={() => setFilter('all')}
            />
            <SeriesRow
              label={t('Ungrouped')}
              count={ungroupedCount}
              active={filter === 'ungrouped'}
              onClick={() => setFilter('ungrouped')}
            />
            <div className="my-2 border-t" />
            {series.isPending ? (
              <div className="flex justify-center py-4"><Spinner /></div>
            ) : (series.data?.length ?? 0) === 0 ? (
              <div className="px-2 py-3 text-xs text-muted-foreground">
                {t('No series yet. Create one to group the catalog.')}
              </div>
            ) : (
              series.data?.map((item) => (
                <div
                  key={item.id}
                  className={cn(
                    'group flex items-center gap-1 rounded-lg px-1 transition-colors',
                    filter === item.id ? 'bg-accent' : 'hover:bg-muted',
                  )}
                >
                  <button
                    type="button"
                    onClick={() => setFilter(item.id)}
                    className="min-w-0 flex-1 px-2 py-2 text-left"
                    aria-current={filter === item.id ? 'true' : undefined}
                  >
                    <span className={cn('block truncate text-sm', filter === item.id && 'font-medium text-accent-foreground')}>{item.name}</span>
                    <span className="block text-[11px] text-muted-foreground">
                      {t('{{count}} models', { count: item.model_count })}
                    </span>
                  </button>
                  <Button variant="ghost" size="sm" onClick={() => openEditSeries(item)} aria-label={t('Edit series')}>
                    <Pencil className="size-3.5" aria-hidden="true" />
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => setDeletingSeries(item)} aria-label={t('Delete series')}>
                    <Trash2 className="size-3.5 text-danger" aria-hidden="true" />
                  </Button>
                </div>
              ))
            )}
          </div>
        </Card>

        <Card>
          <CardHeader
            title={filterLabel}
            description={t('{{count}} models in this view', { count: visibleModels.length })}
            actions={
              <Button variant="outline" size="sm" onClick={openCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('New model')}
              </Button>
            }
          />
          {models.isPending ? (
            <div className="flex justify-center py-12"><Spinner /></div>
          ) : visibleModels.length === 0 ? (
            <EmptyState
              icon={<Tags className="size-6" />}
              title={t('No models in this series')}
              description={t('Publish a model and select this series to group it.')}
              action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New model')}</Button>}
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="px-5 py-3 font-medium">{t('Model')}</th>
                    <th className="px-5 py-3 font-medium">{t('Type')}</th>
                    <th className="px-5 py-3 font-medium">{t('Billing mode')}</th>
                    <th className="px-5 py-3 font-medium">{t('Series')}</th>
                    <th className="px-5 py-3 font-medium">{t('Served by')}</th>
                    <th className="px-5 py-3 font-medium">{t('Price')}</th>
                    <th className="px-5 py-3 font-medium">{t('Context')}</th>
                    <th className="px-5 py-3 font-medium">{t('Status')}</th>
                    <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {visibleModels.map((model) => (
                    <tr key={model.id}>
                      <td className="px-5 py-3">
                        <p className="font-medium">{model.display_name}</p>
                        <p className="font-mono text-xs text-muted-foreground">{model.name}</p>
                        {model.labels ? <p className="mt-1 text-[11px] text-muted-foreground">{model.labels}</p> : null}
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone="neutral">{t(modelTypeLabel(model.type))}</Badge>
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone="accent">{t(billingModeLabel(model.billing_mode))}</Badge>
                      </td>
                      <td className="px-5 py-3">
                        {model.series_name ? <Badge tone="accent">{model.series_name}</Badge> : <span className="text-xs text-muted-foreground">{t('Ungrouped')}</span>}
                      </td>
                      <td className="px-5 py-3">
                        {(model.channels ?? []).length === 0 ? (
                          <span className="text-xs text-muted-foreground">{t('No channels')}</span>
                        ) : (
                          <div className="flex flex-wrap gap-1">
                            {(model.channels ?? []).map((channel) => (
                              <Badge key={channel.channel_id} tone="neutral">
                                {channel.channel_display_name || channel.channel_name}
                              </Badge>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="px-5 py-3">
                        {model.billing_mode === 'token' ? (
                          <>
                            <p className="text-xs">{t('In')}: {formatPrice(model.input_price, model.currency, i18n.language)}</p>
                            <p className="text-xs">{t('Out')}: {formatPrice(model.output_price, model.currency, i18n.language)}</p>
                            <p className="text-[11px] text-muted-foreground">{t('per 1M tokens')}</p>
                          </>
                        ) : (
                          <>
                            <p className="text-xs">{formatPrice(model.unit_price, model.currency, i18n.language)}</p>
                            <p className="text-[11px] text-muted-foreground">{t(billingModeLabel(model.billing_mode))}</p>
                          </>
                        )}
                      </td>
                      <td className="px-5 py-3 tabular-nums text-muted-foreground">
                        {model.context_length > 0 ? formatCompactNumber(model.context_length, i18n.language) : '—'}
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone={statusTone(model.status)}>{t(model.status === 'active' ? 'Listed' : 'Unlisted')}</Badge>
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            title={model.status === 'active' ? t('Unlist model') : t('List model')}
                            aria-label={model.status === 'active' ? t('Unlist model') : t('List model')}
                            loading={toggleStatus.isPending && toggleStatus.variables?.id === model.id}
                            onClick={() => toggleStatus.mutate(model)}
                          >
                            {model.status === 'active'
                              ? <ArrowDownCircle className="size-4" aria-hidden="true" />
                              : <ArrowUpCircle className="size-4" aria-hidden="true" />}
                          </Button>
                          <Button variant="ghost" size="sm" onClick={() => openEdit(model)} aria-label={t('Edit')}>
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button variant="ghost" size="sm" onClick={() => setDeleting(model)} aria-label={t('Delete')}>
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

      <Modal
        open={formOpen}
        wide
        title={editing ? t('Edit model') : t('New model')}
        description={t('Describe the model and choose its billing unit. Channels select which models they serve.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{editing ? t('Save changes') : t('Create')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Model type')} htmlFor="model-type" error={form.formState.errors.type?.message ? t(form.formState.errors.type.message) : undefined}>
              <Select id="model-type" {...form.register('type', { valueAsNumber: true })}>
                {modelTypes.map((item) => (
                  <option key={item.value} value={item.value}>{t(item.label)}</option>
                ))}
              </Select>
            </Field>
            <Field
              label={t('Billing mode')}
              htmlFor="model-billing-mode"
              hint={t('Text models bill per token, image models per image, audio and video models per second.')}
              error={form.formState.errors.billing_mode?.message ? t(form.formState.errors.billing_mode.message) : undefined}
            >
              <Select id="model-billing-mode" {...form.register('billing_mode')}>
                {billingModeOptions.map((item) => (
                  <option key={item.value} value={item.value}>{t(item.label)}</option>
                ))}
              </Select>
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Model series')} htmlFor="model-series" hint={t('Optional. Groups the model in the catalog.')}>
              <Select id="model-series" {...form.register('series_id', { valueAsNumber: true })}>
                <option value={0}>{t('Ungrouped')}</option>
                {series.data?.map((item) => (
                  <option key={item.id} value={item.id}>{item.name}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('Currency')} htmlFor="model-currency">
              <Select id="model-currency" {...form.register('currency')}>
                <option value="CNY">CNY</option>
                <option value="USD">USD</option>
              </Select>
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Model name')} htmlFor="model-name" hint="gpt-4o-mini" error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
              <Input id="model-name" {...form.register('name')} />
            </Field>
            <Field label={t('Display name')} htmlFor="model-display" error={form.formState.errors.display_name?.message ? t(form.formState.errors.display_name.message) : undefined}>
              <Input id="model-display" {...form.register('display_name')} />
            </Field>
          </div>
          <Field label={t('Labels')} htmlFor="model-labels" hint={t('Optional. Show short tags such as vision or reasoning in the catalog.')} error={form.formState.errors.labels?.message ? t(form.formState.errors.labels.message) : undefined}>
            <Input id="model-labels" placeholder="vision, reasoning" {...form.register('labels')} />
          </Field>
          <Field label={t('Description')} htmlFor="model-description" error={form.formState.errors.description?.message ? t(form.formState.errors.description.message) : undefined}>
            <Textarea id="model-description" rows={2} {...form.register('description')} />
          </Field>
          {billingMode === 'token' ? (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Input price')} htmlFor="model-input-price" hint={t('Per 1M tokens')} error={form.formState.errors.input_price?.message ? t(form.formState.errors.input_price.message) : undefined}>
                <Input id="model-input-price" type="number" step="0.0001" min={0} {...form.register('input_price', { setValueAs: number })} />
              </Field>
              <Field label={t('Output price')} htmlFor="model-output-price" hint={t('Per 1M tokens')} error={form.formState.errors.output_price?.message ? t(form.formState.errors.output_price.message) : undefined}>
                <Input id="model-output-price" type="number" step="0.0001" min={0} {...form.register('output_price', { setValueAs: number })} />
              </Field>
            </div>
          ) : (
            <Field
              label={t('Unit price')}
              htmlFor="model-unit-price"
              hint={billingMode === 'image' ? t('Price per generated image') : t('Price per second of audio or video')}
              error={form.formState.errors.unit_price?.message ? t(form.formState.errors.unit_price.message) : undefined}
            >
              <Input id="model-unit-price" type="number" step="0.0001" min={0} {...form.register('unit_price', { setValueAs: number })} />
            </Field>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Context length')} htmlFor="model-context" hint={t('0 means not specified')} error={form.formState.errors.context_length?.message ? t(form.formState.errors.context_length.message) : undefined}>
              <Input id="model-context" type="number" min={0} {...form.register('context_length', { setValueAs: number })} />
            </Field>
            <Field label={t('Max output tokens')} htmlFor="model-max-output" hint={t('0 means not specified')} error={form.formState.errors.max_output?.message ? t(form.formState.errors.max_output.message) : undefined}>
              <Input id="model-max-output" type="number" min={0} {...form.register('max_output', { setValueAs: number })} />
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label={t('Default RPM')}
              htmlFor="model-rpm"
              hint={t('Upstream request limit. Channel links can override it; leave empty for no limit, zero blocks calls.')}
              error={form.formState.errors.rpm?.message ? t(form.formState.errors.rpm.message) : undefined}
            >
              <Input id="model-rpm" type="number" min={0} max={1000000} step="1" {...form.register('rpm', { setValueAs: limitNumber })} />
            </Field>
            <Field
              label={t('Default TPM')}
              htmlFor="model-tpm"
              hint={t('Upstream token limit. Channel links can override it; leave empty for no limit, zero blocks calls.')}
              error={form.formState.errors.tpm?.message ? t(form.formState.errors.tpm.message) : undefined}
            >
              <Input id="model-tpm" type="number" min={0} max={1000000000} step="1" {...form.register('tpm', { setValueAs: limitNumber })} />
            </Field>
          </div>
          <Field label={t('Status')} htmlFor="model-status" hint={t('Unlisted models stay configured but are hidden from users.')}>
            <Select id="model-status" {...form.register('status')}>
              <option value="active">{t('Listed')}</option>
              <option value="disabled">{t('Unlisted')}</option>
            </Select>
          </Field>
        </form>
      </Modal>

      <Modal
        open={seriesFormOpen}
        title={editingSeries ? t('Edit series') : t('New series')}
        description={t('Series group models in the catalog, for example DeepSeek, GLM or GPT.')}
        onClose={() => setSeriesFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setSeriesFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={saveSeries.isPending} onClick={seriesForm.handleSubmit((values) => saveSeries.mutate(values))}>
              {editingSeries ? t('Save changes') : t('Create')}
            </Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={seriesForm.handleSubmit((values) => saveSeries.mutate(values))} noValidate>
          <Field label={t('Series name')} htmlFor="series-name" error={seriesForm.formState.errors.name?.message ? t(seriesForm.formState.errors.name.message) : undefined}>
            <Input id="series-name" {...seriesForm.register('name')} />
          </Field>
          <Field label={t('Description')} htmlFor="series-description" error={seriesForm.formState.errors.description?.message ? t(seriesForm.formState.errors.description.message) : undefined}>
            <Textarea id="series-description" rows={2} {...seriesForm.register('description')} />
          </Field>
          <Field label={t('Sort order')} htmlFor="series-sort" hint={t('Lower values appear first.')} error={seriesForm.formState.errors.sort_order?.message ? t(seriesForm.formState.errors.sort_order.message) : undefined}>
            <Input id="series-sort" type="number" min={0} max={10000} {...seriesForm.register('sort_order', { setValueAs: number })} />
          </Field>
        </form>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete model')}
        description={deleting ? t('Delete {{name}}? Users will no longer be able to call it.', { name: deleting.display_name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />

      <ConfirmDialog
        open={deletingSeries !== null}
        title={t('Delete series')}
        description={deletingSeries ? t('Delete {{name}}? Models in this series will become ungrouped.', { name: deletingSeries.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={removeSeries.isPending}
        onClose={() => setDeletingSeries(null)}
        onConfirm={() => { if (deletingSeries) removeSeries.mutate(deletingSeries) }}
      />
    </div>
  )
}

function SeriesRow(props: { label: string; count: number; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={props.onClick}
      aria-current={props.active ? 'true' : undefined}
      className={cn(
        'flex w-full items-center justify-between gap-2 rounded-lg px-3 py-2 text-left text-sm transition-colors',
        props.active ? 'bg-accent font-medium text-accent-foreground' : 'hover:bg-muted',
      )}
    >
      <span className="truncate">{props.label}</span>
      <span className="text-xs text-muted-foreground tabular-nums">{props.count}</span>
    </button>
  )
}
