import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClipboardList, Search } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime, formatMicrosExact } from '@/lib/format'
import type { RoutingAttempt, UsageEntry, UsagePayload } from '@/lib/types'
import { Badge, Button, Card, CardHeader, CopyButton, EmptyState, Input, Modal, PageHeader, Pagination, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'

const PAGE_SIZE = 20

function prettyPayload(value: string) {
  if (!value) return '—'
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return value
  }
}

function PayloadPanel(props: { title: string; value: string; truncated: boolean }) {
  const { t } = useTranslation()
  return (
    <section>
      <div className="mb-2 flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{props.title}</h3>
        {props.truncated ? <Badge tone="warning">{t('Truncated')}</Badge> : null}
      </div>
      <pre className="max-h-[40vh] overflow-auto whitespace-pre-wrap break-words rounded-lg border bg-muted/40 p-3 font-mono text-xs">
        {prettyPayload(props.value)}
      </pre>
    </section>
  )
}

function attemptStatusTone(status: RoutingAttempt['status']) {
  if (status === 'success') return 'success' as const
  if (status === 'rate_limited') return 'warning' as const
  return 'danger' as const
}

// Shows the per-attempt routing chain: BYOK relays tried in order, each
// fallback/retry, and the platform leg that finally served the call.
function RoutingChainPanel(props: { attempts: RoutingAttempt[] }) {
  const { t } = useTranslation()
  return (
    <section>
      <h3 className="mb-2 text-sm font-semibold">{t('Routing chain')}</h3>
      <ol className="space-y-2">
        {props.attempts.map((attempt, index) => (
          <li key={`${attempt.stage}-${attempt.name}-${index}`} className="rounded-lg border bg-muted/30 p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-muted-foreground">{index + 1}.</span>
              <Badge tone={attempt.stage === 'platform' ? 'neutral' : 'accent'}>
                {attempt.stage === 'platform' ? t('Platform fallback') : t('Custom relay')}
              </Badge>
              <span className="font-medium">{attempt.name || '—'}</span>
              {attempt.provider ? <span className="text-muted-foreground">{attempt.provider}</span> : null}
              {index > 0 ? (
                <span className="text-muted-foreground">
                  {attempt.status === 'rate_limited' ? t('Retried after rate limit') : t('Fallback retry')}
                </span>
              ) : null}
              <Badge tone={attemptStatusTone(attempt.status)}>
                {attempt.status === 'success'
                  ? t('Success')
                  : attempt.status === 'rate_limited'
                    ? t('Rate limited')
                    : t('Failed')}
              </Badge>
              {attempt.latency_millis !== undefined ? (
                <span className="tabular-nums text-muted-foreground">{t('{{count}} ms', { count: attempt.latency_millis })}</span>
              ) : null}
            </div>
            {attempt.error_code ? (
              <p className="mt-1 break-all font-mono text-danger">{attempt.error_code}</p>
            ) : null}
          </li>
        ))}
      </ol>
    </section>
  )
}

export function AdminUsagePage() {
  const { t, i18n } = useTranslation()
  const [model, setModel] = useState('')
  const [appliedModel, setAppliedModel] = useState('')
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<UsageEntry | null>(null)

  const usage = useQuery({
    queryKey: queryKeys.adminUsage(appliedModel, page),
    queryFn: () => apiList<UsageEntry>(`/admin/usage${buildQuery({ model: appliedModel, page, page_size: PAGE_SIZE })}`),
  })

  const payload = useQuery({
    queryKey: queryKeys.adminUsagePayload(selected?.id ?? 0),
    queryFn: () => api<UsagePayload>(`/admin/usage/${selected?.id}/payload`),
    enabled: selected !== null,
    retry: false,
  })

  return (
    <div>
      <PageHeader
        title={t('Call log')}
        description={t('Every proxied call across the platform, including organization requests.')}
      />

      <Card>
        <CardHeader
          title={t('Usage history')}
          description={t('Who called which model, through which channel, and what it cost.')}
          actions={
            <form
              className="flex items-center gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                setAppliedModel(model.trim())
                setPage(1)
              }}
            >
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
                <Input
                  className="w-56 pl-9"
                  value={model}
                  onChange={(event) => setModel(event.target.value)}
                  placeholder={t('Filter by model name')}
                  aria-label={t('Filter by model name')}
                />
              </div>
              <Button type="submit" variant="outline" size="sm">{t('Search')}</Button>
            </form>
          }
        />
        {usage.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : (usage.data?.data.length ?? 0) === 0 ? (
          <EmptyState
            icon={<ClipboardList className="size-6" />}
            title={t('No usage yet')}
            description={t('Usage appears here after you send your first request.')}
          />
        ) : (
          <UsageTable
            entries={usage.data?.data ?? []}
            showUser
            showOrg
            showDepartment
            showRequestID
            onDetails={setSelected}
          />
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={usage.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={selected !== null}
        extraWide
        title={t('Call details')}
        description={t('The full request and response recorded for this call.')}
        onClose={() => setSelected(null)}
        footer={<Button onClick={() => setSelected(null)}>{t('Close')}</Button>}
      >
        {selected ? (
          <div className="space-y-4">
            <dl className="grid gap-3 text-xs sm:grid-cols-2">
              <div>
                <dt className="text-muted-foreground">{t('Request ID')}</dt>
                <dd className="mt-1 flex flex-wrap items-center gap-2 font-mono">
                  <span className="break-all">{selected.request_id || '—'}</span>
                  {selected.request_id ? <CopyButton value={selected.request_id} /> : null}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Upstream request ID')}</dt>
                <dd className="mt-1 break-all font-mono">{selected.upstream_request_id || '—'}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Model')}</dt>
                <dd className="mt-1 font-mono">{selected.model_name || '—'}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('API key')}</dt>
                <dd className="mt-1">
                  {selected.token_name || (selected.token_id > 0 ? `#${selected.token_id}` : '—')}
                  {selected.token_prefix ? <span className="ml-2 font-mono text-muted-foreground">{selected.token_prefix}••••</span> : null}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Caller')}</dt>
                <dd className="mt-1">
                  {selected.caller_display_name || selected.caller_username || '—'}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Status')}</dt>
                <dd className="mt-1">
                  {selected.status === 'success' ? t('Success') : t('Failed')} · {t('HTTP {{status}}', { status: selected.http_status })}
                  {selected.error_code ? <span className="ml-2 font-mono text-danger">{selected.error_code}</span> : null}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Channel')}</dt>
                <dd className="mt-1">
                  {selected.channel_name || (selected.channel_id > 0 ? `#${selected.channel_id}` : '—')}
                  {selected.channel_provider ? <span className="ml-2 text-muted-foreground">{selected.channel_provider}</span> : null}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Tenant')}</dt>
                <dd className="mt-1">
                  {selected.organization_name || (selected.organization_id > 0 ? `#${selected.organization_id}` : '—')}
                </dd>
              </div>
              {selected.organization_id > 0 ? (
                <div>
                  <dt className="text-muted-foreground">{t('Department')}</dt>
                  <dd className="mt-1">
                    {selected.unit_name || t('Unassigned')}
                    {selected.unit_code || selected.unit_id > 0 ? (
                      <span className="ml-2 font-mono text-muted-foreground">
                        {selected.unit_code || `#${selected.unit_id}`}
                      </span>
                    ) : null}
                  </dd>
                </div>
              ) : null}
              <div>
                <dt className="text-muted-foreground">{t('Billing account')}</dt>
                <dd className="mt-1">{selected.username || `#${selected.user_id}`}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Charged')}</dt>
                <dd className="mt-1 tabular-nums">{formatMicrosExact(selected.charged_micros, i18n.language)}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Usage')}</dt>
                <dd className="mt-1 tabular-nums">
                  {selected.prompt_tokens} + {selected.completion_tokens}
                  {selected.image_count > 0 ? ` · ${t('{{count}} images', { count: selected.image_count })}` : ''}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Time')}</dt>
                <dd className="mt-1">{formatDateTime(selected.created_at, i18n.language)}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Client IP')}</dt>
                <dd className="mt-1">
                  {selected.client_ip || '—'}
                  {selected.is_stream ? <Badge className="ml-2" tone="neutral">{t('Stream')}</Badge> : null}
                </dd>
              </div>
              <div className="sm:col-span-2">
                <dt className="text-muted-foreground">{t('User agent')}</dt>
                <dd className="mt-1 break-all font-mono">{selected.user_agent || '—'}</dd>
              </div>
            </dl>

            {(selected.routing_chain?.length ?? 0) > 0 ? (
              <RoutingChainPanel attempts={selected.routing_chain!} />
            ) : null}

            {payload.isPending ? (
              <div className="flex justify-center py-8"><Spinner /></div>
            ) : payload.isError || !payload.data ? (
              <EmptyState
                title={t('No recorded content')}
                description={t('Input and output were not recorded for this call.')}
              />
            ) : (
              <div className="space-y-4">
                <PayloadPanel title={t('Input')} value={payload.data.input} truncated={payload.data.input_truncated} />
                <PayloadPanel title={t('Output')} value={payload.data.output} truncated={payload.data.output_truncated} />
              </div>
            )}
          </div>
        ) : null}
      </Modal>
    </div>
  )
}
