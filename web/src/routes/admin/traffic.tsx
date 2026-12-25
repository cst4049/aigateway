import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Gauge, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { errorText } from '@/i18n'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AdminTraffic, TenantTraffic, TenantTrafficOption, UserTraffic, UserTrafficOption } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner, statusTone } from '@/components/ui'
import { capitalize, cn } from '@/lib/utils'

interface TrafficDraft {
  tenant: TenantTraffic | null
  tenantId: string
  rpm: string
  tpm: string
}

interface UserTrafficDraft {
  user: UserTraffic | null
  userId: string
  rpm: string
  tpm: string
}

// AdminTrafficPage is the platform traffic-control page. It manages the upper
// bound every member of a tenant must stay within and the account-level limit
// of personal users outside organizations; a blank value means the matching
// global default applies. Organization limits and personal user limits are
// shown on separate tabs.
export function AdminTrafficPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<'organizations' | 'users'>('organizations')
  const [draft, setDraft] = useState<TrafficDraft | null>(null)
  const [clearing, setClearing] = useState<TenantTraffic | null>(null)
  const [search, setSearch] = useState('')
  const [formError, setFormError] = useState('')
  const [userDraft, setUserDraft] = useState<UserTrafficDraft | null>(null)
  const [clearingUser, setClearingUser] = useState<UserTraffic | null>(null)
  const [userSearch, setUserSearch] = useState('')
  const [userFormError, setUserFormError] = useState('')

  const traffic = useQuery({
    queryKey: ['admin', 'traffic'],
    queryFn: () => api<AdminTraffic>('/admin/traffic'),
  })

  // /admin/traffic only returns tenants and personal users that already have a
  // record. The Add dialogs need the full lists, so load them separately.
  const tenantList = useQuery({
    queryKey: ['admin', 'traffic-tenants'],
    queryFn: () => api<TenantTrafficOption[]>('/admin/traffic/tenants'),
  })

  const userList = useQuery({
    queryKey: ['admin', 'traffic-users'],
    queryFn: () => api<UserTrafficOption[]>('/admin/traffic/users'),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['admin', 'traffic'] })
    void queryClient.invalidateQueries({ queryKey: ['org', 'traffic'] })
    void queryClient.invalidateQueries({ queryKey: ['org', 'quota'] })
  }

  const save = useMutation({
    mutationFn: (values: TrafficDraft) => {
      const tenantId = values.tenant?.id ?? Number(values.tenantId)
      return api<TenantTraffic>(`/admin/traffic/organizations/${tenantId}`, {
        method: 'PATCH',
        // Empty inherits the platform default; zero blocks the tenant.
        body: {
          rpm: values.rpm === '' ? null : Number(values.rpm),
          tpm: values.tpm === '' ? null : Number(values.tpm),
        },
      })
    },
    onSuccess: (_result, values) => {
      notifySuccess(values.tenant ? t('Traffic limits updated') : t('Traffic limits created'))
      setDraft(null)
      setFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const clear = useMutation({
    mutationFn: (tenant: TenantTraffic) =>
      api<TenantTraffic>(`/admin/traffic/organizations/${tenant.id}`, {
        method: 'PATCH',
        body: { rpm: null, tpm: null },
      }),
    onSuccess: () => {
      notifySuccess(t('Traffic limits removed'))
      setClearing(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setClearing(null)
    },
  })

  const saveUser = useMutation({
    mutationFn: (values: UserTrafficDraft) => {
      const userId = values.user?.user_id ?? Number(values.userId)
      return api<UserTraffic>(`/admin/traffic/users/${userId}`, {
        method: 'PATCH',
        // Empty inherits the personal default; zero blocks the account.
        body: {
          rpm: values.rpm === '' ? null : Number(values.rpm),
          tpm: values.tpm === '' ? null : Number(values.tpm),
        },
      })
    },
    onSuccess: (_result, values) => {
      notifySuccess(values.user ? t('Traffic limits updated') : t('Traffic limits created'))
      setUserDraft(null)
      setUserFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const clearUser = useMutation({
    mutationFn: (user: UserTraffic) =>
      api<UserTraffic>(`/admin/traffic/users/${user.user_id}`, {
        method: 'PATCH',
        body: { rpm: null, tpm: null },
      }),
    onSuccess: () => {
      notifySuccess(t('Traffic limits removed'))
      setClearingUser(null)
      invalidate()
    },
    onError: (error) => {
      notifyError(error)
      setClearingUser(null)
    },
  })

  function openCreate() {
    setFormError('')
    setDraft({
      tenant: null,
      tenantId: '',
      rpm: '',
      tpm: '',
    })
  }

  function openEditor(tenant: TenantTraffic) {
    setFormError('')
    setDraft({
      tenant,
      tenantId: String(tenant.id),
      rpm: tenant.rpm == null ? '' : String(tenant.rpm),
      tpm: tenant.tpm == null ? '' : String(tenant.tpm),
    })
  }

  function submit() {
    if (!draft) {
      return
    }
    if (!draft.tenant && !draft.tenantId) {
      setFormError(t('Select a tenant'))
      return
    }
    if (draft.rpm === '' && draft.tpm === '') {
      setFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    setFormError('')
    save.mutate(draft)
  }

  function openUserCreate() {
    setUserFormError('')
    setUserDraft({
      user: null,
      userId: '',
      rpm: '',
      tpm: '',
    })
  }

  function openUserEditor(user: UserTraffic) {
    setUserFormError('')
    setUserDraft({
      user,
      userId: String(user.user_id),
      rpm: user.rpm == null ? '' : String(user.rpm),
      tpm: user.tpm == null ? '' : String(user.tpm),
    })
  }

  function submitUser() {
    if (!userDraft) {
      return
    }
    if (!userDraft.user && !userDraft.userId) {
      setUserFormError(t('Select a personal user'))
      return
    }
    if (userDraft.rpm === '' && userDraft.tpm === '') {
      setUserFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    setUserFormError('')
    saveUser.mutate(userDraft)
  }

  if (traffic.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (traffic.isError || !traffic.data) {
    return (
      <Card>
        <EmptyState icon={<Gauge className="size-6" />} title={t('Traffic control')} description={errorText(traffic.error)} />
      </Card>
    )
  }

  const defaults = traffic.data.defaults
  const term = search.trim().toLowerCase()
  // A configured limit is marked against the operations default: above it is
  // yellow, below it is green, equal stays unmarked.
  const limitMark = (value: number, base: number): { className?: string; title?: string } => {
    if (value <= 0 || value === base) {
      return {}
    }
    if (value > base) {
      return { className: 'font-medium text-amber-600 dark:text-amber-400', title: t('Above the platform default') }
    }
    return { className: 'font-medium text-emerald-600 dark:text-emerald-400', title: t('Below the platform default') }
  }
  // The table is the list of traffic-control records. A tenant without an
  // explicit limit has no record and is only offered when adding one.
  const allTenants = tenantList.data ?? []
  const recordIDs = new Set(traffic.data.tenants.map((tenant) => tenant.id))
  const availableTenants = allTenants.filter((tenant) => !recordIDs.has(tenant.id))
  const visibleTenants = term
    ? traffic.data.tenants.filter((tenant) => tenant.name.toLowerCase().includes(term))
    : traffic.data.tenants
  const userTerm = userSearch.trim().toLowerCase()
  const allUsers = userList.data ?? []
  const userRecordIDs = new Set(traffic.data.users.map((user) => user.user_id))
  const availableUsers = allUsers.filter((user) => !userRecordIDs.has(user.id))
  const visibleUsers = userTerm
    ? traffic.data.users.filter((user) =>
        (user.display_name || user.username).toLowerCase().includes(userTerm) ||
        user.username.toLowerCase().includes(userTerm))
    : traffic.data.users

  const tabs: { id: 'organizations' | 'users'; label: string }[] = [
    { id: 'organizations', label: t('Tenant traffic') },
    { id: 'users', label: t('Personal traffic') },
  ]
  const description = tab === 'organizations'
    ? t('Set request and token limits for tenants. Tenant administrators can then set member limits below their tenant limit, and users can cap their own API keys.')
    : t('Set account-level request and token limits for personal accounts, including organization members. Every personal API key of the user shares this limit; a user can cap individual keys below it.')

  return (
    <div>
      <PageHeader
        title={t('Traffic control')}
        description={description}
        actions={
          tab === 'organizations' ? (
            availableTenants.length > 0 ? (
              <Button onClick={openCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('Add tenant limit')}
              </Button>
            ) : undefined
          ) : (
            availableUsers.length > 0 ? (
              <Button onClick={openUserCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('Add personal limit')}
              </Button>
            ) : undefined
          )
        }
      />

      <div role="tablist" aria-label={t('Traffic control')} className="mb-6 flex flex-wrap gap-1 border-b">
        {tabs.map((item) => (
          <button
            key={item.id}
            id={`traffic-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            aria-controls={`traffic-panel-${item.id}`}
            onClick={() => setTab(item.id)}
            className={cn(
              'relative -mb-px border-b-2 px-4 py-2.5 text-sm font-medium transition-colors',
              tab === item.id
                ? 'border-primary text-foreground'
                : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            {item.label}
          </button>
        ))}
      </div>

      <div
        role="tabpanel"
        id={`traffic-panel-${tab}`}
        aria-labelledby={`traffic-tab-${tab}`}
      >
        {tab === 'organizations' ? (
          <>
            <div className="mb-6">
              <Card>
                <CardBody>
                  <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Default tenant limits')}</p>
                  <p className="mt-2 text-2xl font-semibold tabular-nums">{defaults.tenant_rpm.toLocaleString()} RPM</p>
                  <p className="mt-1 text-sm text-muted-foreground">{defaults.tenant_tpm.toLocaleString()} TPM</p>
                  <p className="mt-2 text-xs text-muted-foreground">{t('Applied to a tenant that has no limit of its own.')}</p>
                </CardBody>
              </Card>
            </div>

            <div className="mb-3 w-full max-w-xs">
              <Input
                type="search"
                value={search}
                placeholder={t('Search tenants')}
                aria-label={t('Search tenants')}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>

            <Card>
        {tenantList.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : traffic.data.tenants.length === 0 ? (
          allTenants.length === 0 ? (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No tenants yet')} description={t('Tenant limits can be configured after the first organization is created.')} />
          ) : (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No traffic limits yet')} description={t('Add a tenant limit to create a traffic-control record. Tenants without a record follow the platform defaults.')} />
          )
        ) : visibleTenants.length === 0 ? (
          <EmptyState icon={<Gauge className="size-6" />} title={t('No matching tenants')} description={t('Try a different search term.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Tenant')}</th>
                  <th className="px-5 py-3 font-medium">{t('Members')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured RPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured TPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Effective limits')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {visibleTenants.map((tenant) => (
                  <tr key={tenant.id}>
                    <td className="px-5 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{tenant.name}</span>
                        <Badge tone={statusTone(tenant.status)}>{t(capitalize(tenant.status))}</Badge>
                      </div>
                    </td>
                    <td className="px-5 py-3 tabular-nums text-muted-foreground">{tenant.member_count}</td>
                    <td className="px-5 py-3 tabular-nums">
                      {tenant.rpm == null ? (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      ) : tenant.rpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : (
                        <span {...limitMark(tenant.rpm, defaults.tenant_rpm)}>{tenant.rpm.toLocaleString()}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {tenant.tpm == null ? (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      ) : tenant.tpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : (
                        <span {...limitMark(tenant.tpm, defaults.tenant_tpm)}>{tenant.tpm.toLocaleString()}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {tenant.effective_rpm.toLocaleString()} RPM · {tenant.effective_tpm.toLocaleString()} TPM
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => openEditor(tenant)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setClearing(tenant)}
                          aria-label={t('Clear limit')}
                        >
                          <Trash2 className="size-4 text-danger" aria-hidden="true" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
            </Card>
          </>
        ) : (
          <>
            <div className="mb-6">
              <Card>
                <CardBody>
                  <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Default personal limits')}</p>
                  <p className="mt-2 text-2xl font-semibold tabular-nums">{defaults.user_rpm.toLocaleString()} RPM</p>
                  <p className="mt-1 text-sm text-muted-foreground">{defaults.user_tpm.toLocaleString()} TPM</p>
                  <p className="mt-2 text-xs text-muted-foreground">{t('Applied to personal users and API keys that have no limit of their own.')}</p>
                </CardBody>
              </Card>
            </div>

            <div className="mb-3 w-full max-w-xs">
              <Input
                type="search"
                value={userSearch}
                placeholder={t('Search personal users')}
                aria-label={t('Search personal users')}
                onChange={(event) => setUserSearch(event.target.value)}
              />
            </div>

            <Card>
              <CardHeader
                title={t('Personal user limits')}
                description={t('Set account-level request and token limits for personal accounts, including organization members. Every personal API key of the user shares this limit; a user can cap individual keys below it.')}
              />
        {userList.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : traffic.data.users.length === 0 ? (
          allUsers.length === 0 ? (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No personal users yet')} description={t('Personal limits can be configured after a regular account is created.')} />
          ) : (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No personal limits yet')} description={t('Add a personal limit to create a traffic-control record. Users without a record follow the platform personal default.')} />
          )
        ) : visibleUsers.length === 0 ? (
          <EmptyState icon={<Gauge className="size-6" />} title={t('No matching personal users')} description={t('Try a different search term.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Personal user')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured RPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured TPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Effective limits')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {visibleUsers.map((user) => (
                  <tr key={user.user_id}>
                    <td className="px-5 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{user.display_name || user.username}</span>
                        <span className="text-xs text-muted-foreground">@{user.username}</span>
                      </div>
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {user.rpm == null ? (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      ) : user.rpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : (
                        <span {...limitMark(user.rpm, defaults.user_rpm)}>{user.rpm.toLocaleString()}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {user.tpm == null ? (
                        <Badge tone="neutral">{t('Default')}</Badge>
                      ) : user.tpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : (
                        <span {...limitMark(user.tpm, defaults.user_tpm)}>{user.tpm.toLocaleString()}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {user.effective_rpm.toLocaleString()} RPM · {user.effective_tpm.toLocaleString()} TPM
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex justify-end gap-1">
                        <Button variant="ghost" size="sm" onClick={() => openUserEditor(user)} aria-label={t('Edit')}>
                          <Pencil className="size-4" aria-hidden="true" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setClearingUser(user)}
                          aria-label={t('Clear limit')}
                        >
                          <Trash2 className="size-4 text-danger" aria-hidden="true" />
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
            </Card>
          </>
        )}
      </div>

      <Modal
        open={draft !== null}
        title={draft?.tenant ? t('Set tenant traffic limits') : t('Add tenant limit')}
        description={draft?.tenant
          ? t('Limits for {{name}}. Leave a field empty to use the platform default.', { name: draft.tenant.name })
          : t('Choose a tenant and set its request and token limits. Leave a field empty to use the platform default.')}
        onClose={() => setDraft(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDraft(null)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{draft?.tenant ? t('Save') : t('Create')}</Button>
          </>
        }
      >
        {draft ? (
          <div className="space-y-4">
            {draft.tenant ? null : (
              <Field label={t('Tenant')} htmlFor="tenant-traffic-select">
                <Select
                  id="tenant-traffic-select"
                  value={draft.tenantId}
                  onChange={(event) => setDraft({ ...draft, tenantId: event.target.value })}
                >
                  <option value="">{t('Select a tenant')}</option>
                  {availableTenants.map((tenant) => (
                    <option key={tenant.id} value={tenant.id}>{tenant.name}</option>
                  ))}
                </Select>
              </Field>
            )}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Requests per minute (RPM)')} htmlFor="tenant-rpm" hint={t('Leave empty to use the tenant default; zero blocks calls.')}>
                <Input id="tenant-rpm" type="number" min={0} step="1" value={draft.rpm} onChange={(event) => setDraft({ ...draft, rpm: event.target.value })} />
              </Field>
              <Field label={t('Tokens per minute (TPM)')} htmlFor="tenant-tpm" hint={t('Leave empty to use the tenant default; zero blocks calls.')}>
                <Input id="tenant-tpm" type="number" min={0} step="1" value={draft.tpm} onChange={(event) => setDraft({ ...draft, tpm: event.target.value })} />
              </Field>
            </div>
            <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
              {t('Lowering the tenant limit is allowed at any time. Members and API keys configured above it keep their values but are marked red, and the tenant limit takes effect.')}
            </p>
            {formError ? <p className="text-sm text-danger">{formError}</p> : null}
          </div>
        ) : null}
      </Modal>

      <ConfirmDialog
        open={clearing !== null}
        title={t('Remove tenant traffic limits')}
        description={clearing ? t('Remove the traffic limits for {{name}}? The tenant falls back to the platform default.', { name: clearing.name }) : undefined}
        confirmLabel={t('Remove')}
        destructive
        pending={clear.isPending}
        onClose={() => setClearing(null)}
        onConfirm={() => { if (clearing) clear.mutate(clearing) }}
      />

      <Modal
        open={userDraft !== null}
        title={userDraft?.user ? t('Set personal traffic limits') : t('Add personal limit')}
        description={userDraft?.user
          ? t('Limits for {{name}}. Leave a field empty to use the personal default.', { name: userDraft.user.display_name || userDraft.user.username })
          : t('Choose a personal user and set their request and token limits. Leave a field empty to use the personal default.')}
        onClose={() => setUserDraft(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setUserDraft(null)}>{t('Cancel')}</Button>
            <Button loading={saveUser.isPending} onClick={submitUser}>{userDraft?.user ? t('Save') : t('Create')}</Button>
          </>
        }
      >
        {userDraft ? (
          <div className="space-y-4">
            {userDraft.user ? null : (
              <Field label={t('Personal user')} htmlFor="user-traffic-select">
                <Select
                  id="user-traffic-select"
                  value={userDraft.userId}
                  onChange={(event) => setUserDraft({ ...userDraft, userId: event.target.value })}
                >
                  <option value="">{t('Select a personal user')}</option>
                  {availableUsers.map((user) => (
                    <option key={user.id} value={user.id}>
                      {user.display_name || user.username} (@{user.username})
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Requests per minute (RPM)')} htmlFor="user-traffic-rpm" hint={t('Leave empty to use the personal default; zero blocks calls.')}>
                <Input id="user-traffic-rpm" type="number" min={0} step="1" value={userDraft.rpm} onChange={(event) => setUserDraft({ ...userDraft, rpm: event.target.value })} />
              </Field>
              <Field label={t('Tokens per minute (TPM)')} htmlFor="user-traffic-tpm" hint={t('Leave empty to use the personal default; zero blocks calls.')}>
                <Input id="user-traffic-tpm" type="number" min={0} step="1" value={userDraft.tpm} onChange={(event) => setUserDraft({ ...userDraft, tpm: event.target.value })} />
              </Field>
            </div>
            <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
              {t('The personal default is {{rpm}} RPM and {{tpm}} TPM. A user limit applies to every personal API key of the user; a lower account limit also caps keys configured above it.', {
                rpm: defaults.user_rpm.toLocaleString(),
                tpm: defaults.user_tpm.toLocaleString(),
              })}
            </p>
            {userFormError ? <p className="text-sm text-danger">{userFormError}</p> : null}
          </div>
        ) : null}
      </Modal>

      <ConfirmDialog
        open={clearingUser !== null}
        title={t('Remove personal traffic limits')}
        description={clearingUser ? t('Remove the traffic limits for {{name}}? The user falls back to the personal default.', { name: clearingUser.display_name || clearingUser.username }) : undefined}
        confirmLabel={t('Remove')}
        destructive
        pending={clearUser.isPending}
        onClose={() => setClearingUser(null)}
        onConfirm={() => { if (clearingUser) clearUser.mutate(clearingUser) }}
      />
    </div>
  )
}

