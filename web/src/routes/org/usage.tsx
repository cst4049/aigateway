import { useTranslation } from 'react-i18next'
import { BillingPage, buildRangeQuery, PAGE_SIZE } from '@/components/llm/billing-page'
import { buildQuery } from '@/lib/queries'
import { useOrg } from './layout'

export function OrgUsagePage() {
  const { t } = useTranslation()
  const { org, canManage } = useOrg()
  return (
    <BillingPage
      title={t('Billing details')}
      description={
        canManage
          ? t('Requests this organization billed. Organization managers see every member.')
          : t('Your requests billed to this organization.')
      }
      queryKeyBase={['orgs', org.id, 'usage'] as const}
      overviewUrl={(from, to) => `/orgs/${org.id}/overview${buildRangeQuery(from, to)}`}
      usageUrl={({ from, to, model, page }) =>
        `/orgs/${org.id}/usage${buildQuery({ from, to, model, page, page_size: PAGE_SIZE })}`
      }
      table={{ showUser: canManage, showDepartment: true }}
    />
  )
}
