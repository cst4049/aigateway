import { ModelManager } from '@/components/llm/model-manager'

export function AdminModelsPage() {
  return <ModelManager apiBase="/admin" />
}
