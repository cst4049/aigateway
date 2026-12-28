import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Plus, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatMicros } from '@/lib/format'
import type { RechargeRecord, Wallet as WalletView } from '@/lib/types'
import { Button, Card, CardBody, CardHeader, EmptyState, Spinner } from '@/components/ui'
import { RechargeModal } from '@/components/llm/recharge-modal'
import { RechargeRecordsTable } from '@/components/llm/recharge-records'

export function PersonalWalletPage() {
  const { t, i18n } = useTranslation()
  const [recharging, setRecharging] = useState(false)
  const wallet = useQuery({
    queryKey: queryKeys.wallet,
    queryFn: () => api<WalletView>('/me/wallet'),
  })
  const recharges = useQuery({
    queryKey: ['me', 'recharges'],
    queryFn: () => api<RechargeRecord[]>('/me/wallet/recharges'),
  })

  if (wallet.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (wallet.isError || !wallet.data) {
    return <EmptyState icon={<Wallet className="size-6" />} title={t('Wallet')} description={t('Could not load your wallet.')} />
  }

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
            <RechargeRecordsTable records={recharges.data ?? []} isPending={recharges.isPending} />
          </CardBody>
        </Card>
      </div>
    </div>
  )
}
