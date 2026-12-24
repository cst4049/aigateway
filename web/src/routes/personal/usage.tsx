import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Search } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime } from '@/lib/format'
import type { UsageChainView, UsageEntry, UsagePayload } from '@/lib/types'
import { Badge, Button, Card, CardHeader, CopyButton, EmptyState, Input, Modal, PageHeader, Pagination, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'
import { RoutingChainPanel } from '@/components/llm/routing-chain-panel'
import { PayloadPanel } from '@/components/llm/payload-panel'

const PAGE_SIZE = 20

export function PersonalUsagePage() {
  const { t, i18n } = useTranslation()
  const [model, setModel] = useState('')
  const [appliedModel, setAppliedModel] = useState('')
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<UsageEntry | null>(null)

  const usage = useQuery({
    queryKey: queryKeys.personalUsage(appliedModel, page),
    queryFn: () => apiList<UsageEntry>(`/me/usage${buildQuery({ model: appliedModel, page, page_size: PAGE_SIZE })}`),
  })

  // The routing chain is fetched only when the detail view opens: usage lists
  // leave it out so a page of rows never carries every call's chain JSON.
  const chain = useQuery({
    queryKey: queryKeys.personalUsageChain(selected?.id ?? 0),
    queryFn: () => api<UsageChainView>(`/me/usage/${selected?.id}/chain`),
    enabled: selected !== null,
    retry: false,
  })

  // The recorded request/response bodies likewise load on demand and only
  // for calls that actually carry them.
  const payload = useQuery({
    queryKey: queryKeys.personalUsagePayload(selected?.id ?? 0),
    queryFn: () => api<UsagePayload>(`/me/usage/${selected?.id}/payload`),
    enabled: selected !== null && selected.has_payload,
    retry: false,
  })

  return (
    <div>
      <PageHeader
        title={t('Call log')}
        description={t('Personal pay-as-you-go requests. Organization calls are listed in the organization view.')}
      />

      <Card>
        <CardHeader
          title={t('Usage history')}
          description={t('What each request cost, which model served it and who paid for it.')}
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
            title={t('No usage yet')}
            description={t('Usage appears here after you send your first request.')}
          />
        ) : (
          <UsageTable entries={usage.data?.data ?? []} onDetails={setSelected} />
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={usage.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={selected !== null}
        title={t('Call details')}
        description={t('The routing chain and recorded content of this call.')}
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
                <dt className="text-muted-foreground">{t('Model')}</dt>
                <dd className="mt-1 font-mono">{selected.model_name || '—'}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Status')}</dt>
                <dd className="mt-1">
                  <Badge tone={selected.status === 'success' ? 'success' : 'danger'}>
                    {selected.status === 'success' ? t('Success') : t('Failed')}
                  </Badge>
                  {selected.error_code ? <span className="ml-2 font-mono text-danger">{selected.error_code}</span> : null}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('Time')}</dt>
                <dd className="mt-1">{formatDateTime(selected.created_at, i18n.language)}</dd>
              </div>
            </dl>

            {chain.isPending ? (
              <div className="flex justify-center py-8"><Spinner /></div>
            ) : /* Only calls that actually fell back or retried carry a chain;
                   a first-try success is not a fallback. */
            (chain.data?.routing_chain?.length ?? 0) > 1 ? (
              <RoutingChainPanel attempts={chain.data!.routing_chain ?? []} />
            ) : null}

            {selected.has_payload ? (
              payload.isPending ? (
                <div className="flex justify-center py-8"><Spinner /></div>
              ) : payload.data ? (
                <div className="space-y-4">
                  <PayloadPanel title={t('Input')} value={payload.data.input} truncated={payload.data.input_truncated} />
                  <PayloadPanel title={t('Output')} value={payload.data.output} truncated={payload.data.output_truncated} />
                </div>
              ) : null
            ) : null}
          </div>
        ) : null}
      </Modal>
    </div>
  )
}
