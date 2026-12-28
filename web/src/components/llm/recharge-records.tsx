import { useTranslation } from 'react-i18next'
import { MessageCircle, ScanLine } from 'lucide-react'
import { formatDateTime, formatMicrosExact } from '@/lib/format'
import type { RechargeRecord } from '@/lib/types'
import { Badge, Spinner } from '@/components/ui'
import { cn } from '@/lib/utils'

// RechargeRecordsTable renders the shared recharge record columns used by the
// personal wallet, the organization quota page and the administrator recharge
// management: time, type, amount, balance after, note and operator.
export function RechargeRecordsTable(props: { records: RechargeRecord[]; isPending?: boolean }) {
  const { t, i18n } = useTranslation()

  function typeLabel(record: RechargeRecord) {
    if (record.kind === 'topup') {
      if (record.channel === 'alipay') return t('Alipay')
      if (record.channel === 'wechat') return t('WeChat Pay')
      return t('Self-service recharge')
    }
    if (record.kind === 'admin_topup') return t('Admin recharge')
    return record.kind
  }

  if (props.isPending) {
    return <div className="flex justify-center py-12"><Spinner /></div>
  }
  if (props.records.length === 0) {
    return <p className="px-6 py-10 text-center text-sm text-muted-foreground">{t('No recharge records yet.')}</p>
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-5 py-3 font-medium">{t('Time')}</th>
            <th className="px-5 py-3 font-medium">{t('Type')}</th>
            <th className="px-5 py-3 font-medium">{t('Amount')}</th>
            <th className="px-5 py-3 font-medium">{t('Balance after')}</th>
            <th className="px-5 py-3 font-medium">{t('Note')}</th>
            <th className="px-5 py-3 font-medium">{t('Recorded by')}</th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {props.records.map((record) => (
            <tr key={record.id}>
              <td className="whitespace-nowrap px-5 py-3 text-xs text-muted-foreground">{formatDateTime(record.created_at, i18n.language)}</td>
              <td className="px-5 py-3">
                {record.kind === 'topup' ? (
                  <span className="inline-flex items-center gap-1.5">
                    <span className={record.channel === 'wechat' ? 'text-[#07C160]' : 'text-[#1677FF]'} aria-hidden="true">
                      {record.channel === 'wechat' ? <MessageCircle className="size-4" /> : <ScanLine className="size-4" />}
                    </span>
                    {typeLabel(record)}
                  </span>
                ) : (
                  <Badge tone="accent">{typeLabel(record)}</Badge>
                )}
              </td>
              <td className={cn('whitespace-nowrap px-5 py-3 font-medium tabular-nums', record.amount_micros < 0 ? 'text-danger' : 'text-emerald-600 dark:text-emerald-400')}>
                {record.amount_micros > 0 ? '+' : ''}
                {formatMicrosExact(record.amount_micros, i18n.language)}
              </td>
              <td className="whitespace-nowrap px-5 py-3 tabular-nums">{formatMicrosExact(record.balance_after_micros, i18n.language)}</td>
              <td className="max-w-xs px-5 py-3">
                <p className="truncate" title={record.note}>{record.note || '—'}</p>
              </td>
              <td className="px-5 py-3 text-xs text-muted-foreground">{record.created_by_name || '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
