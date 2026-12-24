import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, Building2, Crown, DoorOpen, Plus, Save } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys, useSession } from '@/lib/queries'
import { formatDate } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { orgRoleLabel } from '@/lib/roles'
import type { OrgMember, OrgView, Overview, Unit } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, Field, Input, Modal } from '@/components/ui'
import { OrgOverviewPanel } from '@/components/overview/org-overview-panel'
import { GranularityTabs, OverviewRangeFilter, todayRange, type OverviewGranularity, type OverviewRangeValue } from '@/components/overview/overview-range-filter'
import { useOrg } from './layout'

const settingsSchema = z.object({
  name: z.string().min(2, 'Enter a name').max(64, 'Organization name must be 2-64 characters'),
  description: z.string().max(500, 'Enter a description').optional(),
  unit_admin_manage_subtree: z.boolean(),
})
type SettingsValues = z.infer<typeof settingsSchema>

export function OrgOverviewPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const session = useSession()
  const { org, canManage } = useOrg()
  const [leaveOpen, setLeaveOpen] = useState(false)
  const [transferOpen, setTransferOpen] = useState(false)
  const [transferTo, setTransferTo] = useState('')
  const [range, setRange] = useState<OverviewRangeValue>(todayRange)
  const [granularity, setGranularity] = useState<OverviewGranularity>('auto')

  const overview = useQuery({
    queryKey: queryKeys.orgOverview(org.id, `${range.from}:${range.to}:${granularity}`),
    queryFn: () => {
      const params = new URLSearchParams({ from: range.from, to: range.to })
      if (granularity !== 'auto') params.set('granularity', granularity)
      return api<Overview>(`/orgs/${org.id}/overview?${params.toString()}`)
    },
    placeholderData: (previous) => previous,
  })

  const units = useQuery({
    queryKey: queryKeys.orgUnits(org.id),
    queryFn: () => api<Unit[]>(`/orgs/${org.id}/units`),
  })
  const members = useQuery({
    queryKey: queryKeys.orgMembers(org.id),
    queryFn: () => api<OrgMember[]>(`/orgs/${org.id}/members`),
  })

  const settingsForm = useForm<SettingsValues>({
    resolver: zodResolver(settingsSchema),
    values: {
      name: org.name,
      description: org.description,
      unit_admin_manage_subtree: org.unit_admin_manage_subtree ?? false,
    },
  })

  const saveSettings = useMutation({
    mutationFn: (values: SettingsValues) => api<OrgView>(`/orgs/${org.id}`, { method: 'PATCH', body: values }),
    onSuccess: (next) => {
      queryClient.setQueryData(queryKeys.org(org.id), next)
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
      notifySuccess(t('Organization updated'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields?.name) settingsForm.setError('name', { message: error.fields.name })
      notifyError(error)
    },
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

  const transfer = useMutation({
    mutationFn: () => api<{ ok: boolean }>(`/orgs/${org.id}/transfer-owner`, { method: 'POST', body: { user_id: Number(transferTo) } }),
    onSuccess: () => {
      notifySuccess(t('Ownership transferred'))
      setTransferOpen(false)
      setTransferTo('')
      void queryClient.invalidateQueries({ queryKey: queryKeys.org(org.id) })
      void queryClient.invalidateQueries({ queryKey: queryKeys.orgMembers(org.id) })
      void queryClient.invalidateQueries({ queryKey: queryKeys.session })
    },
    onError: (error) => notifyError(error),
  })

  const myUnit = units.data?.find((unit) => unit.id === org.my_unit_id)
  const ownerName = members.data?.find((member) => member.user_id === org.owner_user_id)?.display_name
  const transferCandidates = members.data?.filter((member) => member.role !== 'owner') ?? []

  const rangeFilter = (
    <OverviewRangeFilter
      range={range}
      granularity={granularity}
      onRangeChange={setRange}
      onGranularityChange={setGranularity}
    />
  )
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
      <OrgOverviewPanel
        overview={overview.data}
        isPending={overview.isPending}
        filter={rangeFilter}
        granularityTabs={granularityTabs}
        canManageOrg={canManage}
      />

      <div className="grid gap-4 sm:grid-cols-3">
        <InfoCard icon={<Crown className="size-5" />} label={t('Owner')} value={ownerName ?? `#${org.owner_user_id}`} />
        <InfoCard icon={<Building2 className="size-5" />} label={t('Your department')} value={myUnit?.path ?? t('Unassigned')} />
        <InfoCard icon={<Building2 className="size-5" />} label={t('Member since')} value={formatDate(session.data?.memberships.find((item) => item.organization_id === org.id)?.joined_at, i18n.language)} />
      </div>

      <Card>
        <CardHeader title={t('Organization overview')} description={t('You are viewing this organization as {{role}}.', { role: t(orgRoleLabel(org.my_role)) })} />
        <CardBody className="grid gap-3 text-sm sm:grid-cols-2">
          <InfoRow label={t('Organization name')} value={org.name} />
          <InfoRow label={t('Status')} value={<Badge tone={org.status === 'active' ? 'success' : 'warning'}>{t(org.status === 'active' ? 'Active' : org.status === 'suspended' ? 'Suspended' : 'Archived')}</Badge>} />
          <InfoRow label={t('Description')} value={org.description || '—'} />
          <InfoRow label={t('Organization ID')} value={`#${org.id}`} />
        </CardBody>
      </Card>

      {canManage ? (
        <Card>
          <CardHeader title={t('Settings')} />
          <CardBody>
            <form className="space-y-4" onSubmit={settingsForm.handleSubmit((values) => saveSettings.mutate(values))} noValidate>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t('Organization name')} htmlFor="org-name" error={settingsForm.formState.errors.name?.message ? t(settingsForm.formState.errors.name.message) : undefined}>
                  <Input id="org-name" {...settingsForm.register('name')} />
                </Field>
                <Field label={t('Description')} htmlFor="org-description" error={settingsForm.formState.errors.description?.message ? t(settingsForm.formState.errors.description.message) : undefined}>
                  <Input id="org-description" {...settingsForm.register('description')} />
                </Field>
              </div>
              <div className="rounded-lg border bg-muted/30 p-3">
                <label className="flex items-start gap-3 text-sm">
                  <input type="checkbox" className="mt-0.5 size-4 rounded border" {...settingsForm.register('unit_admin_manage_subtree')} />
                  <span>
                    <span className="font-medium">{t('Department administrators manage sub-departments')}</span>
                    <span className="mt-1 block text-xs text-muted-foreground">
                      {t('When enabled, a department administrator manages their department and all of its sub-departments. When disabled, they only manage the direct members of their own department.')}
                    </span>
                  </span>
                </label>
              </div>
              <Button type="submit" loading={saveSettings.isPending}>
                <Save className="size-4" aria-hidden="true" />
                {t('Save changes')}
              </Button>
            </form>
          </CardBody>
        </Card>
      ) : null}

      <Card>
        <CardHeader title={t('Create another organization')} description={t('Submit an application to create a new organization. An administrator will review it.')} />
        <CardBody>
          <Button variant="outline" onClick={() => void navigate({ to: '/organizations' })}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Apply to create an organization')}
          </Button>
        </CardBody>
      </Card>

      <Card>
        <CardHeader title={t('Danger zone')} description={t('This action cannot be undone.')} />
        <CardBody className="flex flex-wrap gap-3">
          {org.my_role === 'owner' ? (
            <Button variant="outline" onClick={() => setTransferOpen(true)}>
              <Crown className="size-4" aria-hidden="true" />
              {t('Transfer ownership')}
            </Button>
          ) : (
            <Button variant="danger" onClick={() => setLeaveOpen(true)}>
              <DoorOpen className="size-4" aria-hidden="true" />
              {t('Leave organization')}
            </Button>
          )}
        </CardBody>
      </Card>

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

      <Modal
        open={transferOpen}
        title={t('Transfer ownership')}
        description={t('This action cannot be undone.')}
        onClose={() => setTransferOpen(false)}
        footer={
          <>
            <Button variant="outline" onClick={() => setTransferOpen(false)}>{t('Cancel')}</Button>
            <Button variant="danger" disabled={!transferTo} loading={transfer.isPending} onClick={() => transfer.mutate()}>{t('Transfer')}</Button>
          </>
        }
      >
        <Field label={t('Transfer ownership to')} htmlFor="transfer-owner">
          <select
            id="transfer-owner"
            className="h-10 w-full rounded-lg border bg-input px-3 text-sm"
            value={transferTo}
            onChange={(event) => setTransferTo(event.target.value)}
          >
            <option value="">{t('Select a member')}</option>
            {transferCandidates.map((member) => (
              <option key={member.user_id} value={member.user_id}>{member.display_name} (@{member.username})</option>
            ))}
          </select>
        </Field>
        <p className="mt-3 flex items-start gap-2 rounded-lg bg-amber-500/10 p-3 text-xs text-amber-700 dark:text-amber-400">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('This action cannot be undone.')}
        </p>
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

function InfoRow(props: { label: string; value: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 border-b pb-2 last:border-0">
      <span className="text-muted-foreground">{props.label}</span>
      <span className="text-right font-medium">{props.value}</span>
    </div>
  )
}
