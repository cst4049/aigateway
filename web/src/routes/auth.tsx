import { useEffect, useState, type ReactNode } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Building2, KeyRound, LockKeyhole, RefreshCw, ShieldCheck } from 'lucide-react'
import { api, ApiError, setCSRFToken } from '@/lib/api'
import { queryKeys, useAuthConfig } from '@/lib/queries'
import type { CaptchaChallenge, LoginResponse, SessionResponse } from '@/lib/types'
import { BrandCopyright, BrandIcon, useBrandName } from '@/components/brand'
import { PublicAccountControl } from '@/components/public-shell'
import { AppTopBar } from '@/components/top-bar'
import { Button, Field, FieldError, Input } from '@/components/ui'
import { notifyError, notifySuccess } from '@/lib/notify'

const usernamePattern = /^[a-z0-9_]{3,32}$/
const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export function AuthLayout(props: { title: string; subtitle: string; children: ReactNode; footer?: ReactNode }) {
  const { t } = useTranslation()
  const brand = useBrandName()
  return (
    <div className="flex min-h-screen flex-col">
      {/* The shared top bar keeps the public pages reachable before signing in,
          so an account-less visitor is never trapped on the login screen. */}
      <AppTopBar account={<PublicAccountControl />} />
      <div className="grid flex-1 lg:grid-cols-[1.05fr_1fr]">
        <div className="relative hidden overflow-hidden bg-sidebar p-12 text-white lg:flex lg:flex-col lg:justify-between">
          <div className="absolute -left-24 top-24 size-72 rounded-full bg-indigo-600/20 blur-3xl" aria-hidden="true" />
          <div className="absolute -right-16 bottom-10 size-80 rounded-full bg-cyan-500/10 blur-3xl" aria-hidden="true" />
          <div className="relative flex items-center gap-3">
            <BrandIcon boxClassName="size-11 rounded-2xl bg-indigo-500/20 text-indigo-300" glyphClassName="size-6" />
            <div>
              <p className="text-sm font-semibold tracking-wide">{brand}</p>
              <p className="text-xs text-slate-400">{t('Personal workspace')} · {t('Organization workspace')}</p>
            </div>
          </div>
          <div className="relative max-w-md">
            <h1 className="text-3xl font-semibold leading-tight">{t('Manage your personal space, organizations and access in one place.')}</h1>
            <div className="mt-8 space-y-4 text-sm text-slate-300">
              <Feature icon={<ShieldCheck className="size-4" />} text={t('Each account can join at most {{count}} organizations.', { count: 3 })} />
              <Feature icon={<Building2 className="size-4" />} text={t('Organization workspace')} />
              <Feature icon={<KeyRound className="size-4" />} text={t('Profile and security')} />
            </div>
          </div>
          <p className="relative text-xs text-slate-500"><BrandCopyright /></p>
        </div>
        <div className="flex items-center justify-center px-4 py-10 sm:px-8">
          <div className="w-full max-w-sm">
            <div className="mb-8 lg:hidden">
              <BrandIcon boxClassName="size-11 rounded-2xl bg-accent text-accent-foreground" />
            </div>
            <h2 className="text-2xl font-semibold tracking-tight">{props.title}</h2>
            <p className="mt-1.5 text-sm text-muted-foreground">{props.subtitle}</p>
            <div className="mt-7">{props.children}</div>
            {props.footer ? <div className="mt-6 text-sm text-muted-foreground">{props.footer}</div> : null}
          </div>
        </div>
      </div>
    </div>
  )
}

function Feature(props: { icon: ReactNode; text: string }) {
  return (
    <div className="flex items-center gap-3">
      <span className="flex size-8 items-center justify-center rounded-lg bg-white/5 text-indigo-300">{props.icon}</span>
      <span>{props.text}</span>
    </div>
  )
}

const loginSchema = z.object({
  username: z.string().min(1, 'Enter username'),
  password: z.string().min(1, 'Enter password'),
  captcha_code: z.string(),
})

type LoginValues = z.infer<typeof loginSchema>

const mfaSchema = z.object({
  code: z.string().min(1, 'Enter a verification code'),
})

type MFAValues = z.infer<typeof mfaSchema>

export function LoginPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [formError, setFormError] = useState<string | null>(null)
  const [challenge, setChallenge] = useState<{ token: string; expiresIn: number } | null>(null)
  const [captchaNonce, setCaptchaNonce] = useState(0)
  const form = useForm<LoginValues>({ resolver: zodResolver(loginSchema), defaultValues: { username: '', password: '', captcha_code: '' } })
  const mfaForm = useForm<MFAValues>({ resolver: zodResolver(mfaSchema), defaultValues: { code: '' } })
  const authConfig = useAuthConfig()
  const captchaRequired = authConfig.data?.captcha_required ?? false

  const captcha = useQuery({
    queryKey: ['captcha', captchaNonce],
    queryFn: () => api<CaptchaChallenge>('/auth/captcha'),
    enabled: captchaRequired,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })

  const refreshCaptcha = () => {
    form.setValue('captcha_code', '')
    setCaptchaNonce((current) => current + 1)
  }

  const finish = (session: SessionResponse) => {
    setCSRFToken(session.csrf_token)
    queryClient.setQueryData(queryKeys.session, session)
    void navigate({ to: session.user.must_change_password ? '/change-password' : '/dashboard' })
  }

  const login = useMutation({
    mutationFn: (values: LoginValues) =>
      api<LoginResponse>('/auth/login', {
        method: 'POST',
        body: {
          username: values.username,
          password: values.password,
          captcha_id: captcha.data?.captcha_id ?? '',
          captcha_code: values.captcha_code,
        },
      }),
    onSuccess: (result) => {
      if ('challenge_token' in result) {
        setChallenge({ token: result.challenge_token, expiresIn: result.expires_in })
        mfaForm.reset()
        form.reset({ username: form.getValues('username'), password: '', captcha_code: '' })
        return
      }
      finish(result)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'username' || field === 'password') form.setError(field, { message })
        }
      }
      if (error instanceof ApiError && (error.code === 'invalid_captcha' || error.code === 'captcha_required')) {
        refreshCaptcha()
      }
      setFormError(error instanceof ApiError ? error.message : null)
      notifyError(error)
    },
  })

  const verify = useMutation({
    mutationFn: (values: MFAValues) =>
      api<SessionResponse>('/auth/mfa/verify', {
        method: 'POST',
        body: { challenge_token: challenge?.token ?? '', code: values.code },
      }),
    onSuccess: (session) => {
      setChallenge(null)
      finish(session)
    },
    onError: (error) => {
      if (error instanceof ApiError) {
        if (error.code === 'invalid_mfa_code') {
          mfaForm.setError('code', { message: error.message })
        } else if (error.code === 'mfa_challenge_expired') {
          setChallenge(null)
          mfaForm.reset()
          setFormError(error.message)
        }
      }
      notifyError(error)
    },
  })

  if (challenge) {
    return (
      <AuthLayout
        title={t('Two-factor verification')}
        subtitle={t('Enter the 6-digit code from your authenticator app, or one of your recovery codes.')}
        footer={
          <button
            type="button"
            className="font-medium text-primary hover:underline"
            onClick={() => {
              setChallenge(null)
              setFormError(null)
              mfaForm.reset()
            }}
          >
            {t('Back to sign in')}
          </button>
        }
      >
        <form className="space-y-4" onSubmit={mfaForm.handleSubmit((values) => verify.mutate(values))} noValidate>
          <Field
            label={t('Verification code')}
            htmlFor="login-mfa-code"
            hint={t('The verification expires in {{seconds}} seconds.', { seconds: challenge.expiresIn })}
            error={mfaForm.formState.errors.code?.message ? t(mfaForm.formState.errors.code.message) : undefined}
          >
            <Input id="login-mfa-code" autoComplete="one-time-code" autoFocus {...mfaForm.register('code')} />
          </Field>
          {formError ? <FieldError message={t(formError)} /> : null}
          <Button type="submit" className="w-full" loading={verify.isPending}>
            <ShieldCheck className="size-4" aria-hidden="true" />
            {t('Verify and sign in')}
          </Button>
        </form>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      title={t('Welcome back')}
      subtitle={t('Sign in to manage your organizations and personal workspace.')}
      footer={
        authConfig.data?.registration_enabled ? (
          <span>
            {t('No account yet?')}{' '}
            <Link to="/register" className="font-medium text-primary hover:underline">
              {t('Create an account')}
            </Link>
          </span>
        ) : null
      }
    >
      <form className="space-y-4" onSubmit={form.handleSubmit((values) => login.mutate(values))} noValidate>
        <Field label={t('Username')} htmlFor="login-username" error={form.formState.errors.username?.message ? t(form.formState.errors.username.message) : undefined}>
          <Input id="login-username" autoComplete="username" autoFocus {...form.register('username')} />
        </Field>
        <Field label={t('Password')} htmlFor="login-password" error={form.formState.errors.password?.message ? t(form.formState.errors.password.message) : undefined}>
          <Input id="login-password" type="password" autoComplete="current-password" {...form.register('password')} />
        </Field>
        {captchaRequired ? (
          <Field label={t('Verification code')} htmlFor="login-captcha" error={form.formState.errors.captcha_code?.message ? t(form.formState.errors.captcha_code.message) : undefined}>
            <div className="flex items-center gap-2">
              <Input id="login-captcha" autoComplete="off" className="flex-1" {...form.register('captcha_code')} />
              <button
                type="button"
                className="flex h-10 min-w-28 items-center justify-center overflow-hidden rounded-md border bg-white"
                onClick={refreshCaptcha}
                aria-label={t('Refresh captcha')}
                title={t('Refresh captcha')}
              >
                {captcha.isPending ? (
                  <RefreshCw className="size-4 animate-spin text-muted-foreground" aria-hidden="true" />
                ) : captcha.data ? (
                  <img src={captcha.data.image} alt={t('Captcha')} className="h-full w-full object-contain" />
                ) : (
                  <RefreshCw className="size-4 text-muted-foreground" aria-hidden="true" />
                )}
              </button>
            </div>
          </Field>
        ) : null}
        {formError ? <FieldError message={t(formError)} /> : null}
        <Button type="submit" className="w-full" loading={login.isPending}>
          <LockKeyhole className="size-4" aria-hidden="true" />
          {t('Sign in')}
        </Button>
      </form>
    </AuthLayout>
  )
}

const registerSchema = z
  .object({
    username: z.string().regex(usernamePattern, '3-32 lowercase letters, numbers or underscores'),
    display_name: z.string().max(64, 'Display name must be 1-64 characters'),
    email: z.string().min(1, 'Enter your email address').refine((value) => emailPattern.test(value), 'Enter a valid email address'),
    email_code: z.string().min(1, 'Enter the email verification code'),
    password: z.string().min(8, 'Password must be at least 8 characters'),
    confirm_password: z.string().min(1, 'Required'),
  })
  .refine((values) => values.password === values.confirm_password, {
    message: 'Passwords do not match',
    path: ['confirm_password'],
  })

type RegisterValues = z.infer<typeof registerSchema>

export function RegisterPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const authConfig = useAuthConfig()
  const [cooldown, setCooldown] = useState(0)
  const form = useForm<RegisterValues>({
    resolver: zodResolver(registerSchema),
    defaultValues: { username: '', display_name: '', email: '', email_code: '', password: '', confirm_password: '' },
  })

  useEffect(() => {
    if (cooldown <= 0) return
    const timer = window.setInterval(() => setCooldown((current) => (current <= 1 ? 0 : current - 1)), 1000)
    return () => window.clearInterval(timer)
  }, [cooldown])

  const requestCode = useMutation({
    mutationFn: (email: string) =>
      api<{ ok: boolean; resend_after: number }>('/auth/register/code', { method: 'POST', body: { email } }),
    onSuccess: (result) => {
      setCooldown(result.resend_after || 60)
      notifySuccess(t('Verification code sent'))
    },
    onError: (error) => notifyError(error),
  })

  const register = useMutation({
    mutationFn: (values: RegisterValues) =>
      api<SessionResponse>('/auth/register', {
        method: 'POST',
        body: {
          username: values.username,
          display_name: values.display_name,
          email: values.email,
          email_code: values.email_code,
          password: values.password,
        },
      }),
    onSuccess: (session) => {
      setCSRFToken(session.csrf_token)
      queryClient.setQueryData(queryKeys.session, session)
      notifySuccess(t('Create account'))
      void navigate({ to: '/dashboard' })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in form.getValues()) form.setError(field as keyof RegisterValues, { message })
        }
      }
      notifyError(error)
    },
  })

  const sendCode = () => {
    const email = form.getValues('email').trim()
    if (!emailPattern.test(email)) {
      form.setError('email', { message: t('Enter a valid email address') })
      return
    }
    requestCode.mutate(email)
  }

  if (authConfig.isPending) {
    return (
      <AuthLayout title={t('Create an account')} subtitle={t('Checking registration availability…')}>
        <div className="flex justify-center py-8"><span className="size-5 animate-spin rounded-full border-2 border-muted border-t-primary" /></div>
      </AuthLayout>
    )
  }

  if (!authConfig.data?.registration_enabled) {
    return (
      <AuthLayout
        title={t('Registration is closed')}
        subtitle={t('This platform does not accept self-service registration. Contact an administrator to create an account.')}
        footer={
          <Link to="/login" className="font-medium text-primary hover:underline">
            {t('Back to sign in')}
          </Link>
        }
      >
        <div className="rounded-lg border bg-muted/30 p-4 text-sm text-muted-foreground">
          {t('If you already have an account, sign in with your username and password.')}
        </div>
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      title={t('Create an account')}
      subtitle={t('Verify your email address to create a normal account.')}
      footer={
        <span>
          {t('Already have an account?')}{' '}
          <Link to="/login" className="font-medium text-primary hover:underline">
            {t('Sign in')}
          </Link>
        </span>
      }
    >
      <form className="space-y-4" onSubmit={form.handleSubmit((values) => register.mutate(values))} noValidate>
        <Field label={t('Username')} htmlFor="register-username" error={form.formState.errors.username?.message ? t(form.formState.errors.username.message) : undefined}>
          <Input id="register-username" autoComplete="username" {...form.register('username')} />
        </Field>
        <Field label={t('Display name (optional)')} htmlFor="register-display-name" error={form.formState.errors.display_name?.message ? t(form.formState.errors.display_name.message) : undefined}>
          <Input id="register-display-name" autoComplete="name" {...form.register('display_name')} />
        </Field>
        <Field label={t('Email')} htmlFor="register-email" hint={t('A six-digit verification code is sent to this address.')} error={form.formState.errors.email?.message ? t(form.formState.errors.email.message) : undefined}>
          <Input id="register-email" type="email" autoComplete="email" {...form.register('email')} />
        </Field>
        <Field label={t('Email verification code')} htmlFor="register-email-code" error={form.formState.errors.email_code?.message ? t(form.formState.errors.email_code.message) : undefined}>
          <div className="flex gap-2">
            <Input id="register-email-code" inputMode="numeric" autoComplete="one-time-code" className="flex-1" {...form.register('email_code')} />
            <Button type="button" variant="outline" loading={requestCode.isPending} disabled={cooldown > 0} onClick={sendCode}>
              {cooldown > 0 ? t('Resend in {{seconds}}s', { seconds: cooldown }) : t('Send code')}
            </Button>
          </div>
        </Field>
        <Field label={t('Password')} htmlFor="register-password" hint={t('At least 8 characters. The administrator may require more.')} error={form.formState.errors.password?.message ? t(form.formState.errors.password.message) : undefined}>
          <Input id="register-password" type="password" autoComplete="new-password" {...form.register('password')} />
        </Field>
        <Field label={t('Confirm new password')} htmlFor="register-confirm" error={form.formState.errors.confirm_password?.message ? t(form.formState.errors.confirm_password.message) : undefined}>
          <Input id="register-confirm" type="password" autoComplete="new-password" {...form.register('confirm_password')} />
        </Field>
        <Button type="submit" className="w-full" loading={register.isPending}>
          {t('Create account')}
        </Button>
      </form>
    </AuthLayout>
  )
}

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

export function ChangePasswordPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const form = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: { current_password: '', new_password: '', confirm_password: '' },
  })

  const change = useMutation({
    mutationFn: (values: PasswordValues) =>
      api<SessionResponse>('/auth/password', {
        method: 'POST',
        body: { current_password: values.current_password, new_password: values.new_password },
      }),
    onSuccess: (session) => {
      setCSRFToken(session.csrf_token)
      queryClient.setQueryData(queryKeys.session, session)
      notifySuccess(t('Password updated'))
      void navigate({ to: '/dashboard' })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in form.getValues()) form.setError(field as keyof PasswordValues, { message })
        }
      }
      notifyError(error)
    },
  })

  return (
    <AuthLayout
      title={t('Change password')}
      subtitle={t('You must change your password before continuing.')}
      footer={
        <span className="text-xs text-muted-foreground">
          {t('Set a new password for your account. The default administrator password must be changed on first sign-in.')}
        </span>
      }
    >
      <form className="space-y-4" onSubmit={form.handleSubmit((values) => change.mutate(values))} noValidate>
        <Field label={t('Current password')} htmlFor="change-current" error={form.formState.errors.current_password?.message ? t(form.formState.errors.current_password.message) : undefined}>
          <Input id="change-current" type="password" autoComplete="current-password" autoFocus {...form.register('current_password')} />
        </Field>
        <Field label={t('New password')} htmlFor="change-new" hint={t('At least 8 characters.')} error={form.formState.errors.new_password?.message ? t(form.formState.errors.new_password.message) : undefined}>
          <Input id="change-new" type="password" autoComplete="new-password" {...form.register('new_password')} />
        </Field>
        <Field label={t('Confirm new password')} htmlFor="change-confirm" error={form.formState.errors.confirm_password?.message ? t(form.formState.errors.confirm_password.message) : undefined}>
          <Input id="change-confirm" type="password" autoComplete="new-password" {...form.register('confirm_password')} />
        </Field>
        <Button type="submit" className="w-full" loading={change.isPending}>
          {t('Update password')}
        </Button>
      </form>
    </AuthLayout>
  )
}
