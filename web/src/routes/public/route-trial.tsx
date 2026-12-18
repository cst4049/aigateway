import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, Boxes, ShieldCheck, Sparkles } from 'lucide-react'
import { api } from '@/lib/api'
import { sendTrialChat } from '@/lib/chat-stream'
import { emptyTrialRequestPreview, type TrialRequestPreview } from '@/lib/trial-code'
import { queryKeys, usePublicSession } from '@/lib/queries'
import { smartRouteStrategyLabelKey } from '@/lib/routing'
import type { CatalogRoute } from '@/lib/types'
import { Badge, Button, Card, CardBody, EmptyState, Spinner } from '@/components/ui'
import { TrialChat, TrialSignInRequired } from '@/components/trial-chat'
import { TrialCodeSnippets } from '@/components/trial-snippets'

export function RouteTrialPage(props: { routeId: number }) {
  const { t } = useTranslation()
  const session = usePublicSession()
  const [preview, setPreview] = useState<TrialRequestPreview>(emptyTrialRequestPreview)
  const route = useQuery({
    queryKey: queryKeys.catalogRoute(props.routeId),
    queryFn: () => api<CatalogRoute>(`/public/routes/${props.routeId}`),
    retry: false,
  })

  if (route.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (route.isError || !route.data) {
    return (
      <Card>
        <EmptyState
          icon={<Boxes className="size-6" />}
          title={t('This smart route is not available')}
          description={t('It may have been disabled by the platform administrator. Choose another route or model from the plaza.')}
          action={<Button variant="outline" size="sm" asChild><Link to="/models">{t('Back to model plaza')}</Link></Button>}
        />
      </Card>
    )
  }

  return (
    <div>
      <Link to="/models" className="inline-flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground">
        <ArrowLeft className="size-4" aria-hidden="true" />
        {t('Back to model plaza')}
      </Link>

      <div className="mt-4 grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,420px)]">
        <div className="min-w-0">
          {session.data?.trial_require_login && !session.data.authenticated ? (
            <TrialSignInRequired />
          ) : (
            <TrialChat
              description={t('Chat with {{name}} through a smart route. Supports streaming, up to 2048 output tokens.', { name: route.data.display_name || route.data.name })}
              actions={<Badge tone="accent">{t('Smart route')}</Badge>}
              emptyHint={t('The gateway answers with the first available target model in this route.')}
              onRequestChange={setPreview}
              send={(messages, parameters, options) =>
                sendTrialChat('/public/trial/chat', { route_id: route.data.id, messages, ...parameters }, options)
              }
            />
          )}
        </div>

        <div className="min-w-0 space-y-6">
          <TrialCodeSnippets modelName={route.data.name} preview={preview} />
          <RouteSummary route={route.data} />
        </div>
      </div>
    </div>
  )
}

function RouteSummary(props: { route: CatalogRoute }) {
  const { t } = useTranslation()
  const { route } = props
  return (
    <Card className="h-fit">
      <CardBody className="space-y-4">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight">{route.display_name || route.name}</h1>
            <Badge tone="accent">{t('Smart route')}</Badge>
          </div>
          <p className="mt-1 font-mono text-xs text-muted-foreground">{route.name}</p>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Badge tone="neutral">{t(smartRouteStrategyLabelKey[route.strategy])}</Badge>
            <Badge tone="neutral">{t('{{count}} target models', { count: route.targets.length })}</Badge>
          </div>
        </div>

        <p className="text-sm leading-6 text-muted-foreground">
          {route.description || t('A smart route picks a healthy target model and falls back automatically when a provider is unavailable.')}
        </p>

        <div className="rounded-xl bg-muted/60 p-4">
          <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t('Targets')}</p>
          <ol className="mt-3 space-y-2">
            {route.targets.map((target, index) => (
              <li key={target.model_id} className="flex items-center gap-2 text-sm">
                <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-primary/10 text-[11px] font-semibold text-primary">
                  {index + 1}
                </span>
                <span className="min-w-0">
                  <span className="block truncate font-medium">{target.display_name || target.name}</span>
                  <span className="block truncate font-mono text-[11px] text-muted-foreground">{target.name}</span>
                </span>
              </li>
            ))}
          </ol>
        </div>

        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <ShieldCheck className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {t('The gateway retries the next target when the current model is overloaded or unavailable.')}
        </p>

        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <Sparkles className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {t('Trial calls are free and rate limited. Responses can be streamed in real time.')}
        </p>
      </CardBody>
    </Card>
  )
}
