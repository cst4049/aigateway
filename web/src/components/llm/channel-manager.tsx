import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Network, Pencil, Plus, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { billingModeLabel, modelTypeLabel } from '@/lib/format'
import type { Channel, ManagedModel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, statusTone } from '@/components/ui'

const channelSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  display_name: z.string().trim().max(64, 'Use 1-64 characters'),
  description: z.string().max(256, 'Use at most 256 characters'),
  provider: z.enum(['openai', 'anthropic']),
  base_url: z
    .string()
    .trim()
    .min(1, 'Enter the upstream base URL')
    .refine((value) => {
      try {
        const parsed = new URL(value)
        return parsed.protocol === 'http:' || parsed.protocol === 'https:'
      } catch {
        return false
      }
    }, 'Use an http:// or https:// URL'),
  api_key: z.string(),
  status: z.enum(['active', 'disabled']),
  priority: z.number({ message: 'Enter a number' }).int().min(-1000, 'Use a priority between -1000 and 1000').max(1000, 'Use a priority between -1000 and 1000'),
  weight: z.number({ message: 'Enter a number' }).int().min(0, 'Use a weight between 0 and 1000').max(1000, 'Use a weight between 0 and 1000'),
  probe_enabled: z.boolean(),
  purchase_discount: z.number({ message: 'Enter a number' }).min(0.01, 'Use a multiplier between 0.01 and 1').max(1, 'Use a multiplier between 0.01 and 1'),
  sale_multiplier: z.number({ message: 'Enter a number' }).min(0.01, 'Use a multiplier between 0.01 and 10').max(10, 'Use a multiplier between 0.01 and 10'),
  models: z.array(z.number().int().positive()).max(200, 'Use at most 200 models'),
})

type ChannelValues = z.infer<typeof channelSchema>

const emptyChannel: ChannelValues = {
  name: '',
  display_name: '',
  description: '',
  provider: 'openai',
  base_url: '',
  api_key: '',
  status: 'active',
  priority: 0,
  weight: 0,
  probe_enabled: true,
  purchase_discount: 1,
  sale_multiplier: 1,
  models: [],
}

const number = (value: unknown) => (value === '' || value === null ? 1 : Number(value))
const integer = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

export function ChannelManager(props: { apiBase: string }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Channel | null>(null)
  const [deleting, setDeleting] = useState<Channel | null>(null)

  const form = useForm<ChannelValues>({
    resolver: zodResolver(channelSchema),
    defaultValues: emptyChannel,
  })

  const channels = useQuery({
    queryKey: queryKeys.channels(props.apiBase),
    queryFn: () => api<Channel[]>(`${props.apiBase}/channels`),
  })
  const models = useQuery({
    queryKey: queryKeys.managedModels(props.apiBase),
    queryFn: () => api<ManagedModel[]>(`${props.apiBase}/models`),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['llm'] })
    void queryClient.invalidateQueries({ queryKey: ['public'] })
  }

  const save = useMutation({
    mutationFn: (values: ChannelValues) => {
      const body = {
        name: values.name,
        display_name: values.display_name,
        description: values.description,
        provider: values.provider,
        base_url: values.base_url,
        api_key: values.api_key.trim(),
        status: values.status,
        priority: values.priority,
        weight: values.weight,
        probe_enabled: values.probe_enabled,
        purchase_discount: values.purchase_discount,
        sale_multiplier: values.sale_multiplier,
        models: values.models,
      }
      if (editing) {
        return api<Channel>(`${props.apiBase}/channels/${editing.id}`, { method: 'PATCH', body })
      }
      return api<Channel>(`${props.apiBase}/channels`, { method: 'POST', body })
    },
    onSuccess: () => {
      notifySuccess(editing ? t('Channel updated') : t('Channel created'))
      setFormOpen(false)
      setEditing(null)
      form.reset(emptyChannel)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in emptyChannel) form.setError(field as keyof ChannelValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const remove = useMutation({
    mutationFn: (channel: Channel) => api<{ ok: boolean }>(`${props.apiBase}/channels/${channel.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Channel deleted'))
      setDeleting(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setDeleting(null)
    },
  })

  function openCreate() {
    setEditing(null)
    form.reset(emptyChannel)
    setFormOpen(true)
  }

  function openEdit(channel: Channel) {
    setEditing(channel)
    form.reset({
      name: channel.name,
      display_name: channel.display_name,
      description: channel.description,
      provider: channel.provider === 'anthropic' ? 'anthropic' : 'openai',
      base_url: channel.base_url,
      api_key: '',
      status: channel.status,
      priority: channel.priority,
      weight: channel.weight,
      probe_enabled: channel.probe_enabled,
      purchase_discount: channel.purchase_discount,
      sale_multiplier: channel.sale_multiplier,
      models: (channel.models ?? []).map((item) => item.model_id),
    })
    setFormOpen(true)
  }

  const selectedModels = form.watch('models')
  const provider = form.watch('provider')

  function toggleModel(modelID: number) {
    const current = form.getValues('models')
    form.setValue(
      'models',
      current.includes(modelID) ? current.filter((id) => id !== modelID) : [...current, modelID],
      { shouldValidate: form.formState.isSubmitted },
    )
  }

  const submit = form.handleSubmit((values) => {
    if (!editing && !values.api_key.trim()) {
      form.setError('api_key', { message: 'Enter the upstream API key' })
      return
    }
    save.mutate(values)
  })

  return (
    <div>
      <PageHeader
        title={t('Channel management')}
        description={t('Configure the upstream channels that serve your models. Both OpenAI-compatible and Anthropic-compatible providers are supported. API keys are encrypted at rest.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New channel')}
          </Button>
        }
      />

      <Card>
        {channels.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (channels.data?.length ?? 0) === 0 ? (
          <EmptyState
            icon={<Network className="size-6" />}
            title={t('No channels yet')}
            description={t('Add an upstream channel, then choose the catalog models it serves.')}
            action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New channel')}</Button>}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Channel')}</th>
                  <th className="px-5 py-3 font-medium">{t('API key')}</th>
                  <th className="px-5 py-3 font-medium">{t('Models')}</th>
                  <th className="px-5 py-3 font-medium">{t('Routing')}</th>
                  <th className="px-5 py-3 font-medium">{t('Purchase discount')}</th>
                  <th className="px-5 py-3 font-medium">{t('Sale multiplier')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {channels.data?.map((channel) => (
                  <tr key={channel.id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{channel.display_name || channel.name}</p>
                      <p className="font-mono text-xs text-muted-foreground">{channel.name}</p>
                      <p className="max-w-xs truncate text-xs text-muted-foreground">{channel.base_url}</p>
                    </td>
                    <td className="px-5 py-3">
                      <span className="font-mono text-xs text-muted-foreground">•••• {channel.api_key_suffix}</span>
                      <p className="text-xs text-muted-foreground">{channel.provider}</p>
                    </td>
                    <td className="px-5 py-3">
                      {(channel.models ?? []).length === 0 ? (
                        <Badge tone="warning">{t('No models')}</Badge>
                      ) : (
                        <div className="flex max-w-xs flex-wrap gap-1">
                          {(channel.models ?? []).map((item) => (
                            <Badge key={item.model_id} tone="neutral">
                              {item.display_name || item.name}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-5 py-3">
                      <p className="text-xs tabular-nums">{t('Priority')}: {channel.priority}</p>
                      <p className="text-xs tabular-nums">{t('Weight')}: {channel.weight}</p>
                      {!channel.probe_enabled ? <p className="text-[11px] text-muted-foreground">{t('Probe disabled')}</p> : null}
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      <Badge tone={channel.purchase_discount < 1 ? 'success' : 'neutral'}>× {channel.purchase_discount.toFixed(2)}</Badge>
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      <Badge tone={channel.sale_multiplier > 1 ? 'accent' : 'neutral'}>× {channel.sale_multiplier.toFixed(2)}</Badge>
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={statusTone(channel.status)}>{t(channel.status === 'active' ? 'Active' : 'Disabled')}</Badge>
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => openEdit(channel)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => setDeleting(channel)} aria-label={t('Delete')}>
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
        title={editing ? t('Edit channel') : t('New channel')}
        description={t('Choose the upstream protocol, base URL and credential this channel uses.')}
        onClose={() => setFormOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setFormOpen(false)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>
              {editing ? t('Save changes') : t('Create')}
            </Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={submit} noValidate>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Name')} htmlFor="channel-name" hint={t('Upstream identifier used in routing.')} error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
              <Input id="channel-name" {...form.register('name')} />
            </Field>
            <Field label={t('Display name')} htmlFor="channel-display" hint={t('Optional. Shown in the console and catalog.')} error={form.formState.errors.display_name?.message ? t(form.formState.errors.display_name.message) : undefined}>
              <Input id="channel-display" {...form.register('display_name')} />
            </Field>
          </div>
          <Field label={t('Description')} htmlFor="channel-description" error={form.formState.errors.description?.message ? t(form.formState.errors.description.message) : undefined}>
            <Textarea id="channel-description" rows={2} {...form.register('description')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Provider')} htmlFor="channel-provider" error={form.formState.errors.provider?.message ? t(form.formState.errors.provider.message) : undefined}>
              <Select id="channel-provider" {...form.register('provider')}>
                <option value="openai">{t('OpenAI compatible')}</option>
                <option value="anthropic">{t('Anthropic compatible')}</option>
              </Select>
            </Field>
            <Field label={t('Status')} htmlFor="channel-status">
              <Select id="channel-status" {...form.register('status')}>
                <option value="active">{t('Active')}</option>
                <option value="disabled">{t('Disabled')}</option>
              </Select>
            </Field>
          </div>
          <Field label={t('Base URL')} htmlFor="channel-base-url" hint={provider === 'anthropic' ? 'https://api.anthropic.com' : 'https://api.example.com/v1'} error={form.formState.errors.base_url?.message ? t(form.formState.errors.base_url.message) : undefined}>
            <Input id="channel-base-url" inputMode="url" placeholder="https://api.example.com/v1" {...form.register('base_url')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label={t('Priority')} htmlFor="channel-priority" hint={t('Higher priority channels are tried first.')} error={form.formState.errors.priority?.message ? t(form.formState.errors.priority.message) : undefined}>
              <Input id="channel-priority" type="number" step="1" min={-1000} max={1000} {...form.register('priority', { setValueAs: integer })} />
            </Field>
            <Field label={t('Weight')} htmlFor="channel-weight" hint={t('Breaks ties between equal priorities.')} error={form.formState.errors.weight?.message ? t(form.formState.errors.weight.message) : undefined}>
              <Input id="channel-weight" type="number" step="1" min={0} max={1000} {...form.register('weight', { setValueAs: integer })} />
            </Field>
            <Field label={t('Health probe')} htmlFor="channel-probe">
              <label className="flex h-10 items-center gap-2 text-sm">
                <input id="channel-probe" type="checkbox" className="size-4 accent-foreground" {...form.register('probe_enabled')} />
                {t('Probe enabled')}
              </label>
            </Field>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label={t('Purchase discount')}
              htmlFor="channel-purchase-discount"
              hint={t('Multiplier paid to the upstream, for example 0.9 for a 10% discount.')}
              error={form.formState.errors.purchase_discount?.message ? t(form.formState.errors.purchase_discount.message) : undefined}
            >
              <Input id="channel-purchase-discount" type="number" step="0.01" min={0.01} max={1} {...form.register('purchase_discount', { setValueAs: number })} />
            </Field>
            <Field
              label={t('Sale multiplier')}
              htmlFor="channel-sale-multiplier"
              hint={t('Multiplier applied to the list price toward customers, for example 1.2.')}
              error={form.formState.errors.sale_multiplier?.message ? t(form.formState.errors.sale_multiplier.message) : undefined}
            >
              <Input id="channel-sale-multiplier" type="number" step="0.01" min={0.01} max={10} {...form.register('sale_multiplier', { setValueAs: number })} />
            </Field>
          </div>
          <Field
            label={t('Models served')}
            hint={t('Select the catalog models this channel can serve. Models are created in model management.')}
            error={form.formState.errors.models?.message ? t(form.formState.errors.models.message) : undefined}
          >
            {(models.data?.length ?? 0) === 0 ? (
              <p className="rounded-lg border border-dashed px-3 py-4 text-xs text-muted-foreground">
                {t('No models yet. Create models first, then link them to this channel.')}
              </p>
            ) : (
              <div className="max-h-64 divide-y overflow-y-auto rounded-lg border">
                {models.data?.map((item) => (
                  <label key={item.id} className="flex items-center gap-3 px-3 py-2 text-sm">
                    <input
                      type="checkbox"
                      className="size-4 accent-foreground"
                      checked={selectedModels.includes(item.id)}
                      onChange={() => toggleModel(item.id)}
                    />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate">{item.display_name}</span>
                      <span className="block truncate font-mono text-xs text-muted-foreground">{item.name}</span>
                    </span>
                    <Badge tone="neutral">{t(modelTypeLabel(item.type))}</Badge>
                    <Badge tone="accent">{t(billingModeLabel(item.billing_mode))}</Badge>
                  </label>
                ))}
              </div>
            )}
          </Field>
          <Field
            label={t('API key')}
            htmlFor="channel-api-key"
            hint={editing ? t('Leave blank to keep the current key.') : undefined}
            error={form.formState.errors.api_key?.message ? t(form.formState.errors.api_key.message) : undefined}
          >
            <Input id="channel-api-key" type="password" autoComplete="off" {...form.register('api_key')} />
          </Field>
        </form>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete channel')}
        description={deleting ? t('Delete {{name}}? Its model links are removed, but the models stay in the catalog.', { name: deleting.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
