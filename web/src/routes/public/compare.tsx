import { useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeftRight, MessageSquare, Sparkles } from 'lucide-react'
import { api } from '@/lib/api'
import { codeText, errorText } from '@/i18n'
import { formatMicros, formatNumber, formatPrice } from '@/lib/format'
import { queryKeys, usePublicSession } from '@/lib/queries'
import type {
  CatalogModel,
  ModelComparisonRecommendation,
  ModelComparisonResult,
  ModelComparisonRun,
} from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  EmptyState,
  Field,
  PageHeader,
  Select,
  Spinner,
  Textarea,
} from '@/components/ui'
import { TrialSignInRequired } from '@/components/trial-chat'
import { TrialParameterPanel, useTrialParameters } from '@/components/trial-parameters'

// PublicModelComparisonPage lets visitors compare two platform text models
// under the same rules as the single-model trial. The server decides whether a
// visitor must sign in and charges both upstream calls against the trial quota.
export function PublicModelComparisonPage() {
  const { t } = useTranslation()
  const session = usePublicSession()
  const [firstModelID, setFirstModelID] = useState(0)
  const [secondModelID, setSecondModelID] = useState(0)
  const [prompt, setPrompt] = useState('')
  const parameters = useTrialParameters()

  const models = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/public/models'),
  })
  const textModels = useMemo(
    () => (models.data ?? []).filter((item) => item.type === 1),
    [models.data],
  )
  const firstModel = firstModelID || textModels[0]?.id || 0
  const secondModel = secondModelID || textModels[1]?.id || 0
  const first = textModels.find((item) => item.id === firstModel)
  const second = textModels.find((item) => item.id === secondModel)
  const sameModel = firstModel !== 0 && firstModel === secondModel
  const canSubmit =
    textModels.length > 1 &&
    firstModel !== 0 &&
    secondModel !== 0 &&
    !sameModel &&
    prompt.trim().length > 0 &&
    !parameters.hasErrors
  const signInRequired = Boolean(session.data?.trial_require_login) && !session.data?.authenticated

  const compare = useMutation({
    mutationFn: () =>
      api<ModelComparisonResult>('/public/trial/compare', {
        method: 'POST',
        body: {
          model_a_id: firstModel,
          model_b_id: secondModel,
          prompt: prompt.trim(),
          ...parameters.parameters,
        },
      }),
  })

  function chooseFirst(value: number) {
    setFirstModelID(value)
    compare.reset()
  }

  function chooseSecond(value: number) {
    setSecondModelID(value)
    compare.reset()
  }

  const result = compare.data
  const recommendedID = result?.recommended_model_id ?? 0

  return (
    <div>
      <PageHeader
        title={t('Model comparison')}
        description={t('Send one question to two models in the free trial and compare their answers, latency and cost before choosing a route.')}
      />

      {signInRequired ? (
        <TrialSignInRequired />
      ) : models.isPending ? (
        <div className="flex justify-center py-20"><Spinner /></div>
      ) : models.isError ? (
        <Card><EmptyState title={t('Could not load the model catalog.')} /></Card>
      ) : textModels.length < 2 ? (
        <Card>
          <EmptyState
            icon={<ArrowLeftRight className="size-6" />}
            title={t('At least two text models are required')}
            description={t('Add another active text model and connect it to a channel before comparing.')}
          />
        </Card>
      ) : (
        <Card>
          <CardHeader
            title={t('Ask a question')}
            description={t('The same question and generation parameters are sent to both models below. Responses are not streamed.')}
          />
          <CardBody>
            <form
              className="space-y-4"
              onSubmit={(event) => {
                event.preventDefault()
                if (canSubmit && !compare.isPending) compare.mutate()
              }}
            >
              <Field
                label={t('Question')}
                htmlFor="comparison-prompt"
                hint={t('Both models receive exactly this question. Use up to 8000 characters.')}
              >
                <Textarea
                  id="comparison-prompt"
                  rows={4}
                  value={prompt}
                  disabled={compare.isPending}
                  onChange={(event) => setPrompt(event.target.value)}
                  placeholder={t('Ask a question to compare the two models…')}
                />
              </Field>

              <TrialParameterPanel state={parameters} disabled={compare.isPending} />

              {compare.isError ? <p className="text-sm text-danger">{errorText(compare.error)}</p> : null}

              <div className="flex flex-wrap items-center justify-between gap-3">
                <p className="text-xs text-muted-foreground">
                  {t('Each comparison uses two free trial calls. Cost is calculated from the tokens reported by each provider.')}
                </p>
                <Button type="submit" loading={compare.isPending} disabled={!canSubmit}>
                  <ArrowLeftRight className="size-4" aria-hidden="true" />
                  {t('Compare models')}
                </Button>
              </div>
            </form>
          </CardBody>
        </Card>
      )}

      {!signInRequired && textModels.length > 1 ? (
        <div className="mt-6 grid gap-4 lg:grid-cols-2">
          <ComparisonPane
            label={t('First model')}
            model={first}
            models={textModels}
            selectedID={firstModel}
            onSelect={chooseFirst}
            run={compare.isPending ? undefined : result?.runs[0]}
            pending={compare.isPending}
            recommended={Boolean(result && recommendedID === result.runs[0]?.model.id)}
          />
          <ComparisonPane
            label={t('Second model')}
            model={second}
            models={textModels}
            selectedID={secondModel}
            onSelect={chooseSecond}
            selectError={sameModel ? t('Choose two different models') : undefined}
            run={compare.isPending ? undefined : result?.runs[1]}
            pending={compare.isPending}
            recommended={Boolean(result && recommendedID === result.runs[1]?.model.id)}
          />
        </div>
      ) : null}

      {!signInRequired && result ? (
        <div className="mt-6 space-y-4">
          <ComparisonTable runs={result.runs} />
          <RecommendationCard result={result} />
        </div>
      ) : null}
    </div>
  )
}

function ComparisonPane(props: {
  label: string
  model?: CatalogModel
  models: CatalogModel[]
  selectedID: number
  onSelect: (value: number) => void
  selectError?: string
  run?: ModelComparisonRun
  pending: boolean
  recommended: boolean
}) {
  const { t, i18n } = useTranslation()
  const failed = Boolean(props.run?.error)
  return (
    <Card className="flex min-h-[360px] flex-col">
      <CardHeader
        title={props.model?.display_name ?? t('Select a model')}
        description={props.model ? `${props.model.name} · ${props.model.provider}` : undefined}
        actions={
          props.recommended ? (
            <Badge tone="success">{t('Recommended')}</Badge>
          ) : props.run ? (
            <Badge tone={failed ? 'danger' : 'success'}>{t(failed ? 'Failed' : 'Succeeded')}</Badge>
          ) : null
        }
      />
      <CardBody className="flex flex-1 flex-col">
        <div className="mb-4 space-y-1">
          <Select
            aria-label={props.label}
            value={props.selectedID}
            disabled={props.pending}
            onChange={(event) => props.onSelect(Number(event.target.value))}
          >
            {props.models.map((item) => (
              <option key={item.id} value={item.id}>{item.display_name} · {item.name}</option>
            ))}
          </Select>
          {props.selectError ? <p className="text-xs text-danger">{props.selectError}</p> : null}
        </div>
        {props.pending ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
            <Spinner />
            {t('Waiting for both models…')}
          </div>
        ) : props.run ? (
          <div className="flex flex-1 flex-col">
            {failed ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center">
                <MessageSquare className="size-8 text-danger/70" aria-hidden="true" />
                <p className="text-sm font-medium text-danger">{t('This model did not return a response')}</p>
                <p className="max-w-sm text-xs text-muted-foreground">{codeText(props.run.error_code, props.run.error ?? '')}</p>
              </div>
            ) : (
              <p className="flex-1 whitespace-pre-wrap text-sm leading-6">{props.run.content || t('The model returned an empty response.')}</p>
            )}
            {!failed ? (
              <div className="mt-4 flex flex-wrap gap-3 border-t pt-3 text-xs text-muted-foreground">
                <span>{t('{{millis}} ms', { millis: formatNumber(props.run.latency_millis, i18n.language) })}</span>
                <span>{t('{{count}} tokens', { count: props.run.usage.total_tokens })}</span>
                <span>{formatMicros(props.run.cost_micros, i18n.language)}</span>
              </div>
            ) : null}
          </div>
        ) : (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center">
            <MessageSquare className="size-8 text-muted-foreground/60" aria-hidden="true" />
            <p className="text-sm font-medium">{t('No answer yet')}</p>
            <p className="max-w-sm text-xs text-muted-foreground">
              {t('Enter a question above and start the comparison.')}
            </p>
          </div>
        )}
      </CardBody>
    </Card>
  )
}

function ComparisonTable(props: { runs: ModelComparisonRun[] }) {
  const { t, i18n } = useTranslation()
  const hasTokenBilling = props.runs.every((run) => run.model.billing_mode === 'token')
  const rows: { label: string; render: (run: ModelComparisonRun) => ReactNode }[] = [
    {
      label: t('Input price'),
      render: (run) => hasTokenBilling ? `${formatPrice(run.model.input_price, run.model.currency, i18n.language)} / ${t('per 1M tokens')}` : '—',
    },
    {
      label: t('Output price'),
      render: (run) => hasTokenBilling ? `${formatPrice(run.model.output_price, run.model.currency, i18n.language)} / ${t('per 1M tokens')}` : '—',
    },
    {
      label: t('Cost per 1K input tokens'),
      render: (run) => hasTokenBilling ? formatPrice(run.model.input_price / 1000, run.model.currency, i18n.language) : '—',
    },
    {
      label: t('Cost per 1K output tokens'),
      render: (run) => hasTokenBilling ? formatPrice(run.model.output_price / 1000, run.model.currency, i18n.language) : '—',
    },
    {
      label: t('Prompt tokens'),
      render: (run) => run.error ? '—' : formatNumber(run.usage.prompt_tokens, i18n.language),
    },
    {
      label: t('Completion tokens'),
      render: (run) => run.error ? '—' : formatNumber(run.usage.completion_tokens, i18n.language),
    },
    {
      label: t('Measured latency'),
      render: (run) => t('{{millis}} ms', { millis: formatNumber(run.latency_millis, i18n.language) }),
    },
    {
      label: t('Measured cost'),
      render: (run) => run.error ? '—' : formatMicros(run.cost_micros, i18n.language),
    },
  ]

  return (
    <Card>
      <CardHeader
        title={t('Measured comparison')}
        description={t('Prices are list prices; measured cost uses the usage reported by this comparison run.')}
      />
      <div className="overflow-x-auto">
        <table className="w-full text-left text-sm">
          <thead className="border-b bg-muted/40 text-xs uppercase tracking-wide text-muted-foreground">
            <tr>
              <th className="px-5 py-3 font-medium">{t('Metric')}</th>
              {props.runs.map((run) => (
                <th key={run.model.id} className="px-5 py-3 font-medium">{run.model.display_name}</th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y">
            {rows.map((row) => (
              <tr key={row.label}>
                <td className="px-5 py-3 text-muted-foreground">{row.label}</td>
                {props.runs.map((run) => (
                  <td key={run.model.id} className="px-5 py-3 tabular-nums">{row.render(run)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  )
}

const recommendationText: Record<ModelComparisonRecommendation, string> = {
  only_success: '{{name}} is the only model that returned a response.',
  lower_cost: '{{name}} returned the lower measured cost at comparable latency.',
  lower_latency: '{{name}} returned the faster response at comparable cost.',
  balanced: '{{name}} had the best balance of measured latency and cost.',
  none: 'Neither model returned a response, so no route can be recommended.',
}

function RecommendationCard(props: { result: ModelComparisonResult }) {
  const { t } = useTranslation()
  const winner = props.result.runs.find((run) => run.model.id === props.result.recommended_model_id)
  const tone = props.result.recommendation === 'none' ? 'warning' : 'success'
  return (
    <Card>
      <CardBody className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex items-start gap-3">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent text-accent-foreground" aria-hidden="true">
            <Sparkles className="size-5" />
          </span>
          <div>
            <p className="text-sm font-semibold">{t('Route recommendation')}</p>
            <p className="mt-1 text-sm text-muted-foreground">
              {t(recommendationText[props.result.recommendation], { name: winner?.model.display_name ?? '' })}
            </p>
          </div>
        </div>
        <Badge tone={tone}>{t(props.result.recommendation === 'none' ? 'No recommendation' : 'Based on this run')}</Badge>
      </CardBody>
    </Card>
  )
}
