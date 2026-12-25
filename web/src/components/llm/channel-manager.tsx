import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Activity, Network, Pencil, Plus, Power, PowerOff, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { billingModeLabel, modelTypeLabel } from '@/lib/format'
import { channelProviderOption, channelProviderOptions } from '@/lib/channel-providers'
import { channelProtocolOption, channelProtocolOptions } from '@/lib/channel-protocols'
import type { Channel, ManagedModel } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, statusTone } from '@/components/ui'
import { ChannelHealthModal } from './channel-health-modal'

const channelModelSchema = z.object({
  model_id: z.number().int().positive(),
  upstream_model: z
    .string()
    .trim()
    .max(128, 'Use at most 128 characters')
    .regex(/^[A-Za-z0-9._:/@+-]*$/, "Use the provider's model identifier"),
  // An empty RPM/TPM field stores null so the link inherits the catalog
  // model's own value; an explicit zero blocks the link.
  rpm: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-1000000').max(1000000, 'Use 0-1000000').nullable(),
  tpm: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-1000000000').max(1000000000, 'Use 0-1000000000').nullable(),
  context_length: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-10000000').max(10000000, 'Use 0-10000000').nullable(),
})

const channelSchema = z.object({
  name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  display_name: z.string().trim().max(64, 'Use 1-64 characters'),
  description: z.string().max(256, 'Use at most 256 characters'),
  provider: z
    .string()
    .refine((value) => channelProviderOptions.some((option) => option.value === value), 'Choose a supported channel provider'),
  protocol: z
    .string()
    .refine((value) => channelProtocolOptions.some((option) => option.value === value), 'Choose a supported channel protocol'),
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
  probe_enabled: z.boolean(),
  model_links: z.array(channelModelSchema).max(200, 'Use at most 200 models'),
})

type ChannelValues = z.infer<typeof channelSchema>

const emptyChannel: ChannelValues = {
  name: '',
  display_name: '',
  description: '',
  provider: 'openai',
  protocol: 'openai',
  base_url: '',
  api_key: '',
  status: 'active',
  probe_enabled: true,
  model_links: [],
}

// overrideNumber maps an empty field to null so the link inherits the
// catalog model's own value; an explicit zero blocks the link.
const overrideNumber = (value: unknown) => (value === '' || value === null ? null : Number(value))

export function ChannelManager(props: { apiBase: string }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Channel | null>(null)
  const [deleting, setDeleting] = useState<Channel | null>(null)
  const [detail, setDetail] = useState<Channel | null>(null)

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
        protocol: values.protocol,
        base_url: values.base_url,
        api_key: values.api_key.trim(),
        status: values.status,
        probe_enabled: values.probe_enabled,
        model_links: values.model_links,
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

  const toggleStatus = useMutation({
    mutationFn: (channel: Channel) => api<Channel>(`${props.apiBase}/channels/${channel.id}`, {
      method: 'PATCH',
      body: {
        name: channel.name,
        display_name: channel.display_name,
        description: channel.description,
        provider: channelProviderOption(channel.provider).value,
        protocol: channelProtocolOption(channel.protocol).value,
        base_url: channel.base_url,
        api_key: '',
        status: channel.status === 'active' ? 'disabled' : 'active',
        probe_enabled: channel.probe_enabled,
        model_links: (channel.models ?? []).map((item) => ({
          model_id: item.model_id,
          upstream_model: item.upstream_model ?? '',
          rpm: item.rpm,
          tpm: item.tpm,
          context_length: item.context_length ?? 0,
        })),
      },
    }),
    onSuccess: (_result, channel) => {
      notifySuccess(channel.status === 'active' ? t('Channel disabled') : t('Channel enabled'))
      invalidate()
    },
    onError: (error) => notifyError(error),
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
      provider: channelProviderOption(channel.provider).value,
      protocol: channelProtocolOption(channel.protocol).value,
      base_url: channel.base_url,
      api_key: '',
      status: channel.status,
      probe_enabled: channel.probe_enabled,
      model_links: (channel.models ?? []).map((item) => ({
        model_id: item.model_id,
        upstream_model: item.upstream_model ?? '',
        rpm: item.rpm,
        tpm: item.tpm,
        context_length: item.context_length ?? 0,
      })),
    })
    setFormOpen(true)
  }

  const selectedLinks = form.watch('model_links')
  const provider = form.watch('provider')
  const providerInfo = channelProviderOption(provider)

  function toggleModel(modelID: number) {
    const current = form.getValues('model_links')
    form.setValue(
      'model_links',
      current.some((link) => link.model_id === modelID)
        ? current.filter((link) => link.model_id !== modelID)
        : [...current, { model_id: modelID, upstream_model: '', rpm: null, tpm: null, context_length: null }],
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
        description={t('Configure the upstream channels that serve your models. OpenAI-compatible, Anthropic-compatible and Gemini-compatible providers are supported. API keys are encrypted at rest.')}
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
                      <p className="text-xs text-muted-foreground">{t(channelProviderOption(channel.provider).label)} · {t(channelProtocolOption(channel.protocol).label)}</p>
                    </td>
                    <td className="px-5 py-3">
                      {(channel.models ?? []).length === 0 ? (
                        <Badge tone="warning">{t('No models')}</Badge>
                      ) : (
                        <div className="flex max-w-xs flex-wrap gap-1">
                          {(channel.models ?? []).map((item) => (
                            <Badge key={item.model_id} tone="neutral">
                              {item.display_name || item.name}
                              {item.upstream_model ? ` → ${item.upstream_model}` : ''}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={statusTone(channel.status)}>{t(channel.status === 'active' ? 'Channel enabled' : 'Channel disabled')}</Badge>
                      {!channel.probe_enabled ? <p className="text-[11px] text-muted-foreground">{t('Probe disabled')}</p> : null}
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => setDetail(channel)} aria-label={t('Details')} title={t('Details')}>
                          <Activity className="size-4" aria-hidden="true" />
                          {t('Details')}
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          title={channel.status === 'active' ? t('Disable') : t('Enable')}
                          aria-label={channel.status === 'active' ? t('Disable') : t('Enable')}
                          loading={toggleStatus.isPending && toggleStatus.variables?.id === channel.id}
                          onClick={() => toggleStatus.mutate(channel)}
                        >
                          {channel.status === 'active'
                            ? <PowerOff className="size-4 text-warning" aria-hidden="true" />
                            : <Power className="size-4 text-success" aria-hidden="true" />}
                        </Button>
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
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label={t('Provider')} htmlFor="channel-provider" error={form.formState.errors.provider?.message ? t(form.formState.errors.provider.message) : undefined}>
              <Select id="channel-provider" {...form.register('provider')}>
                {channelProviderOptions.map((option) => (
                  <option key={option.value} value={option.value}>{t(option.label)}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('Protocol')} htmlFor="channel-protocol" error={form.formState.errors.protocol?.message ? t(form.formState.errors.protocol.message) : undefined}>
              <Select id="channel-protocol" {...form.register('protocol')}>
                {channelProtocolOptions.map((option) => (
                  <option key={option.value} value={option.value}>{t(option.label)}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('Status')} htmlFor="channel-status">
              <Select id="channel-status" {...form.register('status')}>
                <option value="active">{t('Channel enabled')}</option>
                <option value="disabled">{t('Channel disabled')}</option>
              </Select>
            </Field>
          </div>
          <Field label={t('Base URL')} htmlFor="channel-base-url" hint={providerInfo.baseUrl} error={form.formState.errors.base_url?.message ? t(form.formState.errors.base_url.message) : undefined}>
            <Input id="channel-base-url" inputMode="url" placeholder={providerInfo.baseUrl} {...form.register('base_url')} />
          </Field>
          <Field label={t('Health probe')} htmlFor="channel-probe">
            <label className="flex h-10 items-center gap-2 text-sm">
              <input id="channel-probe" type="checkbox" className="size-4 accent-foreground" {...form.register('probe_enabled')} />
              {t('Probe enabled')}
            </label>
          </Field>
          <Field
            label={t('Models served')}
            hint={t('Select the catalog models this channel can serve. Each link can override the upstream model name, RPM, TPM and context length; leave a field empty to inherit the model value.')}
            error={form.formState.errors.model_links?.message ? t(form.formState.errors.model_links.message) : undefined}
          >
            {(models.data?.length ?? 0) === 0 ? (
              <p className="rounded-lg border border-dashed px-3 py-4 text-xs text-muted-foreground">
                {t('No models yet. Create models first, then link them to this channel.')}
              </p>
            ) : (
              <div className="max-h-96 divide-y overflow-y-auto rounded-lg border">
                {models.data?.map((item) => {
                  const linkIndex = selectedLinks.findIndex((link) => link.model_id === item.id)
                  const selected = linkIndex >= 0
                  return (
                    <div key={item.id} className="px-3 py-2">
                      <label className="flex items-center gap-3 text-sm">
                        <input
                          type="checkbox"
                          className="size-4 accent-foreground"
                          checked={selected}
                          onChange={() => toggleModel(item.id)}
                        />
                        <span className="min-w-0 flex-1">
                          <span className="block truncate">{item.display_name}</span>
                          <span className="block truncate font-mono text-xs text-muted-foreground">{item.name}</span>
                        </span>
                        <Badge tone="neutral">{t(modelTypeLabel(item.type))}</Badge>
                        <Badge tone="accent">{t(billingModeLabel(item.billing_mode))}</Badge>
                      </label>
                      {selected ? (
                        <div className="mt-3 grid gap-3 pl-7 sm:grid-cols-2 lg:grid-cols-4">
                          <Field label={t('Upstream model name')} htmlFor={`channel-model-upstream-${item.id}`}>
                            <Input
                              id={`channel-model-upstream-${item.id}`}
                              placeholder={item.name}
                              autoComplete="off"
                              {...form.register(`model_links.${linkIndex}.upstream_model`)}
                            />
                          </Field>
                          <Field
                            label={t('RPM')}
                            htmlFor={`channel-model-rpm-${item.id}`}
                            hint={item.rpm != null && item.rpm > 0 ? t('Inherit {{count}} RPM', { count: item.rpm }) : t('No model limit')}
                          >
                            <Input
                              id={`channel-model-rpm-${item.id}`}
                              type="number"
                              min={0}
                              max={1000000}
                              step="1"
                              placeholder={item.rpm != null && item.rpm > 0 ? String(item.rpm) : undefined}
                              {...form.register(`model_links.${linkIndex}.rpm`, { setValueAs: overrideNumber })}
                            />
                          </Field>
                          <Field
                            label={t('TPM')}
                            htmlFor={`channel-model-tpm-${item.id}`}
                            hint={item.tpm != null && item.tpm > 0 ? t('Inherit {{count}} TPM', { count: item.tpm }) : t('No model limit')}
                          >
                            <Input
                              id={`channel-model-tpm-${item.id}`}
                              type="number"
                              min={0}
                              max={1000000000}
                              step="1"
                              placeholder={item.tpm != null && item.tpm > 0 ? String(item.tpm) : undefined}
                              {...form.register(`model_links.${linkIndex}.tpm`, { setValueAs: overrideNumber })}
                            />
                          </Field>
                          <Field
                            label={t('Context length')}
                            htmlFor={`channel-model-context-${item.id}`}
                            hint={item.context_length > 0 ? t('Inherit {{count}} tokens', { count: item.context_length }) : t('Not configured')}
                          >
                            <Input
                              id={`channel-model-context-${item.id}`}
                              type="number"
                              min={0}
                              max={10000000}
                              step="1"
                              placeholder={item.context_length > 0 ? String(item.context_length) : undefined}
                              {...form.register(`model_links.${linkIndex}.context_length`, { setValueAs: overrideNumber })}
                            />
                          </Field>
                        </div>
                      ) : null}
                    </div>
                  )
                })}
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

      <ChannelHealthModal
        apiBase={props.apiBase}
        channel={detail}
        onClose={() => setDetail(null)}
      />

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
