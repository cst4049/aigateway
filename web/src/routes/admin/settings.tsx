import { useEffect, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm, type UseFormRegisterReturn } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import {
  BadgeCheck,
  Bell,
  Download,
  FileUp,
  KeyRound,
  Palette,
  Save,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
} from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import { formatDateTime } from '@/lib/format'
import type {
  LicenseState,
  LicenseStatus,
  PasswordPolicySettings,
  RegistrationSettings,
  SecuritySettings,
  Settings,
} from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  CopyButton,
  Field,
  Input,
  PageHeader,
  Select,
  Spinner,
  Textarea,
} from '@/components/ui'
import { NotificationSettingsPanel } from '@/components/notification-settings'
import { BrandingPanel } from './branding'
import { cn } from '@/lib/utils'

type SettingsTab = 'login' | 'password' | 'notifications' | 'general' | 'branding' | 'license'

const settingsTabs: { value: SettingsTab; label: string; icon: ReactNode }[] = [
  { value: 'login', label: 'Login security', icon: <ShieldCheck className="size-4" /> },
  { value: 'password', label: 'Password policy', icon: <KeyRound className="size-4" /> },
  { value: 'notifications', label: 'Notifications', icon: <Bell className="size-4" /> },
  { value: 'general', label: 'General settings', icon: <SlidersHorizontal className="size-4" /> },
  { value: 'branding', label: 'Brand settings', icon: <Palette className="size-4" /> },
  { value: 'license', label: 'License', icon: <BadgeCheck className="size-4" /> },
]

export function AdminSettingsPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<SettingsTab>('login')

  return (
    <div>
      <PageHeader
        title={t('System settings')}
        description={t('Platform security, password policy, notifications, general defaults, branding and license settings.')}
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
        {tab === 'login' ? (
          <div className="space-y-6">
            <LoginSecurityPanel />
            <RegistrationPanel onOpenNotifications={() => setTab('notifications')} />
          </div>
        ) : null}
        {tab === 'password' ? <PasswordPolicyPanel /> : null}
        {tab === 'notifications' ? <NotificationSettingsPanel compact /> : null}
        {tab === 'general' ? <GeneralSettingsPanel /> : null}
        {tab === 'branding' ? <BrandingPanel /> : null}
        {tab === 'license' ? <LicensePanel /> : null}
      </div>
    </div>
  )
}

const securitySchema = z
  .object({
    session_idle_minutes: z.number({ message: 'Enter a number' }).int().min(5, 'Use 5-10080 minutes').max(10080, 'Use 5-10080 minutes'),
    session_absolute_hours: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-8760 hours').max(8760, 'Use 1-8760 hours'),
    captcha_mode: z.enum(['off', 'captcha']),
  })
  .refine((values) => values.session_idle_minutes <= values.session_absolute_hours * 60, {
    message: 'The idle timeout cannot be longer than the absolute lifetime',
    path: ['session_idle_minutes'],
  })

type SecurityValues = z.infer<typeof securitySchema>

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

function LoginSecurityPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const settings = useQuery({
    queryKey: queryKeys.securitySettings,
    queryFn: () => api<SecuritySettings>('/admin/login-security'),
  })

  const form = useForm<SecurityValues>({
    resolver: zodResolver(securitySchema),
    defaultValues: { session_idle_minutes: 480, session_absolute_hours: 168, captcha_mode: 'off' },
  })

  useEffect(() => {
    if (!settings.data) return
    form.reset({
      session_idle_minutes: settings.data.session_idle_minutes,
      session_absolute_hours: settings.data.session_absolute_hours,
      captcha_mode: settings.data.captcha_required ? 'captcha' : 'off',
    })
  }, [settings.data, form])

  const save = useMutation({
    mutationFn: (values: SecurityValues) =>
      api<SecuritySettings>('/admin/login-security', {
        method: 'PATCH',
        body: {
          session_idle_minutes: values.session_idle_minutes,
          session_absolute_hours: values.session_absolute_hours,
          captcha_required: values.captcha_mode === 'captcha',
        },
      }),
    onSuccess: (view) => {
      queryClient.setQueryData(queryKeys.securitySettings, view)
      notifySuccess(t('Settings saved'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.authConfig })
    },
    onError: (error) => {
      notifyError(error)
    },
  })

  const captchaMode = form.watch('captcha_mode')

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <PageHeader title={t('Login security')} description={t('Could not load the login security settings.')} />
  }

  return (
    <form className="grid gap-6 xl:grid-cols-2" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
      <Card>
        <CardHeader
          title={t('Session lifetime')}
          description={t('How long a signed-in account stays active before it must sign in again.')}
        />
        <CardBody className="space-y-4">
          <Field
            label={t('Idle timeout (minutes)')}
            htmlFor="security-idle"
            hint={t('An account is signed out after this many minutes without activity. Use 5-10080 minutes.')}
            error={form.formState.errors.session_idle_minutes?.message ? t(form.formState.errors.session_idle_minutes.message) : undefined}
          >
            <Input id="security-idle" type="number" min={5} max={10080} {...form.register('session_idle_minutes', { setValueAs: number })} />
          </Field>
          <Field
            label={t('Absolute lifetime (hours)')}
            htmlFor="security-absolute"
            hint={t('The maximum lifetime of a session regardless of activity. Use 1-8760 hours.')}
            error={form.formState.errors.session_absolute_hours?.message ? t(form.formState.errors.session_absolute_hours.message) : undefined}
          >
            <Input id="security-absolute" type="number" min={1} max={8760} {...form.register('session_absolute_hours', { setValueAs: number })} />
          </Field>
          <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
            {t('New values apply to new requests and sessions immediately. Existing sessions are signed out once they exceed the new lifetime.')}
          </p>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('Sign-in verification')}
          description={t('Add a lightweight check before the password is evaluated.')}
        />
        <CardBody className="space-y-4">
          <Field
            label={t('Method')}
            htmlFor="security-captcha"
            hint={t('A graphical captcha is shown on the sign-in page and must be solved before the password is checked.')}
          >
            <Select id="security-captcha" {...form.register('captcha_mode')}>
              <option value="off">{t('Off')}</option>
              <option value="captcha">{t('Graphical captcha')}</option>
            </Select>
          </Field>
          <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
            {captchaMode === 'captcha'
              ? t('Every sign-in request must include a valid one-time captcha. The captcha slows automated password guessing without requiring an extra device.')
              : t('No additional sign-in verification is required. Password rate limits still apply.')}
          </p>
          <Button type="submit" loading={save.isPending}>
            <Save className="size-4" aria-hidden="true" />
            {t('Save changes')}
          </Button>
        </CardBody>
      </Card>
    </form>
  )
}

const passwordSchema = z.object({
  min_length: z.number({ message: 'Enter a number' }).int().min(8, 'Use 8-128 characters').max(128, 'Use 8-128 characters'),
  require_letter: z.boolean(),
  require_digit: z.boolean(),
  require_symbol: z.boolean(),
  allow_chinese: z.boolean(),
  expiry_days: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-3650 days').max(3650, 'Use 0-3650 days'),
})

type PasswordValues = z.infer<typeof passwordSchema>

function PasswordPolicyPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const settings = useQuery({
    queryKey: queryKeys.passwordPolicy,
    queryFn: () => api<PasswordPolicySettings>('/admin/password-policy'),
  })
  const form = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: {
      min_length: 8,
      require_letter: false,
      require_digit: false,
      require_symbol: false,
      allow_chinese: true,
      expiry_days: 0,
    },
  })

  useEffect(() => {
    if (!settings.data) return
    form.reset(settings.data)
  }, [settings.data, form])

  const save = useMutation({
    mutationFn: (values: PasswordValues) => api<PasswordPolicySettings>('/admin/password-policy', { method: 'PATCH', body: values }),
    onSuccess: (view) => {
      queryClient.setQueryData(queryKeys.passwordPolicy, view)
      notifySuccess(t('Password policy saved'))
    },
    onError: (error) => notifyError(error),
  })

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <PageHeader title={t('Password policy')} description={t('Could not load the password policy.')} />
  }

  return (
    <form className="grid gap-6 xl:grid-cols-2" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
      <Card>
        <CardHeader
          title={t('Password complexity')}
          description={t('Rules enforced whenever a password is created or changed, including registration, administrator resets and self-service changes.')}
        />
        <CardBody className="space-y-4">
          <Field
            label={t('Minimum length')}
            htmlFor="password-min-length"
            hint={t('Counted in characters, so a Chinese password is measured the way a person reads it. Use 8-128.')}
            error={form.formState.errors.min_length?.message ? t(form.formState.errors.min_length.message) : undefined}
          >
            <Input id="password-min-length" type="number" min={8} max={128} {...form.register('min_length', { setValueAs: number })} />
          </Field>
          <div className="space-y-2">
            <CheckboxRow registration={form.register('require_letter')} label={t('Require at least one letter')} />
            <CheckboxRow registration={form.register('require_digit')} label={t('Require at least one number')} />
            <CheckboxRow registration={form.register('require_symbol')} label={t('Require at least one symbol')} />
            <CheckboxRow
              registration={form.register('allow_chinese')}
              label={t('Allow Chinese characters')}
              hint={t('When disabled, passwords must not contain Han characters.')}
            />
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('Password rotation')}
          description={t('Advisory reminder shown to accounts whose password is older than the selected interval. Sign-in is never blocked.')}
        />
        <CardBody className="space-y-4">
          <Field
            label={t('Rotation interval')}
            htmlFor="password-expiry"
            hint={t('Accounts with a recorded password change date see a reminder after this interval. Accounts created before tracking are not marked expired.')}
          >
            <Select id="password-expiry" {...form.register('expiry_days', { setValueAs: number })}>
              <option value={0}>{t('Never')}</option>
              <option value={90}>{t('Every 3 months')}</option>
              <option value={180}>{t('Every 6 months')}</option>
              <option value={365}>{t('Every year')}</option>
            </Select>
          </Field>
          <div className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
            <p className="font-medium text-foreground">{t('Resetting a default password')}</p>
            <p className="mt-1">
              {t('Administrators reset an account from Users → Reset password. The platform generates a random temporary password, shows it once, sends it to the account email when email is configured, and requires a change at the next sign-in.')}
            </p>
          </div>
          <Button type="submit" loading={save.isPending}>
            <Save className="size-4" aria-hidden="true" />
            {t('Save changes')}
          </Button>
        </CardBody>
      </Card>
    </form>
  )
}

function CheckboxRow(props: {
  registration: UseFormRegisterReturn
  label: string
  hint?: string
}) {
  return (
    <label className="flex items-start gap-3 rounded-lg border px-3 py-2 text-sm">
      <input type="checkbox" className="mt-0.5 size-4 rounded border" {...props.registration} />
      <span>
        <span className="font-medium">{props.label}</span>
        {props.hint ? <span className="mt-1 block text-xs text-muted-foreground">{props.hint}</span> : null}
      </span>
    </label>
  )
}

function RegistrationPanel(props: { onOpenNotifications: () => void }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [enabled, setEnabled] = useState(false)
  const settings = useQuery({
    queryKey: queryKeys.registrationSettings,
    queryFn: () => api<RegistrationSettings>('/admin/registration-settings'),
  })

  useEffect(() => {
    if (settings.data) setEnabled(settings.data.email_self_registration)
  }, [settings.data])

  const save = useMutation({
    mutationFn: (value: boolean) =>
      api<RegistrationSettings>('/admin/registration-settings', {
        method: 'PATCH',
        body: { email_self_registration: value },
      }),
    onSuccess: (view) => {
      queryClient.setQueryData(queryKeys.registrationSettings, view)
      setEnabled(view.email_self_registration)
      void queryClient.invalidateQueries({ queryKey: queryKeys.authConfig })
      notifySuccess(t('Registration settings saved'))
    },
    onError: (error) => notifyError(error),
  })

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <PageHeader title={t('Registration')} description={t('Could not load the registration settings.')} />
  }

  const smtpReady = settings.data.smtp_configured

  return (
    <Card>
      <CardHeader
        title={t('Email self-registration')}
        description={t('Allow visitors to create a normal account on the sign-in page after verifying their email address.')}
        actions={<Badge tone={enabled ? 'success' : 'neutral'}>{t(enabled ? 'Enabled' : 'Disabled')}</Badge>}
      />
      <CardBody className="space-y-4">
        <div className="rounded-lg border bg-muted/30 p-3">
          <label className="flex items-start gap-3 text-sm">
            <input
              type="checkbox"
              className="mt-0.5 size-4 rounded border"
              checked={enabled}
              disabled={save.isPending || (!smtpReady && !enabled)}
              onChange={(event) => setEnabled(event.target.checked)}
            />
            <span>
              <span className="font-medium">{t('Enable account self-registration')}</span>
              <span className="mt-1 block text-xs text-muted-foreground">
                {t('When enabled, the sign-in page shows a Create an account link. A six-digit code is sent to the email address and must be verified before the account is created. New accounts receive the normal user role.')}
              </span>
            </span>
          </label>
        </div>

        {smtpReady ? (
          <p className="flex items-center gap-2 text-sm text-emerald-600 dark:text-emerald-400">
            <BadgeCheck className="size-4" aria-hidden="true" />
            {t('Email delivery is configured.')}
          </p>
        ) : (
          <div className="rounded-lg border border-amber-300/60 bg-amber-50/60 p-3 text-sm">
            <p className="flex items-center gap-2 font-medium text-amber-800">
              <ShieldAlert className="size-4" aria-hidden="true" />
              {t('Email delivery is not configured')}
            </p>
            <p className="mt-1 text-xs text-amber-700">
              {t('Self-registration sends a verification code, so the email server must be configured first.')}
            </p>
            <Button type="button" size="sm" variant="outline" className="mt-3" onClick={props.onOpenNotifications}>
              {t('Open notification settings')}
            </Button>
          </div>
        )}

        <Button
          type="button"
          loading={save.isPending}
          disabled={!smtpReady && enabled}
          onClick={() => save.mutate(enabled)}
        >
          <Save className="size-4" aria-hidden="true" />
          {t('Save changes')}
        </Button>
      </CardBody>
    </Card>
  )
}

const generalSettingsSchema = z.object({
  channel_monitor_interval_minutes: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1440').max(1440, 'Use 1-1440'),
  system_monitor_interval_minutes: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1440').max(1440, 'Use 1-1440'),
})

type GeneralSettingsValues = z.infer<typeof generalSettingsSchema>

function GeneralSettingsPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const settings = useQuery({
    queryKey: queryKeys.settings,
    queryFn: () => api<Settings>('/admin/ops-settings'),
  })
  const form = useForm<GeneralSettingsValues>({
    resolver: zodResolver(generalSettingsSchema),
    defaultValues: {
      channel_monitor_interval_minutes: 1,
      system_monitor_interval_minutes: 5,
    },
  })

  useEffect(() => {
    if (!settings.data) return
    form.reset({
      channel_monitor_interval_minutes: settings.data.channel_monitor_interval_minutes,
      system_monitor_interval_minutes: settings.data.system_monitor_interval_minutes,
    })
  }, [settings.data, form])

  const save = useMutation({
    mutationFn: (values: GeneralSettingsValues) => {
      // The operations settings endpoint replaces the whole record, so send
      // the current values together with the changed monitoring intervals.
      if (!settings.data) {
        throw new Error(t('Could not load the operations settings.'))
      }
      return api<Settings>('/admin/ops-settings', {
        method: 'PATCH',
        body: {
          ...settings.data,
          channel_monitor_interval_minutes: values.channel_monitor_interval_minutes,
          system_monitor_interval_minutes: values.system_monitor_interval_minutes,
        },
      })
    },
    onSuccess: (view) => {
      queryClient.setQueryData(queryKeys.settings, view)
      notifySuccess(t('Settings saved'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      void queryClient.invalidateQueries({ queryKey: queryKeys.publicSession })
    },
    onError: (error) => notifyError(error),
  })

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <p className="py-10 text-center text-sm text-muted-foreground">{t('Could not load the operations settings.')}</p>
  }

  return (
    <form onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
      <Card>
        <CardHeader
          title={t('Monitoring frequency')}
          description={t('How often channel health probes and system resource samples run. Changes apply to the running service without a restart.')}
        />
        <CardBody className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label={t('Channel monitoring interval (minutes)')}
              htmlFor="settings-channel-monitor-interval"
              hint={t('How often channel health probes run. The default is 1 minute.')}
              error={form.formState.errors.channel_monitor_interval_minutes?.message ? t(form.formState.errors.channel_monitor_interval_minutes.message) : undefined}
            >
              <Input id="settings-channel-monitor-interval" type="number" min={1} max={1440} {...form.register('channel_monitor_interval_minutes', { setValueAs: number })} />
            </Field>
            <Field
              label={t('System monitoring interval (minutes)')}
              htmlFor="settings-system-monitor-interval"
              hint={t('How often disk, database, memory and network usage are sampled. The default is 5 minutes.')}
              error={form.formState.errors.system_monitor_interval_minutes?.message ? t(form.formState.errors.system_monitor_interval_minutes.message) : undefined}
            >
              <Input id="settings-system-monitor-interval" type="number" min={1} max={1440} {...form.register('system_monitor_interval_minutes', { setValueAs: number })} />
            </Field>
          </div>
          <Button type="submit" loading={save.isPending}>
            <Save className="size-4" aria-hidden="true" />
            {t('Save changes')}
          </Button>
        </CardBody>
      </Card>
    </form>
  )
}

const statusTone = (status: LicenseStatus | 'unlicensed') => {
  if (status === 'active') return 'success' as const
  if (status === 'clock_rollback') return 'warning' as const
  if (status === 'unlicensed') return 'neutral' as const
  return 'danger' as const
}

const statusLabel: Record<LicenseStatus | 'unlicensed', string> = {
  active: 'Active',
  expired: 'Expired',
  not_yet_valid: 'Not yet valid',
  invalid: 'Invalid',
  platform_mismatch: 'Wrong platform',
  clock_rollback: 'Clock rollback detected',
  unlicensed: 'Not activated',
}

function LicensePanel() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [importText, setImportText] = useState('')
  const [customer, setCustomer] = useState('')
  const [validDays, setValidDays] = useState(365)
  const [maxUsers, setMaxUsers] = useState(0)
  const [features, setFeatures] = useState('')

  const license = useQuery({
    queryKey: queryKeys.license,
    queryFn: () => api<LicenseState>('/admin/license'),
  })

  const apply = (view: LicenseState) => {
    queryClient.setQueryData(queryKeys.license, view)
  }

  const importLicense = useMutation({
    mutationFn: () => api<LicenseState>('/admin/license/import', { method: 'POST', body: { license: importText } }),
    onSuccess: (view) => {
      apply(view)
      setImportText('')
      notifySuccess(t('License imported'))
    },
    onError: (error) => notifyError(error),
  })

  const issueLicense = useMutation({
    mutationFn: () =>
      api<LicenseState>('/admin/license/issue', {
        method: 'POST',
        body: {
          customer: customer.trim(),
          valid_days: validDays,
          max_users: maxUsers,
          features: features.split(',').map((item) => item.trim()).filter(Boolean),
        },
      }),
    onSuccess: (view) => {
      apply(view)
      if (view.document) downloadLicense(view.document)
      notifySuccess(t('License issued and downloaded'))
    },
    onError: (error) => notifyError(error),
  })

  if (license.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (license.isError || !license.data) {
    return <PageHeader title={t('License management')} description={t('Could not load the license status.')} />
  }

  const data = license.data
  const info = data.license
  const current = info?.status ?? 'unlicensed'

  return (
    <div className="grid gap-6 xl:grid-cols-2">
      <Card className="xl:col-span-2">
        <CardHeader
          title={t('Platform license')}
          description={t('A signed license binds the customer, validity period and platform code. The signature prevents edits to the license text.')}
          actions={<Badge tone={statusTone(current)}>{t(statusLabel[current])}</Badge>}
        />
        <CardBody className="space-y-4">
          {data.clock_tampered || current === 'clock_rollback' ? (
            <div className="rounded-lg border border-amber-300/60 bg-amber-50/60 p-3 text-sm text-amber-800">
              <p className="flex items-center gap-2 font-medium">
                <ShieldAlert className="size-4" aria-hidden="true" />
                {t('The server clock moved backwards')}
              </p>
              <p className="mt-1 text-xs">
                {t('The platform records the latest time at which a valid license was seen. A clock behind that checkpoint is flagged so the license cannot be extended by changing the system time. Keep the server synchronized with NTP.')}
              </p>
            </div>
          ) : null}

          <div className="grid gap-3 sm:grid-cols-2">
            <Info label={t('Platform code')} value={<span className="font-mono text-xs break-all">{data.platform_code || '—'}</span>} action={data.platform_code ? <CopyButton value={data.platform_code} /> : undefined} />
            <Info label={t('Key ID')} value={<span className="font-mono text-xs">{data.key_id || '—'}</span>} />
            <Info label={t('Customer')} value={info?.customer || '—'} />
            <Info label={t('Max users')} value={info?.max_users ? String(info.max_users) : t('Unlimited')} />
            <Info label={t('Issued at')} value={info ? formatDateTime(info.issued_at, i18n.language) : '—'} />
            <Info label={t('Valid from')} value={info ? formatDateTime(info.not_before, i18n.language) : '—'} />
            <Info label={t('Expires at')} value={info ? formatDateTime(info.expires_at, i18n.language) : '—'} />
            <Info label={t('Last verified')} value={data.last_seen_at ? formatDateTime(data.last_seen_at, i18n.language) : '—'} />
            <Info label={t('Server time')} value={formatDateTime(data.server_time, i18n.language)} />
            <Info label={t('Days remaining')} value={current === 'active' ? t('{{count}} days', { count: Math.max(data.expires_in_days, 0) }) : '—'} />
          </div>

          {info?.features.length ? (
            <div>
              <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t('Licensed features')}</p>
              <div className="mt-2 flex flex-wrap gap-2">
                {info.features.map((feature) => <Badge key={feature}>{feature}</Badge>)}
              </div>
            </div>
          ) : null}

          {info?.message ? <p className="text-sm text-muted-foreground">{t(info.message)}</p> : null}

          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={!data.document} onClick={() => data.document && downloadLicense(data.document)}>
              <Download className="size-4" aria-hidden="true" />
              {t('Download current license')}
            </Button>
            {data.document ? <CopyButton value={data.document} label={t('Copy license text')} /> : null}
          </div>

          <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
            {t('License status is displayed here only. Sign-in and API access are not blocked while global enforcement is disabled.')}
          </p>

          <details className="rounded-lg border">
            <summary className="cursor-pointer px-3 py-2 text-sm font-medium">{t('Verification public key')}</summary>
            <div className="space-y-2 border-t p-3">
              <p className="break-all font-mono text-xs text-muted-foreground">{data.public_key || '—'}</p>
              {data.public_key ? <CopyButton value={data.public_key} /> : null}
            </div>
          </details>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('Import license')}
          description={t('Paste a license document or choose a .json or .lic file. The signature is verified before anything is saved.')}
        />
        <CardBody className="space-y-4">
          <Field label={t('License file')} htmlFor="license-file" hint={t('The file is read locally in the browser. Only its text is sent to the server.')}>
            <Input
              id="license-file"
              type="file"
              accept=".json,.lic,.txt,application/json,text/plain"
              onChange={async (event) => {
                const file = event.target.files?.[0]
                if (!file) return
                try {
                  setImportText(await file.text())
                } catch {
                  notifyError(new Error(t('Could not read the selected file.')))
                }
              }}
            />
          </Field>
          <Field label={t('License text')} htmlFor="license-text">
            <Textarea id="license-text" rows={10} value={importText} onChange={(event) => setImportText(event.target.value)} placeholder="{ ... }" className="font-mono text-xs" />
          </Field>
          <Button type="button" loading={importLicense.isPending} disabled={!importText.trim()} onClick={() => importLicense.mutate()}>
            <FileUp className="size-4" aria-hidden="true" />
            {t('Import and verify')}
          </Button>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('Issue license')}
          description={t('Sign a new license for this platform code with the server-held private key. Keep the private key on the licensing server only.')}
          actions={<Badge tone={data.issuing_enabled ? 'success' : 'warning'}>{t(data.issuing_enabled ? 'Signing available' : 'Signing unavailable')}</Badge>}
        />
        <CardBody className="space-y-4">
          <Field label={t('Customer name')} htmlFor="license-customer" hint={t('The licensed organization shown on the license.')}>
            <Input id="license-customer" value={customer} onChange={(event) => setCustomer(event.target.value)} autoComplete="off" />
          </Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Validity')} htmlFor="license-valid-days">
              <Select id="license-valid-days" value={validDays} onChange={(event) => setValidDays(Number(event.target.value))}>
                <option value={30}>{t('30 days')}</option>
                <option value={90}>{t('3 months')}</option>
                <option value={180}>{t('6 months')}</option>
                <option value={365}>{t('1 year')}</option>
                <option value={730}>{t('2 years')}</option>
                <option value={1095}>{t('3 years')}</option>
              </Select>
            </Field>
            <Field label={t('User limit')} htmlFor="license-max-users" hint={t('0 means unlimited.')}>
              <Input id="license-max-users" type="number" min={0} max={1000000} value={maxUsers} onChange={(event) => setMaxUsers(Number(event.target.value) || 0)} />
            </Field>
          </div>
          <Field label={t('Licensed features (optional)')} htmlFor="license-features" hint={t('Comma-separated labels stored in the signed license.')}>
            <Input id="license-features" value={features} onChange={(event) => setFeatures(event.target.value)} autoComplete="off" />
          </Field>
          {!data.issuing_enabled ? (
            <p className="rounded-lg border border-amber-300/60 bg-amber-50/60 p-3 text-xs text-amber-800">
              {t('Set ORG_PORTAL_LICENSE_PRIVATE_KEY on this server, or remove the environment key override so the platform can use its generated keypair.')}
            </p>
          ) : null}
          <Button type="button" loading={issueLicense.isPending} disabled={!data.issuing_enabled || !customer.trim()} onClick={() => issueLicense.mutate()}>
            <BadgeCheck className="size-4" aria-hidden="true" />
            {t('Issue and download license')}
          </Button>
        </CardBody>
      </Card>
    </div>
  )
}

function Info(props: { label: string; value: ReactNode; action?: ReactNode }) {
  return (
    <div className="rounded-lg border px-3 py-2">
      <p className="text-xs text-muted-foreground">{props.label}</p>
      <div className="mt-0.5 flex items-start justify-between gap-2">
        <div className="min-w-0 font-medium">{props.value}</div>
        {props.action}
      </div>
    </div>
  )
}

function downloadLicense(text: string) {
  const blob = new Blob([text], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = 'org-portal-license.json'
  anchor.click()
  URL.revokeObjectURL(url)
}
