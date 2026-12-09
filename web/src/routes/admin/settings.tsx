import { useEffect, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { BadgeCheck, Bell, KeyRound, RefreshCw, Save, Settings2, ShieldCheck, UserPlus } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { cn } from '@/lib/utils'
import type { Settings, TokenCreated } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, ConfirmDialog, CopyButton, Field, Input, Modal, PageHeader, Spinner } from '@/components/ui'

const settingsSchema = z.object({
  default_max_orgs: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-100').max(100, 'Use 1-100'),
  trial_daily_limit: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000').max(1000000, 'Use 1-1000000'),
  trial_rpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-6000').max(6000, 'Use 1-6000'),
  store_request_payloads: z.boolean(),
})

type SettingsValues = z.infer<typeof settingsSchema>

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

type SettingsTab = 'general' | 'login' | 'password' | 'registration' | 'notifications' | 'license'

const settingsTabs: { value: SettingsTab; label: string; icon: ReactNode }[] = [
  { value: 'general', label: 'General settings', icon: <Settings2 className="size-4" /> },
  { value: 'login', label: 'Login security', icon: <ShieldCheck className="size-4" /> },
  { value: 'password', label: 'Password policy', icon: <KeyRound className="size-4" /> },
  { value: 'registration', label: 'Registration', icon: <UserPlus className="size-4" /> },
  { value: 'notifications', label: 'Notifications', icon: <Bell className="size-4" /> },
  { value: 'license', label: 'License management', icon: <BadgeCheck className="size-4" /> },
]

const settingsPlaceholders: Record<Exclude<SettingsTab, 'general'>, {
  title: string
  description: string
  planned: string[]
}> = {
  login: {
    title: 'Login security',
    description: 'Session, multi-factor authentication and sign-in restrictions.',
    planned: ['Session lifetime and idle timeout', 'Two-factor authentication', 'Trusted sign-in policies'],
  },
  password: {
    title: 'Password policy',
    description: 'Password strength, rotation and reuse rules.',
    planned: ['Minimum length and complexity', 'Password reuse limits', 'Forced reset policy'],
  },
  registration: {
    title: 'Registration',
    description: 'Self-registration, invitation and new-account defaults.',
    planned: ['Open or invite-only registration', 'Email verification', 'Default role and quota'],
  },
  notifications: {
    title: 'Notifications',
    description: 'WeChat and email delivery for platform announcements.',
    planned: ['WeChat notifications', 'Email notifications', 'Delivery templates'],
  },
  license: {
    title: 'License management',
    description: 'Platform license and entitlement details.',
    planned: ['License status', 'Seat and usage limits', 'Renewal information'],
  },
}

export function AdminSettingsPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [rotateOpen, setRotateOpen] = useState(false)
  const [created, setCreated] = useState<TokenCreated | null>(null)
  const [tab, setTab] = useState<SettingsTab>('general')

  const settings = useQuery({
    queryKey: queryKeys.settings,
    queryFn: () => api<Settings>('/admin/settings'),
  })

  const form = useForm<SettingsValues>({
    resolver: zodResolver(settingsSchema),
    defaultValues: { default_max_orgs: 3, trial_daily_limit: 100, trial_rpm: 30, store_request_payloads: false },
  })

  useEffect(() => {
    if (!settings.data) return
    form.reset({
      default_max_orgs: settings.data.default_max_orgs,
      trial_daily_limit: settings.data.trial_daily_limit,
      trial_rpm: settings.data.trial_rpm,
      store_request_payloads: settings.data.store_request_payloads,
    })
  }, [settings.data, form])

  const save = useMutation({
    mutationFn: (values: SettingsValues) => api<Settings>('/admin/settings', { method: 'PATCH', body: values }),
    onSuccess: () => {
      notifySuccess(t('Settings saved'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in form.getValues()) form.setError(field as keyof SettingsValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const rotate = useMutation({
    mutationFn: () => api<TokenCreated>('/admin/settings/trial-token', { method: 'POST' }),
    onSuccess: (result) => {
      setRotateOpen(false)
      setCreated(result)
      notifySuccess(t('Trial key generated'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    },
    onError: (error) => {
      notifyError(error)
      setRotateOpen(false)
    },
  })

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <PageHeader title={t('System settings')} description={t('Could not load the global settings.')} />
  }

  const token = settings.data.trial_token

  return (
    <div>
      <PageHeader
        title={t('System settings')}
        description={t('Platform security, registration, notifications and license settings.')}
      />

      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('System settings')}>
        {settingsTabs.map((item) => (
          <button
            key={item.value}
            type="button"
            role="tab"
            id={`settings-tab-${item.value}`}
            aria-selected={tab === item.value}
            aria-controls={`settings-panel-${item.value}`}
            onClick={() => setTab(item.value)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              tab === item.value ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <span aria-hidden="true">{item.icon}</span>
            {t(item.label)}
          </button>
        ))}
      </div>

      <div role="tabpanel" id={`settings-panel-${tab}`} aria-labelledby={`settings-tab-${tab}`}>
        {tab === 'general' ? (
          <div className="grid gap-6 xl:grid-cols-[1.4fr_1fr]">
            <Card>
              <CardHeader title={t('Global settings')} description={t('Changes take effect immediately.')} />
              <CardBody>
                <form className="space-y-4" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
                  <Field
                    label={t('Default organization limit')}
                    htmlFor="settings-max-orgs"
                    hint={t('The maximum number of organizations one account may join or own.')}
                    error={form.formState.errors.default_max_orgs?.message ? t(form.formState.errors.default_max_orgs.message) : undefined}
                  >
                    <Input id="settings-max-orgs" type="number" min={1} max={100} {...form.register('default_max_orgs', { setValueAs: number })} />
                  </Field>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field
                      label={t('Trial daily limit')}
                      htmlFor="settings-trial-daily"
                      hint={t('Requests per day for the public trial.')}
                      error={form.formState.errors.trial_daily_limit?.message ? t(form.formState.errors.trial_daily_limit.message) : undefined}
                    >
                      <Input id="settings-trial-daily" type="number" min={1} max={1000000} {...form.register('trial_daily_limit', { setValueAs: number })} />
                    </Field>
                    <Field
                      label={t('Trial rate limit')}
                      htmlFor="settings-trial-rpm"
                      hint={t('Requests per minute for the public trial.')}
                      error={form.formState.errors.trial_rpm?.message ? t(form.formState.errors.trial_rpm.message) : undefined}
                    >
                      <Input id="settings-trial-rpm" type="number" min={1} max={6000} {...form.register('trial_rpm', { setValueAs: number })} />
                    </Field>
                  </div>
                  <div className="rounded-lg border bg-muted/30 p-3">
                    <label className="flex items-start gap-3 text-sm">
                      <input type="checkbox" className="mt-0.5 size-4 rounded border" {...form.register('store_request_payloads')} />
                      <span>
                        <span className="font-medium">{t('Store request input and output')}</span>
                        <span className="mt-1 block text-xs text-muted-foreground">
                          {t('When enabled, the full prompt and response of each API call are stored separately by request ID. Platform operators and administrators can view them from the call log. When disabled, no prompt or response content is recorded.')}
                        </span>
                      </span>
                    </label>
                  </div>
                  <Button type="submit" loading={save.isPending}>
                    <Save className="size-4" aria-hidden="true" />
                    {t('Save changes')}
                  </Button>
                </form>
              </CardBody>
            </Card>

            <Card>
              <CardHeader
                title={t('Trial key')}
                description={t('The platform key that serves every visitor on the public trial page.')}
                actions={<Settings2 className="size-4 text-muted-foreground" aria-hidden="true" />}
              />
              <CardBody className="space-y-4">
                {token ? (
                  <div className="space-y-3 text-sm">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Status')}</span>
                      <Badge tone={token.status === 'active' ? 'success' : 'danger'}>{t(token.status === 'active' ? 'Active' : 'Revoked')}</Badge>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Key prefix')}</span>
                      <span className="font-mono text-xs">{token.key_prefix}••••</span>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Rate limit')}</span>
                      <span className="tabular-nums">{t('{{count}} requests per minute', { count: token.rpm })}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Daily limit')}</span>
                      <span className="tabular-nums">{t('{{count}} requests per day', { count: token.daily_limit })}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Created')}</span>
                      <span>{formatDateTime(token.created_at, i18n.language)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-muted-foreground">{t('Last used')}</span>
                      <span>{formatDateTime(token.last_used_at, i18n.language)}</span>
                    </div>
                  </div>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    {t('No trial key yet. Generate one to enable the public trial page.')}
                  </p>
                )}

                <Button variant="outline" onClick={() => setRotateOpen(true)} disabled={rotate.isPending}>
                  <RefreshCw className="size-4" aria-hidden="true" />
                  {token ? t('Regenerate trial key') : t('Generate trial key')}
                </Button>
                <p className="text-xs text-muted-foreground">
                  {t('Regenerating revokes the current trial key immediately. The new key is shown only once.')}
                </p>
              </CardBody>
            </Card>
          </div>
        ) : (
          <SettingsPlaceholder {...settingsPlaceholders[tab]} />
        )}
      </div>

      <ConfirmDialog
        open={rotateOpen}
        title={token ? t('Regenerate trial key') : t('Generate trial key')}
        description={t('The public trial page will switch to the new key as soon as it is generated.')}
        confirmLabel={token ? t('Regenerate') : t('Generate')}
        destructive={Boolean(token)}
        pending={rotate.isPending}
        onClose={() => setRotateOpen(false)}
        onConfirm={() => rotate.mutate()}
      />

      <Modal
        open={created !== null}
        wide
        title={t('Trial key generated')}
        description={t('Copy the key now. It is shown only once.')}
        onClose={() => setCreated(null)}
        footer={<Button onClick={() => setCreated(null)}>{t('Done')}</Button>}
      >
        <div className="space-y-4">
          <div className="rounded-lg border bg-muted/40 p-3">
            <p className="mb-1 text-xs font-medium text-muted-foreground">{t('Trial key')}</p>
            <code className="block break-all font-mono text-sm">{created?.key}</code>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <CopyButton value={created?.key ?? ''} label={t('Copy key')} />
            <Badge tone="warning">{t('Shown only once')}</Badge>
          </div>
          <p className="flex items-start gap-2 text-xs text-muted-foreground">
            <KeyRound className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            {t('This key is used by the public trial page. It is not part of your personal API keys.')}
          </p>
        </div>
      </Modal>
    </div>
  )
}

function SettingsPlaceholder(props: { title: string; description: string; planned: string[] }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader
        title={t(props.title)}
        description={t(props.description)}
        actions={<Badge tone="accent">{t('Coming soon')}</Badge>}
      />
      <CardBody className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('This tab is reserved for a later iteration. The page layout and permission entry are in place; the settings will be implemented next.')}
        </p>
        <div className="rounded-xl border bg-muted/30 p-4">
          <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t('Planned')}</p>
          <ul className="mt-2 space-y-1 text-sm">
            {props.planned.map((item) => (
              <li key={item} className="flex gap-2">
                <span className="text-muted-foreground" aria-hidden="true">•</span>
                <span>{t(item)}</span>
              </li>
            ))}
          </ul>
        </div>
      </CardBody>
    </Card>
  )
}
