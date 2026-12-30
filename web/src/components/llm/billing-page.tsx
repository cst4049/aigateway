import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity, CalendarDays, CheckCircle2, ChevronLeft, ChevronRight, Coins, Cpu, Search, TrendingUp, XCircle } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery } from '@/lib/queries'
import { formatCompactNumber, formatDateTime, formatMicros, formatMicrosExact, formatNumber } from '@/lib/format'
import type { Overview, UsageChainView, UsageEntry, UsagePayload } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, CopyButton, EmptyState, Input, Modal, PageHeader, Pagination, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'
import { RoutingChainPanel } from '@/components/llm/routing-chain-panel'
import { PayloadPanel } from '@/components/llm/payload-panel'
import { TrendChart } from '@/components/charts/trend-chart'
import { KpiTile } from '@/components/overview/overview-panel'

export const PAGE_SIZE = 20

// Query string for the overview-range endpoints: month bounds plus the fixed
// day granularity that drives the monthly trend charts.
export function buildRangeQuery(from: string, to: string) {
  return buildQuery({ from, to, granularity: 'day' })
}

export interface BillingTableOptions {
  showUser?: boolean
  showOrg?: boolean
  showDepartment?: boolean
  showRequestID?: boolean
}

export interface BillingPageProps {
  title: string
  description: string
  // Overview-range endpoint for the monthly tab; receives the picked month's
  // inclusive date bounds. The usage list endpoint takes from/to plus the
  // model search and pagination.
  overviewUrl: (from: string, to: string) => string
  usageUrl: (params: { from: string; to: string; model: string; page: number }) => string
  queryKeyBase: readonly unknown[]
  table?: BillingTableOptions
  // When set, usage rows gain a details button that opens the recorded
  // routing chain and request/response bodies.
  detailUrls?: { chain: (usageId: number) => string; payload: (usageId: number) => string }
}

function pad(value: number) {
  return String(value).padStart(2, '0')
}

function dateInputValue(date: Date) {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

// The pickers speak plain dates; the backend resolves them in the display
// timezone and treats the end date as inclusive.
function monthBounds(year: number, month: number) {
  const lastDay = new Date(year, month, 0).getDate()
  return { from: `${year}-${pad(month)}-01`, to: `${year}-${pad(month)}-${pad(lastDay)}` }
}

export function BillingPage(props: BillingPageProps) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<'bill' | 'logs'>('bill')

  return (
    <div>
      <PageHeader title={props.title} description={props.description} />
      <div className="mb-4 flex rounded-lg border bg-muted/40 p-0.5 w-fit">
        {([
          ['bill', t('Monthly bill')],
          ['logs', t('Call log')],
        ] as const).map(([value, label]) => (
          <button
            key={value}
            type="button"
            aria-pressed={tab === value}
            onClick={() => setTab(value)}
            className={
              tab === value
                ? 'rounded-md px-3 py-1.5 text-sm font-medium text-foreground shadow-sm bg-card'
                : 'rounded-md px-3 py-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground'
            }
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'bill' ? (
        <MonthlyBill overviewUrl={props.overviewUrl} queryKeyBase={props.queryKeyBase} />
      ) : (
        <UsageLogTab
          usageUrl={props.usageUrl}
          queryKeyBase={props.queryKeyBase}
          table={props.table}
          detailUrls={props.detailUrls}
        />
      )}
    </div>
  )
}

// MonthlyBill summarizes one calendar month from the overview-range endpoint,
// which reads the usage_daily_stats materialized view for day-granularity
// series and the per-model/per-key/member breakdowns.
function MonthlyBill(props: { overviewUrl: (from: string, to: string) => string; queryKeyBase: readonly unknown[] }) {
  const { t, i18n } = useTranslation()
  const now = new Date()
  const [year, setYear] = useState(now.getFullYear())
  const [month, setMonth] = useState(now.getMonth() + 1)

  const bounds = monthBounds(year, month)
  const overview = useQuery({
    queryKey: [...props.queryKeyBase, 'monthly', year, month],
    queryFn: () => api<Overview>(props.overviewUrl(bounds.from, bounds.to)),
  })

  if (overview.isPending) {
    return <div className="flex justify-center py-16"><Spinner /></div>
  }
  if (!overview.data) {
    return <EmptyState icon={<CalendarDays className="size-6" />} title={t('Could not load usage statistics')} />
  }
  const data = overview.data
  const failed = Math.max(0, data.calls - (data.success_calls ?? 0))
  const rate = data.calls > 0 ? (((data.success_calls ?? 0) / data.calls) * 100).toFixed(1) : '—'
  const num = (value: number) => formatCompactNumber(value, i18n.language)
  const money = (value: number) => formatMicros(value, i18n.language)
  const formatDateLabel = (value: string) => (value.length >= 10 ? value.slice(5, 10) : value)
  const members = data.top_members ?? data.top_users ?? []

  const atCurrentMonth = year === now.getFullYear() && month === now.getMonth() + 1

  function shiftMonth(delta: number) {
    const shifted = new Date(year, month - 1 + delta, 1)
    setYear(shifted.getFullYear())
    setMonth(shifted.getMonth() + 1)
  }

  return (
    <div className="space-y-6">
      <div className="flex w-fit items-center gap-1 rounded-xl border bg-card px-2 py-1.5">
        <CalendarDays className="mr-1 size-4 text-muted-foreground" aria-hidden="true" />
        <button
          type="button"
          aria-label={t('Previous month')}
          onClick={() => shiftMonth(-1)}
          className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
        >
          <ChevronLeft className="size-4" aria-hidden="true" />
        </button>
        <input
          type="month"
          value={`${year}-${pad(month)}`}
          onChange={(event) => {
            const [nextYear, nextMonth] = event.target.value.split('-').map(Number)
            if (nextYear && nextMonth) {
              setYear(nextYear)
              setMonth(nextMonth)
            }
          }}
          className="w-32 bg-transparent text-center text-sm font-medium text-foreground outline-none"
          aria-label={t('Monthly bill')}
        />
        <button
          type="button"
          aria-label={t('Next month')}
          disabled={atCurrentMonth}
          onClick={() => shiftMonth(1)}
          className="rounded-md p-1.5 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground disabled:opacity-40"
        >
          <ChevronRight className="size-4" aria-hidden="true" />
        </button>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiTile icon={<Activity className="size-5" />} label={t('Calls')} value={num(data.calls)} />
        <KpiTile
          icon={<CheckCircle2 className="size-5" />}
          label={t('Success')}
          value={num(data.success_calls ?? 0)}
          caption={`${t('Success rate')} ${rate}%`}
        />
        <KpiTile icon={<XCircle className="size-5" />} label={t('Failed')} value={num(failed)} />
        <KpiTile
          icon={<Cpu className="size-5" />}
          label={t('Tokens')}
          value={num(data.prompt_tokens + data.completion_tokens)}
          caption={t('Input {{input}} · Output {{output}}', {
            input: formatNumber(data.prompt_tokens, i18n.language),
            output: formatNumber(data.completion_tokens, i18n.language),
          })}
        />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <KpiTile icon={<Coins className="size-5" />} label={t('Cost')} value={money(data.cost_micros)} />
        <KpiTile icon={<TrendingUp className="size-5" />} label={t('Amount used')} value={money(data.charged_micros)} />
      </div>

      <div className="grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title={t('Calls trend')} />
          <CardBody>
            <TrendChart
              series={[{ points: data.series.map((point) => ({ date: point.date, value: point.calls })) }]}
              title={t('Calls trend')}
              formatValue={num}
              formatDateLabel={formatDateLabel}
            />
          </CardBody>
        </Card>
        <Card>
          <CardHeader title={t('Spend trend')} />
          <CardBody>
            <TrendChart
              series={[{ points: data.series.map((point) => ({ date: point.date, value: point.charged_micros })) }]}
              title={t('Spend trend')}
              formatValue={money}
              formatAxis={(value) => `¥${formatCompactNumber(value / 1_000_000, i18n.language)}`}
              formatDateLabel={formatDateLabel}
            />
          </CardBody>
        </Card>
      </div>

      <BillTable
        title={t('Model bill')}
        rows={data.top_models.map((model) => ({
          key: model.model_name,
          name: model.model_name,
          calls: model.calls,
          successCalls: model.success_calls,
          tokens: model.tokens,
          chargedMicros: model.charged_micros,
        }))}
      />
      <BillTable
        title={t('API key bill')}
        rows={(data.top_tokens ?? []).map((token) => ({
          key: String(token.token_id),
          name: token.token_name || `#${token.token_id}`,
          calls: token.calls,
          successCalls: token.success_calls,
          tokens: token.tokens,
          chargedMicros: token.charged_micros,
        }))}
      />
      {members.length > 0 ? (
        <BillTable
          title={t('Member bill')}
          rows={members.map((member) => ({
            key: String(member.user_id),
            name: member.display_name || member.username || `#${member.user_id}`,
            sub: member.username,
            calls: member.calls,
            successCalls: member.success_calls,
            tokens: member.tokens,
            chargedMicros: member.charged_micros,
          }))}
        />
      ) : null}
    </div>
  )
}

function BillTable(props: {
  title: string
  rows: { key: string; name: string; sub?: string; calls: number; successCalls: number; tokens: number; chargedMicros: number }[]
}) {
  const { t, i18n } = useTranslation()
  const maxCalls = Math.max(1, ...props.rows.map((row) => row.calls))
  return (
    <Card>
      <CardHeader title={props.title} />
      {props.rows.length === 0 ? (
        <EmptyState title={t('No usage yet')} description={t('Usage appears here after you send your first request.')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="px-5 py-3 font-medium">{t('Name')}</th>
                <th className="px-5 py-3 font-medium">{t('Calls')}</th>
                <th className="px-5 py-3 font-medium">{t('Success')}</th>
                <th className="px-5 py-3 font-medium">{t('Failed')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Tokens')}</th>
                <th className="px-5 py-3 text-right font-medium">{t('Amount used')}</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {props.rows.map((row) => (
                <tr key={row.key}>
                  <td className="px-5 py-3">
                    <p className="max-w-44 truncate font-medium" title={row.name}>{row.name}</p>
                    {row.sub ? <p className="max-w-44 truncate text-xs text-muted-foreground">{row.sub}</p> : null}
                  </td>
                  <td className="px-5 py-3">
                    <div className="flex items-center gap-2">
                      <span className="h-1.5 w-14 overflow-hidden rounded-full bg-muted" aria-hidden="true">
                        <span
                          className="block h-full rounded-r-[4px]"
                          style={{ width: `${Math.max(4, (row.calls / maxCalls) * 100)}%`, backgroundColor: 'var(--chart-series-1)' }}
                        />
                      </span>
                      <span className="tabular-nums">{formatCompactNumber(row.calls, i18n.language)}</span>
                    </div>
                  </td>
                  <td className="px-5 py-3 tabular-nums text-success">{formatCompactNumber(row.successCalls, i18n.language)}</td>
                  <td className="px-5 py-3 tabular-nums text-danger">{formatCompactNumber(Math.max(0, row.calls - row.successCalls), i18n.language)}</td>
                  <td className="px-5 py-3 text-right tabular-nums">{formatCompactNumber(row.tokens, i18n.language)}</td>
                  <td className="px-5 py-3 text-right tabular-nums">{formatMicros(row.chargedMicros, i18n.language)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}

// UsageLogTab lists single calls with a date-range filter that defaults to the
// current month, on top of the model-name search the page already had.
function UsageLogTab(props: {
  usageUrl: (params: { from: string; to: string; model: string; page: number }) => string
  queryKeyBase: readonly unknown[]
  table?: BillingTableOptions
  detailUrls?: BillingPageProps['detailUrls']
}) {
  const { t } = useTranslation()
  const today = new Date()
  const [from, setFrom] = useState(dateInputValue(new Date(today.getFullYear(), today.getMonth(), 1)))
  const [to, setTo] = useState(dateInputValue(today))
  const [applied, setApplied] = useState({ from, to, model: '' })
  const [model, setModel] = useState('')
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<UsageEntry | null>(null)

  const usage = useQuery({
    queryKey: [...props.queryKeyBase, 'logs', applied, page],
    queryFn: () => apiList<UsageEntry>(props.usageUrl({ ...applied, page })),
  })

  return (
    <Card>
      <CardHeader
        title={t('Usage history')}
        description={t('What each request cost, which model served it and who paid for it.')}
        actions={
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              setApplied({ from, to, model: model.trim() })
              setPage(1)
            }}
          >
            <Input
              type="date"
              className="w-36"
              value={from}
              max={to}
              onChange={(event) => setFrom(event.target.value)}
              aria-label={t('From')}
            />
            <span className="text-muted-foreground">–</span>
            <Input
              type="date"
              className="w-36"
              value={to}
              min={from}
              onChange={(event) => setTo(event.target.value)}
              aria-label={t('To')}
            />
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
              <Input
                className="w-52 pl-9"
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
      ) : (
        <UsageTable
          entries={usage.data?.data ?? []}
          onDetails={props.detailUrls ? setSelected : undefined}
          {...props.table}
        />
      )}
      <Pagination page={page} pageSize={PAGE_SIZE} total={usage.data?.meta.total ?? 0} onPage={setPage} />

      {props.detailUrls && selected ? (
        <UsageDetailModal
          entry={selected}
          chainUrl={props.detailUrls.chain(selected.id)}
          payloadUrl={props.detailUrls.payload(selected.id)}
          onClose={() => setSelected(null)}
        />
      ) : null}
    </Card>
  )
}

// UsageDetailModal shows one call's routing chain and recorded bodies. The
// chain and payload load on demand: usage lists never carry them.
function UsageDetailModal(props: { entry: UsageEntry; chainUrl: string; payloadUrl: string; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const chain = useQuery({
    queryKey: ['usage-detail-chain', props.entry.id],
    queryFn: () => api<UsageChainView>(props.chainUrl),
    retry: false,
  })
  const payload = useQuery({
    queryKey: ['usage-detail-payload', props.entry.id],
    queryFn: () => api<UsagePayload>(props.payloadUrl),
    enabled: props.entry.has_payload,
    retry: false,
  })

  return (
    <Modal
      open
      extraWide
      title={t('Call details')}
      description={t('The full request and response recorded for this call.')}
      onClose={props.onClose}
      footer={<Button onClick={props.onClose}>{t('Close')}</Button>}
    >
      <div className="space-y-4">
        <dl className="grid gap-3 text-xs sm:grid-cols-2">
          <div>
            <dt className="text-muted-foreground">{t('Request ID')}</dt>
            <dd className="mt-1 flex flex-wrap items-center gap-2 font-mono">
              <span className="break-all">{props.entry.request_id || '—'}</span>
              {props.entry.request_id ? <CopyButton value={props.entry.request_id} /> : null}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('Model')}</dt>
            <dd className="mt-1 font-mono">{props.entry.model_name || '—'}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('Status')}</dt>
            <dd className="mt-1">
              <Badge tone={props.entry.status === 'success' ? 'success' : 'danger'}>
                {props.entry.status === 'success' ? t('Success') : t('Failed')}
              </Badge>
              {props.entry.error_code ? <span className="ml-2 font-mono text-danger">{props.entry.error_code}</span> : null}
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('Time')}</dt>
            <dd className="mt-1">{formatDateTime(props.entry.created_at, i18n.language)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('Charged')}</dt>
            <dd className="mt-1 tabular-nums">{formatMicrosExact(props.entry.charged_micros, i18n.language)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('Usage')}</dt>
            <dd className="mt-1 tabular-nums">
              {props.entry.prompt_tokens} + {props.entry.completion_tokens}
              {props.entry.image_count > 0 ? ` · ${t('{{count}} images', { count: props.entry.image_count })}` : ''}
            </dd>
          </div>
        </dl>

        {chain.isPending ? (
          <div className="flex justify-center py-8"><Spinner /></div>
        ) : (
          (chain.data?.routing_chain?.length ?? 0) > 1 ? (
            <RoutingChainPanel attempts={chain.data!.routing_chain ?? []} />
          ) : null
        )}

        {props.entry.has_payload ? (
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
    </Modal>
  )
}
