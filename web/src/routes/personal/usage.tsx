import { useTranslation } from 'react-i18next'
import { BillingPage, buildRangeQuery, PAGE_SIZE } from '@/components/llm/billing-page'
import { buildQuery } from '@/lib/queries'

export function PersonalUsagePage() {
  const { t } = useTranslation()
  return (
    <BillingPage
      title={t('Billing details')}
      description={t('Personal pay-as-you-go requests. Organization calls are listed in the organization view.')}
      queryKeyBase={['me', 'usage'] as const}
      overviewUrl={(from, to) => `/me/overview${buildRangeQuery(from, to)}`}
      usageUrl={({ from, to, model, page }) => `/me/usage${buildQuery({ from, to, model, page, page_size: PAGE_SIZE })}`}
      detailUrls={{
        chain: (usageId) => `/me/usage/${usageId}/chain`,
        payload: (usageId) => `/me/usage/${usageId}/payload`,
      }}
    />
  )
}
