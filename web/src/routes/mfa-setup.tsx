import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { KeyRound, ShieldCheck, ShieldOff } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { MFAEnableResponse, MFASetupResponse, SessionResponse } from '@/lib/types'
import { Badge, Button, CopyButton, Field, Input, Spinner } from '@/components/ui'
import { AuthLayout } from '@/routes/auth'

const passwordSchema = z.object({
  password: z.string().min(1, 'Required'),
})
type PasswordValues = z.infer<typeof passwordSchema>

const codeSchema = z.object({
  code: z.string().min(1, 'Enter a verification code'),
})
type CodeValues = z.infer<typeof codeSchema>

const disableSchema = z.object({
  password: z.string().min(1, 'Required'),
  code: z.string().min(1, 'Enter a verification code'),
})
type DisableValues = z.infer<typeof disableSchema>

export function MFASetupPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const session = useSession()
  const [pendingSecret, setPendingSecret] = useState<MFASetupResponse | null>(null)
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null)

  const passwordForm = useForm<PasswordValues>({ resolver: zodResolver(passwordSchema), defaultValues: { password: '' } })
  const codeForm = useForm<CodeValues>({ resolver: zodResolver(codeSchema), defaultValues: { code: '' } })
  const disableForm = useForm<DisableValues>({ resolver: zodResolver(disableSchema), defaultValues: { password: '', code: '' } })

  const enrolled = session.data?.mfa_enrolled ?? false
  const required = session.data?.mfa_required ?? false

  const begin = useMutation({
    mutationFn: (values: PasswordValues) => api<MFASetupResponse>('/auth/mfa/setup', { method: 'POST', body: values }),
    onSuccess: (data) => {
      setPendingSecret(data)
      passwordForm.reset()
      codeForm.reset()
    },
    onError: (error) => {
      if (error instanceof ApiError) {
        if (error.fields?.password) passwordForm.setError('password', { message: error.fields.password })
        if (error.code === 'invalid_current_password') passwordForm.setError('password', { message: error.message })
        if (error.code === 'mfa_already_enabled') {
          void queryClient.invalidateQueries({ queryKey: queryKeys.session })
        }
      }
      notifyError(error)
    },
  })

  const enable = useMutation({
    mutationFn: (values: CodeValues) => api<MFAEnableResponse>('/auth/mfa/enable', { method: 'POST', body: values }),
    onSuccess: (data) => {
      setRecoveryCodes(data.recovery_codes)
      setPendingSecret(null)
      codeForm.reset()
      queryClient.setQueryData<SessionResponse>(queryKeys.session, (current) =>
        current ? { ...current, mfa_enrolled: true } : current,
      )
      void queryClient.invalidateQueries({ queryKey: queryKeys.sessions })
      notifySuccess(t('Two-factor authentication enabled'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'invalid_mfa_code') {
        codeForm.setError('code', { message: error.message })
      }
      if (error instanceof ApiError && error.code === 'mfa_not_enabled') {
        setPendingSecret(null)
        void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      }
      notifyError(error)
    },
  })

  const disable = useMutation({
    mutationFn: (values: DisableValues) =>
      api<{ ok: boolean }>('/auth/mfa/disable', {
        method: 'POST',
        body: { password: values.password, code: values.code },
      }),
    onSuccess: () => {
      queryClient.setQueryData<SessionResponse>(queryKeys.session, (current) =>
        current ? { ...current, mfa_enrolled: false } : current,
      )
      void queryClient.invalidateQueries({ queryKey: queryKeys.sessions })
      notifySuccess(t('Two-factor authentication disabled'))
      void navigate({ to: '/profile' })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        if (error.fields.password) disableForm.setError('password', { message: error.fields.password })
        if (error.fields.code) disableForm.setError('code', { message: error.fields.code })
      }
      if (error instanceof ApiError && error.code === 'invalid_current_password') {
        disableForm.setError('password', { message: error.message })
      }
      if (error instanceof ApiError && error.code === 'invalid_mfa_code') {
        disableForm.setError('code', { message: error.message })
      }
      notifyError(error)
    },
  })

  const logout = useMutation({
    mutationFn: () => api<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
    onSuccess: () => {
      queryClient.clear()
      window.location.assign('/login')
    },
    onError: (error) => notifyError(error),
  })

  if (!session.data) {
    return <div className="flex min-h-screen items-center justify-center"><Spinner /></div>
  }

  const footer = (
    <div className="flex flex-wrap items-center justify-between gap-3">
      {!required || enrolled ? (
        <Button asChild variant="outline" size="sm">
          <Link to="/profile">{t('Back to profile')}</Link>
        </Button>
      ) : <span />}
      <button
        type="button"
        className="text-sm font-medium text-primary hover:underline disabled:opacity-50"
        disabled={logout.isPending}
        onClick={() => logout.mutate()}
      >
        {t('Sign out')}
      </button>
    </div>
  )

  if (recoveryCodes) {
    return (
      <AuthLayout
        title={t('Recovery codes')}
        subtitle={t('These codes will not be shown again. Keep them somewhere safe.')}
        footer={
          <span className="text-xs">
            {t('Each code can be used once to sign in if you lose access to your authenticator app.')}
          </span>
        }
      >
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-2 rounded-xl border bg-muted/30 p-4 font-mono text-xs">
            {recoveryCodes.map((code) => (
              <span key={code} className="break-all">{code}</span>
            ))}
          </div>
          <div className="flex justify-end">
            <CopyButton value={recoveryCodes.join('\n')} label={t('Copy all')} />
          </div>
          <Button className="w-full" onClick={() => { void navigate({ to: '/profile' }) }}>
            <ShieldCheck className="size-4" aria-hidden="true" />
            {t('I have saved my recovery codes')}
          </Button>
        </div>
      </AuthLayout>
    )
  }

  if (enrolled) {
    return (
      <AuthLayout
        title={t('Two-factor authentication')}
        subtitle={t('Your account is protected by an authenticator app.')}
        footer={footer}
      >
        <div className="space-y-5">
          <div className="flex items-center justify-between gap-3 rounded-lg border bg-muted/30 p-3 text-sm">
            <span className="font-medium">{t('Two-factor authentication')}</span>
            <Badge tone="success">{t('Enabled')}</Badge>
          </div>
          {required ? (
            <p className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400">
              {t('Your platform policy requires two-factor authentication for this account, so it cannot be disabled here.')}
            </p>
          ) : (
            <form className="space-y-4" onSubmit={disableForm.handleSubmit((values) => disable.mutate(values))} noValidate>
              <p className="text-sm text-muted-foreground">
                {t('To disable two-factor authentication, confirm your password and a current code. You will then sign in with only your password.')}
              </p>
              <Field
                label={t('Password')}
                htmlFor="mfa-disable-password"
                error={disableForm.formState.errors.password?.message ? t(disableForm.formState.errors.password.message) : undefined}
              >
                <Input id="mfa-disable-password" type="password" autoComplete="current-password" {...disableForm.register('password')} />
              </Field>
              <Field
                label={t('Verification code')}
                htmlFor="mfa-disable-code"
                hint={t('Enter a code from your authenticator app or one of your recovery codes.')}
                error={disableForm.formState.errors.code?.message ? t(disableForm.formState.errors.code.message) : undefined}
              >
                <Input id="mfa-disable-code" autoComplete="one-time-code" {...disableForm.register('code')} />
              </Field>
              <Button type="submit" variant="danger" loading={disable.isPending}>
                <ShieldOff className="size-4" aria-hidden="true" />
                {t('Disable two-factor authentication')}
              </Button>
            </form>
          )}
        </div>
      </AuthLayout>
    )
  }

  if (pendingSecret) {
    return (
      <AuthLayout
        title={t('Enable two-factor authentication')}
        subtitle={t('Add this account to your authenticator app, then confirm the code it shows.')}
        footer={footer}
      >
        <div className="space-y-5">
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground">
              {t('If your app asks for a key, enter the secret below. It is only shown during setup.')}
            </p>
            <div className="flex items-center justify-between gap-3 rounded-lg border bg-muted/30 p-3">
              <code className="break-all font-mono text-sm">{pendingSecret.secret}</code>
              <CopyButton value={pendingSecret.secret} />
            </div>
          </div>
          <form className="space-y-4" onSubmit={codeForm.handleSubmit((values) => enable.mutate(values))} noValidate>
            <Field
              label={t('Verification code')}
              htmlFor="mfa-enable-code"
              hint={t('Enter the 6-digit code from your authenticator app.')}
              error={codeForm.formState.errors.code?.message ? t(codeForm.formState.errors.code.message) : undefined}
            >
              <Input id="mfa-enable-code" autoComplete="one-time-code" autoFocus {...codeForm.register('code')} />
            </Field>
            <Button type="submit" className="w-full" loading={enable.isPending}>
              <ShieldCheck className="size-4" aria-hidden="true" />
              {t('Enable two-factor authentication')}
            </Button>
          </form>
        </div>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      title={t('Enable two-factor authentication')}
      subtitle={required
        ? t('Your account must enable two-factor authentication before you continue.')
        : t('Protect your account with an authenticator app.')}
      footer={footer}
    >
      <form className="space-y-4" onSubmit={passwordForm.handleSubmit((values) => begin.mutate(values))} noValidate>
        <p className="text-sm text-muted-foreground">
          {t('Confirm your password to begin. You will then add the account to your authenticator app.')}
        </p>
        <Field
          label={t('Password')}
          htmlFor="mfa-setup-password"
          error={passwordForm.formState.errors.password?.message ? t(passwordForm.formState.errors.password.message) : undefined}
        >
          <Input id="mfa-setup-password" type="password" autoComplete="current-password" autoFocus {...passwordForm.register('password')} />
        </Field>
        <Button type="submit" className="w-full" loading={begin.isPending}>
          <KeyRound className="size-4" aria-hidden="true" />
          {t('Continue')}
        </Button>
      </form>
    </AuthLayout>
  )
}
