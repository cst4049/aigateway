import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { ScrollText, Search } from 'lucide-react'
import { apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import { orgRoleLabel, platformRoleLabel } from '@/lib/roles'
import type { AuditEntry, PlatformRole } from '@/lib/types'
import { Button, Card, EmptyState, Input, Modal, PageHeader, Pagination, Spinner } from '@/components/ui'

// actionLabels names the operation in the reader's language. The raw action
// code stays visible underneath for troubleshooting.
const actionLabels: Record<string, string> = {
  'admin.member_add': 'Add organization member',
  'admin.org_balance_adjust': 'Adjust organization balance',
  'admin.org_create': 'Create organization',
  'admin.org_status': 'Change organization status',
  'admin.org_transfer_owner': 'Transfer organization ownership',
  'admin.user_balance_adjust': 'Adjust user balance',
  'admin.user_create': 'Create user',
  'admin.user_reset_password': 'Reset user password',
  'admin.user_role': 'Change user role',
  'admin.user_status': 'Change user status',
  'announcement.create': 'Create announcement',
  'announcement.delete': 'Delete announcement',
  'announcement.pin': 'Pin announcement',
  'announcement.status': 'Change announcement status',
  'announcement.update': 'Update announcement',
  'application.cancel': 'Cancel application',
  'application.create': 'Submit application',
  'application.review': 'Review application',
  'auth.login': 'Sign in',
  'auth.login_failed': 'Failed sign-in',
  'auth.logout': 'Sign out',
  'auth.password_change': 'Change password',
  'auth.register': 'Register account',
  'auth.registration_code': 'Send registration code',
  'auth.session_revoke': 'Revoke session',
  'auth.sessions_revoke_others': 'Revoke other sessions',
  'branding.update': 'Update branding',
  'channel.create': 'Create channel',
  'channel.delete': 'Delete channel',
  'channel.update': 'Update channel',
  'license.import': 'Import license',
  'license.issue': 'Issue license',
  'model.create': 'Create model',
  'model.delete': 'Delete model',
  'model.update': 'Update model',
  'model_series.create': 'Create model series',
  'model_series.delete': 'Delete model series',
  'model_series.update': 'Update model series',
  'org.invite_create': 'Create invite',
  'org.invite_revoke': 'Revoke invite',
  'org.join': 'Join organization',
  'org.member_leave': 'Leave organization',
  'org.member_remove': 'Remove member',
  'org.member_role': 'Change member role',
  'org.member_unit': 'Change member department',
  'org.quota_settings': 'Update organization quota settings',
  'org.transfer_owner': 'Transfer organization ownership',
  'org.unit_create': 'Create department',
  'org.unit_delete': 'Delete department',
  'org.unit_rename': 'Rename department',
  'org.update': 'Update organization',
  'permissions.update': 'Update menu permissions',
  'quota.member_set': 'Update member quota',
  'recharge.org': 'Recharge organization balance',
  'recharge.user': 'Recharge user balance',
  'scheduling.delete': 'Reset model scheduling',
  'scheduling.update': 'Update model scheduling',
  'settings.notification_test': 'Send test notification',
  'settings.notification_update': 'Update notification settings',
  'settings.password_update': 'Update password policy',
  'settings.registration_update': 'Update registration settings',
  'settings.security_update': 'Update login security',
  'settings.update': 'Update operations settings',
  'smart_route.create': 'Create smart route',
  'smart_route.delete': 'Delete smart route',
  'smart_route.update': 'Update smart route',
  'token.create': 'Create API key',
  'token.delete': 'Delete API key',
  'token.disable': 'Disable API key',
  'token.enable': 'Enable API key',
  'token.traffic': 'Update API key limits',
  'token.traffic_cleared': 'Clear API key limits',
  'token.update': 'Update API key',
  'traffic.member_set': 'Update member traffic limits',
  'traffic.tenant_set': 'Update organization traffic limits',
  'traffic.user_set': 'Update personal user traffic limits',
  'user.update_profile': 'Update profile',
}

function parseMetadata(raw: string | undefined): Record<string, unknown> {
  if (!raw) return {}
  try {
    const parsed: unknown = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? parsed as Record<string, unknown> : {}
  } catch {
    return {}
  }
}

// actionLabel names the operation in the reader's language, including the
// resource (for example "Disable API key"). Status changes are refined with
// the value recorded in metadata so they read as enable/disable instead of a
// generic "change status".
function actionLabel(entry: AuditEntry, t: TFunction): string {
  const meta = parseMetadata(entry.metadata)
  switch (entry.action) {
    case 'admin.user_status': {
      const status = Number(meta.status)
      if (status === 1) return t('Enable user')
      if (status === 2) return t('Disable user')
      break
    }
    case 'admin.org_status':
      if (meta.status === 'active') return t('Enable organization')
      if (meta.status === 'suspended') return t('Suspend organization')
      if (meta.status === 'archived') return t('Archive organization')
      break
    case 'announcement.status':
      if (meta.status === 'published') return t('Publish announcement')
      if (meta.status === 'hidden') return t('Hide announcement')
      if (meta.status === 'pending') return t('Move announcement to draft')
      break
  }
  return t(actionLabels[entry.action] ?? entry.action)
}

export function AdminAuditPage() {
  const { t, i18n } = useTranslation()
  const [search, setSearch] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [orgFilter, setOrgFilter] = useState('')
  const [appliedOrg, setAppliedOrg] = useState('')
  const [page, setPage] = useState(1)
  const [detail, setDetail] = useState<AuditEntry | null>(null)

  const audit = useQuery({
    queryKey: queryKeys.adminAudit(appliedSearch, appliedOrg, page),
    queryFn: () => apiList<AuditEntry>(`/admin/audit${buildQuery({ q: appliedSearch, organization_id: appliedOrg, page, page_size: 20 })}`),
  })

  const roleText = (entry: AuditEntry) => {
    if (!entry.actor_role) return ''
    if (entry.organization_id && ['owner', 'admin', 'unit_admin', 'member'].includes(entry.actor_role)) {
      return t(orgRoleLabel(entry.actor_role))
    }
    if (['admin', 'ops_admin', 'normal'].includes(entry.actor_role)) {
      return t(platformRoleLabel(entry.actor_role as PlatformRole))
    }
    return t(orgRoleLabel(entry.actor_role))
  }

  return (
    <div>
      <PageHeader title={t('Audit log')} description={t('Security-relevant actions recorded by the portal.')} />

      <Card>
        <div className="border-b px-5 py-4">
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              setAppliedSearch(search.trim())
              setAppliedOrg(orgFilter.trim())
              setPage(1)
            }}
          >
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
              <Input
                className="w-72 pl-9"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder={t('Search action, actor, organization or ID')}
                aria-label={t('Search')}
              />
            </div>
            <Input
              className="w-40"
              value={orgFilter}
              inputMode="numeric"
              placeholder={t('Organization ID')}
              aria-label={t('Organization ID')}
              onChange={(event) => setOrgFilter(event.target.value.replace(/\D/g, ''))}
            />
            <Button type="submit" variant="outline">{t('Search')}</Button>
          </form>
        </div>

        {audit.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (audit.data?.data.length ?? 0) === 0 ? (
          <EmptyState icon={<ScrollText className="size-6" />} title={t('No audit entries found')} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Actor')}</th>
                  <th className="px-5 py-3 font-medium">{t('Action')}</th>
                  <th className="px-5 py-3 font-medium">{t('Organization')}</th>
                  <th className="px-5 py-3 font-medium">{t('Department')}</th>
                  <th className="px-5 py-3 font-medium">{t('IP')}</th>
                  <th className="px-5 py-3 font-medium">{t('Time')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {audit.data?.data.map((entry) => {
                  const actorName = entry.actor_display_name || entry.actor_username || t('System')
                  const role = roleText(entry)
                  return (
                    <tr key={entry.id}>
                      <td className="px-5 py-3">
                        <div className="font-medium">{actorName}</div>
                        <div className="mt-0.5 text-xs text-muted-foreground">
                          {role ? `${role} · ` : ''}
                          {entry.actor_username ? `@${entry.actor_username}` : entry.actor_user_id ? `#${entry.actor_user_id}` : ''}
                        </div>
                      </td>
                      <td className="px-5 py-3">{actionLabel(entry, t)}</td>
                      <td className="px-5 py-3">
                        <NameWithID name={entry.organization_name} id={entry.organization_id} />
                      </td>
                      <td className="px-5 py-3">
                        <NameWithID name={entry.unit_name} id={entry.unit_id} />
                      </td>
                      <td className="px-5 py-3 font-mono text-xs text-muted-foreground">{entry.ip || '—'}</td>
                      <td className="whitespace-nowrap px-5 py-3 text-muted-foreground">{formatDateTime(entry.created_at, i18n.language)}</td>
                      <td className="px-5 py-3 text-right">
                        <Button variant="ghost" size="sm" onClick={() => setDetail(entry)}>{t('Details')}</Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={20} total={audit.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={Boolean(detail)}
        title={t('Audit event')}
        description={detail ? formatDateTime(detail.created_at, i18n.language) : undefined}
        onClose={() => setDetail(null)}
        wide
        footer={<Button variant="outline" onClick={() => setDetail(null)}>{t('Close')}</Button>}
      >
        {detail ? (
          <dl className="grid grid-cols-2 gap-3 text-sm">
            <Detail label={t('Actor name')} value={detail.actor_display_name || detail.actor_username || t('System')} />
            <Detail label={t('Username')} value={detail.actor_username || '—'} />
            <Detail label={t('Actor ID')} value={detail.actor_user_id ? String(detail.actor_user_id) : '—'} />
            <Detail label={t('Role')} value={roleText(detail) || '—'} />
            <Detail label={t('Action')} value={actionLabel(detail, t)} />
            <Detail label={t('Action code')} value={detail.action} mono />
            <Detail label={t('Organization name')} value={detail.organization_name || '—'} />
            <Detail label={t('Organization ID')} value={detail.organization_id ? String(detail.organization_id) : '—'} />
            <Detail label={t('Department name')} value={detail.unit_name || '—'} />
            <Detail label={t('Department ID')} value={detail.unit_id ? String(detail.unit_id) : '—'} />
            <Detail label={t('IP')} value={detail.ip || '—'} mono />
            <Detail label={t('User agent')} value={detail.user_agent || '—'} />
            <div className="col-span-2">
              <dt className="text-xs text-muted-foreground">{t('Metadata')}</dt>
              <dd className="mt-1 overflow-x-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs">
                <pre className="whitespace-pre-wrap">{formatMetadata(detail.metadata)}</pre>
              </dd>
            </div>
          </dl>
        ) : null}
      </Modal>
    </div>
  )
}

function NameWithID(props: { name?: string; id?: number }) {
  if (!props.name && !props.id) return <span className="text-muted-foreground">—</span>
  return (
    <span>
      {props.name || '—'}
      {props.id ? <span className="ml-1 text-xs tabular-nums text-muted-foreground">#{props.id}</span> : null}
    </span>
  )
}

function Detail(props: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{props.label}</dt>
      <dd className={props.mono ? 'mt-0.5 break-all font-mono text-xs' : 'mt-0.5 break-words'}>{props.value}</dd>
    </div>
  )
}

function formatMetadata(raw: string | undefined) {
  if (!raw || raw === '{}') return '—'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}
