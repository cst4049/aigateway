import { useTranslation } from 'react-i18next'
import { BillingPage, buildRangeQuery, PAGE_SIZE } from '@/components/llm/billing-page'
import { buildQuery } from '@/lib/queries'

export function AdminUsagePage() {
  const { t } = useTranslation()
  return (
    <BillingPage
      title={t('Billing details')}
      description={t('Every proxied call across the platform, including organization requests.')}
      queryKeyBase={['admin', 'usage'] as const}
      overviewUrl={(from, to) => `/admin/overview${buildRangeQuery(from, to)}`}
      usageUrl={({ from, to, model, page }) =>
        `/admin/usage${buildQuery({ from, to, model, page, page_size: PAGE_SIZE })}`
      }
      table={{ showUser: true, showOrg: true, showDepartment: true, showRequestID: true }}
      detailUrls={{
        chain: (usageId) => `/admin/usage/${usageId}/chain`,
        payload: (usageId) => `/admin/usage/${usageId}/payload`,
      }}
    />
  )
}
