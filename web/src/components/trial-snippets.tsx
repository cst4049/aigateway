import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Terminal } from 'lucide-react'
import { Card, CardBody, CardHeader, CopyButton } from '@/components/ui'
import { cn } from '@/lib/utils'
import {
  buildTrialRequestBody,
  buildTrialSnippets,
  type TrialRequestPreview,
  type TrialSnippetLanguage,
} from '@/lib/trial-code'

const LANGUAGES: { value: TrialSnippetLanguage; label: string }[] = [
  { value: 'curl', label: 'curl' },
  { value: 'python', label: 'Python SDK' },
  { value: 'node', label: 'Node.js SDK' },
]

// TrialCodeSnippets shows a live curl/Python/Node example beside the chat.
// It follows every message, parameter and streaming change; the API key is
// intentionally blank so the visitor fills in their own.
export function TrialCodeSnippets(props: {
  modelName: string
  preview: TrialRequestPreview
  description?: string
  className?: string
}) {
  const { t } = useTranslation()
  const [language, setLanguage] = useState<TrialSnippetLanguage>('curl')
  const baseURL = `${window.location.origin}/api/v1`
  const snippets = useMemo(
    () => buildTrialSnippets(baseURL, buildTrialRequestBody(props.modelName, props.preview)),
    [baseURL, props.modelName, props.preview],
  )
  const snippet = snippets[language]

  return (
    <Card className={props.className}>
      <CardHeader
        title={t('Integration examples')}
        description={props.description ?? t('The request updates as you type, adjust parameters, or toggle streaming.')}
        actions={<Terminal className="size-4 text-muted-foreground" aria-hidden="true" />}
      />
      <CardBody className="space-y-3">
        <div className="flex gap-1" role="tablist" aria-label={t('Code language')}>
          {LANGUAGES.map((item) => (
            <button
              key={item.value}
              type="button"
              role="tab"
              aria-selected={language === item.value}
              className={cn(
                'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                language === item.value ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted',
              )}
              onClick={() => setLanguage(item.value)}
            >
              {item.label}
            </button>
          ))}
        </div>
        <pre className="max-h-96 overflow-auto rounded-xl bg-slate-950 p-4 text-xs leading-5 text-slate-100"><code>{snippet}</code></pre>
        <div className="flex items-center justify-between gap-3">
          <p className="text-xs text-muted-foreground">
            {t('Replace YOUR_API_KEY with your own API key.')}
          </p>
          <CopyButton value={snippet} label={t('Copy code')} />
        </div>
      </CardBody>
    </Card>
  )
}
