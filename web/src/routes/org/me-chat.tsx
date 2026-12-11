import { OrgMemberTrialPage } from '@/routes/personal/trial'
import { useOrg } from './layout'

// OrgMemberChatPage runs the existing chat workspace against this
// organization's member billing and own-key scope.
export function OrgMemberChatPage() {
  const { org } = useOrg()
  return <OrgMemberTrialPage orgId={org.id} />
}
