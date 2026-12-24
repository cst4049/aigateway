import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui'

function prettyPayload(value: string) {
  if (!value) return '—'
  try {
    return JSON.stringify(JSON.parse(value), null, 2)
  } catch {
    return value
  }
}

// PayloadPanel renders one recorded call body as a read-only code box.
export function PayloadPanel(props: { title: string; value: string; truncated: boolean }) {
  const { t } = useTranslation()
  return (
    <section>
      <div className="mb-2 flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{props.title}</h3>
        {props.truncated ? <Badge tone="warning">{t('Truncated')}</Badge> : null}
      </div>
      <pre className="max-h-[40vh] overflow-auto whitespace-pre-wrap break-words rounded-lg border bg-muted/40 p-3 font-mono text-xs">
        {prettyPayload(props.value)}
      </pre>
    </section>
  )
}
