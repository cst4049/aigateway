import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Plus, Power, PowerOff, SlidersHorizontal, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { modelRoutingStrategies, modelRoutingStrategyHintKey, modelRoutingStrategyLabelKey } from '@/lib/routing'
import type { ModelScheduling, SchedulingChannel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, CardHeader, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner } from '@/components/ui'
import { cn } from '@/lib/utils'

const channelSchema = z.object({
  channel_id: z.number().int().positive(),
  selected: z.boolean(),
  priority: z.number({ message: 'Enter a number' }).int().min(-1000, 'Use a priority between -1000 and 1000').max(1000, 'Use a priority between -1000 and 1000'),
  weight: z.number({ message: 'Enter a number' }).int().min(0, 'Use a weight between 0 and 1000').max(1000, 'Use a weight between 0 and 1000'),
})

const schedulingSchema = z.object({
  // The model is the unique key of a scheduling configuration.
  model_id: z.number({ message: 'Choose a model' }).int().min(1, 'Choose a model'),
  strategy: z.enum(modelRoutingStrategies),
  // A disabled policy keeps its settings but routes like a model without one.
  enabled: z.boolean(),
  channels: z
    .array(channelSchema)
    .refine((items) => items.length === 0 || items.some((item) => item.selected), {
      message: 'Select at least one channel',
    }),
})

type SchedulingValues = z.infer<typeof schedulingSchema>

const emptyScheduling: SchedulingValues = {
  model_id: 0,
  strategy: 'priority',
  enabled: true,
  channels: [],
}

const integer = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

function channelValues(channels: SchedulingChannel[]) {
  return channels.map((channel) => ({
    channel_id: channel.channel_id,
    selected: channel.scheduled,
    priority: channel.priority,
    weight: channel.weight,
  }))
}

// valuesFromScheduling hydrates the editor with the saved policy.
function valuesFromScheduling(item: ModelScheduling): SchedulingValues {
  return {
    model_id: item.model_id,
    strategy: item.strategy === 'auto' ? 'priority' : item.strategy,
    enabled: item.enabled,
    channels: channelValues(item.channels),
  }
}

// hasCustomSettings reports whether the model stores a policy, so only models
// with a configuration are listed. Models without one route automatically
// across all of their channels.
function hasCustomSettings(item: ModelScheduling): boolean {
  return item.has_policy
}

type DialogState = { mode: 'create' } | { mode: 'edit'; item: ModelScheduling } | null

export function SchedulingManager() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [dialog, setDialog] = useState<DialogState>(null)
  const [deleting, setDeleting] = useState<ModelScheduling | null>(null)

  const form = useForm<SchedulingValues>({
    resolver: zodResolver(schedulingSchema),
    defaultValues: emptyScheduling,
  })

  const scheduling = useQuery({
    queryKey: queryKeys.scheduling,
    queryFn: () => api<ModelScheduling[]>('/admin/scheduling'),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['llm'] })
    void queryClient.invalidateQueries({ queryKey: ['public'] })
  }

  const save = useMutation({
    mutationFn: ({ modelID, values }: { modelID: number; values: SchedulingValues }) =>
      api<ModelScheduling>(`/admin/scheduling/${modelID}`, {
        method: 'PATCH',
        body: {
          strategy: values.strategy,
          enabled: values.enabled,
          channels: values.channels
            .filter((channel) => channel.selected)
            .map((channel) => ({
              channel_id: channel.channel_id,
              priority: channel.priority,
              weight: channel.weight,
            })),
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Scheduling saved'))
      setDialog(null)
      form.reset(emptyScheduling)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'strategy') {
            form.setError('strategy', { message })
          } else if (field === 'model_id') {
            form.setError('model_id', { message })
          } else {
            form.setError('channels', { message })
          }
        }
      }
      notifyError(error)
    },
  })

  const toggleStatus = useMutation({
    mutationFn: (item: ModelScheduling) =>
      api<ModelScheduling>(`/admin/scheduling/${item.model_id}`, {
        method: 'PATCH',
        body: {
          strategy: item.strategy === 'auto' ? 'priority' : item.strategy,
          enabled: !item.enabled,
        },
      }),
    onSuccess: (_result, item) => {
      notifySuccess(item.enabled ? t('Scheduling disabled') : t('Scheduling enabled'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (item: ModelScheduling) =>
      api<ModelScheduling>(`/admin/scheduling/${item.model_id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Scheduling deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  function openCreate() {
    form.reset(emptyScheduling)
    setDialog({ mode: 'create' })
  }

  function openEdit(item: ModelScheduling) {
    form.reset(valuesFromScheduling(item))
    setDialog({ mode: 'edit', item })
  }

  const list = scheduling.data ?? []
  const configured = list.filter(hasCustomSettings)
  const available = list.filter((item) => !hasCustomSettings(item))
  const creating = dialog?.mode === 'create'
  const selectedModelID = form.watch('model_id')
  const selectedModel = list.find((item) => item.model_id === selectedModelID)

  // When a model is picked in the create dialog, preload its channels with
  // their current settings so the operator can adjust them.
  useEffect(() => {
    if (!creating) return
    const source = list.find((item) => item.model_id === selectedModelID)
    form.setValue('channels', source ? channelValues(source.channels) : [])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [creating, selectedModelID, scheduling.data])

  const submit = form.handleSubmit((values) => {
    save.mutate({ modelID: values.model_id, values })
  })

  function toggleChannel(index: number) {
    form.setValue(`channels.${index}.selected`, !form.getValues(`channels.${index}.selected`), {
      shouldValidate: form.formState.isSubmitted,
    })
  }

  const strategy = form.watch('strategy')
  const channels = form.watch('channels')

  // Round robin ignores priority and weight, so the list shows the rotation
  // order instead: checked channels take turns in channel name order.
  const orderedChannels = channels.map((channel, index) => ({ channel, index }))
  if (strategy === 'round_robin') {
    const nameOf = (channelID: number) =>
      selectedModel?.channels.find((item) => item.channel_id === channelID)?.channel_name ?? ''
    orderedChannels.sort((a, b) => nameOf(a.channel.channel_id).localeCompare(nameOf(b.channel.channel_id)) || a.channel.channel_id - b.channel.channel_id)
  }

  const showPriority = strategy === 'priority'
  const showWeight = strategy === 'weight'
  const channelHint = showPriority
    ? t('Checked channels are tried from the highest priority down. The highest priority channel is used until it fails.')
    : showWeight
      ? t('Checked channels are picked at random in proportion to their weights.')
      : strategy === 'round_robin'
        ? t('Checked channels take turns in name order. No per-channel settings are needed.')
        : t('Only checked channels participate in scheduling. The effective strategy decides the order.')

  const channelsError = form.formState.errors.channels
  const channelsMessage = !channelsError || Array.isArray(channelsError)
    ? undefined
    : channelsError.message ?? channelsError.root?.message

  return (
    <div>
      <PageHeader
        title={t('Smart scheduling')}
        description={t('Configure how the gateway picks and fails over between the channels of each model. Models without an enabled policy route automatically across all of their channels.')}
        actions={
          <Button onClick={openCreate} disabled={available.length === 0}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New scheduling')}
          </Button>
        }
      />

      <Card>
        <CardHeader title={t('Model scheduling')} description={t('{{count}} models configured', { count: configured.length })} />
        {scheduling.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : configured.length === 0 ? (
          <EmptyState
            icon={<SlidersHorizontal className="size-6" />}
            title={t('No scheduling configured')}
            description={t('Configure a strategy and channel order for a model. Models without an enabled policy route automatically across all of their channels.')}
            action={available.length > 0 ? <Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New scheduling')}</Button> : undefined}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Model')}</th>
                  <th className="px-5 py-3 font-medium">{t('Strategy')}</th>
                  <th className="px-5 py-3 font-medium">{t('Channels')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {configured.map((item) => {
                  const scheduledChannels = item.channels.filter((channel) => channel.scheduled)
                  // Round robin rotates the channels in name order, so the
                  // badges show that order; other strategies try the returned
                  // priority order.
                  const ordered = item.strategy === 'round_robin'
                    ? [...scheduledChannels].sort((a, b) =>
                      a.channel_name.localeCompare(b.channel_name) || a.channel_id - b.channel_id)
                    : scheduledChannels
                  const showKnobs = item.strategy === 'priority' || item.strategy === 'weight'
                  return (
                    <tr key={item.model_id}>
                      <td className="px-5 py-3">
                        <p className="font-medium">{item.model_display_name || item.model_name}</p>
                        <p className="font-mono text-xs text-muted-foreground">{item.model_name}</p>
                      </td>
                      <td className="px-5 py-3">
                        <Badge tone={item.enabled ? 'accent' : 'warning'}>
                          {t(modelRoutingStrategyLabelKey[item.strategy])}
                        </Badge>
                        {item.enabled ? null : (
                          <p className="mt-1 text-[11px] text-muted-foreground">{t('Disabled')}</p>
                        )}
                      </td>
                      <td className="px-5 py-3">
                        {item.enabled ? null : (
                          <p className="text-xs text-muted-foreground">{t('Automatic across all channels')}</p>
                        )}
                        {item.enabled && scheduledChannels.length === 0 ? (
                          <span className="text-xs text-muted-foreground">{t('No channels')}</span>
                        ) : null}
                        {item.enabled && scheduledChannels.length > 0 ? (
                          <div className="flex max-w-md flex-wrap gap-1">
                            {ordered.map((channel, index) => (
                              <span
                                key={channel.channel_id}
                                title={showKnobs
                                  ? `${t('Priority')} ${channel.priority} · ${t('Weight')} ${channel.weight}`
                                  : undefined}
                              >
                                <Badge tone={channel.channel_status === 'active' ? 'neutral' : 'warning'}>
                                  {index + 1}. {channel.channel_display_name || channel.channel_name}
                                </Badge>
                              </span>
                            ))}
                          </div>
                        ) : null}
                        {item.enabled && item.channels.length > scheduledChannels.length ? (
                          <p className="mt-1 text-[11px] text-muted-foreground">
                            {t('{{count}} channels excluded from scheduling', { count: item.channels.length - scheduledChannels.length })}
                          </p>
                        ) : null}
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          <Button
                            variant="ghost"
                            size="sm"
                            title={item.enabled ? t('Disable') : t('Enable')}
                            aria-label={item.enabled ? t('Disable') : t('Enable')}
                            loading={toggleStatus.isPending && toggleStatus.variables?.model_id === item.model_id}
                            onClick={() => toggleStatus.mutate(item)}
                          >
                            {item.enabled
                              ? <PowerOff className="size-4 text-warning" aria-hidden="true" />
                              : <Power className="size-4 text-success" aria-hidden="true" />}
                          </Button>
                          <Button variant="ghost" size="sm" onClick={() => openEdit(item)} aria-label={t('Edit')}>
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            disabled={remove.isPending}
                            onClick={() => setDeleting(item)}
                            aria-label={t('Delete')}
                          >
                            <Trash2 className="size-4 text-danger" aria-hidden="true" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={dialog !== null}
        wide
        title={creating
          ? t('New scheduling')
          : t('Edit scheduling for {{name}}', {
            name: dialog?.mode === 'edit' ? dialog.item.model_display_name || dialog.item.model_name : '',
          })}
        description={t('The gateway only uses the checked channels. Each strategy has its own options.')}
        onClose={() => setDialog(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDialog(null)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{creating ? t('Create') : t('Save changes')}</Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          {creating ? (
            <Field
              label={t('Model')}
              htmlFor="scheduling-model"
              hint={t('Each model can have one scheduling configuration.')}
              error={form.formState.errors.model_id?.message ? t(form.formState.errors.model_id.message) : undefined}
            >
              <Select id="scheduling-model" {...form.register('model_id', { valueAsNumber: true })}>
                <option value={0}>{t('Choose a model')}</option>
                {available.map((item) => (
                  <option key={item.model_id} value={item.model_id}>
                    {item.model_display_name || item.model_name} ({item.model_name})
                  </option>
                ))}
              </Select>
            </Field>
          ) : dialog?.mode === 'edit' ? (
            <div className="rounded-xl border p-3">
              <p className="text-sm font-medium">{dialog.item.model_display_name || dialog.item.model_name}</p>
              <p className="font-mono text-xs text-muted-foreground">{dialog.item.model_name}</p>
            </div>
          ) : null}

          <Field
            label={t('Scheduling strategy')}
            htmlFor="scheduling-strategy"
            hint={t(modelRoutingStrategyHintKey[strategy])}
            error={form.formState.errors.strategy?.message ? t(form.formState.errors.strategy.message) : undefined}
          >
            <Select id="scheduling-strategy" {...form.register('strategy')}>
              {modelRoutingStrategies.map((option) => (
                <option key={option} value={option}>{t(modelRoutingStrategyLabelKey[option])}</option>
              ))}
            </Select>
          </Field>

          <div className="rounded-lg border bg-muted/30 p-3">
            <label className="flex items-start gap-3 text-sm">
              <input type="checkbox" className="mt-0.5 size-4 rounded border" {...form.register('enabled')} />
              <span>
                <span className="font-medium">{t('Enabled')}</span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  {t('A disabled policy keeps its strategy and channel selection, but routes automatically across all channels until it is enabled again.')}
                </span>
              </span>
            </label>
          </div>

          <div className="space-y-2">
            <div>
              <p className="text-sm font-medium">{t('Channels')}</p>
              <p className="text-xs text-muted-foreground">{channelHint}</p>
            </div>
            {channelsMessage ? <p className="text-xs text-danger">{t(channelsMessage)}</p> : null}
            {channels.length === 0 ? (
              <p className="rounded-lg border border-dashed px-3 py-4 text-xs text-muted-foreground">
                {t('No channels serve this model yet.')}
              </p>
            ) : (
              <div className="space-y-2">
                {orderedChannels.map(({ channel, index }) => {
                  const info = selectedModel?.channels.find((item) => item.channel_id === channel.channel_id)
                  const priorityError = form.formState.errors.channels?.[index]?.priority
                  const weightError = form.formState.errors.channels?.[index]?.weight
                  const name = info?.channel_display_name || info?.channel_name || `#${channel.channel_id}`
                  return (
                    <div
                      key={channel.channel_id}
                      className={cn(
                        'grid items-center gap-3 rounded-xl border p-3',
                        showPriority || showWeight ? 'sm:grid-cols-[auto_minmax(0,1fr)_120px]' : 'sm:grid-cols-[auto_minmax(0,1fr)]',
                        !channel.selected && 'opacity-60',
                      )}
                    >
                      <input
                        type="checkbox"
                        className="size-4 accent-foreground"
                        checked={channel.selected}
                        onChange={() => toggleChannel(index)}
                        aria-label={name}
                      />
                      <div className="min-w-0">
                        <p className="truncate text-sm font-medium">{name}</p>
                        <p className="truncate font-mono text-xs text-muted-foreground">{info?.channel_name}</p>
                        {info && info.channel_status !== 'active' ? (
                          <Badge tone="warning">{t('Channel disabled')}</Badge>
                        ) : null}
                      </div>
                      {showPriority ? (
                        <Field
                          label={t('Priority')}
                          htmlFor={`scheduling-priority-${index}`}
                          error={priorityError?.message ? t(priorityError.message) : undefined}
                        >
                          <Input
                            id={`scheduling-priority-${index}`}
                            type="number"
                            step="1"
                            min={-1000}
                            max={1000}
                            disabled={!channel.selected}
                            {...form.register(`channels.${index}.priority`, { setValueAs: integer })}
                          />
                        </Field>
                      ) : null}
                      {showWeight ? (
                        <Field
                          label={t('Weight')}
                          htmlFor={`scheduling-weight-${index}`}
                          error={weightError?.message ? t(weightError.message) : undefined}
                        >
                          <Input
                            id={`scheduling-weight-${index}`}
                            type="number"
                            step="1"
                            min={0}
                            max={1000}
                            disabled={!channel.selected}
                            {...form.register(`channels.${index}.weight`, { setValueAs: integer })}
                          />
                        </Field>
                      ) : null}
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </form>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete scheduling')}
        description={deleting ? t('Delete the scheduling configuration for {{name}}? The model routes automatically across all of its channels and returns to the default channel order.', { name: deleting.model_display_name || deleting.model_name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
