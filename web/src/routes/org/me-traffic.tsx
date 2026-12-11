import { useTranslation } from 'react-i18next'
import { TokenTrafficControl } from '@/components/llm/token-traffic'
import { useOrg } from './layout'

// OrgMemberTrafficPage is the unified entry for the caller's own traffic rules
// in this organization. A rule limits one of the caller's keys here; the
// organization's own traffic policy stays with the administrators.
export function OrgMemberTrafficPage() {
  const { t } = useTranslation()
  const { org } = useOrg()
  return (
    <TokenTrafficControl
      apiBase={`/orgs/${org.id}`}
      mineOnly
      context="org"
      tokensPath={`/orgs/${org.id}/me/tokens`}
      title={t('Traffic control')}
      description={t('Set request and token limits for your API keys in this organization. The member limit set by the organization always applies.')}
    />
  )
}
