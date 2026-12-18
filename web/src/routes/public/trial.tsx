import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, ArrowLeftRight, Boxes, Sparkles } from 'lucide-react'
import { api } from '@/lib/api'
import { sendTrialChat } from '@/lib/chat-stream'
import { emptyTrialRequestPreview, type TrialRequestPreview } from '@/lib/trial-code'
import { queryKeys, usePublicSession } from '@/lib/queries'
import { billingModeLabel, formatCompactNumber, formatPrice, modelTypeLabel } from '@/lib/format'
import type { CatalogModel, ImageReply } from '@/lib/types'
import { Badge, Button, Card, CardBody, EmptyState, Spinner } from '@/components/ui'
import { ModelHealthPanel } from '@/components/model-health'
import { TrialChat, TrialSignInRequired } from '@/components/trial-chat'
import { TrialImage } from '@/components/trial-image'
import { TrialCodeSnippets } from '@/components/trial-snippets'

export function ModelTrialPage(props: { modelId: number }) {
  const { t } = useTranslation()
  const session = usePublicSession()
  const [preview, setPreview] = useState<TrialRequestPreview>(emptyTrialRequestPreview)
  const model = useQuery({
    queryKey: queryKeys.catalogModel(props.modelId),
    queryFn: () => api<CatalogModel>(`/public/models/${props.modelId}`),
    retry: false,
  })

  if (model.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (model.isError || !model.data) {
    return (
      <Card>
        <EmptyState
          icon={<Boxes className="size-6" />}
          title={t('This model is not available')}
          description={t('It may have been disabled, or you may need to sign in with an account that has access.')}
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
          ) : model.data.type === 3 ? (
            <TrialImage
              description={t('Generate images with {{name}} from your prompt.', { name: model.data.display_name })}
              actions={<Badge tone="success">{t('Free trial')}</Badge>}
              send={(prompt, options) =>
                api<ImageReply>('/public/trial/image', {
                  method: 'POST',
                  body: { model_id: model.data.id, prompt, ...options },
                })
              }
            />
          ) : (
            <TrialChat
              description={t('Chat with {{name}}. Supports streaming, up to 2048 output tokens.', { name: model.data.display_name })}
              actions={<Badge tone="success">{t('Free trial')}</Badge>}
              onRequestChange={setPreview}
              send={(messages, parameters, options) =>
                sendTrialChat('/public/trial/chat', { model_id: model.data.id, messages, ...parameters }, options)
              }
            />
          )}
        </div>

        <div className="min-w-0 space-y-6">
          {model.data.type !== 3 ? (
            <TrialCodeSnippets modelName={model.data.name} preview={preview} />
          ) : null}
          <ModelSummary model={model.data} />
        </div>
      </div>

      {model.data.type !== 3 ? (
        <div className="mt-6">
          <ModelHealthPanel modelId={model.data.id} />
        </div>
      ) : null}
    </div>
  )
}

function ModelSummary(props: { model: CatalogModel }) {
  const { t, i18n } = useTranslation()
  const { model } = props
  return (
    <Card className="h-fit">
      <CardBody className="space-y-4">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight">{model.display_name}</h1>
            <Badge tone="success">{t('Free trial')}</Badge>
          </div>
          <p className="mt-1 font-mono text-xs text-muted-foreground">{model.name}</p>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Badge tone="neutral">{t(modelTypeLabel(model.type))}</Badge>
            {model.labels
              .split(',')
              .map((label) => label.trim())
              .filter(Boolean)
              .slice(0, 4)
              .map((label) => (
                <Badge key={label} tone="neutral">{label}</Badge>
              ))}
          </div>
        </div>

        <p className="text-sm leading-6 text-muted-foreground">
          {model.description || t('An OpenAI-compatible model served through this portal.')}
        </p>

        <dl className="space-y-3 rounded-xl bg-muted/60 p-4 text-sm">
          <div className="flex items-center justify-between gap-3">
            <dt className="text-muted-foreground">{t('Provider')}</dt>
            <dd className="font-medium">{model.provider}</dd>
          </div>
          {model.organization_name ? (
            <div className="flex items-center justify-between gap-3">
              <dt className="text-muted-foreground">{t('Organization')}</dt>
              <dd className="truncate font-medium">{model.organization_name}</dd>
            </div>
          ) : null}
          {model.context_length > 0 ? (
            <div className="flex items-center justify-between gap-3">
              <dt className="text-muted-foreground">{t('Context window')}</dt>
              <dd className="font-medium">{formatCompactNumber(model.context_length, i18n.language)}</dd>
            </div>
          ) : null}
          {model.max_output > 0 ? (
            <div className="flex items-center justify-between gap-3">
              <dt className="text-muted-foreground">{t('Max output')}</dt>
              <dd className="font-medium">{formatCompactNumber(model.max_output, i18n.language)}</dd>
            </div>
          ) : null}
        </dl>

        <div className="grid grid-cols-2 gap-3">
          {model.billing_mode === 'token' ? (
            <>
              <div className="rounded-xl border p-3">
                <p className="text-xs text-muted-foreground">{t('Input')}</p>
                <p className="mt-1 text-sm font-semibold">{formatPrice(model.input_price, model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{t('per 1M tokens')}</p>
              </div>
              <div className="rounded-xl border p-3">
                <p className="text-xs text-muted-foreground">{t('Output')}</p>
                <p className="mt-1 text-sm font-semibold">{formatPrice(model.output_price, model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{t('per 1M tokens')}</p>
              </div>
            </>
          ) : (
            <div className="col-span-2 rounded-xl border p-3">
              <p className="text-xs text-muted-foreground">{t('Unit price')}</p>
              <p className="mt-1 text-sm font-semibold">{formatPrice(model.unit_price, model.currency, i18n.language)}</p>
              <p className="text-[11px] text-muted-foreground">{t(billingModeLabel(model.billing_mode))}</p>
            </div>
          )}
        </div>

        {model.type !== 3 ? (
          <Button variant="outline" className="w-full" asChild>
            <Link to="/compare">
              <ArrowLeftRight className="size-4" aria-hidden="true" />
              {t('Compare with another model')}
            </Link>
          </Button>
        ) : null}

        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <Sparkles className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {t('Trial calls are free and rate limited. Responses can be streamed in real time.')}
        </p>
      </CardBody>
    </Card>
  )
}
