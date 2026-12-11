import { TokenManager } from '@/components/llm/token-manager'
import { useOrg } from './layout'

// OrgMemberTokensPage lists only the keys the caller created in this
// organization, even when the caller manages it.
export function OrgMemberTokensPage() {
  const { org } = useOrg()
  return <TokenManager apiBase={`/orgs/${org.id}`} orgId={org.id} mineOnly />
}
