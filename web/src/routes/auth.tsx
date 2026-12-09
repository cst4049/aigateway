import { useState, type ReactNode } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Building2, KeyRound, LockKeyhole, ShieldCheck } from 'lucide-react'
import { api, ApiError, setCSRFToken } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import type { SessionResponse } from '@/lib/types'
import { BrandCopyright, BrandIcon, useBrandName } from '@/components/brand'
import { Button, Field, FieldError, Input } from '@/components/ui'
import { notifyError, notifySuccess } from '@/lib/notify'

const usernamePattern = /^[a-z0-9_]{3,32}$/
const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function AuthLayout(props: { title: string; subtitle: string; children: ReactNode; footer?: ReactNode }) {
  const { t } = useTranslation()
  const brand = useBrandName()
  return (
    <div className="grid min-h-screen lg:grid-cols-[1.05fr_1fr]">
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
})

type LoginValues = z.infer<typeof loginSchema>

export function LoginPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [formError, setFormError] = useState<string | null>(null)
  const form = useForm<LoginValues>({ resolver: zodResolver(loginSchema), defaultValues: { username: '', password: '' } })

  const login = useMutation({
    mutationFn: (values: LoginValues) => api<SessionResponse>('/auth/login', { method: 'POST', body: values }),
    onSuccess: (session) => {
      setCSRFToken(session.csrf_token)
      queryClient.setQueryData(queryKeys.session, session)
      void navigate({ to: session.user.must_change_password ? '/change-password' : '/dashboard' })
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field === 'username' || field === 'password') form.setError(field, { message })
        }
      }
      setFormError(error instanceof ApiError ? error.message : null)
      notifyError(error)
    },
  })

  return (
    <AuthLayout
      title={t('Welcome back')}
      subtitle={t('Sign in to manage your organizations and personal workspace.')}
      footer={
        <span>
          {t('No account yet?')}{' '}
          <Link to="/register" className="font-medium text-primary hover:underline">
            {t('Create an account')}
          </Link>
        </span>
      }
    >
      <form className="space-y-4" onSubmit={form.handleSubmit((values) => login.mutate(values))} noValidate>
        <Field label={t('Username')} htmlFor="login-username" error={form.formState.errors.username?.message ? t(form.formState.errors.username.message) : undefined}>
          <Input id="login-username" autoComplete="username" autoFocus {...form.register('username')} />
        </Field>
        <Field label={t('Password')} htmlFor="login-password" error={form.formState.errors.password?.message ? t(form.formState.errors.password.message) : undefined}>
          <Input id="login-password" type="password" autoComplete="current-password" {...form.register('password')} />
        </Field>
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
    email: z.string().refine((value) => !value || emailPattern.test(value), 'Enter a valid email address'),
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
  const form = useForm<RegisterValues>({
    resolver: zodResolver(registerSchema),
    defaultValues: { username: '', display_name: '', email: '', password: '', confirm_password: '' },
  })

  const register = useMutation({
    mutationFn: (values: RegisterValues) =>
      api<SessionResponse>('/auth/register', {
        method: 'POST',
        body: { username: values.username, display_name: values.display_name, email: values.email, password: values.password },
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

  return (
    <AuthLayout
      title={t('Create an account')}
      subtitle={t('Manage your personal space, organizations and access in one place.')}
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
        <Field label={t('Email (optional)')} htmlFor="register-email" error={form.formState.errors.email?.message ? t(form.formState.errors.email.message) : undefined}>
          <Input id="register-email" type="email" autoComplete="email" {...form.register('email')} />
        </Field>
        <Field label={t('Password')} htmlFor="register-password" hint={t('At least 8 characters.')} error={form.formState.errors.password?.message ? t(form.formState.errors.password.message) : undefined}>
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
