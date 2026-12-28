import { useEffect, useState, type ChangeEvent, type UIEvent } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Coins, Eye, Paperclip, Plus, Search, Wallet, X } from 'lucide-react'
import { api, apiList } from '@/lib/api'
import { buildQuery, queryKeys } from '@/lib/queries'
import { formatDateTime, formatMicrosExact, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { AdminOrg, AdminUser, AdminWalletRecord } from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardHeader,
  EmptyState,
  Field,
  Input,
  Modal,
  PageHeader,
  Pagination,
  Select,
  Spinner,
} from '@/components/ui'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 20
const TARGET_PAGE_SIZE = 20

type OwnerType = 'user' | 'org'
type KindTone = 'success' | 'warning' | 'accent' | 'neutral'
type RechargeTarget = { id: number; name: string }

// recordKindLabel refines self-service top-ups into their payment channel;
// admin recharges keep their own label.
function recordKindLabel(record: { kind: string; channel?: string }, t: (key: string) => string) {
  if (record.kind === 'topup') {
    if (record.channel === 'alipay') return t('Alipay')
    if (record.channel === 'wechat') return t('WeChat Pay')
    return t('Self-service recharge')
  }
  if (record.kind === 'admin_topup') return t('Admin recharge')
  return record.kind
}

function kindTone(kind: string): KindTone {
  switch (kind) {
    case 'topup':
      return 'success'
    case 'admin_topup':
      return 'accent'
    default:
      return 'neutral'
  }
}

export function AdminRechargesPage() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [appliedSearch, setAppliedSearch] = useState('')
  const [ownerType, setOwnerType] = useState('')
  const [kind, setKind] = useState('')
  const [page, setPage] = useState(1)

  const [open, setOpen] = useState(false)
  const [targetType, setTargetType] = useState<OwnerType>('user')
  const [targetSearch, setTargetSearch] = useState('')
  const [targetQuery, setTargetQuery] = useState('')
  const [selectedTarget, setSelectedTarget] = useState<RechargeTarget | null>(null)
  const [listOpen, setListOpen] = useState(false)
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [voucher, setVoucher] = useState<{ data: string; name: string } | null>(null)
  const [formError, setFormError] = useState('')

  // Search-as-you-type with a small debounce. The list loads one page at a
  // time — the first page shows immediately, scrolling loads more — so the
  // picker never pulls the whole user or organization table.
  useEffect(() => {
    const timer = setTimeout(() => setTargetQuery(targetSearch.trim()), 300)
    return () => clearTimeout(timer)
  }, [targetSearch])

  const records = useQuery({
    queryKey: queryKeys.adminRecharges(appliedSearch, ownerType, kind, page),
    queryFn: () =>
      apiList<AdminWalletRecord>(
        `/admin/recharges${buildQuery({ q: appliedSearch, owner_type: ownerType, kind, page, page_size: PAGE_SIZE })}`,
      ),
  })

  const targets = useInfiniteQuery({
    queryKey: ['admin', 'recharge-targets', targetType, targetQuery],
    queryFn: async ({ pageParam }) => {
      if (targetType === 'user') {
        const result = await apiList<AdminUser>(`/admin/users${buildQuery({ q: targetQuery, page: pageParam, page_size: TARGET_PAGE_SIZE })}`)
        return { items: result.data.map((user) => ({ id: user.id, name: `${user.display_name} (${user.username})` })), total: result.meta.total }
      }
      const result = await apiList<AdminOrg>(`/admin/organizations${buildQuery({ q: targetQuery, page: pageParam, page_size: TARGET_PAGE_SIZE })}`)
      return { items: result.data.map((org) => ({ id: org.id, name: org.name })), total: result.meta.total }
    },
    initialPageParam: 1,
    getNextPageParam: (lastPage, allPages) =>
      allPages.reduce((sum, page) => sum + page.items.length, 0) < lastPage.total ? allPages.length + 1 : undefined,
    enabled: listOpen,
    staleTime: 30_000,
  })
  const flatTargets = targets.data?.pages.flatMap((page) => page.items) ?? []

  const recharge = useMutation({
    mutationFn: () => {
      const path = targetType === 'user' ? `/admin/users/${selectedTarget?.id}/recharge` : `/admin/organizations/${selectedTarget?.id}/recharge`
      return api<{ balance_micros: number }>(path, {
        method: 'POST',
        body: {
          amount_micros: yuanToMicros(Number(amount)),
          note: note.trim(),
          voucher: voucher?.data ?? '',
          voucher_name: voucher?.name ?? '',
        },
      })
    },
    onSuccess: () => {
      notifySuccess(t('Recharge completed'))
      setOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['admin', 'recharges'] })
      void queryClient.invalidateQueries({ queryKey: ['admin', 'users'] })
      void queryClient.invalidateQueries({ queryKey: ['admin', 'orgs'] })
    },
    onError: (error) => notifyError(error),
  })

  async function pickVoucher(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) {
      return
    }
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type) || file.size > 512 * 1024) {
      setFormError(t('The voucher must be a PNG, JPEG or WebP image of at most 512 KB'))
      return
    }
    setFormError('')
    const data = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result ?? ''))
      reader.onerror = () => reject(reader.error ?? new Error('read_failed'))
      reader.readAsDataURL(file)
    })
    setVoucher({ data, name: file.name })
  }

  function openRecharge() {
    setTargetType('user')
    setTargetSearch('')
    setTargetQuery('')
    setSelectedTarget(null)
    setListOpen(false)
    setAmount('')
    setNote('')
    setVoucher(null)
    setFormError('')
    setOpen(true)
  }

  function submitRecharge() {
    const value = Number(amount)
    if (!selectedTarget) {
      setFormError(t('Choose a target'))
      return
    }
    if (!amount || Number.isNaN(value) || value <= 0) {
      setFormError(t('Enter an amount greater than zero'))
      return
    }
    if (!note.trim()) {
      setFormError(t('Add a note describing the recharge'))
      return
    }
    setFormError('')
    recharge.mutate()
  }

  const rows = records.data?.data ?? []

  // Load the next page when the dropdown is scrolled near its bottom.
  function onTargetListScroll(event: UIEvent<HTMLDivElement>) {
    const el = event.currentTarget
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 24) {
      if (targets.hasNextPage && !targets.isFetchingNextPage) {
        void targets.fetchNextPage()
      }
    }
  }

  return (
    <div>
      <PageHeader
        title={t('Recharge management')}
        description={t('Review every wallet top-up and adjustment, and credit user or organization wallets from one place.')}
        actions={
          <Button onClick={openRecharge}>
            <Plus className="size-4" aria-hidden="true" />
            {t('New recharge')}
          </Button>
        }
      />

      <Card>
        <CardHeader
          title={t('Recharge records')}
          description={t('Every recharge is kept with its amount, balance after the change, note and payment voucher.')}
          actions={
            <form
              className="flex flex-wrap items-center gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                setAppliedSearch(search.trim())
                setPage(1)
              }}
            >
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
                <Input
                  className="w-64 pl-9"
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                  placeholder={t('Search by owner name or note')}
                  aria-label={t('Search by owner name or note')}
                />
              </div>
              <Select
                className="w-36"
                aria-label={t('Wallet owner')}
                value={ownerType}
                onChange={(event) => {
                  setOwnerType(event.target.value)
                  setPage(1)
                }}
              >
                <option value="">{t('All')}</option>
                <option value="user">{t('Users')}</option>
                <option value="org">{t('Organizations')}</option>
              </Select>
              <Select
                className="w-36"
                aria-label={t('Record type')}
                value={kind}
                onChange={(event) => {
                  setKind(event.target.value)
                  setPage(1)
                }}
              >
                <option value="">{t('All')}</option>
                <option value="topup">{t('Self-service recharge')}</option>
                <option value="admin_topup">{t('Admin recharge')}</option>
              </Select>
              <Button type="submit" variant="outline">{t('Search')}</Button>
            </form>
          }
        />

        {records.isPending ? (
          <div className="flex justify-center py-12"><Spinner /></div>
        ) : rows.length === 0 ? (
          <EmptyState
            icon={<Wallet className="size-6" />}
            title={t('No recharge records yet.')}
            description={t('Recharges appear here after you credit a user or organization wallet.')}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
                <tr>
                  <th className="px-5 py-3 font-medium">{t('Time')}</th>
                  <th className="px-5 py-3 font-medium">{t('Target')}</th>
                  <th className="px-5 py-3 font-medium">{t('Type')}</th>
                  <th className="px-5 py-3 font-medium">{t('Amount')}</th>
                  <th className="px-5 py-3 font-medium">{t('Balance after')}</th>
                  <th className="px-5 py-3 font-medium">{t('Note')}</th>
                  <th className="px-5 py-3 font-medium">{t('Voucher')}</th>
                  <th className="px-5 py-3 font-medium">{t('Recorded by')}</th>
                </tr>
              </thead>
              <tbody className="divide-y">
                {rows.map((record) => (
                  <tr key={record.id}>
                    <td className="px-5 py-3 text-xs text-muted-foreground">{formatDateTime(record.created_at, i18n.language)}</td>
                    <td className="px-5 py-3">
                      <p className="font-medium">{record.owner_name || `#${record.owner_id}`}</p>
                      <p className="text-xs text-muted-foreground">
                        {record.owner_type === 'user'
                          ? record.owner_username
                            ? `@${record.owner_username}`
                            : t('User')
                          : t('Organization')}
                      </p>
                    </td>
                    <td className="px-5 py-3">
                      <Badge tone={kindTone(record.kind)}>{recordKindLabel(record, t)}</Badge>
                    </td>
                    <td className={cn('px-5 py-3 font-medium tabular-nums', record.amount_micros < 0 ? 'text-danger' : 'text-emerald-600 dark:text-emerald-400')}>
                      {record.amount_micros > 0 ? '+' : ''}
                      {formatMicrosExact(record.amount_micros, i18n.language)}
                    </td>
                    <td className="px-5 py-3 tabular-nums">{formatMicrosExact(record.balance_after_micros, i18n.language)}</td>
                    <td className="max-w-xs px-5 py-3">
                      <p className="truncate" title={record.note}>{record.note || '—'}</p>
                    </td>
                    <td className="px-5 py-3">
                      {record.has_voucher ? (
                        <Button variant="ghost" size="sm" asChild>
                          <a href={`/api/admin/recharges/${record.id}/voucher`} target="_blank" rel="noopener noreferrer">
                            <Eye className="size-4" aria-hidden="true" />
                            {t('Voucher')}
                          </a>
                        </Button>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </td>
                    <td className="px-5 py-3 text-xs text-muted-foreground">
                      {record.created_by_name || `#${record.created_by}`}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pagination page={page} pageSize={PAGE_SIZE} total={records.data?.meta.total ?? 0} onPage={setPage} />
      </Card>

      <Modal
        open={open}
        title={t('New recharge')}
        description={t('Credit a user or organization wallet. The payment note and optional voucher are stored with the record.')}
        onClose={() => setOpen(false)}
        wide
        footer={
          <>
            <Button variant="outline" onClick={() => setOpen(false)}>{t('Cancel')}</Button>
            <Button loading={recharge.isPending} onClick={submitRecharge}>
              <Coins className="size-4" aria-hidden="true" />
              {t('Recharge')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <Field label={t('Recharge target')} htmlFor="recharge-target-type">
            <Select
              id="recharge-target-type"
              value={targetType}
              onChange={(event) => {
                setTargetType(event.target.value as OwnerType)
                setTargetSearch('')
                setTargetQuery('')
                setSelectedTarget(null)
                setFormError('')
              }}
            >
              <option value="user">{t('User wallet')}</option>
              <option value="org">{t('Organization wallet')}</option>
            </Select>
          </Field>

          <Field
            label={targetType === 'user' ? t('User account') : t('Organization')}
            htmlFor="recharge-target"
            hint={t('The first page is listed by default; scroll to the bottom to load more. Type a keyword to filter.')}
          >
            <div className="relative">
              <Input
                value={selectedTarget ? selectedTarget.name : targetSearch}
                onChange={(event) => {
                  setTargetSearch(event.target.value)
                  setSelectedTarget(null)
                  setListOpen(true)
                  setFormError('')
                }}
                onFocus={() => setListOpen(true)}
                onBlur={() => setTimeout(() => setListOpen(false), 150)}
                placeholder={targetType === 'user' ? t('Search by username or display name') : t('Search organizations')}
                aria-label={targetType === 'user' ? t('Search by username or display name') : t('Search organizations')}
                role="combobox"
                aria-expanded={listOpen && !selectedTarget}
                aria-controls="recharge-target-list"
                autoComplete="off"
              />
              {listOpen && !selectedTarget ? (
                <div
                  id="recharge-target-list"
                  className="absolute inset-x-0 top-full z-10 mt-1 max-h-56 overflow-y-auto rounded-lg border bg-card shadow-sm"
                  onScroll={onTargetListScroll}
                >
                  {targets.isFetching && flatTargets.length === 0 ? (
                    <p className="px-3 py-2 text-xs text-muted-foreground">{t('Searching…')}</p>
                  ) : flatTargets.length === 0 ? (
                    <p className="px-3 py-2 text-xs text-muted-foreground">{t('No matches found')}</p>
                  ) : (
                    <>
                      {flatTargets.map((target) => (
                        <button
                          key={target.id}
                          type="button"
                          onClick={() => {
                            setSelectedTarget(target)
                            setListOpen(false)
                            setFormError('')
                          }}
                          className="block w-full px-3 py-2 text-left text-sm hover:bg-muted/60"
                        >
                          {target.name}
                        </button>
                      ))}
                      {targets.isFetchingNextPage ? (
                        <p className="px-3 py-2 text-xs text-muted-foreground">{t('Loading more…')}</p>
                      ) : null}
                    </>
                  )}
                </div>
              ) : null}
            </div>
          </Field>

          <Field
            label={t('Amount (CNY)')}
            htmlFor="recharge-amount"
            hint={t('The amount is credited to the selected wallet immediately.')}
          >
            <Input
              id="recharge-amount"
              type="number"
              min="0.01"
              step="0.01"
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
            />
          </Field>

          <Field label={t('Note')} htmlFor="recharge-note" hint={t('Required. Describes where the payment came from.')}>
            <Input id="recharge-note" maxLength={200} value={note} onChange={(event) => setNote(event.target.value)} />
          </Field>

          <Field label={`${t('Payment voucher')} (${t('Optional')})`} htmlFor="recharge-voucher" hint={t('PNG, JPEG or WebP, up to 512 KB.')}>
            <div className="space-y-2">
              <Input id="recharge-voucher" type="file" accept="image/png,image/jpeg,image/webp" onChange={pickVoucher} />
              {voucher ? (
                <div className="flex items-center gap-3 rounded-lg border p-2">
                  <img src={voucher.data} alt={voucher.name} className="max-h-24 rounded" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium">{voucher.name}</p>
                    <Badge tone="success">{t('Attached')}</Badge>
                  </div>
                  <Button variant="ghost" size="sm" onClick={() => setVoucher(null)} aria-label={t('Remove')}>
                    <X className="size-4" aria-hidden="true" />
                  </Button>
                </div>
              ) : (
                <p className="flex items-center gap-1 text-xs text-muted-foreground">
                  <Paperclip className="size-3.5" aria-hidden="true" />
                  {t('No voucher attached')}
                </p>
              )}
            </div>
          </Field>

          {formError ? <p className="text-sm text-danger">{formError}</p> : null}
        </div>
      </Modal>
    </div>
  )
}
