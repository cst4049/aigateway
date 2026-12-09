import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRight, BookOpen, GitCompare, KeyRound, LifeBuoy, MonitorSmartphone, ShieldCheck } from 'lucide-react'
import { Badge, Button, Card, CardBody, CardHeader, CopyButton, PageHeader } from '@/components/ui'

// DocsPage is a compact platform guide for visitors and new accounts. It only
// documents capabilities that exist in this portal: the public trial, model
// comparison, the console, and the OpenAI-compatible relay endpoint.
export function DocsPage() {
  const { t } = useTranslation()
  const origin = typeof window === 'undefined' ? '' : window.location.origin

  const example = `curl ${origin}/v1/chat/completions \\
  -H "Authorization: Bearer $PLATFORM_TOKEN" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "your-model",
    "messages": [{ "role": "user", "content": "Hello" }],
    "stream": true
  }'`

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('Docs')}
        description={t('Everything you need to browse models, run a free trial and call the platform API.')}
      />

      <div className="grid gap-4 md:grid-cols-3">
        <QuickCard
          icon={<BookOpen className="size-5" aria-hidden="true" />}
          title={t('Browse and try')}
          text={t('Open the model plaza, pick a model and send a question. Trial calls do not require an API token.')}
          action={<Button size="sm" variant="outline" asChild><Link to="/models">{t('Model plaza')}<ArrowRight className="size-4" aria-hidden="true" /></Link></Button>}
        />
        <QuickCard
          icon={<GitCompare className="size-5" aria-hidden="true" />}
          title={t('Compare models')}
          text={t('Send one question to two models and compare their answers, latency and cost before choosing a route.')}
          action={<Button size="sm" variant="outline" asChild><Link to="/compare">{t('Model comparison')}<ArrowRight className="size-4" aria-hidden="true" /></Link></Button>}
        />
        <QuickCard
          icon={<MonitorSmartphone className="size-5" aria-hidden="true" />}
          title={t('Use the console')}
          text={t('Manage API tokens, balances, organizations, members and usage from the console.')}
          action={<Button size="sm" variant="outline" asChild><Link to="/dashboard">{t('Console')}<ArrowRight className="size-4" aria-hidden="true" /></Link></Button>}
        />
      </div>

      <Card>
        <CardHeader
          title={t('Free trial and limits')}
          description={t('The trial is shared by anonymous visitors and signed-in accounts according to administrator settings.')}
        />
        <CardBody className="space-y-3 text-sm leading-6 text-muted-foreground">
          <p>{t('Every trial call and every model comparison is charged against the same per-minute and daily limits.')}</p>
          <p>{t('A comparison sends the question to two models, so it consumes two trial calls.')}</p>
          <p>{t('Trial responses are generated without streaming. Sign in when the administrator requires it.')}</p>
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title={t('API access')}
          description={t('Create an API token in the console, then send OpenAI-compatible chat completion requests to the endpoint below.')}
        />
        <CardBody className="space-y-5">
          <div className="space-y-2">
            <p className="text-sm font-medium">{t('Endpoint')}</p>
            <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-muted/40 px-3 py-2">
              <code className="min-w-0 flex-1 truncate font-mono text-xs">{origin}/v1/chat/completions</code>
              <Badge tone="neutral">POST</Badge>
              <CopyButton value={`${origin}/v1/chat/completions`} label={t('Copy')} />
            </div>
          </div>

          <div className="space-y-2">
            <p className="text-sm font-medium">{t('Authentication')}</p>
            <p className="text-sm leading-6 text-muted-foreground">
              {t('Send the token as a bearer credential in the Authorization header. Tokens are managed in the console.')}
            </p>
            <div className="flex items-center gap-2 rounded-xl border bg-muted/40 px-3 py-2">
              <KeyRound className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
              <code className="min-w-0 flex-1 truncate font-mono text-xs">Authorization: Bearer &lt;token&gt;</code>
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between gap-3">
              <p className="text-sm font-medium">{t('Example request')}</p>
              <CopyButton value={example} label={t('Copy')} />
            </div>
            <pre className="overflow-x-auto rounded-xl bg-sidebar px-4 py-4 font-mono text-[11px] leading-6 text-slate-300">
              {example}
            </pre>
            <p className="text-xs text-muted-foreground">
              {t('The endpoint accepts OpenAI-compatible chat completion payloads. Streaming is supported.')}
            </p>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardHeader title={t('Security')} description={t('Access is enforced by the server, not by the browser.')} />
        <CardBody className="grid gap-3 text-sm text-muted-foreground sm:grid-cols-3">
          <div className="flex items-start gap-2">
            <ShieldCheck className="mt-0.5 size-4 shrink-0 text-emerald-500" aria-hidden="true" />
            <span>{t('Session and CSRF protections on console actions.')}</span>
          </div>
          <div className="flex items-start gap-2">
            <KeyRound className="mt-0.5 size-4 shrink-0 text-emerald-500" aria-hidden="true" />
            <span>{t('API tokens are scoped to an account or organization.')}</span>
          </div>
          <div className="flex items-start gap-2">
            <LifeBuoy className="mt-0.5 size-4 shrink-0 text-emerald-500" aria-hidden="true" />
            <span>{t('Contact your platform administrator for model or quota changes.')}</span>
          </div>
        </CardBody>
      </Card>
    </div>
  )
}

function QuickCard(props: { icon: ReactNode; title: string; text: string; action: ReactNode }) {
  return (
    <Card className="flex h-full flex-col p-5">
      <div className="flex size-10 items-center justify-center rounded-xl bg-primary/10 text-primary">{props.icon}</div>
      <h2 className="mt-4 text-base font-semibold">{props.title}</h2>
      <p className="mt-2 flex-1 text-sm leading-6 text-muted-foreground">{props.text}</p>
      <div className="mt-4">{props.action}</div>
    </Card>
  )
}
