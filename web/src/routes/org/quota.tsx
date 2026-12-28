import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Coins, Pencil, Plus } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatMicros, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { MemberQuota, OrgQuota, RechargeRecord } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Field, Input, Modal, PageHeader, Spinner } from '@/components/ui'
import { RechargeModal } from '@/components/llm/recharge-modal'
import { RechargeRecordsTable } from '@/components/llm/recharge-records'
import { cn } from '@/lib/utils'
import { orgRoleLabel } from '@/lib/roles'
import { useOrg } from './layout'

type QuotaTab = 'wallet' | 'members'

interface QuotaDraft {
  user_id: number
  // Empty string means unlimited (null on the server); "0" means no allowance.
  daily: string
  monthly: string
  note: string
}

export function OrgQuotaPage() {
  const { t } = useTranslation()
  const { org, canManage } = useOrg()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<QuotaTab>('wallet')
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
          daily_quota_micros: draftToMicros(payload.daily),
          monthly_quota_micros: draftToMicros(payload.monthly),
          note: payload.note,
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Member quota updated'))
      setDraft(null)
      setFormError('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgQuota(org.id) })
      void queryClient.invalidateQueries({ queryKey: ['admin', 'orgs'] })
    },
    onError: (error) => notifyError(error),
  })

  if (quota.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (quota.isError || !quota.data) {
    return <EmptyState icon={<Coins className="size-6" />} title={t('Quota management')} description={t('Could not load quota information.')} />
  }

  const data = quota.data
  const tabs: { id: QuotaTab; label: string }[] = [
    { id: 'wallet', label: t('Wallet quota') },
    { id: 'members', label: t('Member allowances') },
  ]

  function openEditor(member: MemberQuota) {
    setFormError('')
    setDraft({
      user_id: member.user_id,
      daily: member.daily_quota_micros == null ? '' : String(member.daily_quota_micros / 1_000_000),
      monthly: member.monthly_quota_micros == null ? '' : String(member.monthly_quota_micros / 1_000_000),
      note: member.note ?? '',
    })
  }

  function submit() {
    if (!draft) {
      return
    }
    if ((draft.daily !== '' && Number(draft.daily) < 0) || (draft.monthly !== '' && Number(draft.monthly) < 0)) {
      setFormError(t('Enter an amount of zero or more'))
      return
    }
    setFormError('')
    saveQuota.mutate(draft)
  }

  return (
    <div>
      <PageHeader
        title={t('Quota management')}
        description={t('Every member starts without allowance: a cap of zero blocks calls, null removes the limit, and a configured value is the CNY cap. The daily cap bounds a stolen key; the monthly cap bounds the whole month.')}
      />

      <div role="tablist" aria-label={t('Quota management')} className="mb-6 flex flex-wrap gap-1 border-b">
        {tabs.map((item) => (
          <button
            key={item.id}
            id={`quota-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            aria-controls={`quota-panel-${item.id}`}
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
        id={`quota-panel-${tab}`}
        aria-labelledby={`quota-tab-${tab}`}
      >
        {tab === 'wallet' ? <WalletQuotaTab data={data} canManage={canManage} /> : null}

        {tab === 'members' ? <MembersQuotaTab data={data} canManage={canManage} onEdit={openEditor} /> : null}
      </div>

      <Modal
        open={draft !== null}
        title={t('Set member quota')}
        description={t('The daily and monthly caps bound how much this member can spend. Assigning them moves no money; the wallet is charged only as the member uses it.')}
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
            <Field label={t('Daily quota (CNY)')} htmlFor="member-daily-quota" hint={t('Leave empty for no limit (unlimited); enter 0 for no allowance (calls are blocked).')}>
              <Input id="member-daily-quota" type="number" min="0" step="0.01" placeholder={t('Empty means unlimited')} value={draft.daily} onChange={(event) => setDraft({ ...draft, daily: event.target.value })} />
            </Field>
            <Field label={t('Monthly quota (CNY)')} htmlFor="member-monthly-quota" hint={t('Leave empty for no limit (unlimited); enter 0 for no allowance (calls are blocked).')}>
              <Input id="member-monthly-quota" type="number" min="0" step="0.01" placeholder={t('Empty means unlimited')} value={draft.monthly} onChange={(event) => setDraft({ ...draft, monthly: event.target.value })} />
            </Field>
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

// draftToMicros maps the editor input onto the nullable API value: an empty
// field lifts the limit (null), zero means no allowance.
function draftToMicros(value: string): number | null {
  if (value.trim() === '') {
    return null
  }
  return yuanToMicros(Number(value))
}

// WalletQuotaTab is the amount view: one quota-consumption card and one
// recharge card, in the same layout.
function WalletQuotaTab(props: { data: OrgQuota; canManage: boolean }) {
  const { t, i18n } = useTranslation()
  const data = props.data
  const myQuota = data.members[0]

  // A member without a configured cap makes the summed total meaningless, so
  // the totals then read as unlimited.
  const dailyUnlimited = data.members.some((member) => member.daily_quota_micros == null)
  const monthlyUnlimited = data.members.some((member) => member.monthly_quota_micros == null)
  const totalDailyCap = dailyUnlimited ? null : data.members.reduce((sum, member) => sum + (member.daily_quota_micros ?? 0), 0)
  const totalMonthlyCap = monthlyUnlimited ? null : data.members.reduce((sum, member) => sum + (member.monthly_quota_micros ?? 0), 0)

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <Card>
        <CardHeader
          title={t('Quota consumption')}
          description={props.canManage
            ? t("All members' usage against the summed caps of the current day and month. Each period resets automatically.")
            : t('Your usage against your own caps. Each period resets automatically.')}
        />
        <CardBody className="space-y-5">
          <div>
            <p className="mb-1.5 text-sm font-medium">{t('Daily spending')}</p>
            <QuotaBar
              used={props.canManage ? data.total_daily_used_micros : myQuota?.daily_used_micros ?? 0}
              total={props.canManage ? totalDailyCap : myQuota?.daily_quota_micros ?? null}
              language={i18n.language}
            />
          </div>
          <div>
            <p className="mb-1.5 text-sm font-medium">{t('Monthly spending')}</p>
            <QuotaBar
              used={props.canManage ? data.total_monthly_used_micros : myQuota?.monthly_used_micros ?? 0}
              total={props.canManage ? totalMonthlyCap : myQuota?.monthly_quota_micros ?? null}
              language={i18n.language}
            />
          </div>
        </CardBody>
      </Card>

      {props.canManage ? <RechargeCard balance={data.balance_micros} orgId={data.organization_id} /> : null}

      <div className="lg:col-span-2">
        <OrgRechargeRecords orgId={data.organization_id} />
      </div>
    </div>
  )
}

// OrgRechargeRecords lists the organization wallet's recharge history with the
// same columns as the administrator recharge management. Every member of the
// organization may read it; placing recharges stays an administrator action.
function OrgRechargeRecords(props: { orgId: number }) {
  const { t } = useTranslation()
  const records = useQuery({
    queryKey: ['org', 'recharges', props.orgId],
    queryFn: () => api<RechargeRecord[]>(`/orgs/${props.orgId}/wallet/recharges`),
  })
  return (
    <Card>
      <CardHeader title={t('Recharge records')} description={t('The latest completed recharges of the organization wallet. Unpaid orders are not kept.')} />
      <CardBody className="p-0">
        <RechargeRecordsTable records={records.data ?? []} isPending={records.isPending} />
      </CardBody>
    </Card>
  )
}

// MembersQuotaTab lists every member with daily and monthly progress bars
// that read "used / cap" in one value. Managers can edit the caps; the used
// amounts are computed from usage and never editable.
function MembersQuotaTab(props: {
  data: OrgQuota
  canManage: boolean
  onEdit: (member: MemberQuota) => void
}) {
  const { t, i18n } = useTranslation()
  const data = props.data

  return (
    <Card>
      <CardHeader
        title={t('Member allowances')}
        description={t('Each member can spend up to their daily and monthly caps; the wallet is charged only for actual usage. A member with both quotas at zero cannot use the organization wallet.')}
      />
      {data.members.length === 0 ? (
        <EmptyState title={t('No members yet')} description={t('Invite members before assigning allowance.')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">{t('Member')}</th>
                <th className="px-5 py-3 font-medium">{t('Department')}</th>
                <th className="px-5 py-3 font-medium">{t('Daily quota')}</th>
                <th className="px-5 py-3 font-medium">{t('Monthly quota')}</th>
                {props.canManage ? <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th> : null}
              </tr>
            </thead>
            <tbody className="divide-y">
              {data.members.map((member) => (
                <tr key={member.user_id}>
                  <td className="px-5 py-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{member.display_name || member.username}</span>
                      <span className="text-xs text-muted-foreground">@{member.username}</span>
                      <Badge tone={member.role === 'owner' ? 'success' : member.role === 'admin' ? 'accent' : member.role === 'unit_admin' ? 'warning' : 'neutral'}>{t(orgRoleLabel(member.role))}</Badge>
                    </div>
                  </td>
                  <td className="px-5 py-3 text-xs text-muted-foreground">{member.unit_name || '—'}</td>
                  <td className="min-w-[11rem] px-5 py-3">
                    <QuotaBar used={member.daily_used_micros} total={member.daily_quota_micros} language={i18n.language} />
                  </td>
                  <td className="min-w-[11rem] px-5 py-3">
                    <QuotaBar used={member.monthly_used_micros} total={member.monthly_quota_micros} language={i18n.language} />
                  </td>
                  {props.canManage ? (
                    <td className="px-5 py-3 text-right">
                      <Button variant="ghost" size="sm" onClick={() => props.onEdit(member)}>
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
  )
}

// QuotaBar renders one period's consumption as a progress bar with the used
// and total amounts combined into a single "used / total" value. A null cap
// is unlimited and shows only the consumed amount; a zero cap means the
// member has no allowance at all.
function QuotaBar(props: { used: number; total: number | null; language: string }) {
  const { t } = useTranslation()
  const total = props.total
  if (total == null) {
    return (
      <div className="text-sm tabular-nums">
        <span className="font-semibold">{formatMicros(props.used, props.language)}</span>
        <span className="text-muted-foreground"> · {t('No limit')}</span>
      </div>
    )
  }
  if (total === 0) {
    return <Badge tone="warning">{t('No allowance')}</Badge>
  }
  const percent = Math.min(100, Math.round((props.used / total) * 100))
  return (
    <div>
      <div className="mb-1.5 flex items-center justify-between text-sm tabular-nums">
        <span>
          <span className={props.used >= total ? 'font-medium text-danger' : 'font-semibold'}>{formatMicros(props.used, props.language)}</span>
          <span className="text-muted-foreground"> / {formatMicros(total, props.language)}</span>
        </span>
        <span className="text-xs text-muted-foreground">{percent}%</span>
      </div>
      <div
        className="h-2 w-full overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        aria-label={`${formatMicros(props.used, props.language)} / ${formatMicros(total, props.language)}`}
      >
        <div
          className={percent >= 100 ? 'h-full rounded-full bg-danger' : 'h-full rounded-full bg-primary'}
          style={{ width: `${percent}%` }}
        />
      </div>
    </div>
  )
}

function RechargeCard(props: { balance: number; orgId: number }) {
  const { t, i18n } = useTranslation()
  const [recharging, setRecharging] = useState(false)
  return (
    <Card>
      <CardHeader
        title={t('Recharge management')}
        description={t('The organization wallet pays for member usage. Recharge it with WeChat Pay or Alipay; the balance updates as soon as the payment is confirmed.')}
      />
      <CardBody className="space-y-4">
        <div className="rounded-lg border bg-muted/30 px-4 py-3">
          <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Organization wallet')}</p>
          <p className="mt-1 text-2xl font-semibold tabular-nums">{formatMicros(props.balance, i18n.language)}</p>
          <p className="mt-1 text-xs text-muted-foreground">{t('The total funded amount. Only actual usage is deducted.')}</p>
        </div>
        <Button className="w-full" onClick={() => setRecharging(true)}>
          <Plus className="size-4" aria-hidden="true" />
          {t('Recharge')}
        </Button>
        <RechargeModal
          open={recharging}
          onClose={() => setRecharging(false)}
          apiBase={`/orgs/${props.orgId}`}
          invalidateKeys={[queryKeys.orgQuota(props.orgId), ['org', 'recharges', props.orgId], ['admin', 'orgs']]}
        />
      </CardBody>
    </Card>
  )
}
