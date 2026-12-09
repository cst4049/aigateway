import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { KeyRound, Plus, Search } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys, useSession } from '@/lib/queries'
import { formatDate, formatDateTime, formatMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AdminUser, Membership, PasswordResetResult, PlatformRole } from '@/lib/types'
import { canManageUser, platformRoleLabel, platformRoleTone } from '@/lib/roles'
import {
  Badge,
  Button,
  Card,
  CopyButton,
  EmptyState,
  Field,
  Input,
  Modal,
  PageHeader,
  Pagination,
  Select,
  Spinner,
  statusTone,
} from '@/components/ui'
import { capitalize } from '@/lib/utils'

const createUserSchema = z.object({
  username: z
    .string()
    .trim()
    .min(1, 'Username is required')
    .regex(/^[a-z0-9_]{3,32}$/, 'Use 3-32 lowercase letters, numbers or underscores'),
  display_name: z.string().trim().max(64, 'Display name must be 1-64 characters'),
  email: z.union([z.literal(''), z.email('Enter a valid email address')]),
  password: z
    .string()
    .min(8, 'Password must be at least 8 characters')
    .max(128, 'Password must be at most 128 characters'),
  role: z.enum(['normal', 'ops_admin', 'admin']),
})

type CreateUserValues = z.infer<typeof createUserSchema>

export function AdminUsersPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const session = useSession()
  const actorRole = session.data?.user.role
  const isAdmin = actorRole === 'admin'
  const canChooseRole = actorRole === 'admin' || actorRole === 'ops_admin'
  const [search, setSearch] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [page, setPage] = useState(1)
  const [resetting, setResetting] = useState<AdminUser | null>(null)
  const [resetResult, setResetResult] = useState<PasswordResetResult | null>(null)
  const [detail, setDetail] = useState<AdminUser | null>(null)
  const [createOpen, setCreateOpen] = useState(false)

  const createForm = useForm<CreateUserValues>({
    resolver: zodResolver(createUserSchema),
    defaultValues: { username: '', display_name: '', email: '', password: '', role: 'normal' },
  })

  const users = useQuery({
    queryKey: queryKeys.adminUsers(appliedSearch, page),
    queryFn: () => apiList<AdminUser>(`/admin/users${buildQuery({ q: appliedSearch, page, page_size: 20 })}`),
  })

  const detailQuery = useQuery({
    queryKey: detail ? queryKeys.adminUser(detail.id) : ['admin', 'user', 'none'],
    queryFn: () => api<{ user: AdminUser; memberships: Membership[] }>(`/admin/users/${detail?.id}`),
    enabled: Boolean(detail),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'users'] })
    if (detail) void queryClient.invalidateQueries({ queryKey: queryKeys.adminUser(detail.id) })
  }

  const setStatus = useMutation({
    mutationFn: (input: { userId: number; status: number }) =>
      api<{ ok: boolean }>(`/admin/users/${input.userId}/status`, { method: 'PATCH', body: { status: input.status } }),
    onSuccess: () => {
      notifySuccess(t('User status updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const setRole = useMutation({
    mutationFn: (input: { userId: number; role: PlatformRole }) =>
      api<{ ok: boolean }>(`/admin/users/${input.userId}/role`, { method: 'PATCH', body: { role: input.role } }),
    onSuccess: () => {
      notifySuccess(t('Role updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const resetPassword = useMutation({
    mutationFn: (userId: number) =>
      api<PasswordResetResult>(`/admin/users/${userId}/reset-password`, { method: 'POST' }),
    onSuccess: (result) => {
      setResetResult(result)
      notifySuccess(t('Password reset'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const createUser = useMutation({
    mutationFn: (values: CreateUserValues) =>
      api<AdminUser>('/admin/users', {
        method: 'POST',
        body: {
          username: values.username,
          display_name: values.display_name,
          email: values.email,
          password: values.password,
          role: canChooseRole ? values.role : 'normal',
        },
      }),
    onSuccess: () => {
      notifySuccess(t('User created'))
      setCreateOpen(false)
      createForm.reset()
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  return (
    <div>
      <PageHeader title={t('Users')} description={t('Search by username or display name')} />

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
          <form
            className="flex w-full max-w-md items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              setAppliedSearch(search.trim())
              setPage(1)
            }}
          >
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
              <Input className="pl-9" value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t('Search by username or display name')} aria-label={t('Search')} />
            </div>
            <Button type="submit" variant="outline">{t('Search')}</Button>
          </form>
          <Button size="sm" onClick={() => { createForm.reset(); setCreateOpen(true) }}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Create user')}
          </Button>
        </div>

        {users.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (users.data?.data.length ?? 0) === 0 ? (
          <EmptyState title={t('No users found')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('User')}</th>
                  <th className="px-5 py-3 font-medium">{t('Role')}</th>
                  <th className="px-5 py-3 font-medium">{t('Organizations')}</th>
                  <th className="px-5 py-3 font-medium">{t('Balance')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Last login')}</th>
                  <th className="px-5 py-3 font-medium">{t('Created')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {users.data?.data.map((user) => {
                  const isSelf = user.id === session.data?.user.id
                  const canManage = actorRole ? canManageUser(actorRole, user.role, isSelf) : false
                  return (
                    <tr key={user.id}>
                      <td className="px-5 py-3">
                        <button type="button" className="text-left" onClick={() => setDetail(user)}>
                          <p className="font-medium hover:text-primary">{user.display_name}</p>
                          <p className="text-xs text-muted-foreground">@{user.username}{user.email ? ` · ${user.email}` : ''}</p>
                        </button>
                      </td>
                      <td className="px-5 py-3">
                        {isAdmin && canManage ? (
                          <Select
                            className="h-8 w-32 text-xs"
                            aria-label={t('Role')}
                            value={user.role}
                            disabled={setRole.isPending}
                            onChange={(event) => setRole.mutate({ userId: user.id, role: event.target.value as PlatformRole })}
                          >
                            <option value="normal">{t('Normal user')}</option>
                            <option value="ops_admin">{t('Operations admin')}</option>
                            <option value="admin">{t('Administrator')}</option>
                          </Select>
                        ) : (
                          <Badge tone={platformRoleTone(user.role)}>{t(platformRoleLabel(user.role))}</Badge>
                        )}
                      </td>
                      <td className="px-5 py-3 tabular-nums">{user.organization_count}</td>
                      <td className="px-5 py-3 tabular-nums">{formatMicros(user.balance_micros, i18n.language)}</td>
                      <td className="px-5 py-3">
                        <Badge tone={statusTone(user.status === 1 ? 'active' : 'disabled')}>{t(user.status === 1 ? 'Active' : 'Disabled')}</Badge>
                      </td>
                      <td className="px-5 py-3 text-muted-foreground">{user.last_login_at ? formatDateTime(user.last_login_at, i18n.language) : t('Never')}</td>
                      <td className="px-5 py-3 text-muted-foreground">{formatDate(user.created_at, i18n.language)}</td>
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          {canManage ? (
                            <>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={setStatus.isPending}
                                onClick={() => setStatus.mutate({ userId: user.id, status: user.status === 1 ? 2 : 1 })}
                              >
                                {user.status === 1 ? t('Disable') : t('Enable')}
                              </Button>
                              <Button variant="ghost" size="sm" onClick={() => { setResetting(user); setResetResult(null) }}>
                                <KeyRound className="size-4" aria-hidden="true" />
                                <span className="hidden sm:inline">{t('Reset password')}</span>
                              </Button>
                            </>
                          ) : isSelf ? (
                            <Badge>{t('You')}</Badge>
                          ) : null}
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={20} total={users.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={createOpen}
        title={t('Create user')}
        description={t('Create an account manually. The user must change the password on first sign in.')}
        onClose={() => setCreateOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>{t('Cancel')}</Button>
            <Button
              loading={createUser.isPending}
              onClick={createForm.handleSubmit((values) => createUser.mutate(values))}
            >
              {t('Create')}
            </Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={createForm.handleSubmit((values) => createUser.mutate(values))} noValidate>
          <Field
            label={t('Username')}
            htmlFor="create-user-username"
            hint={t('Use 3-32 lowercase letters, numbers or underscores')}
            error={createForm.formState.errors.username?.message ? t(createForm.formState.errors.username.message) : undefined}
          >
            <Input id="create-user-username" autoComplete="off" {...createForm.register('username')} />
          </Field>
          <Field
            label={t('Display name')}
            htmlFor="create-user-display-name"
            hint={t('Leave empty to use the username')}
            error={createForm.formState.errors.display_name?.message ? t(createForm.formState.errors.display_name.message) : undefined}
          >
            <Input id="create-user-display-name" autoComplete="off" {...createForm.register('display_name')} />
          </Field>
          <Field
            label={`${t('Email')} (${t('Optional')})`}
            htmlFor="create-user-email"
            error={createForm.formState.errors.email?.message ? t(createForm.formState.errors.email.message) : undefined}
          >
            <Input id="create-user-email" type="email" autoComplete="off" {...createForm.register('email')} />
          </Field>
          <Field
            label={t('Initial password')}
            htmlFor="create-user-password"
            hint={t('The user must change it on the next sign in.')}
            error={createForm.formState.errors.password?.message ? t(createForm.formState.errors.password.message) : undefined}
          >
            <Input id="create-user-password" type="text" autoComplete="off" {...createForm.register('password')} />
          </Field>
          {canChooseRole ? (
            <Field label={t('Role')} htmlFor="create-user-role">
              <Select id="create-user-role" {...createForm.register('role')}>
                <option value="normal">{t('Normal user')}</option>
                <option value="ops_admin">{t('Operations admin')}</option>
                {isAdmin ? <option value="admin">{t('Administrator')}</option> : null}
              </Select>
            </Field>
          ) : null}
        </form>
      </Modal>

      <Modal
        open={Boolean(resetting)}
        title={resetting ? t('Reset password for {{name}}', { name: resetting.display_name }) : t('Reset password')}
        description={
          resetResult
            ? t('The temporary password is shown once. Share it securely or let the user read it from their email.')
            : t('A random temporary password is generated and the user must change it on the next sign in.')
        }
        onClose={() => { setResetting(null); setResetResult(null) }}
        footer={
          resetResult ? (
            <Button onClick={() => { setResetting(null); setResetResult(null) }}>{t('Close')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={() => setResetting(null)}>{t('Cancel')}</Button>
              <Button
                variant="danger"
                loading={resetPassword.isPending}
                onClick={() => resetting && resetPassword.mutate(resetting.id)}
              >
                <KeyRound className="size-4" aria-hidden="true" />
                {t('Generate temporary password')}
              </Button>
            </>
          )
        }
      >
        {resetResult ? (
          <div className="space-y-4">
            <div className="rounded-lg border bg-muted/30 p-3">
              <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t('Temporary password')}</p>
              <p className="mt-1 break-all font-mono text-lg font-semibold">{resetResult.temporary_password}</p>
              <div className="mt-2"><CopyButton value={resetResult.temporary_password} label={t('Copy password')} /></div>
            </div>
            <p className="text-sm text-muted-foreground">
              {resetResult.email_sent
                ? t('The temporary password was also sent to the account email address.')
                : t('No email was sent. The account has no email address or email delivery is not configured. Share the password securely.')}
            </p>
            <p className="rounded-lg border border-amber-300/60 bg-amber-50/60 p-3 text-xs text-amber-800">
              {t('This password cannot be viewed again after this dialog closes.')}
            </p>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('The platform generates a random password, revokes the account sessions and requires a password change at the next sign-in.')}
          </p>
        )}
      </Modal>

      <Modal
        open={Boolean(detail)}
        title={detail?.display_name ?? ''}
        description={detail ? `@${detail.username}` : undefined}
        onClose={() => setDetail(null)}
        wide
      >
        {detailQuery.isPending ? (
          <div className="flex justify-center py-6"><Spinner /></div>
        ) : (
          <div className="space-y-4 text-sm">
            <div className="grid grid-cols-2 gap-3">
              <Info label={t('Email')} value={detail?.email ?? '—'} />
              <Info label={t('Role')} value={t(detail ? platformRoleLabel(detail.role) : 'Normal user')} />
              <Info label={t('Status')} value={t(detail?.status === 1 ? 'Active' : 'Disabled')} />
              <Info label={t('Last login')} value={detail?.last_login_at ? formatDateTime(detail.last_login_at, i18n.language) : t('Never')} />
            </div>
            <div>
              <p className="mb-2 font-medium">{t('Memberships')}</p>
              {(detailQuery.data?.memberships.length ?? 0) === 0 ? (
                <p className="text-muted-foreground">{t('This user does not belong to any organization.')}</p>
              ) : (
                <ul className="divide-y rounded-lg border">
                  {detailQuery.data?.memberships.map((membership) => (
                    <li key={membership.organization_id} className="flex items-center justify-between gap-2 px-3 py-2">
                      <span>{membership.name}</span>
                      <Badge tone={membership.role === 'owner' ? 'success' : membership.role === 'admin' ? 'accent' : 'neutral'}>{t(capitalize(membership.role))}</Badge>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        )}
      </Modal>
    </div>
  )
}

function Info(props: { label: string; value: string }) {
  return (
    <div className="rounded-lg border px-3 py-2">
      <p className="text-xs text-muted-foreground">{props.label}</p>
      <p className="mt-0.5 font-medium">{props.value}</p>

    </div>
  )
}
