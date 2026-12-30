import { useTranslation } from 'react-i18next'
import { BillingPage, buildRangeQuery, PAGE_SIZE } from '@/components/llm/billing-page'
import { buildQuery } from '@/lib/queries'
import { useOrg } from './layout'

// OrgMemberUsagePage is the caller's own bill in this organization. It is
// isolated from the manager view even when the caller manages the organization.
export function OrgMemberUsagePage() {
  const { t } = useTranslation()
  const { org } = useOrg()
  return (
    <BillingPage
      title={t('Billing details')}
      description={t('Your own requests billed to this organization. Other members’ calls are not shown here.')}
      queryKeyBase={['orgs', org.id, 'me', 'usage'] as const}
      overviewUrl={(from, to) => `/orgs/${org.id}/me/overview${buildRangeQuery(from, to)}`}
      usageUrl={({ from, to, model, page }) =>
        `/orgs/${org.id}/me/usage${buildQuery({ from, to, model, page, page_size: PAGE_SIZE })}`
      }
      table={{ showDepartment: true }}
    />
  )
}
