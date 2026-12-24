import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { BarChart3, Coins, MessageCircle, Pencil, ScanLine, Settings2, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatCompactNumber, formatDate, formatMicros, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type {
  MemberQuota,
  MemberUsage,
  OrgQuota,
  OrgQuotaSettings,
  OrgUsageOverview,
  OverviewWindow,
} from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Field, Input, Modal, PageHeader, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'
import { TrendChart } from '@/components/charts/trend-chart'
import { cn } from '@/lib/utils'
import { orgRoleLabel } from '@/lib/roles'
import { useOrg } from './layout'

type QuotaTab = 'overview' | 'usage' | 'settings'

interface QuotaDraft {
  user_id: number
  quota: string
  note: string
}

interface SettingsDraft {
  cap: string
  monthlyReset: boolean
}

export function OrgQuotaPage() {
  const { t, i18n } = useTranslation()
  const { org, canManage } = useOrg()
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<QuotaTab>('overview')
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
          note: payload.note,
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Member quota updated'))
      setDraft(null)
      setFormError('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgQuota(org.id) })
      void queryClient.invalidateQueries({ queryKey: ['org', org.id, 'usage-overview'] })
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
    { id: 'overview', label: t('Quota overview') },
    { id: 'usage', label: t('Usage overview') },
    ...(canManage ? [{ id: 'settings' as const, label: t('Amount and quota settings') }] : []),
  ]

  function openEditor(member: MemberQuota) {
    setFormError('')
    setDraft({
      user_id: member.user_id,
      quota: member.quota_micros > 0 ? String(member.quota_micros / 1_000_000) : '',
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
        title={t('Quota management')}
        description={t('Manage the organization wallet, member allowances, and the monthly reset cycle in one place.')}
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
        {tab === 'overview' ? (
          <QuotaOverviewTab
            data={data}
            canManage={canManage}
            onEdit={openEditor}
            onOpenSettings={() => setTab('settings')}
          />
        ) : null}

        {tab === 'usage' ? <UsageOverviewTab orgId={org.id} canManage={canManage} /> : null}

        {tab === 'settings' && canManage ? (
          <QuotaSettingsTab key={`${data.quota_cap_micros}-${data.quota_reset_monthly}`} orgId={org.id} data={data} />
        ) : null}
      </div>

      <Modal
        open={draft !== null}
        title={t('Set member quota')}
        description={t('An allowance caps how much this member can spend and cannot exceed the unallocated organization quota or the part of the wallet not already promised to other members. Assigning it moves no money; the wallet is charged only as the member uses it.')}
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
            <p className="text-xs text-muted-foreground">
              {data.quota_cap_micros > 0
                ? t('At most {{amount}} can be assigned to this member.', {
                    amount: formatMicros(
                      data.unallocated_micros + (data.members.find((member) => member.user_id === draft.user_id)?.quota_micros ?? 0),
                      i18n.language,
                    ),
                  })
                : t('The organization has no quota limit configured.')}
            </p>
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

function QuotaOverviewTab(props: {
  data: OrgQuota
  canManage: boolean
  onEdit: (member: MemberQuota) => void
  onOpenSettings: () => void
}) {
  const { t, i18n } = useTranslation()
  const data = props.data
  const myQuota = data.members[0]
  const cycleText = quotaCycleText(data, i18n.language, t)
  const usedLabel = data.quota_reset_monthly ? t('Used in current cycle') : t('Total used')

  return (
    <div className="space-y-6">
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {props.canManage ? (
          <>
            <StatCard
              icon={<Wallet className="size-5" />}
              label={t('Current total amount')}
              value={formatMicros(data.balance_micros, i18n.language)}
              caption={t('The wallet balance available to this organization right now.')}
            />
            <StatCard
              icon={<Coins className="size-5" />}
              label={t('Allocated')}
              value={formatMicros(data.allocated_micros, i18n.language)}
              caption={t('{{count}} active members', { count: data.members.length })}
            />
            <StatCard
              icon={<BarChart3 className="size-5" />}
              label={t('Unallocated')}
              value={data.quota_cap_micros > 0 ? formatMicros(data.unallocated_micros, i18n.language) : '—'}
              caption={data.quota_cap_micros > 0
                ? t('Of {{amount}} total quota limit', { amount: formatMicros(data.quota_cap_micros, i18n.language) })
                : t('No quota limit configured')}
            />
            <StatCard
              icon={<BarChart3 className="size-5" />}
              label={usedLabel}
              value={formatMicros(data.total_used_micros, i18n.language)}
              caption={cycleText}
            />
          </>
        ) : (
          <>
            <StatCard
              icon={<Coins className="size-5" />}
              label={t('My allowance')}
              value={myQuota && myQuota.quota_micros > 0 ? formatMicros(myQuota.quota_micros, i18n.language) : t('No allowance')}
              caption={t('Assigning an allowance moves no money; the wallet is charged only for actual usage.')}
            />
            <StatCard
              icon={<BarChart3 className="size-5" />}
              label={usedLabel}
              value={formatMicros(myQuota?.used_micros ?? 0, i18n.language)}
              caption={cycleText}
            />
            <StatCard
              icon={<Wallet className="size-5" />}
              label={t('Remaining')}
              value={myQuota && myQuota.quota_micros > 0 ? formatMicros(myQuota.remaining_micros, i18n.language) : '—'}
              caption={t('Calls are blocked when the remaining allowance reaches zero.')}
            />
          </>
        )}
      </div>

      {props.canManage ? (
        <Card>
          <CardHeader
            title={t('Organization quota pool')}
            description={t('The total allowance that can be assigned to members. It is separate from the wallet balance.')}
            actions={
              <Button variant="outline" size="sm" onClick={props.onOpenSettings}>
                <Settings2 className="size-4" aria-hidden="true" />
                {t('Manage settings')}
              </Button>
            }
          />
          <CardBody className="space-y-4">
            {data.quota_cap_micros > 0 ? (
              <>
                <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
                  <span>{t('Allocated')}</span>
                  <span className="tabular-nums text-muted-foreground">
                    {formatMicros(data.allocated_micros, i18n.language)} / {formatMicros(data.quota_cap_micros, i18n.language)}
                  </span>
                </div>
                <div
                  className="h-2 overflow-hidden rounded-full bg-muted"
                  role="img"
                  aria-label={t('{{percent}}% of the total quota limit is allocated', {
                    percent: data.quota_cap_micros > 0 ? Math.round((data.allocated_micros / data.quota_cap_micros) * 100) : 0,
                  })}
                >
                  <div
                    className="h-full rounded-r-[4px] bg-[var(--chart-series-1)]"
                    style={{ width: `${data.quota_cap_micros > 0 ? Math.min(100, (data.allocated_micros / data.quota_cap_micros) * 100) : 0}%` }}
                  />
                </div>
              </>
            ) : (
              <p className="text-sm text-muted-foreground">
                {t('No quota limit is configured. Member allowances are bounded only by the wallet balance.')}
              </p>
            )}
            <div className="flex flex-wrap gap-x-6 gap-y-1 text-xs text-muted-foreground">
              <span>{t('Unallocated')}: {data.quota_cap_micros > 0 ? formatMicros(data.unallocated_micros, i18n.language) : '—'}</span>
              <span>{cycleText}</span>
            </div>
          </CardBody>
        </Card>
      ) : null}

      <Card>
        <CardHeader
          title={t('Member allowances')}
          description={t('Each member can spend up to their allowance; the wallet is charged only for actual usage. A member without an allowance cannot use the organization wallet.')}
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
                  <th className="px-5 py-3 font-medium">{t('Allowance')}</th>
                  <th className="px-5 py-3 font-medium">{usedLabel}</th>
                  <th className="px-5 py-3 font-medium">{t('Remaining')}</th>
                  <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  <th className="px-5 py-3 font-medium">{t('Note')}</th>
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
                    <td className="px-5 py-3">
                      <MemberAllowanceBadge quotaMicros={member.quota_micros} remainingMicros={member.remaining_micros} />
                    </td>
                    <td className="max-w-[16rem] truncate px-5 py-3 text-xs text-muted-foreground" title={member.note}>{member.note || '—'}</td>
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

      <Card>
        <CardHeader title={t('Usage history')} description={props.canManage ? t('Requests billed to this organization.') : t('Your requests billed to this organization.')} />
        <UsageTable entries={data.usage} showUser={props.canManage} showDepartment />
      </Card>
    </div>
  )
}

function UsageOverviewTab(props: { orgId: number; canManage: boolean }) {
  const { t, i18n } = useTranslation()
  const [window, setWindow] = useState<OverviewWindow>('7d')
  const usage = useQuery({
    queryKey: queryKeys.orgUsageOverview(props.orgId, window),
    queryFn: () => api<OrgUsageOverview>(`/orgs/${props.orgId}/usage-overview?window=${window}`),
  })

  if (usage.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (usage.isError || !usage.data) {
    return <EmptyState icon={<BarChart3 className="size-6" />} title={t('Usage overview')} description={t('Could not load usage statistics')} />
  }

  const data = usage.data
  const totalTokens = data.prompt_tokens + data.completion_tokens
  const cycleText = data.quota_reset_monthly && data.cycle_start && data.cycle_end
    ? t('Current cycle: {{start}} – {{end}}', {
        start: formatDate(data.cycle_start, i18n.language),
        end: formatDate(data.cycle_end, i18n.language),
      })
    : null

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {t('Period: {{start}} – {{end}}', {
            start: formatDate(data.period_start, i18n.language),
            end: formatDate(data.period_end, i18n.language),
          })}
          {cycleText ? <span className="ml-2 text-xs">· {cycleText}</span> : null}
        </p>
        <WindowPicker value={window} onChange={setWindow} />
      </div>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard icon={<BarChart3 className="size-5" />} label={t('Calls')} value={formatCompactNumber(data.calls, i18n.language)} />
        <StatCard
          icon={<BarChart3 className="size-5" />}
          label={t('Tokens')}
          value={formatCompactNumber(totalTokens, i18n.language)}
          caption={t('Input {{input}} · Output {{output}}', {
            input: formatCompactNumber(data.prompt_tokens, i18n.language),
            output: formatCompactNumber(data.completion_tokens, i18n.language),
          })}
        />
        <StatCard icon={<Coins className="size-5" />} label={t('Amount used')} value={formatMicros(data.charged_micros, i18n.language)} />
        <StatCard icon={<BarChart3 className="size-5" />} label={t('Models used')} value={formatCompactNumber(data.distinct_models, i18n.language)} />
      </div>

      <Card>
        <CardHeader title={t('Usage trend')} description={t('Daily totals over the selected period.')} />
        <CardBody>
          <TrendChart
            series={[{ points: data.series.map((point) => ({ date: point.date, value: point.charged_micros })) }]}
            title={t('Amount used')}
            formatValue={(value) => formatMicros(value, i18n.language)}
            formatAxis={(value) => `¥${formatCompactNumber(value / 1_000_000, i18n.language)}`}
          />
        </CardBody>
      </Card>

      <div className="grid gap-6 xl:grid-cols-[1.2fr_1fr]">
        <Card>
          <CardHeader
            title={t('Top members')}
            description={t('Top 10 members by amount used in the selected period.')}
          />
          <CardBody>
            <MemberUsageBars members={data.members} language={i18n.language} title={t('Member usage by amount')} />
          </CardBody>
        </Card>

        <Card>
          <CardHeader
            title={props.canManage ? t('Member usage') : t('Your usage')}
            description={t('Calls in the selected period and the current allowance state.')}
          />
          {data.members.length === 0 ? (
            <EmptyState title={t('No member usage yet')} description={t('Member usage appears here after requests are made.')} />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                  <tr>
                    <th className="px-5 py-3 font-medium">{t('Member')}</th>
                    <th className="px-5 py-3 font-medium">{t('Calls')}</th>
                    <th className="px-5 py-3 font-medium">{t('Tokens')}</th>
                    <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
                    <th className="px-5 py-3 font-medium">{t('Remaining')}</th>
                    <th className="px-5 py-3 font-medium">{t('Status')}</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {data.members.map((member) => (
                    <tr key={member.user_id}>
                      <td className="px-5 py-3">
                        <p className="font-medium">{member.display_name || member.username}</p>
                        <p className="text-xs text-muted-foreground">{member.unit_name || `@${member.username}`}</p>
                      </td>
                      <td className="px-5 py-3 tabular-nums">{formatCompactNumber(member.calls, i18n.language)}</td>
                      <td className="px-5 py-3 tabular-nums">{formatCompactNumber(member.tokens, i18n.language)}</td>
                      <td className="px-5 py-3 text-right tabular-nums">{formatMicros(member.charged_micros, i18n.language)}</td>
                      <td className="px-5 py-3 tabular-nums">
                        {member.quota_micros > 0 ? formatMicros(member.remaining_micros, i18n.language) : '—'}
                      </td>
                      <td className="px-5 py-3">
                        <MemberAllowanceBadge quotaMicros={member.quota_micros} remainingMicros={member.remaining_micros} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>
    </div>
  )
}

function QuotaSettingsTab(props: { orgId: number; data: OrgQuota }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<SettingsDraft>({
    cap: props.data.quota_cap_micros > 0 ? String(props.data.quota_cap_micros / 1_000_000) : '',
    monthlyReset: props.data.quota_reset_monthly,
  })
  const [error, setError] = useState('')

  const saveSettings = useMutation({
    mutationFn: (payload: SettingsDraft) =>
      api<OrgQuotaSettings>(`/orgs/${props.orgId}/quota`, {
        method: 'PATCH',
        body: {
          quota_cap_micros: yuanToMicros(Number(payload.cap || 0)),
          quota_reset_monthly: payload.monthlyReset,
        },
      }),
    onSuccess: () => {
      notifySuccess(t('Quota settings updated'))
      setError('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgQuota(props.orgId) })
      void queryClient.invalidateQueries({ queryKey: ['org', props.orgId, 'usage-overview'] })
    },
    onError: (mutationError) => notifyError(mutationError),
  })

  function submit() {
    if (Number(draft.cap || 0) < 0) {
      setError(t('Enter an amount of zero or more'))
      return
    }
    setError('')
    saveSettings.mutate(draft)
  }

  const cycleText = quotaCycleText(props.data, i18n.language, t)

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader
          title={t('Recharge the organization wallet')}
          description={t('The organization wallet pays for member usage. Contact an operations administrator to top up the balance.')}
        />
        <CardBody>
          <div className="mb-4 rounded-lg border bg-muted/30 px-4 py-3">
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Organization wallet')}</p>
            <p className="mt-1 text-2xl font-semibold tabular-nums">{formatMicros(props.data.balance_micros, i18n.language)}</p>
            <p className="mt-1 text-xs text-muted-foreground">{t('The total funded amount. Only actual usage is deducted.')}</p>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex items-center gap-3 rounded-lg border px-4 py-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[#07C160]/10 text-[#07C160]">
                <MessageCircle className="size-5" aria-hidden="true" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="font-medium">{t('WeChat Pay')}</p>
                <p className="text-xs text-muted-foreground">{t('Scan the operations team’s QR code to transfer.')}</p>
              </div>
              <Badge>{t('Coming soon')}</Badge>
            </div>
            <div className="flex items-center gap-3 rounded-lg border px-4 py-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[#1677FF]/10 text-[#1677FF]">
                <ScanLine className="size-5" aria-hidden="true" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="font-medium">{t('Alipay')}</p>
                <p className="text-xs text-muted-foreground">{t('Scan the operations team’s QR code to transfer.')}</p>
              </div>
              <Badge>{t('Coming soon')}</Badge>
            </div>
          </div>
          <p className="mt-3 text-xs text-muted-foreground">
            {t('Self-service payment is not available yet. After you transfer, an operations administrator credits the organization wallet and records the payment voucher.')}
          </p>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('Organization quota limit and reset cycle')}
          description={t('The quota limit bounds the total allowance assigned to members. The reset cycle restores the consumed part of each allowance.')}
        />
        <CardBody className="space-y-5">
          <Field
            label={t('Total quota limit (CNY)')}
            htmlFor="org-quota-cap"
            hint={t('Zero means no organization-level limit. The value cannot be lower than the amount already allocated.')}
          >
            <Input
              id="org-quota-cap"
              type="number"
              min="0"
              step="0.01"
              value={draft.cap}
              onChange={(event) => setDraft({ ...draft, cap: event.target.value })}
            />
          </Field>

          <div className="grid gap-3 rounded-lg border bg-muted/20 p-4 text-sm sm:grid-cols-3">
            <div>
              <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Allocated')}</p>
              <p className="mt-1 font-semibold tabular-nums">{formatMicros(props.data.allocated_micros, i18n.language)}</p>
            </div>
            <div>
              <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Unallocated')}</p>
              <p className="mt-1 font-semibold tabular-nums">
                {props.data.quota_cap_micros > 0 ? formatMicros(props.data.unallocated_micros, i18n.language) : '—'}
              </p>
            </div>
            <div>
              <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Current cycle')}</p>
              <p className="mt-1 text-xs text-muted-foreground">{cycleText}</p>
            </div>
          </div>

          <fieldset className="space-y-3">
            <legend className="text-sm font-medium">{t('Reset cycle')}</legend>
            <label className="flex cursor-pointer items-start gap-3 rounded-lg border px-4 py-3">
              <input
                type="radio"
                name="quota-reset"
                className="mt-1 size-4"
                checked={draft.monthlyReset}
                onChange={() => setDraft({ ...draft, monthlyReset: true })}
              />
              <span>
                <span className="block font-medium">{t('Monthly reset')}</span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  {t('Consumed allowance is cleared at the start of each month, so the configured allowance becomes available again.')}
                </span>
              </span>
            </label>
            <label className="flex cursor-pointer items-start gap-3 rounded-lg border px-4 py-3">
              <input
                type="radio"
                name="quota-reset"
                className="mt-1 size-4"
                checked={!draft.monthlyReset}
                onChange={() => setDraft({ ...draft, monthlyReset: false })}
              />
              <span>
                <span className="block font-medium">{t('No reset')}</span>
                <span className="mt-1 block text-xs text-muted-foreground">
                  {t('Consumed allowance is never cleared automatically.')}
                </span>
              </span>
            </label>
          </fieldset>

          {error ? <p className="text-sm text-danger">{error}</p> : null}

          <div>
            <Button loading={saveSettings.isPending} onClick={submit}>
              {t('Save settings')}
            </Button>
          </div>
        </CardBody>
      </Card>
    </div>
  )
}

function StatCard(props: { icon: ReactNode; label: string; value: string; caption?: string }) {
  return (
    <Card>
      <CardBody className="flex items-center gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-foreground" aria-hidden="true">
          {props.icon}
        </span>
        <div className="min-w-0">
          <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{props.label}</p>
          <p className="mt-0.5 truncate text-xl font-semibold tabular-nums">{props.value}</p>
          {props.caption ? <p className="mt-0.5 line-clamp-2 text-[11px] text-muted-foreground">{props.caption}</p> : null}
        </div>
      </CardBody>
    </Card>
  )
}

function MemberAllowanceBadge(props: { quotaMicros: number; remainingMicros: number }) {
  const { t } = useTranslation()
  if (props.quotaMicros <= 0) {
    return (
      <span className="block">
        <Badge tone="warning">{t('No allowance')}</Badge>
        <span className="mt-1 block text-xs text-muted-foreground">{t('Calls are blocked')}</span>
      </span>
    )
  }
  if (props.remainingMicros <= 0) {
    return (
      <span className="block">
        <Badge tone="danger">{t('Exhausted')}</Badge>
        <span className="mt-1 block text-xs text-muted-foreground">{t('Calls are blocked')}</span>
      </span>
    )
  }
  return <Badge tone="success">{t('Available')}</Badge>
}

function MemberUsageBars(props: { members: MemberUsage[]; language: string; title: string }) {
  const { t } = useTranslation()
  const top = props.members.filter((member) => member.charged_micros > 0).slice(0, 10)
  if (top.length === 0) {
    return <EmptyState title={t('No member usage yet')} description={t('Member usage appears here after requests are made.')} />
  }
  const maximum = Math.max(1, ...top.map((member) => member.charged_micros))
  return (
    <div className="space-y-3" role="img" aria-label={props.title}>
      {top.map((member) => {
        const name = member.display_name || member.username
        return (
          <div key={member.user_id} className="grid grid-cols-[minmax(0,9rem)_1fr_auto] items-center gap-3">
            <span className="truncate text-sm" title={name}>{name}</span>
            <div className="h-2.5 overflow-hidden rounded-full bg-muted" title={`${name}: ${formatMicros(member.charged_micros, props.language)}`}>
              <div
                className="h-full rounded-r-[4px] bg-[var(--chart-series-1)]"
                style={{ width: `${Math.max(2, (member.charged_micros / maximum) * 100)}%` }}
              />
            </div>
            <span className="text-xs tabular-nums text-muted-foreground">{formatMicros(member.charged_micros, props.language)}</span>
          </div>
        )
      })}
    </div>
  )
}

function WindowPicker(props: { value: OverviewWindow; onChange: (value: OverviewWindow) => void }) {
  const { t } = useTranslation()
  const windows: OverviewWindow[] = ['7d', '30d', '90d']
  return (
    <div className="flex rounded-lg border bg-muted/40 p-0.5">
      {windows.map((item) => (
        <button
          key={item}
          type="button"
          aria-pressed={props.value === item}
          onClick={() => props.onChange(item)}
          className={cn(
            'rounded-md px-2 py-1 text-xs transition-colors',
            props.value === item ? 'bg-card font-medium text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t(item === '7d' ? '7 days' : item === '30d' ? '30 days' : '90 days')}
        </button>
      ))}
    </div>
  )
}

function quotaCycleText(data: OrgQuota, language: string, t: TFunction) {
  if (!data.quota_reset_monthly) {
    return t('Member allowances do not reset automatically.')
  }
  if (data.usage_period_start && data.usage_period_end) {
    return t('Current cycle: {{start}} – {{end}}', {
      start: formatDate(data.usage_period_start, language),
      end: formatDate(data.usage_period_end, language),
    })
  }
  return t('Member allowances reset every month: the consumed part is cleared at the start of each month, so the configured allowance is available again.')
}
