import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Key, Sparkles, Terminal } from 'lucide-react'
import { api } from '@/lib/api'
import { sendTrialChat } from '@/lib/chat-stream'
import { emptyTrialRequestPreview, type TrialRequestPreview } from '@/lib/trial-code'
import { queryKeys } from '@/lib/queries'
import { errorText } from '@/i18n'
import { billingModeLabel, formatPrice, modelTypeLabel } from '@/lib/format'
import { smartRouteStrategyLabelKey } from '@/lib/routing'
import type { APIToken, CatalogModel, CatalogRoute, ImageReply } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, CopyButton, EmptyState, PageHeader, Select, Spinner } from '@/components/ui'
import { TrialChat } from '@/components/trial-chat'
import { TrialImage } from '@/components/trial-image'
import { TrialCodeSnippets } from '@/components/trial-snippets'
import { cn } from '@/lib/utils'

type SnippetLanguage = 'curl' | 'python'

// A trial entry is either a catalog model or a smart route alias. Both are
// selectable with an API key and send the same chat request shape.
type TrialChoice =
  | { kind: 'model'; model: CatalogModel }
  | { kind: 'route'; route: CatalogRoute }

function choiceKey(choice: TrialChoice) {
  return choice.kind === 'model' ? `model:${choice.model.id}` : `route:${choice.route.id}`
}

function choiceName(choice: TrialChoice) {
  return choice.kind === 'model' ? choice.model.name : choice.route.name
}

function choiceDisplayName(choice: TrialChoice) {
  return choice.kind === 'model' ? choice.model.display_name : choice.route.display_name || choice.route.name
}

// choicesForToken applies the API key's allowed-model list to both kinds of
// entry. The gateway matches the route alias, never its target models.
function choicesForToken(models: CatalogModel[], routes: CatalogRoute[], token: APIToken | undefined): TrialChoice[] {
  const allowed = token?.allowed_models ?? []
  const names = new Set(allowed.map((name) => name.toLowerCase()))
  const permitted = (name: string) => allowed.length === 0 || names.has(name.toLowerCase())
  return [
    ...routes.filter((route) => permitted(route.name)).map((route) => ({ kind: 'route' as const, route })),
    ...models.filter((model) => permitted(model.name)).map((model) => ({ kind: 'model' as const, model })),
  ]
}

interface TrialPageProps {
  // Organization members chat with their own organization keys, so the token
  // list, the chat endpoint and the image endpoint point at the member view of
  // that organization.
  tokensURL: string
  chatPath: string
  imagePath: string
  tokensPageTo: string
  variant: 'personal' | 'org'
}

export function PersonalTrialPage() {
  return (
    <TrialPage
      tokensURL="/me/tokens"
      chatPath="/me/trial/chat"
      imagePath="/me/trial/image"
      tokensPageTo="/personal/tokens"
      variant="personal"
    />
  )
}

export function OrgMemberTrialPage(props: { orgId: number }) {
  return (
    <TrialPage
      tokensURL={`/orgs/${props.orgId}/tokens?mine=1`}
      chatPath={`/orgs/${props.orgId}/me/trial/chat`}
      imagePath={`/orgs/${props.orgId}/me/trial/image`}
      tokensPageTo={`/orgs/${props.orgId}/me/tokens`}
      variant="org"
    />
  )
}

function TrialPage(props: TrialPageProps) {
  const { t } = useTranslation()
  const title = t('Online chat')
  const description = props.variant === 'org'
    ? t('Choose one of your keys in this organization and a model or smart route, then send a real request through the gateway.')
    : t('Choose one of your API keys and a model or smart route, then send a real request through the gateway.')
  const models = useQuery({
    queryKey: queryKeys.trialModels,
    queryFn: () => api<CatalogModel[]>('/me/trial/models'),
  })
  const routes = useQuery({
    queryKey: queryKeys.catalogRoutes,
    queryFn: () => api<CatalogRoute[]>('/public/routes'),
  })
  const tokens = useQuery({
    queryKey: queryKeys.tokens(props.tokensURL),
    queryFn: () => api<APIToken[]>(props.tokensURL),
  })

  if (models.isPending || routes.isPending || tokens.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  const queryError = models.error ?? routes.error ?? tokens.error
  if (queryError) {
    return <EmptyState icon={<Sparkles className="size-6" />} title={title} description={errorText(queryError)} />
  }

  const trialModels = models.data ?? []
  const trialRoutes = routes.data ?? []
  const activeTokens = (tokens.data ?? []).filter((token) => {
    if (token.status !== 'active') return false
    return !token.expires_at || new Date(token.expires_at).getTime() > Date.now()
  })

  if (activeTokens.length === 0) {
    return (
      <div>
        <PageHeader title={title} description={description} />
        <Card>
          <EmptyState
            icon={<Key className="size-6" />}
            title={t('No API keys yet')}
            description={props.variant === 'org'
              ? t('Create an API key in this organization to use the online chat. Calls are billed to your assigned allowance.')
              : t('Create an API token to use the online trial. The selected key authorizes the call and applies its rate limits and billing.')}
            action={<Button size="sm" asChild><Link to={props.tokensPageTo as never}>{t('Create API token')}</Link></Button>}
          />
        </Card>
      </div>
    )
  }

  if (trialModels.length === 0 && trialRoutes.length === 0) {
    return (
      <div>
        <PageHeader title={title} description={description} />
        <Card>
          <EmptyState
            icon={<Sparkles className="size-6" />}
            title={t('No models are available yet')}
            description={t('An administrator has not published any platform models or smart routes yet. Please check back later.')}
          />
        </Card>
      </div>
    )
  }

  return (
    <TrialWorkspace
      models={trialModels}
      routes={trialRoutes}
      tokens={activeTokens}
      title={title}
      description={description}
      chatPath={props.chatPath}
      imagePath={props.imagePath}
      tokensPageTo={props.tokensPageTo}
      variant={props.variant}
    />
  )
}

function TrialWorkspace(props: {
  models: CatalogModel[]
  routes: CatalogRoute[]
  tokens: APIToken[]
  title: string
  description: string
  chatPath: string
  imagePath: string
  tokensPageTo: string
  variant: 'personal' | 'org'
}) {
  const { t } = useTranslation()
  const [tokenId, setTokenId] = useState(props.tokens[0]?.id ?? 0)
  const token = props.tokens.find((item) => item.id === tokenId) ?? props.tokens[0]
  const choices = useMemo(() => choicesForToken(props.models, props.routes, token), [props.models, props.routes, token])
  const [selectedKey, setSelectedKey] = useState(() => (choices[0] ? choiceKey(choices[0]) : ''))
  const selected = choices.find((choice) => choiceKey(choice) === selectedKey) ?? choices[0]
  const [preview, setPreview] = useState<TrialRequestPreview>(emptyTrialRequestPreview)

  function chooseToken(nextId: number) {
    setTokenId(nextId)
    setPreview(emptyTrialRequestPreview)
    const nextToken = props.tokens.find((item) => item.id === nextId)
    const permitted = choicesForToken(props.models, props.routes, nextToken)
    if (!permitted.some((choice) => choiceKey(choice) === selectedKey)) {
      setSelectedKey(permitted[0] ? choiceKey(permitted[0]) : '')
    }
  }

  function chooseSelected(nextKey: string) {
    setSelectedKey(nextKey)
    setPreview(emptyTrialRequestPreview)
  }

  return (
    <div>
      <PageHeader title={props.title} description={props.description} />
      <div className="mb-6 grid gap-3 sm:grid-cols-2">
        <label className="text-sm font-medium">
          <span className="mb-1.5 block">{t('Your API key')}</span>
          <Select value={token?.id ?? 0} onChange={(event) => chooseToken(Number(event.target.value))}>
            {props.tokens.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name} · {item.key_prefix}…
              </option>
            ))}
          </Select>
        </label>
        <label className="text-sm font-medium">
          <span className="mb-1.5 block">{t('Model or smart route')}</span>
          <Select value={selected ? choiceKey(selected) : ''} onChange={(event) => chooseSelected(event.target.value)} disabled={choices.length === 0}>
            {choices.map((choice) => (
              <option key={choiceKey(choice)} value={choiceKey(choice)}>
                {choice.kind === 'route'
                  ? `${choiceDisplayName(choice)} · ${choiceName(choice)} · ${t('Smart route')}`
                  : `${choiceDisplayName(choice)} · ${choiceName(choice)}`}
              </option>
            ))}
          </Select>
        </label>
      </div>

      {selected ? (
        <>
          <div className="mb-6 flex flex-wrap items-center gap-2">
            {selected.kind === 'route' ? (
              <Badge tone="accent">{t('Smart route')}</Badge>
            ) : (
              <Badge tone="accent">{t('Platform model')}</Badge>
            )}
            <Badge>{props.variant === 'org' ? t('Member allowance') : t('Wallet billing')}</Badge>
            <span className="text-xs text-muted-foreground">
              {selected.kind === 'route'
                ? t('The selected API key controls which models and smart routes you can call and how the request is billed.')
                : t('The selected API key controls which models you can call and how the request is billed.')}
            </span>
          </div>
          <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,420px)]">
            {selected.kind === 'model' && selected.model.type === 3 ? (
              <TrialImage
                key={`${token?.id}-${choiceKey(selected)}`}
                disabled={!token}
                description={t('Generate images with {{name}} using {{key}}.', {
                  name: choiceDisplayName(selected),
                  key: token?.name ?? t('your API key'),
                })}
                actions={<Sparkles className="size-4 text-muted-foreground" aria-hidden="true" />}
                emptyHint={t('The request is authorized by the selected API key and billed per generated image.')}
                send={(prompt, options) =>
                  api<ImageReply>(props.imagePath, {
                    method: 'POST',
                    body: {
                      token_id: token?.id,
                      model_id: selected.model.id,
                      prompt,
                      ...options,
                    },
                  })
                }
              />
            ) : (
              <TrialChat
                key={`${token?.id}-${choiceKey(selected)}`}
                disabled={!token}
                description={
                  selected.kind === 'route'
                    ? t('Chat with {{name}} through a smart route using {{key}}. Up to 2048 output tokens.', {
                        name: choiceDisplayName(selected),
                        key: token?.name ?? t('your API key'),
                      })
                    : t('Chat with {{name}} using {{key}}. Up to 2048 output tokens.', {
                        name: choiceDisplayName(selected),
                        key: token?.name ?? t('your API key'),
                      })
                }
                actions={<Sparkles className="size-4 text-muted-foreground" aria-hidden="true" />}
                onRequestChange={setPreview}
                emptyHint={
                  selected.kind === 'route'
                    ? t('The gateway tries the target models of this route in order until one answers.')
                    : t('The request is authorized by the selected API key and follows its rate limits and billing.')
                }
                send={(messages, parameters, options) =>
                  sendTrialChat(
                    props.chatPath,
                    {
                      token_id: token?.id,
                      ...(selected.kind === 'route' ? { route_id: selected.route.id } : { model_id: selected.model.id }),
                      messages,
                      ...parameters,
                    },
                    options,
                  )
                }
              />
            )}
            <div className="space-y-6">
              <Snippets
                modelName={choiceName(selected)}
                image={selected.kind === 'model' && selected.model.type === 3}
                token={token}
                variant={props.variant}
                preview={preview}
              />
              {selected.kind === 'route' ? (
                <RouteFacts key={`route-facts-${selected.route.id}`} route={selected.route} />
              ) : (
                <ModelFacts key={`facts-${selected.model.id}`} model={selected.model} variant={props.variant} />
              )}
            </div>
          </div>
        </>
      ) : (
        <Card>
          <EmptyState
            icon={<Sparkles className="size-6" />}
            title={t('No models available for this API key')}
            description={t('This API key cannot call any available platform model or smart route. Choose another key.')}
            action={<Button variant="outline" size="sm" asChild><Link to={props.tokensPageTo as never}>{t('My API tokens')}</Link></Button>}
          />
        </Card>
      )}
    </div>
  )
}

function ModelFacts(props: { model: CatalogModel; variant: 'personal' | 'org' }) {
  const { t, i18n } = useTranslation()
  const priceCaption = props.variant === 'org' ? t('per 1M tokens') : t('per 1M tokens (wallet billing)')
  return (
    <Card>
      <CardBody className="space-y-3">
        <div>
          <p className="font-semibold">{props.model.display_name}</p>
          <p className="font-mono text-xs text-muted-foreground">{props.model.name}</p>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Badge tone="neutral">{t(modelTypeLabel(props.model.type))}</Badge>
            {props.model.labels
              .split(',')
              .map((label) => label.trim())
              .filter(Boolean)
              .slice(0, 4)
              .map((label) => (
                <Badge key={label} tone="neutral">{label}</Badge>
              ))}
          </div>
        </div>
        <p className="text-sm text-muted-foreground">{props.model.description || t('An OpenAI-compatible model served through this portal.')}</p>
        <div className="grid grid-cols-2 gap-3 text-sm">
          {props.model.billing_mode === 'token' ? (
            <>
              <div className="rounded-xl border p-3">
                <p className="text-xs text-muted-foreground">{t('Input')}</p>
                <p className="mt-1 font-semibold">{formatPrice(props.model.input_price, props.model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{priceCaption}</p>
              </div>
              <div className="rounded-xl border p-3">
                <p className="text-xs text-muted-foreground">{t('Output')}</p>
                <p className="mt-1 font-semibold">{formatPrice(props.model.output_price, props.model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{priceCaption}</p>
              </div>
            </>
          ) : (
            <div className="col-span-2 rounded-xl border p-3">
              <p className="text-xs text-muted-foreground">{t('Unit price')}</p>
              <p className="mt-1 font-semibold">{formatPrice(props.model.unit_price, props.model.currency, i18n.language)}</p>
              <p className="text-[11px] text-muted-foreground">{t(billingModeLabel(props.model.billing_mode))}</p>
            </div>
          )}
        </div>
        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <Sparkles className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {props.variant === 'org'
            ? t('This model is served by the platform and charged to your assigned allowance through the selected API key.')
            : t('This model is served by the platform and charged to your wallet through the selected API key.')}
        </p>
      </CardBody>
    </Card>
  )
}

function RouteFacts(props: { route: CatalogRoute }) {
  const { t } = useTranslation()
  const { route } = props
  return (
    <Card>
      <CardBody className="space-y-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <p className="font-semibold">{route.display_name || route.name}</p>
            <Badge tone="accent">{t('Smart route')}</Badge>
          </div>
          <p className="font-mono text-xs text-muted-foreground">{route.name}</p>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Badge tone="neutral">{t(smartRouteStrategyLabelKey[route.strategy])}</Badge>
            <Badge tone="neutral">{t('{{count}} target models', { count: route.targets.length })}</Badge>
          </div>
        </div>
        <p className="text-sm text-muted-foreground">
          {route.description || t('A smart route picks a healthy target model and falls back automatically when a provider is unavailable.')}
        </p>
        <div className="rounded-xl border p-3">
          <p className="text-xs font-medium text-muted-foreground">{t('Targets')}</p>
          <ol className="mt-2 space-y-1.5">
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
          <Sparkles className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          {t('The gateway bills the model that answers. The selected API key controls access and limits.')}
        </p>
      </CardBody>
    </Card>
  )
}

function Snippets(props: {
  modelName: string
  image: boolean
  token?: APIToken
  variant: 'personal' | 'org'
  preview: TrialRequestPreview
}) {
  if (!props.image) {
    return <TrialCodeSnippets modelName={props.modelName} preview={props.preview} />
  }
  return <ImageSnippets modelName={props.modelName} token={props.token} variant={props.variant} />
}

function ImageSnippets(props: { modelName: string; token?: APIToken; variant: 'personal' | 'org' }) {
  const { t } = useTranslation()
  const [language, setLanguage] = useState<SnippetLanguage>('curl')
  const baseURL = `${window.location.origin}/api/v1`
  const tokenLabel = props.token ? `${props.token.name} (${props.token.key_prefix}…)` : t('your API key')
  const snippet = useMemo(() => {
    if (language === 'python') {
      return `from openai import OpenAI

# API key: ${tokenLabel}
client = OpenAI(
    base_url="${baseURL}",
    api_key="sk-your-api-token",
)

response = client.images.generate(
    model="${props.modelName}",
    prompt="A watercolor fox resting in a forest",
    n=1,
)
image = response.data[0]
print(image.url or image.b64_json)`
    }
    return `# API key: ${tokenLabel}
curl ${baseURL}/images/generations \\
  -H "Authorization: Bearer sk-your-api-token" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${props.modelName}",
    "prompt": "A watercolor fox resting in a forest",
    "n": 1
  }'`
  }, [baseURL, language, props.modelName, tokenLabel])

  return (
    <Card>
      <CardHeader
        title={t('Integration examples')}
        description={props.variant === 'org'
          ? t('Use the selected API key. Requests are billed to your assigned allowance.')
          : t('Use the selected API key. Platform models are charged to your wallet.')}
        actions={<Terminal className="size-4 text-muted-foreground" aria-hidden="true" />}
      />
      <CardBody className="space-y-3">
        <div className="flex gap-1" role="tablist" aria-label={t('Code language')}>
          {(['curl', 'python'] as const).map((value) => (
            <button
              key={value}
              type="button"
              role="tab"
              aria-selected={language === value}
              className={cn(
                'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                language === value ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted',
              )}
              onClick={() => setLanguage(value)}
            >
              {value === 'curl' ? 'curl' : 'Python SDK'}
            </button>
          ))}
        </div>
        <pre className="max-h-80 overflow-auto rounded-xl bg-slate-950 p-4 text-xs leading-5 text-slate-100"><code>{snippet}</code></pre>
        <div className="flex items-center justify-between gap-3">
          <p className="text-xs text-muted-foreground">{t('Replace sk-your-api-token with the key you saved when creating {{name}}.', { name: props.token?.name ?? t('the API token') })}</p>
          <CopyButton value={snippet} label={t('Copy code')} />
        </div>
      </CardBody>
    </Card>
  )
}
