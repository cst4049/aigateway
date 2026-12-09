import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ScrollText, Search } from 'lucide-react'
import { apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import type { AuditEntry } from '@/lib/types'
import { Button, Card, EmptyState, Input, Modal, PageHeader, Pagination, Spinner } from '@/components/ui'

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
              <Input className="w-64 pl-9" value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t('Search action or actor')} aria-label={t('Search')} />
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
                  <th className="px-5 py-3 font-medium">{t('Time')}</th>
                  <th className="px-5 py-3 font-medium">{t('Actor')}</th>
                  <th className="px-5 py-3 font-medium">{t('Action')}</th>
                  <th className="px-5 py-3 font-medium">{t('Target')}</th>
                  <th className="px-5 py-3 font-medium">{t('Organization ID')}</th>
                  <th className="px-5 py-3 font-medium">{t('IP')}</th>
                  <th className="px-5 py-3 text-right font-medium">{t('Actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {audit.data?.data.map((entry) => (
                  <tr key={entry.id}>
                    <td className="whitespace-nowrap px-5 py-3 text-muted-foreground">{formatDateTime(entry.created_at, i18n.language)}</td>
                    <td className="px-5 py-3">{entry.actor_username || (entry.actor_user_id ? `#${entry.actor_user_id}` : t('System'))}</td>
                    <td className="px-5 py-3 font-mono text-xs">{entry.action}</td>
                    <td className="px-5 py-3 text-muted-foreground">{entry.target_type}{entry.target_id ? `:${entry.target_id}` : ''}</td>
                    <td className="px-5 py-3 tabular-nums text-muted-foreground">{entry.organization_id ?? '—'}</td>
                    <td className="px-5 py-3 font-mono text-xs text-muted-foreground">{entry.ip || '—'}</td>
                    <td className="px-5 py-3 text-right">
                      <Button variant="ghost" size="sm" onClick={() => setDetail(entry)}>{t('Details')}</Button>
                    </td>
                  </tr>
                ))}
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
            <Detail label={t('Actor')} value={detail.actor_username || (detail.actor_user_id ? `#${detail.actor_user_id}` : t('System'))} />
            <Detail label={t('Action')} value={detail.action} mono />
            <Detail label={t('Target')} value={`${detail.target_type}${detail.target_id ? `:${detail.target_id}` : ''}`} />
            <Detail label={t('Organization ID')} value={detail.organization_id ? String(detail.organization_id) : '—'} />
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

function Detail(props: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{props.label}</dt>
      <dd className={props.mono ? 'mt-0.5 break-all font-mono text-xs' : 'mt-0.5 break-words'}>{props.value}</dd>
    </div>
  )
}

function formatMetadata(raw: string | undefined) {
  if (!raw) return '—'
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}
