import { TokenManager } from '@/components/llm/token-manager'
import { OrgResourceForbidden, useOrg } from './layout'

export function OrgTokensPage() {
  const { org, canManage } = useOrg()
  if (!canManage) return <OrgResourceForbidden />
  return <TokenManager apiBase={`/orgs/${org.id}`} orgId={org.id} />
}
