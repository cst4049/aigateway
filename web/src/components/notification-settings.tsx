import { useEffect, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellRing, Mail, MessageCircle, Save, Send, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { EmailNotificationSettings, NotificationChannel, NotificationSettings } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, Field, Input, Select, Spinner } from '@/components/ui'

type EmailForm = Omit<EmailNotificationSettings, 'configured' | 'password_set'>

const emptyEmail: EmailForm = {
  host: '',
  port: 587,
  username: '',
  from_address: '',
  from_name: '',
  tls_mode: 'starttls',
}

interface NotificationSettingsProps {
  /**
   * compact omits the outer page-level cards and is used inside the System
   * settings tab where each channel already gets its own section.
   */
  compact?: boolean
}

export function NotificationSettingsPanel(props: NotificationSettingsProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [wecom, setWecom] = useState('')
  const [dingtalk, setDingtalk] = useState('')
  const [dingtalkSecret, setDingtalkSecret] = useState('')
  const [email, setEmail] = useState<EmailForm>(emptyEmail)
  const [smtpPassword, setSMTPPassword] = useState('')
  const [testEmail, setTestEmail] = useState('')

  const settings = useQuery({
    queryKey: queryKeys.notificationSettings,
    queryFn: () => api<NotificationSettings>('/admin/announcement-settings'),
  })

  useEffect(() => {
    if (!settings.data) return
    setWecom('')
    setDingtalk('')
    setDingtalkSecret('')
    setSMTPPassword('')
    setEmail({
      host: settings.data.email.host,
      port: settings.data.email.port || 587,
      username: settings.data.email.username,
      from_address: settings.data.email.from_address,
      from_name: settings.data.email.from_name,
      tls_mode: settings.data.email.tls_mode || 'starttls',
    })
  }, [settings.data])

  const applyResult = (view: NotificationSettings) => {
    queryClient.setQueryData(queryKeys.notificationSettings, view)
    void queryClient.invalidateQueries({ queryKey: queryKeys.registrationSettings })
    void queryClient.invalidateQueries({ queryKey: queryKeys.authConfig })
  }

  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = {}
      if (wecom.trim()) body.wecom_webhook = wecom.trim()
      if (dingtalk.trim()) body.dingtalk_webhook = dingtalk.trim()
      if (dingtalkSecret.trim()) body.dingtalk_secret = dingtalkSecret.trim()
      if (email.host.trim()) {
        body.smtp_host = email.host.trim()
        body.smtp_port = email.port
        body.smtp_username = email.username.trim()
        body.smtp_from_address = email.from_address.trim()
        body.smtp_from_name = email.from_name.trim()
        body.smtp_tls_mode = email.tls_mode
        if (smtpPassword) body.smtp_password = smtpPassword
      }
      return api<NotificationSettings>('/admin/announcement-settings', { method: 'PATCH', body })
    },
    onSuccess: (view) => {
      applyResult(view)
      setWecom('')
      setDingtalk('')
      setDingtalkSecret('')
      setSMTPPassword('')
      notifySuccess(t('Notification settings saved'))
    },
    onError: (error) => notifyError(error),
  })

  const clearChannel = useMutation({
    mutationFn: (body: Record<string, string>) =>
      api<NotificationSettings>('/admin/announcement-settings', { method: 'PATCH', body }),
    onSuccess: (view) => {
      applyResult(view)
      notifySuccess(t('Notification channel removed'))
    },
    onError: (error) => notifyError(error),
  })

  const test = useMutation({
    mutationFn: (input: { channel: NotificationChannel; email?: string }) =>
      api<{ ok: boolean }>('/admin/announcement-settings/test', { method: 'POST', body: input }),
    onSuccess: () => notifySuccess(t('Test notification sent')),
    onError: (error) => notifyError(error),
  })

  if (settings.isPending) {
    return <div className="flex justify-center py-16"><Spinner /></div>
  }
  if (settings.isError || !settings.data) {
    return <p className="py-10 text-center text-sm text-muted-foreground">{t('Could not load the notification settings.')}</p>
  }

  const data = settings.data
  const container = (children: ReactNode) => (props.compact ? <div className="space-y-6">{children}</div> : <div className="grid gap-6 xl:grid-cols-2">{children}</div>)

  return (
    <form
      className="space-y-6"
      onSubmit={(event) => {
        event.preventDefault()
        save.mutate()
      }}
    >
      {container(
        <>
          <ChannelCard
            icon={<MessageCircle className="size-4" aria-hidden="true" />}
            title={t('WeCom notifications')}
            description={t('Send platform announcements to a WeCom group robot.')}
            configured={data.wecom_configured}
            hint={t('Paste the group robot webhook. Leave blank to keep the saved URL.')}
            value={wecom}
            onChange={setWecom}
            inputId="notify-wecom"
            placeholder={data.wecom_configured ? t('Saved. Enter a new webhook to replace it.') : 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...'}
            onTest={() => test.mutate({ channel: 'wecom' })}
            testing={test.isPending && test.variables?.channel === 'wecom'}
            onClear={() => clearChannel.mutate({ wecom_webhook: '' })}
            clearing={clearChannel.isPending}
          />

          <ChannelCard
            icon={<BellRing className="size-4" aria-hidden="true" />}
            title={t('DingTalk notifications')}
            description={t('Send platform announcements to a DingTalk group robot.')}
            configured={data.dingtalk_configured}
            hint={t('Paste the group robot webhook. Leave blank to keep the saved URL.')}
            value={dingtalk}
            onChange={setDingtalk}
            inputId="notify-dingtalk"
            placeholder={data.dingtalk_configured ? t('Saved. Enter a new webhook to replace it.') : 'https://oapi.dingtalk.com/robot/send?access_token=...'}
            onTest={() => test.mutate({ channel: 'dingtalk' })}
            testing={test.isPending && test.variables?.channel === 'dingtalk'}
            onClear={() => clearChannel.mutate({ dingtalk_webhook: '' })}
            clearing={clearChannel.isPending}
          >
            <Field
              label={t('Signing secret (optional)')}
              htmlFor="notify-dingtalk-secret"
              hint={t('Leave blank to keep the saved secret. Robots without a signing secret can leave this empty.')}
            >
              <Input
                id="notify-dingtalk-secret"
                type="password"
                autoComplete="off"
                value={dingtalkSecret}
                onChange={(event) => setDingtalkSecret(event.target.value)}
                placeholder={data.dingtalk_configured ? t('Saved') : t('SEC...')}
              />
            </Field>
          </ChannelCard>
        </>,
      )}

      <Card>
        <CardHeader
          title={
            <span className="flex items-center gap-2">
              <Mail className="size-4" aria-hidden="true" />
              {t('Email notifications')}
            </span>
          }
          description={t('Send verification codes, password resets and announcements through SMTP.')}
          actions={<Badge tone={data.email.configured ? 'success' : 'neutral'}>{t(data.email.configured ? 'Configured' : 'Not configured')}</Badge>}
        />
        <CardBody className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('SMTP host')} htmlFor="notify-smtp-host" hint={t('Hostname only, without a scheme or port.')}>
              <Input id="notify-smtp-host" value={email.host} onChange={(event) => setEmail({ ...email, host: event.target.value })} placeholder="smtp.example.com" autoComplete="off" />
            </Field>
            <Field label={t('Port')} htmlFor="notify-smtp-port">
              <Input
                id="notify-smtp-port"
                type="number"
                min={1}
                max={65535}
                value={email.port}
                onChange={(event) => setEmail({ ...email, port: Number(event.target.value) || 0 })}
              />
            </Field>
            <Field label={t('Username')} htmlFor="notify-smtp-username" hint={t('Leave empty for an unauthenticated relay.')}>
              <Input id="notify-smtp-username" value={email.username} onChange={(event) => setEmail({ ...email, username: event.target.value })} autoComplete="off" />
            </Field>
            <Field label={t('Password')} htmlFor="notify-smtp-password" hint={data.email.password_set ? t('A password is saved. Leave blank to keep it.') : undefined}>
              <Input
                id="notify-smtp-password"
                type="password"
                autoComplete="new-password"
                value={smtpPassword}
                onChange={(event) => setSMTPPassword(event.target.value)}
                placeholder={data.email.password_set ? t('Saved') : ''}
              />
            </Field>
            <Field label={t('Sender address')} htmlFor="notify-smtp-from" hint={t('The From address shown to recipients.')}>
              <Input id="notify-smtp-from" type="email" value={email.from_address} onChange={(event) => setEmail({ ...email, from_address: event.target.value })} autoComplete="off" />
            </Field>
            <Field label={t('Sender name')} htmlFor="notify-smtp-from-name">
              <Input id="notify-smtp-from-name" value={email.from_name} onChange={(event) => setEmail({ ...email, from_name: event.target.value })} autoComplete="off" />
            </Field>
            <Field label={t('Encryption')} htmlFor="notify-smtp-tls" hint={t('Authentication requires STARTTLS or TLS.')}>
              <Select id="notify-smtp-tls" value={email.tls_mode} onChange={(event) => setEmail({ ...email, tls_mode: event.target.value as EmailForm['tls_mode'] })}>
                <option value="starttls">{t('STARTTLS')}</option>
                <option value="ssl">{t('TLS (implicit)')}</option>
                <option value="none">{t('None')}</option>
              </Select>
            </Field>
          </div>

          <div className="flex flex-wrap items-end gap-3 rounded-lg border bg-muted/30 p-3">
            <Field label={t('Test recipient')} htmlFor="notify-test-email" hint={t('Leave empty to send the test to your account email.')}>
              <Input id="notify-test-email" type="email" value={testEmail} onChange={(event) => setTestEmail(event.target.value)} placeholder={t('you@example.com')} autoComplete="off" />
            </Field>
            <div className="flex gap-2 pb-0.5">
              <Button type="button" variant="outline" loading={test.isPending && test.variables?.channel === 'email'} onClick={() => test.mutate({ channel: 'email', email: testEmail.trim() || undefined })}>
                <Send className="size-4" aria-hidden="true" />
                {t('Send test email')}
              </Button>
              {data.email.configured ? (
                <Button type="button" variant="ghost" loading={clearChannel.isPending} onClick={() => clearChannel.mutate({ smtp_host: '' })}>
                  <Trash2 className="size-4" aria-hidden="true" />
                  {t('Remove')}
                </Button>
              ) : null}
            </div>
          </div>
          <p className="text-xs text-muted-foreground">
            {t('Save the configuration before testing. Test messages use the saved settings.')}
          </p>
        </CardBody>
      </Card>

      <div className="flex justify-end">
        <Button type="submit" loading={save.isPending}>
          <Save className="size-4" aria-hidden="true" />
          {t('Save changes')}
        </Button>
      </div>
    </form>
  )
}

function ChannelCard(props: {
  icon: ReactNode
  title: string
  description: string
  configured: boolean
  hint: string
  value: string
  onChange: (value: string) => void
  inputId: string
  placeholder: string
  onTest: () => void
  testing: boolean
  onClear: () => void
  clearing: boolean
  children?: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader
        title={
          <span className="flex items-center gap-2">
            {props.icon}
            {props.title}
          </span>
        }
        description={props.description}
        actions={<Badge tone={props.configured ? 'success' : 'neutral'}>{t(props.configured ? 'Configured' : 'Not configured')}</Badge>}
      />
      <CardBody className="space-y-4">
        <Field label={t('Webhook URL')} htmlFor={props.inputId} hint={props.hint}>
          <Input id={props.inputId} value={props.value} onChange={(event) => props.onChange(event.target.value)} placeholder={props.placeholder} autoComplete="off" />
        </Field>
        {props.children}
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" loading={props.testing} onClick={props.onTest}>
            <Send className="size-4" aria-hidden="true" />
            {t('Send test')}
          </Button>
          {props.configured ? (
            <Button type="button" variant="ghost" loading={props.clearing} onClick={props.onClear}>
              <Trash2 className="size-4" aria-hidden="true" />
              {t('Remove')}
            </Button>
          ) : null}
        </div>
        <p className="text-xs text-muted-foreground">{t('Save the configuration before testing. Test messages use the saved settings.')}</p>
      </CardBody>
    </Card>
  )
}
