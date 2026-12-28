import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Building2, ClipboardList, Plus, Search, UserPlus } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDate, formatMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AdminOrg, AdminUser } from '@/lib/types'
import { Badge, Button, Card, EmptyState, Field, FieldError, Input, Modal, PageHeader, Pagination, Select, Spinner, Textarea } from '@/components/ui'
import { capitalize, cn } from '@/lib/utils'
import { AdminApplicationsPage } from './applications'

const orgSchema = z.object({
  name: z.string().trim().min(2, 'Organization name must be 2-64 characters').max(64, 'Organization name must be 2-64 characters'),
  description: z.string().max(500, 'Description must be 500 characters or fewer'),
})
type OrgValues = z.infer<typeof orgSchema>

const STATUSES = ['all', 'active', 'suspended'] as const

type OrganizationTab = 'organizations' | 'applications'

export function AdminOrganizationsPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<OrganizationTab>(() =>
    typeof window !== 'undefined' && window.location.hash === '#applications' ? 'applications' : 'organizations',
  )

  function selectTab(next: OrganizationTab) {
    setTab(next)
    if (typeof window !== 'undefined') {
      window.history.replaceState(null, '', next === 'applications' ? '#applications' : '#organizations')
    }
  }

  return (
    <div>
      <PageHeader
        title={t('Organization management')}
        description={t('Create organizations, assign owners, review applications and manage their lifecycle.')}
      />
      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Organization management')}>
        {([
          { value: 'organizations' as const, label: t('Organizations'), icon: Building2 },
          { value: 'applications' as const, label: t('Organization applications'), icon: ClipboardList },
        ]).map((item) => (
          <button
            key={item.value}
            id={`organizations-tab-${item.value}`}
            type="button"
            role="tab"
            aria-selected={tab === item.value}
            aria-controls={`organizations-panel-${item.value}`}
            onClick={() => selectTab(item.value)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              tab === item.value ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <item.icon className="size-4" aria-hidden="true" />
            {item.label}
          </button>
        ))}
      </div>
      <div role="tabpanel" id={`organizations-panel-${tab}`} aria-labelledby={`organizations-tab-${tab}`}>
        {tab === 'organizations' ? <OrganizationsTable /> : <AdminApplicationsPage embedded />}
      </div>
    </div>
  )
}

function OrganizationsTable() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [status, setStatus] = useState<string>('all')
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [owner, setOwner] = useState<AdminUser | null>(null)
  const [addingTo, setAddingTo] = useState<AdminOrg | null>(null)
  const [newMember, setNewMember] = useState<AdminUser | null>(null)
  const [newMemberRole, setNewMemberRole] = useState<'member' | 'admin'>('member')
  const [transferring, setTransferring] = useState<AdminOrg | null>(null)
  const [transferTo, setTransferTo] = useState<AdminUser | null>(null)

  const form = useForm<OrgValues>({
    resolver: zodResolver(orgSchema),
    defaultValues: { name: '', description: '' },
  })

  const orgs = useQuery({
    queryKey: queryKeys.adminOrgs(appliedSearch, status, page),
    queryFn: () => apiList<AdminOrg>(`/admin/organizations${buildQuery({ q: appliedSearch, status, page, page_size: 20 })}`),
  })

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['admin', 'orgs'] })

  const create = useMutation({
    mutationFn: (values: OrgValues) =>
      api<AdminOrg>('/admin/organizations', {
        method: 'POST',
        body: { name: values.name, description: values.description, owner_user_id: owner?.id },
      }),
    onSuccess: () => {
      notifySuccess(t('Organization created'))
      setCreateOpen(false)
      setOwner(null)
      form.reset()
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const setOrgStatus = useMutation({
    mutationFn: (input: { orgId: number; status: string }) =>
      api<{ ok: boolean }>(`/admin/organizations/${input.orgId}/status`, { method: 'PATCH', body: { status: input.status } }),
    onSuccess: () => {
      notifySuccess(t('Organization status updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const addMember = useMutation({
    mutationFn: (input: { orgId: number; userId: number; role: string }) =>
      api<{ ok: boolean }>(`/admin/organizations/${input.orgId}/members`, {
        method: 'POST',
        body: { user_id: input.userId, role: input.role },
      }),
    onSuccess: () => {
      notifySuccess(t('Member added'))
      setAddingTo(null)
      setNewMember(null)
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const transferOwner = useMutation({
    mutationFn: (input: { orgId: number; userId: number }) =>
      api<{ ok: boolean }>(`/admin/organizations/${input.orgId}/transfer-owner`, {
        method: 'POST',
        body: { user_id: input.userId },
      }),
    onSuccess: () => {
      notifySuccess(t('Ownership transferred'))
      setTransferring(null)
      setTransferTo(null)
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  return (
    <div>
      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              setAppliedSearch(search.trim())
              setPage(1)
            }}
          >
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
              <Input className="w-64 pl-9" value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t('Search organizations')} aria-label={t('Search')} />
            </div>
            <Select
              className="w-36"
              aria-label={t('Status')}
              value={status}
              onChange={(event) => {
                setStatus(event.target.value)
                setPage(1)
              }}
            >
              {STATUSES.map((value) => (
                <option key={value} value={value}>{t(capitalize(value))}</option>
              ))}
            </Select>
            <Button type="submit" variant="outline">{t('Search')}</Button>
          </form>
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Create organization')}
          </Button>
        </div>

        {orgs.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (orgs.data?.data.length ?? 0) === 0 ? (
          <EmptyState icon={<Building2 className="size-6" />} title={t('No organizations yet')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Organization')}</th>
                  <th className="px-5 py-3 font-medium">{t('Owner')}</th>
                  <th className="px-5 py-3 font-medium">{t('Members')}</th>
                  <th className="px-5 py-3 font-medium">{t('Balance')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Created')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {orgs.data?.data.map((org) => (
                  <tr key={org.id}>
                    <td className="px-5 py-3">
                      <p className="font-medium">{org.name}</p>
                      {org.description ? <p className="max-w-xs truncate text-xs text-muted-foreground">{org.description}</p> : null}
                    </td>
                    <td className="px-5 py-3">
                      <p>{org.owner_name || '—'}</p>
                      <p className="text-xs text-muted-foreground">@{org.owner_username || '—'}</p>
                    </td>
                    <td className="px-5 py-3 tabular-nums">{org.member_count}</td>
                    <td className="px-5 py-3 tabular-nums">{formatMicros(org.balance_micros, i18n.language)}</td>
                    <td className="px-5 py-3">
                      {/* Archived organizations predate the enabled/disabled
                          statuses; show them as disabled so an administrator can
                          move them to a current status. */}
                      <Select
                        className="h-8 w-32 text-xs"
                        aria-label={t('Status')}
                        value={org.status === 'archived' ? 'suspended' : org.status}
                        disabled={setOrgStatus.isPending}
                        onChange={(event) => setOrgStatus.mutate({ orgId: org.id, status: event.target.value })}
                      >
                        {STATUSES.filter((value) => value !== 'all').map((value) => (
                          <option key={value} value={value}>{t(capitalize(value))}</option>
                        ))}
                      </Select>
                    </td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDate(org.created_at, i18n.language)}</td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => { setAddingTo(org); setNewMember(null); setNewMemberRole('member') }}>
                          <UserPlus className="size-4" aria-hidden="true" />
                          <span className="hidden sm:inline">{t('Add member')}</span>
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => { setTransferring(org); setTransferTo(null) }}>
                          {t('Transfer owner')}
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={20} total={orgs.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={createOpen}
        title={t('Create organization')}
        description={t('The selected owner becomes the organization owner.')}
        onClose={() => setCreateOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>{t('Cancel')}</Button>
            <Button
              loading={create.isPending}
              disabled={!owner}
              onClick={form.handleSubmit((values) => create.mutate(values))}
            >
              {t('Create')}
            </Button>
          </>
        }
      >
        <form className="space-y-4" onSubmit={form.handleSubmit((values) => create.mutate(values))} noValidate>
          <Field label={t('Organization name')} htmlFor="admin-org-name" error={form.formState.errors.name?.message ? t(form.formState.errors.name.message) : undefined}>
            <Input id="admin-org-name" {...form.register('name')} />
          </Field>
          <Field label={t('Description')} htmlFor="admin-org-description" error={form.formState.errors.description?.message ? t(form.formState.errors.description.message) : undefined}>
            <Textarea id="admin-org-description" rows={3} {...form.register('description')} />
          </Field>
          <Field label={t('Owner')} hint={t('Search for the account that will own this organization.')}>
            <UserPicker selected={owner} onSelect={setOwner} />
          </Field>
          {!owner ? <FieldError message={t('Select an owner')} /> : null}
        </form>
      </Modal>

      <Modal
        open={Boolean(addingTo)}
        title={t('Add member')}
        description={addingTo?.name}
        onClose={() => setAddingTo(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setAddingTo(null)}>{t('Cancel')}</Button>
            <Button
              loading={addMember.isPending}
              disabled={!newMember}
              onClick={() => addingTo && newMember && addMember.mutate({ orgId: addingTo.id, userId: newMember.id, role: newMemberRole })}
            >
              {t('Add member')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('User')}>
            <UserPicker selected={newMember} onSelect={setNewMember} />
          </Field>
          <Field label={t('Role')} htmlFor="admin-member-role">
            <Select id="admin-member-role" value={newMemberRole} onChange={(event) => setNewMemberRole(event.target.value as 'member' | 'admin')}>
              <option value="member">{t('Member')}</option>
              <option value="admin">{t('Admin')}</option>
            </Select>
          </Field>
        </div>
      </Modal>

      <Modal
        open={Boolean(transferring)}
        title={t('Transfer owner')}
        description={transferring ? t('Transfer ownership of {{name}}', { name: transferring.name }) : undefined}
        onClose={() => setTransferring(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setTransferring(null)}>{t('Cancel')}</Button>
            <Button
              variant="danger"
              loading={transferOwner.isPending}
              disabled={!transferTo}
              onClick={() => transferring && transferTo && transferOwner.mutate({ orgId: transferring.id, userId: transferTo.id })}
            >
              {t('Transfer owner')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <p className="text-sm text-muted-foreground">
            {t('The target must already be an active member. The current owner becomes an organization admin.')}
          </p>
          <Field label={t('New owner')}>
            <UserPicker selected={transferTo} onSelect={setTransferTo} />
          </Field>
        </div>
      </Modal>
    </div>
  )
}

export function UserPicker(props: { selected: AdminUser | null; onSelect: (user: AdminUser | null) => void }) {
  const { t } = useTranslation()
  const [term, setTerm] = useState('')
  const [open, setOpen] = useState(false)
  const users = useQuery({
    // Only regular users can join an organization, so staff accounts never
    // appear in the picker even when their name matches the search.
    queryKey: ['admin', 'user-picker', term],
    queryFn: () => apiList<AdminUser>(`/admin/users${buildQuery({ q: term, role: 'normal', page: 1, page_size: 8 })}`),
    enabled: open,
  })

  if (props.selected) {
    return (
      <div className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2">
        <div className="min-w-0">
          <p className="truncate text-sm font-medium">{props.selected.display_name}</p>
          <p className="truncate text-xs text-muted-foreground">@{props.selected.username}</p>
        </div>
        <Button variant="ghost" size="sm" onClick={() => props.onSelect(null)}>{t('Change')}</Button>
      </div>
    )
  }

  return (
    <div
      className="relative"
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setOpen(false)
      }}
    >
      <Input
        value={term}
        placeholder={t('Search by username or display name')}
        aria-label={t('Search by username or display name')}
        onFocus={() => setOpen(true)}
        onChange={(event) => {
          setTerm(event.target.value)
          setOpen(true)
        }}
      />
      {open ? (
        <div className="absolute z-20 mt-1 max-h-56 w-full overflow-auto rounded-lg border bg-popover shadow-lg">
          {users.isPending ? (
            <div className="flex justify-center py-3"><Spinner /></div>
          ) : (users.data?.data.length ?? 0) === 0 ? (
            <p className="px-3 py-2 text-sm text-muted-foreground">{t('No users found')}</p>
          ) : (
            users.data?.data.map((user) => (
              <button
                key={user.id}
                type="button"
                className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-muted"
                onClick={() => {
                  props.onSelect(user)
                  setOpen(false)
                  setTerm('')
                }}
              >
                <span className="min-w-0">
                  <span className="block truncate font-medium">{user.display_name}</span>
                  <span className="block truncate text-xs text-muted-foreground">@{user.username}</span>
                </span>
                <Badge tone={user.status === 1 ? 'success' : 'danger'}>{t(user.status === 1 ? 'Active' : 'Disabled')}</Badge>
              </button>
            ))
          )}
        </div>
      ) : null}
    </div>
  )
}
