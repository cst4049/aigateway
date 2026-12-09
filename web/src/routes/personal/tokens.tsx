import { TokenManager } from '@/components/llm/token-manager'

export function PersonalTokensPage() {
  return <TokenManager apiBase="/me" personal />
}
