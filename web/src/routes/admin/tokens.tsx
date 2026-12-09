import { TokenManager } from '@/components/llm/token-manager'

export function AdminTokensPage() {
  return <TokenManager apiBase="/admin" orgId={0} platform />
}
