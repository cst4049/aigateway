import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ClipboardList, DoorOpen, Gauge, LayoutDashboard, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { formatDate, formatMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { orgRoleLabel } from '@/lib/roles'
import type { Overview } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, Modal, PageHeader } from '@/components/ui'
import { OverviewPanel } from '@/components/overview/overview-panel'
import { GranularityTabs, OverviewRangeFilter, todayRange, type OverviewGranularity, type OverviewRangeValue } from '@/components/overview/overview-range-filter'
import { useOrg } from './layout'

// OrgMemberOverviewPage is the caller's own view of this organization: their
// usage, their allowance and their membership. It never includes another
// member's data, even for owners and admins.
export function OrgMemberOverviewPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const session = useSession()
  const { org } = useOrg()
  const [range, setRange] = useState<OverviewRangeValue>(todayRange)
  const [granularity, setGranularity] = useState<OverviewGranularity>('auto')
  const [leaveOpen, setLeaveOpen] = useState(false)

  const overview = useQuery({
    queryKey: queryKeys.orgMemberOverview(org.id, `${range.from}:${range.to}:${granularity}`),
    queryFn: () => {
      const params = new URLSearchParams({ from: range.from, to: range.to })
      if (granularity !== 'auto') params.set('granularity', granularity)
      return api<Overview>(`/orgs/${org.id}/me/overview?${params.toString()}`)
    },
    placeholderData: (previous) => previous,
  })

  const leave = useMutation({
    mutationFn: () => api<{ ok: boolean }>(`/orgs/${org.id}/leave`, { method: 'POST' }),
    onSuccess: () => {
      notifySuccess(t('Left organization'))
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      setLeaveOpen(false)
      void navigate({ to: '/organizations' })
    },
    onError: (error) => notifyError(error),
  })

  const membership = session.data?.memberships.find((item) => item.organization_id === org.id)
  // The server returns the calling member's own allowance; the organization
  // record carries the same values and covers the first render.
  const quota = overview.data?.quota_micros ?? org.quota_micros
  const used = overview.data?.used_micros ?? org.used_micros
  const remaining = overview.data?.remaining_micros ?? org.remaining_micros
  const percent = quota > 0 ? Math.min(100, Math.round((used / quota) * 100)) : 0
  // All-time spans have empty inputs; the loaded overview's actual bounds
  // decide which granularities are offered.
  const granularityTabs = (
    <GranularityTabs
      value={overview.data?.granularity ?? granularity}
      from={range.from || overview.data?.range_start || ''}
      to={range.to || overview.data?.range_end || ''}
      onChange={setGranularity}
    />
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('My overview')}
        description={t('Your own usage and allowance in this organization. Other members’ data is not shown here.')}
        actions={
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" asChild>
              <Link to={`/orgs/${org.id}/me/usage` as never}>
                <ClipboardList className="size-4" aria-hidden="true" />
                {t('View call log')}
              </Link>
            </Button>
            <Button variant="outline" size="sm" asChild>
              <Link to={`/orgs/${org.id}/me/tokens` as never}>
                <Gauge className="size-4" aria-hidden="true" />
                {t('My API keys')}
              </Link>
            </Button>
          </div>
        }
      />

      <OverviewPanel
        overview={overview.data}
        isPending={overview.isPending}
        variant="personal"
        granularityTabs={granularityTabs}
        filter={
          <OverviewRangeFilter
            range={range}
            granularity={granularity}
            onRangeChange={setRange}
            onGranularityChange={setGranularity}
          />
        }
      />

      <Card>
        <CardHeader
          title={t('My allowance')}
          description={quota > 0
            ? t('Assigned to you in this organization. Calls made with this organization’s keys draw from it first.')
            : t('No personal cap is assigned. Your calls are charged to the organization balance.')}
        />
        <CardBody className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-3">
            <InfoCard
              icon={<Wallet className="size-5" />}
              label={t('Assigned allowance')}
              value={quota > 0 ? formatMicros(quota, i18n.language) : t('No personal cap')}
            />
            <InfoCard icon={<LayoutDashboard className="size-5" />} label={t('Used')} value={formatMicros(used, i18n.language)} />
            <InfoCard
              icon={<Gauge className="size-5" />}
              label={t('Remaining')}
              value={quota > 0 ? formatMicros(remaining, i18n.language) : '—'}
            />
          </div>
          {quota > 0 ? (
            <div>
              <div className="mb-1.5 flex items-center justify-between text-xs text-muted-foreground">
                <span>{t('{{percent}}% used', { percent })}</span>
                <span>{formatMicros(remaining, i18n.language)} {t('remaining')}</span>
              </div>
              <div
                className="h-2 w-full overflow-hidden rounded-full bg-muted"
                role="progressbar"
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={percent}
                aria-label={t('Allowance used')}
              >
                <div
                  className={percent >= 100 ? 'h-full rounded-full bg-danger' : 'h-full rounded-full bg-primary'}
                  style={{ width: `${percent}%` }}
                />
              </div>
            </div>
          ) : null}
        </CardBody>
      </Card>

      <div className="grid gap-4 sm:grid-cols-3">
        <InfoCard
          icon={<LayoutDashboard className="size-5" />}
          label={t('Your role')}
          value={t(orgRoleLabel(org.my_role))}
        />
        <InfoCard
          icon={<ClipboardList className="size-5" />}
          label={t('Member since')}
          value={formatDate(membership?.joined_at, i18n.language)}
        />
        <InfoCard
          icon={<Wallet className="size-5" />}
          label={t('Organization status')}
          value={t(org.status === 'active' ? 'Active' : org.status === 'suspended' ? 'Suspended' : 'Archived')}
        />
      </div>

      {org.my_role === 'owner' ? (
        <Card>
          <CardHeader title={t('Danger zone')} description={t('Owners cannot leave their own organization. Transfer ownership first.')} />
          <CardBody>
            <Badge tone="accent">{t('Owner')}</Badge>
          </CardBody>
        </Card>
      ) : (
        <Card>
          <CardHeader title={t('Danger zone')} description={t('This action cannot be undone.')} />
          <CardBody>
            <Button variant="danger" onClick={() => setLeaveOpen(true)}>
              <DoorOpen className="size-4" aria-hidden="true" />
              {t('Leave organization')}
            </Button>
          </CardBody>
        </Card>
      )}

      <Modal
        open={leaveOpen}
        title={t('Leave this organization?')}
        description={t('You will lose access to this organization immediately.')}
        onClose={() => setLeaveOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setLeaveOpen(false)}>{t('Cancel')}</Button>
            <Button variant="danger" loading={leave.isPending} onClick={() => leave.mutate()}>{t('Leave organization')}</Button>
          </>
        }
      >
        <p className="text-sm text-muted-foreground">{org.name}</p>
      </Modal>
    </div>
  )
}

function InfoCard(props: { icon: ReactNode; label: string; value: string }) {
  return (
    <Card>
      <CardBody className="flex items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-xl bg-accent text-accent-foreground">{props.icon}</span>
        <div className="min-w-0">
          <p className="text-xs text-muted-foreground">{props.label}</p>
          <p className="truncate text-sm font-medium">{props.value}</p>
        </div>
      </CardBody>
    </Card>
  )
}
