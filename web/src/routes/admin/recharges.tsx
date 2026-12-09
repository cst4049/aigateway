import { useState, type ChangeEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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

type OwnerType = 'user' | 'org'
type KindTone = 'success' | 'warning' | 'accent' | 'neutral'
type RechargeTarget = { id: number; name: string }

function kindLabel(kind: string, t: (key: string) => string) {
  switch (kind) {
    case 'topup':
      return t('Recharge')
    case 'adjustment':
      return t('Adjustment')
    case 'allocation':
      return t('Allocation')
    case 'reclaim':
      return t('Reclaim')
    default:
      return kind
  }
}

function kindTone(kind: string): KindTone {
  switch (kind) {
    case 'topup':
      return 'success'
    case 'adjustment':
      return 'warning'
    case 'allocation':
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
  const [targetId, setTargetId] = useState(0)
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [voucher, setVoucher] = useState<{ data: string; name: string } | null>(null)
  const [formError, setFormError] = useState('')

  const records = useQuery({
    queryKey: queryKeys.adminRecharges(appliedSearch, ownerType, kind, page),
    queryFn: () =>
      apiList<AdminWalletRecord>(
        `/admin/recharges${buildQuery({ q: appliedSearch, owner_type: ownerType, kind, page, page_size: PAGE_SIZE })}`,
      ),
  })

  const targets = useQuery<RechargeTarget[]>({
    queryKey: ['admin', 'recharge-targets', targetType, targetSearch],
    queryFn: async () => {
      if (targetType === 'user') {
        const result = await apiList<AdminUser>(`/admin/users${buildQuery({ q: targetSearch, page: 1, page_size: 20 })}`)
        return result.data.map((user) => ({ id: user.id, name: `${user.display_name} (${user.username})` }))
      }
      const result = await apiList<AdminOrg>(`/admin/organizations${buildQuery({ q: targetSearch, page: 1, page_size: 20 })}`)
      return result.data.map((org) => ({ id: org.id, name: org.name }))
    },
    enabled: open,
    staleTime: 30_000,
  })

  const recharge = useMutation({
    mutationFn: () => {
      const path = targetType === 'user' ? `/admin/users/${targetId}/recharge` : `/admin/organizations/${targetId}/recharge`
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
    setTargetId(0)
    setAmount('')
    setNote('')
    setVoucher(null)
    setFormError('')
    setOpen(true)
  }

  function submitRecharge() {
    const value = Number(amount)
    if (!targetId) {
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
                <option value="topup">{t('Recharge')}</option>
                <option value="adjustment">{t('Adjustment')}</option>
                <option value="allocation">{t('Allocation')}</option>
                <option value="reclaim">{t('Reclaim')}</option>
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
                      <Badge tone={kindTone(record.kind)}>{kindLabel(record.kind, t)}</Badge>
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
                setTargetId(0)
                setFormError('')
              }}
            >
              <option value="user">{t('User wallet')}</option>
              <option value="org">{t('Organization wallet')}</option>
            </Select>
          </Field>

          <Field
            label={t('Target')}
            htmlFor="recharge-target"
            hint={t('Type a name to narrow the list, then choose the wallet to credit.')}
          >
            <div className="space-y-2">
              <Input
                value={targetSearch}
                onChange={(event) => {
                  setTargetSearch(event.target.value)
                  setTargetId(0)
                }}
                placeholder={targetType === 'user' ? t('Search by username or display name') : t('Search organizations')}
                aria-label={targetType === 'user' ? t('Search by username or display name') : t('Search organizations')}
              />
              <Select
                id="recharge-target"
                value={targetId}
                onChange={(event) => setTargetId(Number(event.target.value))}
              >
                <option value={0}>{t('Choose a target')}</option>
                {(targets.data ?? []).map((target) => (
                  <option key={target.id} value={target.id}>{target.name}</option>
                ))}
              </Select>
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
