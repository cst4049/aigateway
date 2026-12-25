import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Gauge, Pencil, Plus, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { errorText } from '@/i18n'
import { notifyError, notifySuccess } from '@/lib/notify'
import { queryKeys } from '@/lib/queries'
import type { MemberTraffic, OrgMember, OrgTraffic } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, ConfirmDialog, EmptyState, Field, Input, Modal, PageHeader, Select, Spinner } from '@/components/ui'
import { orgRoleLabel } from '@/lib/roles'
import { useOrg } from './layout'

interface TrafficDraft {
  member: MemberTraffic | null
  memberId: string
  rpm: string
  tpm: string
}

// OrgTrafficPage is the tenant administrator's traffic-control page. Member
// limits stay within the tenant limit; a blank value inherits the tenant limit.
export function OrgTrafficPage() {
  const { t } = useTranslation()
  const { org, canManage } = useOrg()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<TrafficDraft | null>(null)
  const [clearing, setClearing] = useState<MemberTraffic | null>(null)
  const [search, setSearch] = useState('')
  const [formError, setFormError] = useState('')

  const traffic = useQuery({
    queryKey: ['org', 'traffic', org.id],
    queryFn: () => api<OrgTraffic>(`/orgs/${org.id}/traffic`),
  })

  // /orgs/:orgId/traffic only returns members that already have a record. The
  // Add dialog needs the full member list, so load it separately.
  const members = useQuery({
    queryKey: queryKeys.orgMembers(org.id),
    queryFn: () => api<OrgMember[]>(`/orgs/${org.id}/members`),
    enabled: canManage,
  })

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['org', 'traffic', org.id] })
    void queryClient.invalidateQueries({ queryKey: ['org', 'quota', org.id] })
  }

  const save = useMutation({
    mutationFn: (values: TrafficDraft) => {
      const userId = values.member?.user_id ?? Number(values.memberId)
      return api<MemberTraffic>(`/orgs/${org.id}/traffic/members/${userId}`, {
        method: 'PATCH',
        // Empty inherits the tenant limit; zero blocks the member.
        body: {
          rpm: values.rpm === '' ? null : Number(values.rpm),
          tpm: values.tpm === '' ? null : Number(values.tpm),
        },
      })
    },
    onSuccess: (_result, values) => {
      notifySuccess(values.member ? t('Traffic limits updated') : t('Traffic limits created'))
      setDraft(null)
      setFormError('')
      invalidate()
    },
    onError: (error) => notifyError(error),
  })

  const clear = useMutation({
    mutationFn: (member: MemberTraffic) =>
      api<MemberTraffic>(`/orgs/${org.id}/traffic/members/${member.user_id}`, {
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

  function openCreate() {
    setFormError('')
    setDraft({
      member: null,
      memberId: '',
      rpm: '',
      tpm: '',
    })
  }

  function openEditor(member: MemberTraffic) {
    setFormError('')
    setDraft({
      member,
      memberId: String(member.user_id),
      rpm: member.rpm == null ? '' : String(member.rpm),
      tpm: member.tpm == null ? '' : String(member.tpm),
    })
  }

  function submit() {
    if (!draft) {
      return
    }
    if (!draft.member && !draft.memberId) {
      setFormError(t('Select a member'))
      return
    }
    const rpm = draft.rpm === '' ? null : Number(draft.rpm)
    const tpm = draft.tpm === '' ? null : Number(draft.tpm)
    if (rpm === null && tpm === null) {
      setFormError(t('Enter an RPM or TPM limit.'))
      return
    }
    const tenant = traffic.data
    if (tenant && ((rpm != null && rpm > tenant.effective_rpm) || (tpm != null && tpm > tenant.effective_tpm))) {
      setFormError(t('The member limit cannot exceed the tenant limit of {{rpm}} RPM and {{tpm}} TPM.', {
        rpm: tenant.effective_rpm.toLocaleString(),
        tpm: tenant.effective_tpm.toLocaleString(),
      }))
      return
    }
    setFormError('')
    save.mutate(draft)
  }

  if (traffic.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (traffic.isError || !traffic.data) {
    return <EmptyState icon={<Gauge className="size-6" />} title={t('Traffic control')} description={errorText(traffic.error)} />
  }

  const data = traffic.data
  const term = search.trim().toLowerCase()
  // The table is the list of member traffic-control records. A member without
  // an explicit limit has no record and is only offered when adding one.
  const allMembers = members.data ?? []
  const recordIDs = new Set(data.members.map((member) => member.user_id))
  const availableMembers = allMembers.filter((member) => !recordIDs.has(member.user_id))
  const visibleMembers = term
    ? data.members.filter((member) =>
        (member.display_name || member.username).toLowerCase().includes(term) ||
        member.username.toLowerCase().includes(term))
    : data.members

  return (
    <div>
      <PageHeader
        title={t('Traffic control')}
        description={t('Set request and token limits for each member. New member limits cannot exceed the tenant limit; if the platform administrator later lowers the tenant limit, the smaller value takes effect and over-limit member settings are marked red.')}
        actions={canManage && availableMembers.length > 0 ? (
          <Button onClick={openCreate}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Add member limit')}
          </Button>
        ) : undefined}
      />

      <Card className="mb-6">
        <CardBody>
          <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Tenant limits')}</p>
          <p className="mt-2 text-2xl font-semibold tabular-nums">
            {data.effective_rpm.toLocaleString()} RPM · {data.effective_tpm.toLocaleString()} TPM
          </p>
          <p className="mt-2 text-xs text-muted-foreground">
            {data.rpm != null || data.tpm != null
              ? t('Configured by the platform administrator.')
              : t('The platform default applies while the tenant has no limit of its own.')}
          </p>
        </CardBody>
      </Card>

      {canManage && data.members.length > 0 ? (
        <div className="mb-3 w-full max-w-xs">
          <Input
            type="search"
            value={search}
            placeholder={t('Search members')}
            aria-label={t('Search members')}
            onChange={(event) => setSearch(event.target.value)}
          />
        </div>
      ) : null}

      <Card>
        <CardHeader title={t('Member limits')} description={t('Leave a member limit empty to inherit the tenant limit. Members can lower their own API-key limits below this value.')} />
        {canManage && members.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : data.members.length === 0 ? (
          canManage ? (
            allMembers.length === 0 ? (
              <EmptyState icon={<Gauge className="size-6" />} title={t('No members yet')} description={t('Invite members before setting traffic limits.')} />
            ) : (
              <EmptyState icon={<Gauge className="size-6" />} title={t('No traffic limits yet')} description={t("Add a member limit to create a traffic-control record. Members without a record follow the tenant limit.")} />
            )
          ) : (
            <EmptyState icon={<Gauge className="size-6" />} title={t('No member limit set')} description={t('Your API keys follow the tenant limit shown above.')} />
          )
        ) : visibleMembers.length === 0 ? (
          <EmptyState icon={<Gauge className="size-6" />} title={t('No matching members')} description={t('Try a different search term.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Member')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured RPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Configured TPM')}</th>
                  <th className="px-5 py-3 font-medium">{t('Effective limits')}</th>
                  {canManage ? <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th> : null}
                </tr>
              </thead>
              <tbody className="divide-y">
                {visibleMembers.map((member) => (
                  <tr key={member.user_id}>
                    <td className="px-5 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{member.display_name || member.username}</span>
                        <span className="text-xs text-muted-foreground">@{member.username}</span>
                        <Badge tone={member.role === 'owner' ? 'success' : member.role === 'admin' ? 'accent' : member.role === 'unit_admin' ? 'warning' : 'neutral'}>{t(orgRoleLabel(member.role))}</Badge>
                      </div>
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {member.rpm == null ? (
                        <Badge tone="neutral">{t('Tenant default')}</Badge>
                      ) : member.rpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : member.rpm > data.effective_rpm ? (
                        <span className="font-medium text-danger" title={t('Above the tenant limit; the tenant limit takes effect.')}>{member.rpm.toLocaleString()}</span>
                      ) : (
                        member.rpm.toLocaleString()
                      )}
                    </td>
                    <td className="px-5 py-3 tabular-nums">
                      {member.tpm == null ? (
                        <Badge tone="neutral">{t('Tenant default')}</Badge>
                      ) : member.tpm === 0 ? (
                        <Badge tone="warning">{t('Blocked')}</Badge>
                      ) : member.tpm > data.effective_tpm ? (
                        <span className="font-medium text-danger" title={t('Above the tenant limit; the tenant limit takes effect.')}>{member.tpm.toLocaleString()}</span>
                      ) : (
                        member.tpm.toLocaleString()
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {member.effective_rpm.toLocaleString()} RPM · {member.effective_tpm.toLocaleString()} TPM
                    </td>
                    {canManage ? (
                      <td className="px-5 py-3">
                        <div className="flex justify-end gap-1">
                          <Button variant="ghost" size="sm" onClick={() => openEditor(member)} aria-label={t('Edit')}>
                            <Pencil className="size-4" aria-hidden="true" />
                          </Button>
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setClearing(member)}
                            aria-label={t('Clear limit')}
                          >
                            <Trash2 className="size-4 text-danger" aria-hidden="true" />
                          </Button>
                        </div>
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={draft !== null}
        title={draft?.member ? t('Set member traffic limits') : t('Add member limit')}
        description={draft?.member
          ? t('Limits for {{name}}. Leave a field empty to inherit the tenant limit.', { name: draft.member.display_name || draft.member.username })
          : t('Choose a member and set their request and token limits. Leave a field empty to inherit the tenant limit.')}
        onClose={() => setDraft(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDraft(null)}>{t('Cancel')}</Button>
            <Button loading={save.isPending} onClick={submit}>{draft?.member ? t('Save') : t('Create')}</Button>
          </>
        }
      >
        {draft ? (
          <div className="space-y-4">
            {draft.member ? null : (
              <Field label={t('Member')} htmlFor="member-traffic-select">
                <Select
                  id="member-traffic-select"
                  value={draft.memberId}
                  onChange={(event) => setDraft({ ...draft, memberId: event.target.value })}
                >
                  <option value="">{t('Select a member')}</option>
                  {availableMembers.map((member) => (
                    <option key={member.user_id} value={member.user_id}>
                      {member.display_name || member.username} (@{member.username})
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Requests per minute (RPM)')} htmlFor="member-traffic-rpm" hint={t('Leave empty to inherit the tenant limit; zero blocks calls.')}>
                <Input id="member-traffic-rpm" type="number" min={0} max={data.effective_rpm} step="1" value={draft.rpm} onChange={(event) => setDraft({ ...draft, rpm: event.target.value })} />
              </Field>
              <Field label={t('Tokens per minute (TPM)')} htmlFor="member-traffic-tpm" hint={t('Leave empty to inherit the tenant limit; zero blocks calls.')}>
                <Input id="member-traffic-tpm" type="number" min={0} max={data.effective_tpm} step="1" value={draft.tpm} onChange={(event) => setDraft({ ...draft, tpm: event.target.value })} />
              </Field>
            </div>
            <p className="rounded-lg border bg-muted/30 p-3 text-xs text-muted-foreground">
              {t('The tenant limit is {{rpm}} RPM and {{tpm}} TPM. Member limits cannot exceed it.', {
                rpm: data.effective_rpm.toLocaleString(),
                tpm: data.effective_tpm.toLocaleString(),
              })}
            </p>
            {formError ? <p className="text-sm text-danger">{formError}</p> : null}
          </div>
        ) : null}
      </Modal>

      <ConfirmDialog
        open={clearing !== null}
        title={t('Remove member traffic limits')}
        description={clearing ? t('Remove the traffic limits for {{name}}? The member falls back to the tenant limit.', { name: clearing.display_name || clearing.username }) : undefined}
        confirmLabel={t('Remove')}
        destructive
        pending={clear.isPending}
        onClose={() => setClearing(null)}
        onConfirm={() => { if (clearing) clear.mutate(clearing) }}
      />
    </div>
  )
}
