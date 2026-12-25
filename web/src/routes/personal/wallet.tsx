import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { MessageCircle, Plus, ScanLine, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatDateTime, formatMicros } from '@/lib/format'
import type { RechargeOrder, Wallet as WalletView } from '@/lib/types'
import { Button, Card, CardBody, CardHeader, EmptyState, Spinner } from '@/components/ui'
import { RechargeModal } from '@/components/llm/recharge-modal'

// channelIcon picks the brand mark for one payment channel.
function channelIcon(channel: string) {
  if (channel === 'wechat') return <MessageCircle className="size-4" aria-hidden="true" />
  return <ScanLine className="size-4" aria-hidden="true" />
}

// channelLabel translates the channel id into the record label.
function channelLabel(channel: string, t: (key: string) => string) {
  if (channel === 'wechat') return t('WeChat Pay')
  return t('Alipay')
}

export function PersonalWalletPage() {
  const { t, i18n } = useTranslation()
  const [recharging, setRecharging] = useState(false)
  const wallet = useQuery({
    queryKey: queryKeys.wallet,
    queryFn: () => api<WalletView>('/me/wallet'),
  })
  const recharges = useQuery({
    queryKey: ['me', 'recharges'],
    queryFn: () => api<RechargeOrder[]>('/me/wallet/recharges'),
  })

  if (wallet.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (wallet.isError || !wallet.data) {
    return <EmptyState icon={<Wallet className="size-6" />} title={t('Wallet')} description={t('Could not load your wallet.')} />
  }

  const records = recharges.data ?? []

  return (
    <div>
      <RechargeModal open={recharging} onClose={() => setRecharging(false)} apiBase="/me" invalidateKeys={[queryKeys.wallet, ['me', 'recharges']]} />

      {/* 余额与充值入口放在同一张卡片里，操作不用跨屏寻找。 */}
      <Card>
        <CardBody className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Available balance')}</p>
            <p className="mt-2 text-3xl font-semibold tabular-nums">{formatMicros(wallet.data.balance_micros, i18n.language)}</p>
            <p className="mt-2 text-xs text-muted-foreground">{t('The balance pays for platform model usage as it happens.')}</p>
          </div>
          <Button onClick={() => setRecharging(true)}>
            <Plus className="size-4" aria-hidden="true" />
            {t('Recharge')}
          </Button>
        </CardBody>
      </Card>

      <div className="mt-6">
        <Card>
          <CardHeader title={t('Recharge records')} description={t('Your latest completed recharges. Unpaid orders are not kept.')} />
          <CardBody className="p-0">
            {recharges.isPending ? (
              <div className="flex justify-center py-12"><Spinner /></div>
            ) : records.length === 0 ? (
              <p className="px-6 py-10 text-center text-sm text-muted-foreground">{t('No recharge records yet.')}</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b text-left text-xs uppercase tracking-wide text-muted-foreground">
                      <th className="px-6 py-3 font-medium">{t('Time')}</th>
                      <th className="px-6 py-3 font-medium">{t('Channel')}</th>
                      <th className="px-6 py-3 font-medium">{t('Amount')}</th>
                      <th className="px-6 py-3 font-medium">{t('Order no.')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {records.map((order) => (
                      <tr key={order.payment_no} className="border-b last:border-0">
                        <td className="whitespace-nowrap px-6 py-3 text-xs tabular-nums text-muted-foreground">
                          {formatDateTime(order.paid_at ?? order.created_at, i18n.language)}
                        </td>
                        <td className="px-6 py-3">
                          <span className="inline-flex items-center gap-2">
                            <span className="text-[#07C160]" aria-hidden="true">{channelIcon(order.channel)}</span>
                            {channelLabel(order.channel, t)}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-6 py-3 font-medium tabular-nums">{formatMicros(order.amount_micros, i18n.language)}</td>
                        <td className="px-6 py-3 font-mono text-xs">{order.payment_no}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardBody>
        </Card>
      </div>
    </div>
  )
}
