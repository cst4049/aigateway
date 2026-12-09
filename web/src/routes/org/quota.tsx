import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Coins, Pencil } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatMicros, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { MemberQuota, OrgQuota } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Field, Input, Modal, PageHeader, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'
import { useOrg } from './layout'

interface QuotaDraft {
  user_id: number
  quota: string
  rpm: string
  tpm: string
  note: string
}

export function OrgQuotaPage() {
  const { t, i18n } = useTranslation()
  const { org, canManage } = useOrg()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<QuotaDraft | null>(null)
  const [formError, setFormError] = useState('')

  const quota = useQuery({
    queryKey: queryKeys.orgQuota(org.id),
    queryFn: () => api<OrgQuota>(`/orgs/${org.id}/quota`),
  })

  const saveQuota = useMutation({
    mutationFn: (payload: QuotaDraft) =>
      api<MemberQuota>(`/orgs/${org.id}/members/${payload.user_id}/quota`, {
        method: 'PATCH',
        body: {
          quota_micros: yuanToMicros(Number(payload.quota || 0)),
          rpm: Number(payload.rpm || 0),
          tpm: Number(payload.tpm || 0),
          note: payload.note,
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Member quota updated'))
      setDraft(null)
      setFormError('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgQuota(org.id) })
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgMembers(org.id) })
      void queryClient.invalidateQueries({ queryKey: ['admin', 'orgs'] })
    },
    onError: (error) => notifyError(error),
  })

  if (quota.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (quota.isError || !quota.data) {
    return <EmptyState icon={<Coins className="size-6" />} title={t('Quota and usage')} description={t('Could not load quota information.')} />
  }

  const data = quota.data

  function openEditor(member: MemberQuota) {
    setFormError('')
    setDraft({
      user_id: member.user_id,
      quota: member.quota_micros > 0 ? String(member.quota_micros / 1_000_000) : '',
      rpm: member.rpm > 0 ? String(member.rpm) : '',
      tpm: member.tpm > 0 ? String(member.tpm) : '',
      note: member.note ?? '',
    })
  }

  function submit() {
    if (!draft) {
      return
    }
    if (Number(draft.quota || 0) < 0) {
      setFormError(t('Enter an amount of zero or more'))
      return
    }
    setFormError('')
    saveQuota.mutate(draft)
  }

  return (
    <div>
      <PageHeader
        title={t('Quota and usage')}
        description={t('The organization wallet shows the total funded amount and is deducted only for actual usage. Assigning a member allowance moves no money; each member can spend up to their allowance, and the total allowances can never exceed the wallet.')}
      />

      <div className="mb-6 grid gap-4 sm:grid-cols-2">
        {data.balance_visible ? (
          <Card>
            <CardBody>
              <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Organization wallet')}</p>
              <p className="mt-2 text-2xl font-semibold tabular-nums">{formatMicros(data.balance_micros, i18n.language)}</p>
              <p className="mt-2 text-xs text-muted-foreground">{t('The total funded amount. Only actual usage is deducted.')}</p>
            </CardBody>
          </Card>
        ) : null}
        <Card>
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('My rate limits')}</p>
            <p className="mt-2 text-2xl font-semibold tabular-nums">{data.my_rpm > 0 ? `${data.my_rpm} RPM` : t('Unlimited')}</p>
            <p className="mt-2 text-xs text-muted-foreground">{data.my_tpm > 0 ? `${data.my_tpm.toLocaleString()} TPM` : t('Unlimited')}</p>
          </CardBody>
        </Card>
      </div>

      <Card className="mb-6">
        <CardHeader title={t('Member allowances')} description={t('Each member can spend up to their allowance; the wallet is charged only for actual usage. A member without an allowance cannot use the organization wallet.')} />
        {data.members.length === 0 ? (
          <EmptyState title={t('No members yet')} description={t('Invite members before assigning allowance.')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Member')}</th>
                  <th className="px-5 py-3 font-medium">{t('Department')}</th>
                  <th className="px-5 py-3 font-medium">{t('Allowance')}</th>
                  <th className="px-5 py-3 font-medium">{t('Used')}</th>
                  <th className="px-5 py-3 font-medium">{t('Remaining')}</th>
                  <th className="px-5 py-3 font-medium">RPM</th>
                  <th className="px-5 py-3 font-medium">TPM</th>
                  <th className="px-5 py-3 font-medium">{t('Note')}</th>
                  {canManage ? <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th> : null}
                </tr>
              </thead>
              <tbody className="divide-y">
                {data.members.map((member) => (
                  <tr key={member.user_id}>
                    <td className="px-5 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{member.display_name || member.username}</span>
                        <span className="text-xs text-muted-foreground">@{member.username}</span>
                        <Badge tone={member.role === 'member' ? 'neutral' : 'accent'}>{t(capitalize(member.role))}</Badge>
                      </div>
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">{member.unit_name || '—'}</td>
                    <td className="px-5 py-3 tabular-nums">{member.quota_micros > 0 ? formatMicros(member.quota_micros, i18n.language) : t('No allowance')}</td>
                    <td className="px-5 py-3 tabular-nums">{formatMicros(member.used_micros, i18n.language)}</td>
                    <td className="px-5 py-3 tabular-nums">
                      {member.quota_micros > 0 ? (
                        <span className={member.remaining_micros === 0 ? 'font-medium text-danger' : undefined}>
                          {formatMicros(member.remaining_micros, i18n.language)}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">{t('No allowance')}</span>
                      )}
                    </td>
                    <td className="px-5 py-3 tabular-nums">{member.rpm > 0 ? member.rpm : '—'}</td>
                    <td className="px-5 py-3 tabular-nums">{member.tpm > 0 ? member.tpm.toLocaleString() : '—'}</td>
                    <td className="max-w-[16rem] truncate px-5 py-3 text-xs text-muted-foreground" title={member.note}>{member.note || '—'}</td>
                    {canManage ? (
                      <td className="px-5 py-3 text-right">
                        <Button variant="ghost" size="sm" onClick={() => openEditor(member)}>
                          <Pencil className="size-4" aria-hidden="true" />
                          {t('Edit')}
                        </Button>
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Card>
        <CardHeader title={t('Usage history')} description={canManage ? t('Requests billed to this organization.') : t('Your requests billed to this organization.')} />
        <UsageTable entries={data.usage} showUser={canManage} />
      </Card>

      <Modal
        open={draft !== null}
        title={t('Set member quota')}
        description={t('An allowance caps how much this member can spend and cannot exceed the part of the wallet not already promised to other members. Assigning it moves no money; the wallet is charged only as the member uses it, and the consumed amount can never be reduced.')}
        onClose={() => setDraft(null)}
        footer={
          <>
            <Button variant="outline" onClick={() => setDraft(null)}>{t('Cancel')}</Button>
            <Button loading={saveQuota.isPending} onClick={submit}>{t('Save')}</Button>
          </>
        }
      >
        {draft ? (
          <div className="space-y-4">
            <Field label={t('Allowance (CNY)')} htmlFor="member-quota" hint={t('Zero removes the allowance; the member cannot use the organization wallet.')}>
              <Input id="member-quota" type="number" min="0" step="0.01" value={draft.quota} onChange={(event) => setDraft({ ...draft, quota: event.target.value })} />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('Requests per minute')} htmlFor="member-rpm" hint={t('Zero means unlimited.')}>
                <Input id="member-rpm" type="number" min="0" step="1" value={draft.rpm} onChange={(event) => setDraft({ ...draft, rpm: event.target.value })} />
              </Field>
              <Field label={t('Tokens per minute')} htmlFor="member-tpm" hint={t('Zero means unlimited.')}>
                <Input id="member-tpm" type="number" min="0" step="1" value={draft.tpm} onChange={(event) => setDraft({ ...draft, tpm: event.target.value })} />
              </Field>
            </div>
            <Field label={t('Note')} htmlFor="member-quota-note">
              <Input id="member-quota-note" maxLength={200} value={draft.note} onChange={(event) => setDraft({ ...draft, note: event.target.value })} />
            </Field>
            {formError ? <p className="text-sm text-danger">{formError}</p> : null}
          </div>
        ) : null}
      </Modal>
    </div>
  )
}

function capitalize(value: string): string {
  return value ? value[0].toUpperCase() + value.slice(1) : value
}
