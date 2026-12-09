import { ChannelManager } from '@/components/llm/channel-manager'

export function AdminChannelsPage() {
  return <ChannelManager apiBase="/admin" />
}
