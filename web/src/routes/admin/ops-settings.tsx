import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Save } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Settings } from '@/lib/types'
import { Button, Card, CardBody, CardHeader, Field, Input, PageHeader, Spinner } from '@/components/ui'

const settingsSchema = z.object({
  default_max_orgs: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-100').max(100, 'Use 1-100'),
  trial_daily_limit: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000').max(1000000, 'Use 1-1000000'),
  trial_rpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-6000').max(6000, 'Use 1-6000'),
  trial_require_login: z.boolean(),
  store_request_payloads: z.boolean(),
  tenant_default_rpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000').max(1000000, 'Use 1-1000000'),
  tenant_default_tpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000000').max(1000000000, 'Use 1-1000000000'),
  user_default_rpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000').max(1000000, 'Use 1-1000000'),
  user_default_tpm: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1000000000').max(1000000000, 'Use 1-1000000000'),
  channel_monitor_interval_minutes: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1440').max(1440, 'Use 1-1440'),
  system_monitor_interval_minutes: z.number({ message: 'Enter a number' }).int().min(1, 'Use 1-1440').max(1440, 'Use 1-1440'),
  alert_channel_success_rate_percent: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-100, 0 disables').max(100, 'Use 0-100, 0 disables'),
  alert_channel_latency_ms: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-3600000, 0 disables').max(3600000, 'Use 0-3600000, 0 disables'),
  alert_disk_usage_percent: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-100, 0 disables').max(100, 'Use 0-100, 0 disables'),
  alert_memory_usage_percent: z.number({ message: 'Enter a number' }).int().min(0, 'Use 0-100, 0 disables').max(100, 'Use 0-100, 0 disables'),
})

type SettingsValues = z.infer<typeof settingsSchema>

const number = (value: unknown) => (value === '' || value === null ? 0 : Number(value))

export function AdminOpsSettingsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const settings = useQuery({
    queryKey: queryKeys.settings,
    queryFn: () => api<Settings>('/admin/ops-settings'),
  })

  const form = useForm<SettingsValues>({
    resolver: zodResolver(settingsSchema),
    defaultValues: {
      default_max_orgs: 3,
      trial_daily_limit: 100,
      trial_rpm: 30,
      trial_require_login: false,
      store_request_payloads: false,
      tenant_default_rpm: 10000,
      tenant_default_tpm: 100000,
      user_default_rpm: 10000,
      user_default_tpm: 10000,
      channel_monitor_interval_minutes: 1,
      system_monitor_interval_minutes: 5,
      alert_channel_success_rate_percent: 80,
      alert_channel_latency_ms: 10000,
      alert_disk_usage_percent: 90,
      alert_memory_usage_percent: 90,
    },
  })

  useEffect(() => {
    if (!settings.data) return
    form.reset({
      default_max_orgs: settings.data.default_max_orgs,
      trial_daily_limit: settings.data.trial_daily_limit,
      trial_rpm: settings.data.trial_rpm,
      trial_require_login: settings.data.trial_require_login,
      store_request_payloads: settings.data.store_request_payloads,
      tenant_default_rpm: settings.data.tenant_default_rpm,
      tenant_default_tpm: settings.data.tenant_default_tpm,
      user_default_rpm: settings.data.user_default_rpm,
      user_default_tpm: settings.data.user_default_tpm,
      channel_monitor_interval_minutes: settings.data.channel_monitor_interval_minutes,
      system_monitor_interval_minutes: settings.data.system_monitor_interval_minutes,
      alert_channel_success_rate_percent: settings.data.alert_channel_success_rate_percent,
      alert_channel_latency_ms: settings.data.alert_channel_latency_ms,
      alert_disk_usage_percent: settings.data.alert_disk_usage_percent,
      alert_memory_usage_percent: settings.data.alert_memory_usage_percent,
    })
  }, [settings.data, form])

  const save = useMutation({
    mutationFn: (values: SettingsValues) => api<Settings>('/admin/ops-settings', { method: 'PATCH', body: values }),
    onSuccess: () => {
      notifySuccess(t('Settings saved'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.settings })
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      void queryClient.invalidateQueries({ queryKey: queryKeys.publicSession })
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

  if (settings.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <PageHeader title={t('Operations settings')} description={t('Could not load the operations settings.')} />
  }

  return (
    <div>
      <PageHeader
        title={t('Operations settings')}
        description={t('Organization, trial and call-data defaults managed by the operations team.')}
      />

      <form className="grid gap-6 xl:grid-cols-2" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
        <Card>
          <CardHeader title={t('Organization settings')} description={t('Defaults applied when accounts create or join organizations.')} />
          <CardBody>
            <Field
              label={t('Default organization limit')}
              htmlFor="ops-max-orgs"
              hint={t('The maximum number of organizations one account may join or own.')}
              error={form.formState.errors.default_max_orgs?.message ? t(form.formState.errors.default_max_orgs.message) : undefined}
            >
              <Input id="ops-max-orgs" type="number" min={1} max={100} {...form.register('default_max_orgs', { setValueAs: number })} />
            </Field>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title={t('Trial settings')} description={t('Limits for the public model trial. No trial key is needed; visitors call models directly while within these limits.')} />
          <CardBody className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                label={t('Trial daily quota')}
                htmlFor="ops-trial-daily"
                hint={t('Requests per day for the public trial.')}
                error={form.formState.errors.trial_daily_limit?.message ? t(form.formState.errors.trial_daily_limit.message) : undefined}
              >
                <Input id="ops-trial-daily" type="number" min={1} max={1000000} {...form.register('trial_daily_limit', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Trial rate limit')}
                htmlFor="ops-trial-rpm"
                hint={t('Requests per minute for the public trial.')}
                error={form.formState.errors.trial_rpm?.message ? t(form.formState.errors.trial_rpm.message) : undefined}
              >
                <Input id="ops-trial-rpm" type="number" min={1} max={6000} {...form.register('trial_rpm', { setValueAs: number })} />
              </Field>
            </div>
            <div className="rounded-lg border bg-muted/30 p-3">
              <label className="flex items-start gap-3 text-sm">
                <input type="checkbox" className="mt-0.5 size-4 rounded border" {...form.register('trial_require_login')} />
                <span>
                  <span className="font-medium">{t('Require sign-in for the trial')}</span>
                  <span className="mt-1 block text-xs text-muted-foreground">
                    {t('When disabled, visitors can try models anonymously and the limits apply per client address. When enabled, visitors must sign in and the limits apply per account.')}
                  </span>
                </span>
              </label>
            </div>
          </CardBody>
        </Card>

        <Card className="xl:col-span-2">
          <CardHeader
            title={t('Traffic control defaults')}
            description={t('Fallback limits for tenants and personal accounts that have no limit of their own. Explicit limits set under Traffic control take priority.')}
          />
          <CardBody>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <Field
                label={t('Default tenant RPM')}
                htmlFor="ops-tenant-rpm"
                hint={t('Applied to every tenant without its own limit.')}
                error={form.formState.errors.tenant_default_rpm?.message ? t(form.formState.errors.tenant_default_rpm.message) : undefined}
              >
                <Input id="ops-tenant-rpm" type="number" min={1} max={1000000} {...form.register('tenant_default_rpm', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Default tenant TPM')}
                htmlFor="ops-tenant-tpm"
                hint={t('Applied to every tenant without its own limit.')}
                error={form.formState.errors.tenant_default_tpm?.message ? t(form.formState.errors.tenant_default_tpm.message) : undefined}
              >
                <Input id="ops-tenant-tpm" type="number" min={1} max={1000000000} {...form.register('tenant_default_tpm', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Default personal RPM')}
                htmlFor="ops-user-rpm"
                hint={t('Applied to personal API keys without their own limit.')}
                error={form.formState.errors.user_default_rpm?.message ? t(form.formState.errors.user_default_rpm.message) : undefined}
              >
                <Input id="ops-user-rpm" type="number" min={1} max={1000000} {...form.register('user_default_rpm', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Default personal TPM')}
                htmlFor="ops-user-tpm"
                hint={t('Applied to personal API keys without their own limit.')}
                error={form.formState.errors.user_default_tpm?.message ? t(form.formState.errors.user_default_tpm.message) : undefined}
              >
                <Input id="ops-user-tpm" type="number" min={1} max={1000000000} {...form.register('user_default_tpm', { setValueAs: number })} />
              </Field>
            </div>
          </CardBody>
        </Card>

        <Card className="xl:col-span-2">
          <CardHeader
            title={t('Monitoring frequency')}
            description={t('How often channel health probes and system resource samples run. Changes apply to the running service without a restart.')}
          />
          <CardBody>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                label={t('Channel monitoring interval (minutes)')}
                htmlFor="ops-channel-monitor-interval"
                hint={t('How often channel health probes run. The default is 1 minute.')}
                error={form.formState.errors.channel_monitor_interval_minutes?.message ? t(form.formState.errors.channel_monitor_interval_minutes.message) : undefined}
              >
                <Input id="ops-channel-monitor-interval" type="number" min={1} max={1440} {...form.register('channel_monitor_interval_minutes', { setValueAs: number })} />
              </Field>
              <Field
                label={t('System monitoring interval (minutes)')}
                htmlFor="ops-system-monitor-interval"
                hint={t('How often disk, database, memory and network usage are sampled. The default is 5 minutes.')}
                error={form.formState.errors.system_monitor_interval_minutes?.message ? t(form.formState.errors.system_monitor_interval_minutes.message) : undefined}
              >
                <Input id="ops-system-monitor-interval" type="number" min={1} max={1440} {...form.register('system_monitor_interval_minutes', { setValueAs: number })} />
              </Field>
            </div>
          </CardBody>
        </Card>

        <Card className="xl:col-span-2">
          <CardHeader
            title={t('Alert thresholds')}
            description={t('When a value crosses its threshold, an alert is recorded on the system alerts page until the condition recovers. A zero value disables that check.')}
          />
          <CardBody>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <Field
                label={t('Channel success rate (%)')}
                htmlFor="ops-alert-channel-success-rate"
                hint={t('Alert when a channel success rate drops below this value. The default is 80.')}
                error={form.formState.errors.alert_channel_success_rate_percent?.message ? t(form.formState.errors.alert_channel_success_rate_percent.message) : undefined}
              >
                <Input id="ops-alert-channel-success-rate" type="number" min={0} max={100} {...form.register('alert_channel_success_rate_percent', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Channel latency (ms)')}
                htmlFor="ops-alert-channel-latency"
                hint={t('Alert when a channel average probe latency exceeds this value. The default is 10000.')}
                error={form.formState.errors.alert_channel_latency_ms?.message ? t(form.formState.errors.alert_channel_latency_ms.message) : undefined}
              >
                <Input id="ops-alert-channel-latency" type="number" min={0} max={3600000} {...form.register('alert_channel_latency_ms', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Disk usage (%)')}
                htmlFor="ops-alert-disk"
                hint={t('Alert when disk usage exceeds this percentage. The default is 90.')}
                error={form.formState.errors.alert_disk_usage_percent?.message ? t(form.formState.errors.alert_disk_usage_percent.message) : undefined}
              >
                <Input id="ops-alert-disk" type="number" min={0} max={100} {...form.register('alert_disk_usage_percent', { setValueAs: number })} />
              </Field>
              <Field
                label={t('Memory usage (%)')}
                htmlFor="ops-alert-memory"
                hint={t('Alert when memory usage exceeds this percentage. The default is 90.')}
                error={form.formState.errors.alert_memory_usage_percent?.message ? t(form.formState.errors.alert_memory_usage_percent.message) : undefined}
              >
                <Input id="ops-alert-memory" type="number" min={0} max={100} {...form.register('alert_memory_usage_percent', { setValueAs: number })} />
              </Field>
            </div>
          </CardBody>
        </Card>

        <Card className="xl:col-span-2">
          <CardHeader title={t('Call data')} description={t('Whether prompt and response content is retained with each call.')} />
          <CardBody className="space-y-4">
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
          </CardBody>
        </Card>
      </form>
    </div>
  )
}
