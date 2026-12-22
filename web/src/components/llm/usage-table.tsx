import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { formatDateTime, formatMicrosExact, formatNumber } from '@/lib/format'
import type { UsageEntry } from '@/lib/types'
import { Badge, Button, EmptyState } from '@/components/ui'

const sourceLabels: Record<string, string> = {
  free: 'Free',
  own_channel: 'Own channel',
  org_channel: 'Organization channel',
  user_balance: 'Wallet balance',
  member_quota: 'Member allowance',
  unit_quota: 'Department quota',
  org_balance: 'Organization balance',
  mixed: 'Mixed sources',
  byok: 'BYOK',
}

function usageLabel(entry: UsageEntry, t: TFunction) {
  if (entry.image_count > 0) return t('{{count}} images', { count: entry.image_count })
  if (entry.duration_millis > 0) return t('{{seconds}} seconds', { seconds: (entry.duration_millis / 1000).toFixed(1) })
  if (entry.status === 'error') return '—'
  return `${entry.prompt_tokens} + ${entry.completion_tokens}`
}

function callerLabel(entry: UsageEntry) {
  return entry.caller_display_name || entry.caller_username || ''
}

function StatusCell(props: { entry: UsageEntry; t: TFunction }) {
  const { entry, t } = props
  const failed = entry.status !== 'success'
  const providerStatus = entry.upstream_status > 0 && entry.upstream_status !== entry.http_status ? entry.upstream_status : 0
  return (
    <td className="px-5 py-3 text-xs">
      <Badge tone={failed ? 'danger' : 'success'}>{failed ? t('Failed') : t('Success')}</Badge>
      <p className="mt-1 tabular-nums text-muted-foreground">
        {entry.http_status > 0 ? t('HTTP {{status}}', { status: entry.http_status }) : '—'}
        {providerStatus > 0 ? ` · ${t('Provider {{status}}', { status: providerStatus })}` : ''}
      </p>
      {failed && entry.error_code ? <p className="mt-1 font-mono text-danger">{entry.error_code}</p> : null}
    </td>
  )
}

function UserCell(props: { entry: UsageEntry; t: TFunction }) {
  const { entry, t } = props
  const caller = callerLabel(entry)
  const billedTo = entry.username
  return (
    <td className="px-5 py-3 text-xs">
      <p>{caller || billedTo || `#${entry.user_id}`}</p>
      {caller && entry.caller_username && caller !== entry.caller_username ? (
        <p className="mt-1 text-muted-foreground">@{entry.caller_username}</p>
      ) : null}
      {billedTo && billedTo !== caller ? <p className="mt-1 text-muted-foreground">{t('Billed to {{name}}', { name: billedTo })}</p> : null}
      {entry.unit_name ? <p className="mt-1 text-muted-foreground">{entry.unit_name}</p> : null}
    </td>
  )
}

function DepartmentCell(props: { entry: UsageEntry }) {
  const { entry } = props
  // The hierarchical code is the department id; the surrogate row id is only a
  // fallback for records written before codes existed. Personal calls have no
  // department and render an empty cell.
  const code = entry.unit_code || (entry.unit_id > 0 ? `#${entry.unit_id}` : '')
  if (!code && !entry.unit_name) {
    return <td className="px-5 py-3 text-xs text-muted-foreground">—</td>
  }
  return (
    <td className="px-5 py-3 text-xs">
      {code ? <p className="font-mono">{code}</p> : null}
      {entry.unit_name ? <p className={code ? 'mt-1 text-muted-foreground' : ''}>{entry.unit_name}</p> : null}
    </td>
  )
}

export function UsageTable(props: {
  entries: UsageEntry[]
  showUser?: boolean
  showOrg?: boolean
  showDepartment?: boolean
  showRequestID?: boolean
  onDetails?: (entry: UsageEntry) => void
}) {
  const { t, i18n } = useTranslation()
  if (props.entries.length === 0) {
    return <EmptyState title={t('No usage yet')} description={t('Usage appears here after you send your first request.')} />
  }
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-5 py-3 font-medium">{t('Model')}</th>
            {props.showRequestID ? <th className="px-5 py-3 font-medium">{t('Request ID')}</th> : null}
            {props.showUser ? <th className="px-5 py-3 font-medium">{t('User')}</th> : null}
            {props.showRequestID ? <th className="px-5 py-3 font-medium">{t('API key')}</th> : null}
            {props.showOrg ? <th className="px-5 py-3 font-medium">{t('Tenant')}</th> : null}
            {props.showDepartment ? <th className="px-5 py-3 font-medium">{t('Department')}</th> : null}
            <th className="px-5 py-3 font-medium">{t('Status')}</th>
            <th className="px-5 py-3 font-medium">{t('Usage')}</th>
            <th className="px-5 py-3 font-medium">{t('Cache')}</th>
            <th className="px-5 py-3 font-medium">{t('Channel')}</th>
            <th className="px-5 py-3 font-medium">{t('Latency')}</th>
            <th className="px-5 py-3 font-medium">{t('TTFT')}</th>
            <th className="px-5 py-3 font-medium">{t('TPOT')}</th>
            <th className="px-5 py-3 font-medium">{t('E2E')}</th>
            <th className="px-5 py-3 font-medium">{t('Cost')}</th>
            <th className="px-5 py-3 font-medium">{t('Charged')}</th>
            <th className="px-5 py-3 font-medium">{t('Source')}</th>
            <th className="px-5 py-3 font-medium">{t('Time')}</th>
            {props.onDetails ? <th className="px-5 py-3 font-medium">{t('Details')}</th> : null}
          </tr>
        </thead>
        <tbody className="divide-y">
          {props.entries.map((entry) => (
            <tr key={entry.id}>
              <td className="px-5 py-3 font-mono text-xs">
                <p>{entry.model_name || '—'}</p>
                {entry.model_display_name && entry.model_display_name !== entry.model_name ? (
                  <p className="mt-1 text-muted-foreground">{entry.model_display_name}</p>
                ) : null}
                {entry.requested_model ? (
                  <p className="mt-1 text-muted-foreground">{t('via {{route}}', { route: entry.requested_model })}</p>
                ) : null}
                {entry.is_stream ? <Badge className="mt-1" tone="neutral">{t('Stream')}</Badge> : null}
                {entry.routing_attempts > 1 ? (
                  <Badge className="mt-1" tone="warning">{t('{{count}} attempts', { count: entry.routing_attempts })}</Badge>
                ) : null}
              </td>
              {props.showRequestID ? (
                <td className="max-w-52 px-5 py-3 font-mono text-xs">
                  <p className="truncate" title={entry.request_id}>{entry.request_id || '—'}</p>
                  {entry.upstream_request_id ? (
                    <p className="mt-1 truncate text-muted-foreground" title={entry.upstream_request_id}>
                      {entry.upstream_request_id}
                    </p>
                  ) : null}
                </td>
              ) : null}
              {props.showUser ? <UserCell entry={entry} t={t} /> : null}
              {props.showRequestID ? (
                <td className="px-5 py-3 text-xs">
                  <p>{entry.token_name || (entry.token_id > 0 ? `#${entry.token_id}` : '—')}</p>
                  {entry.token_prefix ? <p className="mt-1 font-mono text-muted-foreground">{entry.token_prefix}••••</p> : null}
                </td>
              ) : null}
              {props.showOrg ? (
                <td className="px-5 py-3 text-xs">
                  {entry.organization_name || (entry.organization_id > 0 ? `#${entry.organization_id}` : '—')}
                </td>
              ) : null}
              {props.showDepartment ? <DepartmentCell entry={entry} /> : null}
              <StatusCell entry={entry} t={t} />
              <td className="px-5 py-3 text-xs text-muted-foreground">{usageLabel(entry, t)}</td>
              <td className="px-5 py-3 text-xs tabular-nums text-muted-foreground">
                {entry.cache_hit_tokens > 0 || entry.cache_write_tokens > 0 ? (
                  <>
                    {entry.cache_hit_tokens > 0 ? (
                      <p>{t('{{count}} hit', { count: formatNumber(entry.cache_hit_tokens, i18n.language) })}</p>
                    ) : null}
                    {entry.cache_write_tokens > 0 ? (
                      <p className={entry.cache_hit_tokens > 0 ? 'mt-1' : ''}>
                        {t('{{count}} write', { count: formatNumber(entry.cache_write_tokens, i18n.language) })}
                      </p>
                    ) : null}
                  </>
                ) : '—'}
              </td>
              <td className="px-5 py-3 text-xs">
                <p>{entry.channel_name || (entry.channel_id > 0 ? `#${entry.channel_id}` : '—')}</p>
                {entry.channel_provider ? <p className="mt-1 text-muted-foreground">{entry.channel_provider}</p> : null}
              </td>
              <td className="px-5 py-3 text-xs tabular-nums text-muted-foreground">
                {entry.latency_millis > 0 ? t('{{seconds}} seconds', { seconds: (entry.latency_millis / 1000).toFixed(2) }) : '—'}
              </td>
              <td className="px-5 py-3 text-xs tabular-nums text-muted-foreground">
                {entry.ttft_millis > 0 ? t('{{millis}} ms', { millis: entry.ttft_millis }) : '—'}
              </td>
              <td className="px-5 py-3 text-xs tabular-nums text-muted-foreground">
                {entry.tpot_millis > 0 ? t('{{millis}} ms', { millis: entry.tpot_millis.toFixed(1) }) : '—'}
              </td>
              <td className="px-5 py-3 text-xs tabular-nums text-muted-foreground">
                {entry.e2e_millis > 0 ? t('{{seconds}} seconds', { seconds: (entry.e2e_millis / 1000).toFixed(2) }) : '—'}
              </td>
              <td className="px-5 py-3 tabular-nums">{formatMicrosExact(entry.cost_micros, i18n.language)}</td>
              <td className="px-5 py-3 tabular-nums">{formatMicrosExact(entry.charged_micros, i18n.language)}</td>
              <td className="px-5 py-3 text-xs">{t(sourceLabels[entry.billing_source] ?? entry.billing_source)}</td>
              <td className="px-5 py-3 text-xs text-muted-foreground">{formatDateTime(entry.created_at, i18n.language)}</td>
              {props.onDetails ? (
                <td className="px-5 py-3">
                  {entry.has_payload ? (
                    <Button variant="outline" size="sm" onClick={() => props.onDetails?.(entry)}>
                      {t('Details')}
                    </Button>
                  ) : (
                    <span className="text-xs text-muted-foreground">—</span>
                  )}
                </td>
              ) : null}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
