import { useEffect, useState } from 'react'
import { useFieldArray, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowDown, ArrowUp, Pencil, Plus, Power, PowerOff, Route as RouteIcon, Trash2, X } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { smartRouteStrategies, smartRouteStrategyHintKey, smartRouteStrategyLabelKey, smartRouteTargetHintKey } from '@/lib/routing'
import type { ManagedModel, SmartRoute } from '@/lib/types'
import { notifyError, notifySuccess } from '@/lib/notify'
import { Badge, Button, Card, CardHeader, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, Textarea, statusTone } from '@/components/ui'

const targetSchema = z.object({
  model_id: z.number({ message: 'Choose a target model' }).int().min(1, 'Choose a target model'),
  weight: z.number({ message: 'Use a weight between 1 and 10000' }).int().min(1, 'Use a weight between 1 and 10000').max(10000, 'Use a weight between 1 and 10000'),
})

const routeSchema = z.object({
  name: z
    .string()
    .trim()
    .regex(/^[A-Za-z0-9._:/@+-]{1,64}$/, 'Use letters, numbers or . _ : / @ + -'),
  display_name: z.string().trim().min(1, 'Use 1-64 characters').max(64, 'Use 1-64 characters'),
  description: z.string().max(255, 'Use at most 255 characters'),
  strategy: z.enum(smartRouteStrategies),
  status: z.enum(['active', 'disabled']),
  targets: z
    .array(targetSchema)
    .min(1, 'At least one target model is required')
    .max(50, 'A smart route can contain at most 50 models')
    .refine((targets) => new Set(targets.map((target) => target.model_id)).size === targets.length, {
      message: 'A model can only appear once in a route',
    }),
})

type RouteValues = z.infer<typeof routeSchema>

const emptyRoute: RouteValues = {
  name: '',
  display_name: '',
  description: '',
  strategy: 'priority',
  status: 'active',
  targets: [{ model_id: 0, weight: 100 }],
}

// valuesFromRoute hydrates the editor. Target order is the configured priority
// order, so the array index becomes the saved priority on submit.
function valuesFromRoute(route: SmartRoute): RouteValues {
  const targets = [...route.targets].sort((a, b) => a.priority - b.priority || b.weight - a.weight)
  return {
    name: route.name,
    display_name: route.display_name,
    description: route.description,
    strategy: route.strategy,
    status: route.status,
    targets: targets.length > 0 ? targets.map((target) => ({ model_id: target.model_id, weight: target.weight })) : [{ model_id: 0, weight: 100 }],
  }
}

export function SmartRouteManager(props: { apiBase: string }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<SmartRoute | null>(null)
  const [deleting, setDeleting] = useState<SmartRoute | null>(null)

  const form = useForm<RouteValues>({
    resolver: zodResolver(routeSchema),
    defaultValues: emptyRoute,
  })
  const targets = useFieldArray({ control: form.control, name: 'targets' })

  const routes = useQuery({
    queryKey: queryKeys.smartRoutes,
    queryFn: () => api<SmartRoute[]>(`${props.apiBase}/routes`),
  })
  const models = useQuery({
    queryKey: queryKeys.managedModels(props.apiBase),
    queryFn: () => api<ManagedModel[]>(`${props.apiBase}/models`),
  })

  const targetOptions = (models.data ?? []).filter((model) => model.type === 1)

  useEffect(() => {
    if (!formOpen) return
    // Reset a target that points at a model removed while the dialog was open.
    const known = new Set(targetOptions.map((model) => model.id))
    form.getValues('targets').forEach((target, index) => {
      if (target.model_id > 0 && !known.has(target.model_id)) {
        form.setValue(`targets.${index}.model_id`, 0)
      }
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [formOpen, models.data])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['llm'] })
    void queryClient.invalidateQueries({ queryKey: ['public'] })
  }

  const save = useMutation({
    mutationFn: (values: RouteValues) => {
      const body = {
        name: values.name,
        display_name: values.display_name,
        description: values.description,
        strategy: values.strategy,
        status: values.status,
        targets: values.targets.map((target, index) => ({ model_id: target.model_id, priority: index, weight: target.weight })),
      }
      if (editing) {
        return api<SmartRoute>(`${props.apiBase}/routes/${editing.id}`, { method: 'PATCH', body })
      }
      return api<SmartRoute>(`${props.apiBase}/routes`, { method: 'POST', body })
    },
    onSuccess: () => {
      notifySuccess(editing ? t('Smart route updated') : t('Smart route created'))
      setFormOpen(false)
      setEditing(null)
      form.reset(emptyRoute)
      invalidate()
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'name' || field === 'display_name' || field === 'description' || field === 'strategy' || field === 'status') {
            form.setError(field, { message })
          } else {
            form.setError('targets', { message })
          }
        }
      }
      notifyError(error)
    },
  })

  const toggleStatus = useMutation({
    mutationFn: (route: SmartRoute) => api<SmartRoute>(`${props.apiBase}/routes/${route.id}`, {
      method: 'PATCH',
      body: {
        name: route.name,
        display_name: route.display_name,
        description: route.description,
        strategy: route.strategy,
        status: route.status === 'active' ? 'disabled' : 'active',
        targets: route.targets.map((target) => ({
          model_id: target.model_id,
          priority: target.priority,
          weight: target.weight,
        })),
      },
    }),
    onSuccess: (_result, route) => {
      notifySuccess(route.status === 'active' ? t('Smart route disabled') : t('Smart route enabled'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (route: SmartRoute) => api<{ ok: boolean }>(`${props.apiBase}/routes/${route.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Smart route deleted'))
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
    form.reset(emptyRoute)
    setFormOpen(true)
  }

  function openEdit(route: SmartRoute) {
    setEditing(route)
    form.reset(valuesFromRoute(route))
    setFormOpen(true)
  }

  function addTarget() {
    const used = new Set(form.getValues('targets').map((target) => target.model_id))
    const next = targetOptions.find((model) => !used.has(model.id))
    targets.append({ model_id: next?.id ?? 0, weight: 100 })
  }

  const submit = form.handleSubmit((values) => save.mutate(values))
  const strategy = form.watch('strategy')
  // Only the weight strategy uses per-target weights; every other strategy
  // tries the target models strictly in the configured row order.
  const showWeight = strategy === 'weight'
  const list = routes.data ?? []
  const targetsError = form.formState.errors.targets
  const targetsMessage = !targetsError || Array.isArray(targetsError)
    ? undefined
    : targetsError.message ?? targetsError.root?.message

  return (
    <div>
      <PageHeader
        title={t('Smart routes')}
        description={t('Create an alias that callers request like a model. The gateway expands it into an ordered list of models and retries the next one when a provider is unavailable.')}
        actions={
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New smart route')}
          </Button>
        }
      />

      <Card>
        <CardHeader title={t('Smart routes')} description={t('{{count}} routes configured', { count: list.length })} />
        {routes.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : list.length === 0 ? (
          <EmptyState
            icon={<RouteIcon className="size-6" />}
            title={t('No smart routes yet')}
            description={t('Create an alias and choose the target models the gateway may fall back across.')}
            action={<Button size="sm" onClick={openCreate}><Plus className="size-4" aria-hidden="true" />{t('New smart route')}</Button>}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Route')}</th>
                  <th className="px-5 py-3 font-medium">{t('Strategy')}</th>
                  <th className="px-5 py-3 font-medium">{t('Targets')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {list.map((route) => (
                  <tr key={route.id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{route.display_name || route.name}</p>
                      <p className="font-mono text-xs text-muted-foreground">{route.name}</p>
                      {route.description ? <p className="mt-1 text-[11px] text-muted-foreground">{route.description}</p> : null}
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone="accent">{t(smartRouteStrategyLabelKey[route.strategy])}</Badge>
                    </td>
                    <td className="px-5 py-3">
                      {route.targets.length === 0 ? (
                        <span className="text-xs text-muted-foreground">{t('No targets')}</span>
                      ) : (
                        <div className="flex flex-wrap items-center gap-1">
                          {route.targets.map((target, index) => (
                            <span key={target.model_id} className="flex items-center gap-1">
                              {index > 0 ? <span className="text-muted-foreground" aria-hidden="true">→</span> : null}
                              <span title={route.strategy === 'weight' ? `${target.name} · ${t('Weight')} ${target.weight}` : target.name}>
                                <Badge tone="neutral">
                                  {index + 1}. {target.display_name || target.name}
                                </Badge>
                              </span>
                            </span>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={statusTone(route.status)}>{t(route.status === 'active' ? 'Active' : 'Disabled')}</Badge>
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          title={route.status === 'active' ? t('Disable') : t('Enable')}
                          aria-label={route.status === 'active' ? t('Disable') : t('Enable')}
                          loading={toggleStatus.isPending && toggleStatus.variables?.id === route.id}
                          onClick={() => toggleStatus.mutate(route)}
                        >
                          {route.status === 'active'
                            ? <PowerOff className="size-4 text-warning" aria-hidden="true" />
                            : <Power className="size-4 text-success" aria-hidden="true" />}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => openEdit(route)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => setDeleting(route)} aria-label={t('Delete')}>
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
        title={editing ? t('Edit smart route') : t('New smart route')}
        description={t('Callers send the route name in the model field. The target order below is the fallback order.')}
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
            <Field
              label={t('Route name')}
              htmlFor="route-name"
              hint={t('The alias callers send, for example auto-glm.')}
              error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}
            >
              <Input id="route-name" {...form.register('name')} />
            </Field>
            <Field
              label={t('Display name')}
              htmlFor="route-display"
              error={form.formState.errors.display_name?.message ? t(form.formState.errors.display_name.message) : undefined}
            >
              <Input id="route-display" {...form.register('display_name')} />
            </Field>
          </div>
          <Field label={t('Description')} htmlFor="route-description" error={form.formState.errors.description?.message ? t(form.formState.errors.description.message) : undefined}>
            <Textarea id="route-description" rows={2} {...form.register('description')} />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label={t('Strategy')}
              htmlFor="route-strategy"
              hint={t(smartRouteStrategyHintKey[strategy])}
            >
              <Select id="route-strategy" {...form.register('strategy')}>
                {smartRouteStrategies.map((option) => (
                  <option key={option} value={option}>{t(smartRouteStrategyLabelKey[option])}</option>
                ))}
              </Select>
            </Field>
            <Field label={t('Status')} htmlFor="route-status" hint={t('Disabled routes stay configured but reject calls.')}>
              <Select id="route-status" {...form.register('status')}>
                <option value="active">{t('Active')}</option>
                <option value="disabled">{t('Disabled')}</option>
              </Select>
            </Field>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between gap-3">
              <div>
                <p className="text-sm font-medium">{t('Target models')}</p>
                <p className="text-xs text-muted-foreground">
                  {t(smartRouteTargetHintKey[strategy])}
                </p>
              </div>
              <Button type="button" variant="outline" size="sm" onClick={addTarget} disabled={targets.fields.length >= 50}>
                <Plus className="size-4" aria-hidden="true" />
                {t('Add target')}
              </Button>
            </div>
            {targetsMessage ? (
              <p className="text-xs text-danger">{t(targetsMessage)}</p>
            ) : null}
            <div className="space-y-2">
              {targets.fields.map((field, index) => {
                const used = new Set(form.getValues('targets').map((target) => target.model_id))
                const selected = form.watch(`targets.${index}.model_id`)
                const fieldError = form.formState.errors.targets?.[index]
                return (
                  <div key={field.id} className="rounded-xl border p-3">
                    <div className={`grid items-end gap-2 ${showWeight ? 'sm:grid-cols-[minmax(0,1fr)_120px_auto]' : 'sm:grid-cols-[minmax(0,1fr)_auto]'}`}>
                      <Field
                        label={t('Model')}
                        htmlFor={`route-target-${index}`}
                        error={fieldError?.model_id?.message ? t(fieldError.model_id.message) : undefined}
                      >
                        <Select
                          id={`route-target-${index}`}
                          {...form.register(`targets.${index}.model_id`, { valueAsNumber: true })}
                        >
                          <option value={0}>{t('Choose a model')}</option>
                          {targetOptions.map((model) => (
                            <option key={model.id} value={model.id} disabled={model.id !== selected && used.has(model.id)}>
                              {model.display_name} ({model.name}){model.status !== 'active' ? ` · ${t('Disabled')}` : ''}
                            </option>
                          ))}
                        </Select>
                      </Field>
                      {showWeight ? (
                        <Field
                          label={t('Weight')}
                          htmlFor={`route-target-weight-${index}`}
                          error={fieldError?.weight?.message ? t(fieldError.weight.message) : undefined}
                        >
                          <Input
                            id={`route-target-weight-${index}`}
                            type="number"
                            min={1}
                            max={10000}
                            {...form.register(`targets.${index}.weight`, { valueAsNumber: true })}
                          />
                        </Field>
                      ) : null}
                      <div className="flex gap-1 pb-0.5">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => targets.move(index, index - 1)}
                          disabled={index === 0}
                          aria-label={t('Move up')}
                        >
                          <ArrowUp className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => targets.move(index, index + 1)}
                          disabled={index === targets.fields.length - 1}
                          aria-label={t('Move down')}
                        >
                          <ArrowDown className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          onClick={() => targets.remove(index)}
                          disabled={targets.fields.length === 1}
                          aria-label={t('Remove target')}
                        >
                          <X className="size-4 text-danger" aria-hidden="true" />
                        </Button>
                      </div>
                    </div>
                  </div>
                )
              })}
            </div>
          </div>
        </form>
      </Modal>

      <ConfirmDialog
        open={deleting !== null}
        title={t('Delete smart route')}
        description={deleting ? t('Delete {{name}}? Requests using this alias will stop resolving.', { name: deleting.display_name || deleting.name }) : undefined}
        confirmLabel={t('Delete')}
        destructive
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) remove.mutate(deleting) }}
      />
    </div>
  )
}
