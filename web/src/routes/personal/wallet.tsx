import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { MessageCircle, ScanLine, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { formatMicros } from '@/lib/format'
import type { Wallet as WalletView } from '@/lib/types'
import { Badge, Card, CardBody, CardHeader, EmptyState, PageHeader, Spinner } from '@/components/ui'
import { UsageTable } from '@/components/llm/usage-table'

export function PersonalWalletPage() {
  const { t, i18n } = useTranslation()
  const wallet = useQuery({
    queryKey: queryKeys.wallet,
    queryFn: () => api<WalletView>('/me/wallet'),
  })

  if (wallet.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (wallet.isError || !wallet.data) {
    return <EmptyState icon={<Wallet className="size-6" />} title={t('Wallet')} description={t('Could not load your wallet.')} />
  }

  return (
    <div>
      <PageHeader
        title={t('Wallet')}
        description={t('Your personal balance pays for platform models. Requests to your own channels are always free.')}
      />
      <div className="mb-6 grid gap-4 sm:grid-cols-2">
        <Card>
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Available balance')}</p>
            <p className="mt-2 text-3xl font-semibold tabular-nums">{formatMicros(wallet.data.balance_micros, i18n.language)}</p>
            <p className="mt-2 text-xs text-muted-foreground">{t('Contact an operations administrator to top up your balance.')}</p>
          </CardBody>
        </Card>
        <Card>
          <CardBody>
            <p className="text-xs uppercase tracking-wide text-muted-foreground">{t('Recent requests')}</p>
            <p className="mt-2 text-3xl font-semibold tabular-nums">{wallet.data.usage.length}</p>
            <p className="mt-2 text-xs text-muted-foreground">{t('Only the latest 50 requests are shown.')}</p>
          </CardBody>
        </Card>
      </div>
      <Card className="mb-6">
        <CardHeader title={t('Recharge balance')} description={t('Pay with WeChat or Alipay, then the operations team credits your wallet.')} />
        <CardBody>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex items-center gap-3 rounded-lg border px-4 py-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[#07C160]/10 text-[#07C160]">
                <MessageCircle className="size-5" aria-hidden="true" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="font-medium">{t('WeChat Pay')}</p>
                <p className="text-xs text-muted-foreground">{t('Scan the operations team’s QR code to transfer.')}</p>
              </div>
              <Badge>{t('Coming soon')}</Badge>
            </div>
            <div className="flex items-center gap-3 rounded-lg border px-4 py-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-[#1677FF]/10 text-[#1677FF]">
                <ScanLine className="size-5" aria-hidden="true" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="font-medium">{t('Alipay')}</p>
                <p className="text-xs text-muted-foreground">{t('Scan the operations team’s QR code to transfer.')}</p>
              </div>
              <Badge>{t('Coming soon')}</Badge>
            </div>
          </div>
          <p className="mt-3 text-xs text-muted-foreground">
            {t('Self-service payment is not available yet. After you transfer, an operations administrator credits your balance and records the payment voucher.')}
          </p>
        </CardBody>
      </Card>
      <Card>
        <CardHeader title={t('Usage history')} description={t('What each request cost and who paid for it.')} />
        <UsageTable entries={wallet.data.usage} />
      </Card>
    </div>
  )
}
