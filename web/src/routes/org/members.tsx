import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Search, ShieldMinus, ShieldPlus, Ticket, Trash2, UsersRound, type LucideIcon } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { MenuKeys } from '@/lib/menus'
import { formatDate } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { OrgMember, Unit } from '@/lib/types'
import { Badge, Button, Card, EmptyState, Input, Modal, Select, Spinner } from '@/components/ui'
import { cn } from '@/lib/utils'
import { orgRoleLabel, orgRoleRank } from '@/lib/roles'
import { useOrg } from './layout'
import { OrgInvitesPage } from './invites'

type OrgMemberTab = 'members' | 'invites'

export function OrgMembersPage(props: { initialTab?: OrgMemberTab }) {
  const { t } = useTranslation()
  const session = useSession()
  const { canManage } = useOrg()
  const [tab, setTab] = useState<OrgMemberTab>(props.initialTab ?? 'members')
  const orgPermissions = session.data?.org_menu_permissions ?? []
  const tabs: { id: OrgMemberTab; label: string; icon: LucideIcon }[] = [
    ...(!canManage || orgPermissions.includes(MenuKeys.orgMembers) ? [{ id: 'members' as const, label: 'Organization members', icon: UsersRound }] : []),
    ...(canManage && orgPermissions.includes(MenuKeys.orgInvites) ? [{ id: 'invites' as const, label: 'Invite codes', icon: Ticket }] : []),
  ]
  const activeTab = tabs.some((item) => item.id === tab) ? tab : (tabs[0]?.id ?? 'members')

  return (
    <div>
      {tabs.length > 1 ? (
        <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Organization members')}>
          {tabs.map((item) => (
            <button
              key={item.id}
              id={`org-members-tab-${item.id}`}
              type="button"
              role="tab"
              aria-selected={activeTab === item.id}
              aria-controls={`org-members-panel-${item.id}`}
              onClick={() => setTab(item.id)}
              className={cn(
                '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
                activeTab === item.id ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
            >
              <item.icon className="size-4" aria-hidden="true" />
              {t(item.label)}
            </button>
          ))}
        </div>
      ) : null}
      <div
        role="tabpanel"
        id={`org-members-panel-${activeTab}`}
        aria-labelledby={tabs.length > 1 ? `org-members-tab-${activeTab}` : undefined}
      >
        {activeTab === 'members' ? <OrgMembersPanel /> : <OrgInvitesPage />}
      </div>
    </div>
  )
}

function OrgMembersPanel() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const session = useSession()
  const { org, canManage } = useOrg()
  const [search, setSearch] = useState('')
  const [removing, setRemoving] = useState<OrgMember | null>(null)

  const members = useQuery({
    queryKey: queryKeys.orgMembers(org.id),
    queryFn: () => api<OrgMember[]>(`/orgs/${org.id}/members`),
  })
  const units = useQuery({
    queryKey: queryKeys.orgUnits(org.id),
    queryFn: () => api<Unit[]>(`/orgs/${org.id}/units`),
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.orgMembers(org.id) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.org(org.id) })
    void queryClient.invalidateQueries({ queryKey: queryKeys.session })
  }

  const setRole = useMutation({
    mutationFn: (input: { userId: number; role: 'admin' | 'unit_admin' | 'member' }) =>
      api<{ ok: boolean }>(`/orgs/${org.id}/members/${input.userId}/role`, { method: 'PATCH', body: { role: input.role } }),
    onSuccess: () => {
      notifySuccess(t('Role updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const setUnit = useMutation({
    mutationFn: (input: { userId: number; unitId: number | null }) =>
      api<{ ok: boolean }>(`/orgs/${org.id}/members/${input.userId}/unit`, {
        method: 'PATCH',
        body: { unit_id: input.unitId },
      }),
    onSuccess: () => {
      notifySuccess(t('Department updated'))
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const remove = useMutation({
    mutationFn: (userId: number) => api<{ ok: boolean }>(`/orgs/${org.id}/members/${userId}`, { method: 'DELETE' }),
    onSuccess: () => {
      notifySuccess(t('Member removed'))
      setRemoving(null)
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const rows = useMemo(() => {
    const list = members.data ?? []
    const term = search.trim().toLowerCase()
    if (!term) return list
    return list.filter((member) =>
      [member.username, member.display_name, member.email ?? ''].some((value) => value.toLowerCase().includes(term)),
    )
  }, [members.data, search])

  const currentUserId = session.data?.user.id
  const actorRank = orgRoleRank(org.my_role)

  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-4">
        <div>
          <h2 className="text-base font-semibold">{t('Members')}</h2>
          <p className="mt-1 text-sm text-muted-foreground">{t('Members are assigned to departments by organization admins.')}</p>
        </div>
        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
          <Input className="pl-9" placeholder={t('Search members')} value={search} onChange={(event) => setSearch(event.target.value)} aria-label={t('Search members')} />
        </div>
      </div>

      {members.isPending ? (
        <div className="flex justify-center py-12"><Spinner /></div>
      ) : rows.length === 0 ? (
        <EmptyState icon={<UsersRound className="size-6" />} title={t('No users in this organization')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">{t('Member')}</th>
                <th className="px-5 py-3 font-medium">{t('Role')}</th>
                <th className="px-5 py-3 font-medium">{t('Department')}</th>
                <th className="px-5 py-3 font-medium">{t('Joined')}</th>
                {canManage ? <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th> : null}
              </tr>
            </thead>
            <tbody className="divide-y">
              {rows.map((member) => {
                const targetRank = orgRoleRank(member.role)
                const editable = canManage && member.role !== 'owner' && targetRank < actorRank
                return (
                  <tr key={member.user_id} className={cn('align-middle', member.user_id === currentUserId && 'bg-accent/30')}>
                    <td className="px-5 py-3">
                      <p className="font-medium">
                        {member.display_name}
                        {member.user_id === currentUserId ? <span className="ml-2 text-xs text-muted-foreground">({t('You')})</span> : null}
                      </p>
                      <p className="text-xs text-muted-foreground">
                        @{member.username}
                        {member.email ? ` · ${member.email}` : ''}
                      </p>
                    </td>
                    <td className="px-5 py-3">
                      {editable ? (
                        <Select
                          className="h-8 w-32 text-xs"
                          aria-label={t('Change role')}
                          value={member.role}
                          disabled={setRole.isPending}
                          onChange={(event) => setRole.mutate({ userId: member.user_id, role: event.target.value as 'admin' | 'unit_admin' | 'member' })}
                        >
                          <option value="member">{t('Member')}</option>
                          <option value="unit_admin" disabled={!member.unit_id}>{t('Department administrator')}</option>
                          <option value="admin">{t('Admin')}</option>
                        </Select>
                      ) : (
                        <Badge tone={member.role === 'owner' ? 'success' : member.role === 'admin' ? 'accent' : member.role === 'unit_admin' ? 'warning' : 'neutral'}>
                          {t(orgRoleLabel(member.role))}
                        </Badge>
                      )}
                    </td>
                    <td className="px-5 py-3">
                      {canManage && member.user_id !== currentUserId ? (
                        <Select
                          className="h-8 w-44 text-xs"
                          aria-label={t('Department')}
                          value={member.unit_id ?? ''}
                          disabled={setUnit.isPending}
                          onChange={(event) =>
                            setUnit.mutate({ userId: member.user_id, unitId: event.target.value ? Number(event.target.value) : null })
                          }
                        >
                          <option value="">{t('Unassigned')}</option>
                          {units.data?.map((unit) => (
                            <option key={unit.id} value={unit.id}>{unit.path}</option>
                          ))}
                        </Select>
                      ) : (
                        <span className="text-muted-foreground">
                          {units.data?.find((unit) => unit.id === member.unit_id)?.path ?? t('Unassigned')}
                        </span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-muted-foreground">{formatDate(member.joined_at, i18n.language)}</td>
                    {canManage ? (
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          {editable ? (
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={setRole.isPending}
                              onClick={() => setRole.mutate({ userId: member.user_id, role: member.role === 'admin' ? 'member' : 'admin' })}
                            >
                              {member.role === 'admin' ? <ShieldMinus className="size-4" aria-hidden="true" /> : <ShieldPlus className="size-4" aria-hidden="true" />}
                              <span className="hidden sm:inline">{member.role === 'admin' ? t('Demote to member') : t('Promote to admin')}</span>
                            </Button>
                          ) : null}
                          {editable ? (
                            <Button variant="ghost" size="sm" onClick={() => setRemoving(member)}>
                              <Trash2 className="size-4 text-danger" aria-hidden="true" />
                              <span className="hidden sm:inline">{t('Remove')}</span>
                            </Button>
                          ) : null}
                        </div>
                      </td>
                    ) : null}
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <Modal
        open={Boolean(removing)}
        title={t('Remove member')}
        description={removing ? t('Remove {{name}} from this organization?', { name: removing.display_name }) : undefined}
        onClose={() => setRemoving(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setRemoving(null)}>{t('Cancel')}</Button>
            <Button variant="danger" loading={remove.isPending} onClick={() => removing && remove.mutate(removing.user_id)}>{t('Remove')}</Button>
          </>
        }
      >
        <p className="text-sm text-muted-foreground">{t('This action cannot be undone.')}</p>
      </Modal>
    </Card>
  )
}
