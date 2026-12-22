import { useEffect, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { BellRing, KeyRound, MonitorSmartphone, ShieldCheck, UserRound } from 'lucide-react'
import { api, ApiError, setCSRFToken } from '@/lib/api'
import { queryKeys, rememberSession, useSession } from '@/lib/queries'
import { formatDate, formatDateTime, MICROS_PER_CNY, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AlertRule, PublicSession, SessionInfo, SessionResponse, User } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Field, Input, PageHeader, Spinner } from '@/components/ui'
import { isStaffRole, platformRoleLabel } from '@/lib/roles'

const profileSchema = z.object({
  display_name: z.string().min(1, 'Display name must be 1-64 characters').max(64, 'Display name must be 1-64 characters'),
  email: z.string().refine((value) => !value || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value), 'Enter a valid email address'),
})
type ProfileValues = z.infer<typeof profileSchema>

const passwordSchema = z
  .object({
    current_password: z.string().min(1, 'Required'),
    new_password: z.string().min(8, 'Password must be at least 8 characters'),
    confirm_password: z.string().min(1, 'Required'),
  })
  .refine((values) => values.new_password === values.confirm_password, {
    message: 'Passwords do not match',
    path: ['confirm_password'],
  })
  .refine((values) => values.new_password !== values.current_password, {
    message: 'New password must be different from the current password',
    path: ['new_password'],
  })
type PasswordValues = z.infer<typeof passwordSchema>

export function ProfilePage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const session = useSession()

  const sessions = useQuery({
    queryKey: queryKeys.sessions,
    queryFn: () => api<SessionInfo[]>('/auth/sessions'),
  })

  const profileForm = useForm<ProfileValues>({
    resolver: zodResolver(profileSchema),
    values: session.data
      ? { display_name: session.data.user.display_name, email: session.data.user.email ?? '' }
      : { display_name: '', email: '' },
  })
  const passwordForm = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: { current_password: '', new_password: '', confirm_password: '' },
  })

  const updateProfile = useMutation({
    mutationFn: (values: ProfileValues) => api<User>('/me/profile', { method: 'PATCH', body: values }),
    onSuccess: (user) => {
      queryClient.setQueryData<SessionResponse>(queryKeys.session, (current) => (current ? { ...current, user } : current))
      queryClient.setQueryData<PublicSession>(queryKeys.publicSession, (current) =>
        current?.authenticated ? { ...current, user } : current,
      )
      notifySuccess(t('Profile updated'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'display_name' || field === 'email') profileForm.setError(field, { message })
        }
      }
      notifyError(error)
    },
  })

  const changePassword = useMutation({
    mutationFn: (values: PasswordValues) =>
      api<SessionResponse>('/auth/password', {
        method: 'POST',
        body: { current_password: values.current_password, new_password: values.new_password },
      }),
    onSuccess: (next) => {
      setCSRFToken(next.csrf_token)
      rememberSession(queryClient, next)
      passwordForm.reset()
      void queryClient.invalidateQueries({ queryKey: queryKeys.sessions })
      notifySuccess(t('Password updated'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in passwordForm.getValues()) passwordForm.setError(field as keyof PasswordValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const revoke = useMutation({
    mutationFn: (sessionId: string) => api<{ ok: boolean }>(`/auth/sessions/${sessionId}`, { method: 'DELETE' }),
    onSuccess: (_data, sessionId) => {
      const current = sessions.data?.find((item) => item.id === sessionId)
      notifySuccess(t('Session revoked'))
      if (current?.current) {
        queryClient.clear()
        void navigate({ to: '/login' })
        return
      }
      void queryClient.invalidateQueries({ queryKey: queryKeys.sessions })
    },
    onError: (error) => notifyError(error),
  })

  const revokeOthers = useMutation({
    mutationFn: () => api<{ ok: boolean }>('/auth/sessions/revoke-others', { method: 'POST' }),
    onSuccess: () => {
      notifySuccess(t('Other sessions revoked'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.sessions })
    },
    onError: (error) => notifyError(error),
  })

  if (!session.data) return <Spinner />

  const user = session.data.user

  return (
    <div>
      <PageHeader title={t('Profile and security')} description={t('Manage your personal space, organizations and access in one place.')} />

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader title={t('Profile information')} />
          <CardBody>
            <form className="space-y-4" onSubmit={profileForm.handleSubmit((values) => updateProfile.mutate(values))} noValidate>
              <Field label={t('Username')} htmlFor="profile-username">
                <Input id="profile-username" value={user.username} disabled readOnly />
              </Field>
              <Field
                label={t('Display name')}
                htmlFor="profile-display-name"
                error={profileForm.formState.errors.display_name?.message ? t(profileForm.formState.errors.display_name.message) : undefined}
              >
                <Input id="profile-display-name" {...profileForm.register('display_name')} />
              </Field>
              <Field
                label={t('Email')}
                htmlFor="profile-email"
                error={profileForm.formState.errors.email?.message ? t(profileForm.formState.errors.email.message) : undefined}
              >
                <Input id="profile-email" type="email" {...profileForm.register('email')} />
              </Field>
              <Button type="submit" loading={updateProfile.isPending}>
                <UserRound className="size-4" aria-hidden="true" />
                {t('Save profile')}
              </Button>
            </form>
          </CardBody>
        </Card>

        <Card>
          <CardHeader title={t('Account')} />
          <CardBody className="space-y-3 text-sm">
            <InfoRow label={t('Account')} value={user.username} />
            <InfoRow label={t('Role')} value={t(platformRoleLabel(user.role))} />
            <InfoRow label={t('Member since')} value={formatDate(user.created_at, i18n.language)} />
            <InfoRow label={t('Last login')} value={user.last_login_at ? formatDateTime(user.last_login_at, i18n.language) : t('Never')} />
            <InfoRow
              label={t('Status')}
              value={<Badge tone={user.status === 1 ? 'success' : 'danger'}>{t(user.status === 1 ? 'Active' : 'Disabled')}</Badge>}
            />
          </CardBody>
        </Card>
      </div>

      {isStaffRole(user.role) ? null : <BalanceAlertCard />}

      <Card className="mt-6">
        <CardHeader
          title={t('Change password')}
          description={t('Changing your password signs out other sessions.')}
          actions={<KeyRound className="size-5 text-muted-foreground" aria-hidden="true" />}
        />
        <CardBody>
          <form className="grid gap-4 sm:grid-cols-3" onSubmit={passwordForm.handleSubmit((values) => changePassword.mutate(values))} noValidate>
            <Field label={t('Current password')} htmlFor="profile-current" error={passwordForm.formState.errors.current_password?.message ? t(passwordForm.formState.errors.current_password.message) : undefined}>
              <Input id="profile-current" type="password" autoComplete="current-password" {...passwordForm.register('current_password')} />
            </Field>
            <Field label={t('New password')} htmlFor="profile-new" error={passwordForm.formState.errors.new_password?.message ? t(passwordForm.formState.errors.new_password.message) : undefined}>
              <Input id="profile-new" type="password" autoComplete="new-password" {...passwordForm.register('new_password')} />
            </Field>
            <Field label={t('Confirm new password')} htmlFor="profile-confirm" error={passwordForm.formState.errors.confirm_password?.message ? t(passwordForm.formState.errors.confirm_password.message) : undefined}>
              <Input id="profile-confirm" type="password" autoComplete="new-password" {...passwordForm.register('confirm_password')} />
            </Field>
            <div className="sm:col-span-3">
              <Button type="submit" loading={changePassword.isPending}>
                <ShieldCheck className="size-4" aria-hidden="true" />
                {t('Update password')}
              </Button>
            </div>
          </form>
        </CardBody>
      </Card>

      <Card className="mt-6">
        <CardHeader
          title={t('Active sessions')}
          actions={
            <Button variant="outline" size="sm" loading={revokeOthers.isPending} onClick={() => revokeOthers.mutate()}>
              {t('Revoke other sessions')}
            </Button>
          }
        />
        {sessions.isPending ? (
          <div className="flex justify-center py-8"><Spinner /></div>
        ) : (sessions.data?.length ?? 0) === 0 ? (
          <EmptyState icon={<MonitorSmartphone className="size-6" />} title={t('No active sessions')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Device')}</th>
                  <th className="px-5 py-3 font-medium">{t('IP address')}</th>
                  <th className="px-5 py-3 font-medium">{t('Last seen')}</th>
                  <th className="px-5 py-3 font-medium">{t('Expires')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {sessions.data?.map((item) => (
                  <tr key={item.id}>
                    <td className="px-5 py-3">
                      <span className="font-medium">{item.user_agent || t('Unknown')}</span>
                      {item.current ? <Badge tone="success" className="ml-2">{t('This device')}</Badge> : null}
                    </td>
                    <td className="px-5 py-3 text-muted-foreground">{item.ip || '—'}</td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDateTime(item.last_seen_at, i18n.language)}</td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDateTime(item.expires_at, i18n.language)}</td>
                    <td className="px-5 py-3 text-right">
                      <Button size="sm" variant="ghost" loading={revoke.isPending && revoke.variables === item.id} onClick={() => revoke.mutate(item.id)}>
                        {t('Revoke')}
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  )
}

function InfoRow(props: { label: string; value: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b pb-2 last:border-0 last:pb-0">
      <span className="text-muted-foreground">{props.label}</span>
      <span className="font-medium">{props.value}</span>
    </div>
  )
}

function BalanceAlertCard() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const rules = useQuery({
    queryKey: queryKeys.alertRules,
    queryFn: () => api<AlertRule[]>('/me/alert-rules'),
  })
  const [threshold, setThreshold] = useState('')
  const [error, setError] = useState('')
  const balanceRule = rules.data?.find((item) => item.metric === 'balance')

  useEffect(() => {
    if (!rules.data) return
    const rule = rules.data.find((item) => item.metric === 'balance')
    setThreshold(rule ? String(rule.threshold_micros / MICROS_PER_CNY) : '')
  }, [rules.data])

  const save = useMutation({
    mutationFn: (thresholdMicros: number) =>
      api<AlertRule>('/me/alert-rules', {
        method: 'POST',
        body: {
          scope: 'user',
          organization_id: 0,
          metric: 'balance',
          threshold_micros: thresholdMicros,
          enabled: true,
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Balance alert saved'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertRules })
      void queryClient.invalidateQueries({ queryKey: ['me', 'alerts'] })
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertUnread })
    },
    onError: (saveError) => {
      if (saveError instanceof ApiError && (saveError.fields?.threshold || saveError.fields?.threshold_micros)) {
        setError(t(saveError.fields.threshold || saveError.fields.threshold_micros || ''))
        return
      }
      notifyError(saveError)
    },
  })

  const remove = useMutation({
    mutationFn: (ruleId: number) => api<{ ok: boolean }>(`/me/alert-rules/${ruleId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Balance alert cleared'))
      setThreshold('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.alertRules })
    },
    onError: (removeError) => notifyError(removeError),
  })

  return (
    <Card className="mt-6">
      <CardHeader
        title={
          <span className="flex items-center gap-2">
            <BellRing className="size-5 text-muted-foreground" aria-hidden="true" />
            {t('Balance alert')}
          </span>
        }
        description={t('Get notified when your balance drops below the threshold.')}
      />
      <CardBody>
        {rules.isPending ? (
          <div className="flex justify-center py-8"><Spinner /></div>
        ) : (
          <form
            className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_auto] sm:items-end"
            onSubmit={(event) => {
              event.preventDefault()
              if (!threshold.trim()) {
                setError('')
                if (balanceRule) remove.mutate(balanceRule.id)
                return
              }
              const amount = Number(threshold)
              if (!Number.isFinite(amount) || amount <= 0) {
                setError(t('Choose an amount greater than zero'))
                return
              }
              setError('')
              save.mutate(yuanToMicros(amount))
            }}
            noValidate
          >
            <Field
              label={t('Threshold (CNY)')}
              htmlFor="profile-balance-threshold"
              hint={t('The alert fires once when the value drops below the threshold and re-arms after it recovers. Leave empty and save to turn it off.')}
              error={error || undefined}
            >
              <Input
                id="profile-balance-threshold"
                type="number"
                min="0.000001"
                step="0.000001"
                inputMode="decimal"
                value={threshold}
                onChange={(event) => setThreshold(event.target.value)}
              />
            </Field>
            <div className="flex items-center gap-3 pb-1">
              <Button type="submit" loading={save.isPending || remove.isPending}>
                {t('Save')}
              </Button>
            </div>
          </form>
        )}
      </CardBody>
    </Card>
  )
}
