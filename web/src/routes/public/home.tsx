import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRight, Boxes, Route as RouteIcon, Search, Sparkles, Wand2 } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, usePublicSession } from '@/lib/queries'
import { billingModeLabel, formatCompactNumber, formatPrice, modelTypeLabel } from '@/lib/format'
import { smartRouteStrategyLabelKey } from '@/lib/routing'
import type { CatalogModel, CatalogRoute } from '@/lib/types'
import { Badge, Button, Card, EmptyState, Input, Spinner } from '@/components/ui'

export function ModelPlazaPage() {
  const { t } = useTranslation()
  const session = usePublicSession()
  const catalog = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/public/models'),
  })
  const routes = useQuery({
    queryKey: queryKeys.catalogRoutes,
    queryFn: () => api<CatalogRoute[]>('/public/routes'),
  })
  const [search, setSearch] = useState('')
  // The public session reports whether the administrator requires an account
  // for trial calls. Anonymous visitors see the sign-in wording instead of the
  // anonymous-trial wording so the page never promises access it will refuse.
  const signInRequired = Boolean(session.data?.trial_require_login) && !session.data?.authenticated

  const models = useMemo(() => {
    const term = search.trim().toLowerCase()
    const items = catalog.data ?? []
    if (!term) return items
    return items.filter((model) =>
      model.display_name.toLowerCase().includes(term) ||
      model.name.toLowerCase().includes(term) ||
      model.provider.toLowerCase().includes(term) ||
      (model.organization_name ?? '').toLowerCase().includes(term),
    )
  }, [catalog.data, search])

  const routeItems = useMemo(() => {
    const term = search.trim().toLowerCase()
    const items = routes.data ?? []
    if (!term) return items
    return items.filter((route) =>
      route.display_name.toLowerCase().includes(term) ||
      route.name.toLowerCase().includes(term) ||
      route.description.toLowerCase().includes(term) ||
      route.targets.some((target) =>
        target.display_name.toLowerCase().includes(term) || target.name.toLowerCase().includes(term),
      ),
    )
  }, [routes.data, search])

  return (
    <div>
      <section className="relative overflow-hidden rounded-3xl bg-sidebar px-6 py-10 text-white sm:px-10 sm:py-14">
        <div className="absolute -right-16 -top-20 size-72 rounded-full bg-indigo-500/25 blur-3xl" aria-hidden="true" />
        <div className="absolute -bottom-24 left-1/3 size-72 rounded-full bg-cyan-400/10 blur-3xl" aria-hidden="true" />
        <div className="relative max-w-3xl">
          <span className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-xs font-medium text-indigo-200">
            <Sparkles className="size-3.5" aria-hidden="true" />
            {t('Model plaza')}
          </span>
          <h1 className="mt-4 text-3xl font-semibold leading-tight sm:text-4xl">{t('Find the right model for every task')}</h1>
          <p className="mt-3 max-w-2xl text-sm leading-6 text-slate-300 sm:text-base">
            {signInRequired
              ? t('Browse every platform model. Sign in to try any model free of charge, within the administrator’s trial rate limit.')
              : t('Browse every platform model without signing in. Try any model right here, free of charge, within the administrator’s trial rate limit.')}
          </p>
          <div className="mt-6 flex flex-wrap items-center gap-3">
            <Button onClick={() => document.getElementById('model-catalog')?.scrollIntoView({ behavior: 'smooth' })}>
              <Wand2 className="size-4" aria-hidden="true" />
              {t('Browse models')}
            </Button>
            <Button variant="outline" className="border-white/20 bg-white/5 text-white hover:bg-white/10" asChild>
              <Link to="/compare">
                <ArrowRight className="size-4" aria-hidden="true" />
                {t('Model comparison')}
              </Link>
            </Button>
            {session.data?.authenticated ? (
              <Button variant="outline" className="border-white/20 bg-white/5 text-white hover:bg-white/10" asChild>
                <Link to="/dashboard">{t('Go to console')}</Link>
              </Button>
            ) : (
              <Button variant="outline" className="border-white/20 bg-white/5 text-white hover:bg-white/10" asChild>
                <Link to="/login">{t('Sign in for more models')}</Link>
              </Button>
            )}
          </div>
          <div className="mt-8 flex flex-wrap gap-6 text-sm">
            <div>
              <p className="text-2xl font-semibold tabular-nums">{catalog.data?.length ?? '—'}</p>
              <p className="text-xs text-slate-400">{t('Available models')}</p>
            </div>
            <div>
              <p className="text-2xl font-semibold">{t('All models')}</p>
              <p className="text-xs text-slate-400">{t('Free to try')}</p>
            </div>
            <div>
              <p className="text-2xl font-semibold">{t('Pay as you go')}</p>
              <p className="text-xs text-slate-400">{t('Clear per-token pricing')}</p>
            </div>
          </div>
        </div>
      </section>

      <div id="model-catalog" className="mt-8 scroll-mt-20">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h2 className="text-lg font-semibold tracking-tight">{t('Model catalog')}</h2>
            <p className="mt-1 text-sm text-muted-foreground">
              {t('Every model and smart route here is published by the platform administrator.')}
            </p>
          </div>
          <div className="relative w-full sm:w-72">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
            <Input
              className="pl-9"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder={t('Search models or routes')}
              aria-label={t('Search models or routes')}
            />
          </div>
        </div>

        {catalog.isPending || routes.isPending ? (
          <div className="flex justify-center py-20"><Spinner /></div>
        ) : catalog.isError || routes.isError ? (
          <Card className="mt-6">
            <EmptyState
              icon={<Boxes className="size-6" />}
              title={t('The model catalog is unavailable')}
              description={t('Refresh the page to try again.')}
              action={<Button variant="outline" size="sm" onClick={() => { void catalog.refetch(); void routes.refetch() }}>{t('Refresh')}</Button>}
            />
          </Card>
        ) : models.length === 0 && routeItems.length === 0 ? (
          <Card className="mt-6">
            <EmptyState
              icon={<Search className="size-6" />}
              title={search ? t('No models match your search') : t('No models are available yet')}
              description={search ? t('Try a different name or provider.') : t('An administrator has not published any models yet.')}
            />
          </Card>
        ) : (
          <div className="mt-6 grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {routeItems.map((route) => (
              <RouteCard key={`route-${route.id}`} route={route} signInRequired={signInRequired} />
            ))}
            {models.map((model) => (
              <ModelCard key={`model-${model.id}`} model={model} signInRequired={signInRequired} />
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function RouteCard(props: { route: CatalogRoute; signInRequired: boolean }) {
  const { t } = useTranslation()
  const { route } = props
  return (
    <Card className="flex h-full flex-col border-accent/50">
      <div className="flex flex-1 flex-col p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h3 className="truncate text-base font-semibold">{route.display_name || route.name}</h3>
            <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{route.name}</p>
          </div>
          <Badge tone="accent">{t('Smart route')}</Badge>
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-1.5">
          <Badge tone="neutral">{t(smartRouteStrategyLabelKey[route.strategy])}</Badge>
          <Badge tone="neutral">{t('{{count}} target models', { count: route.targets.length })}</Badge>
        </div>

        <p className="mt-3 line-clamp-2 min-h-10 text-sm text-muted-foreground">
          {route.description || t('A smart route picks a healthy target model and falls back automatically when a provider is unavailable.')}
        </p>

        <div className="mt-4 rounded-xl bg-muted/60 p-3">
          <p className="text-[11px] uppercase tracking-wide text-muted-foreground">{t('Targets')}</p>
          <div className="mt-2 flex flex-wrap items-center gap-1">
            {route.targets.slice(0, 4).map((target, index) => (
              <span key={target.model_id} className="flex items-center gap-1">
                {index > 0 ? <span className="text-muted-foreground" aria-hidden="true">→</span> : null}
                <Badge tone="neutral">{target.display_name || target.name}</Badge>
              </span>
            ))}
            {route.targets.length > 4 ? <Badge tone="neutral">+{route.targets.length - 4}</Badge> : null}
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1">
            <RouteIcon className="size-3.5" aria-hidden="true" />
            {t('Automatic fallback')}
          </span>
          <Badge tone="success">{t('Free trial')}</Badge>
        </div>
      </div>

      <div className="flex items-center justify-between gap-3 border-t px-5 py-3">
        <span className="text-xs text-muted-foreground">
          {props.signInRequired ? t('Sign in required') : t('No sign-in required')}
        </span>
        <Button size="sm" asChild>
          <Link to="/routes/$routeId" params={{ routeId: String(route.id) }}>
            {props.signInRequired ? t('Sign in to try') : t('Try it')}
            <ArrowRight className="size-4" aria-hidden="true" />
          </Link>
        </Button>
      </div>
    </Card>
  )
}

function ModelCard(props: { model: CatalogModel; signInRequired: boolean }) {
  const { t, i18n } = useTranslation()
  const { model } = props
  return (
    <Card className="flex h-full flex-col">
      <div className="flex flex-1 flex-col p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <h3 className="truncate text-base font-semibold">{model.display_name}</h3>
            <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">{model.name}</p>
          </div>
          {model.organization_name ? <Badge>{t('Organization')}</Badge> : null}
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-1.5">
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

        <p className="mt-3 line-clamp-2 min-h-10 text-sm text-muted-foreground">
          {model.description || t('An OpenAI-compatible model served through this portal.')}
        </p>

        <div className="mt-4 grid grid-cols-2 gap-3 rounded-xl bg-muted/60 p-3 text-xs">
          {model.billing_mode === 'token' ? (
            <>
              <div>
                <p className="text-muted-foreground">{t('Input')}</p>
                <p className="mt-0.5 font-medium">{formatPrice(model.input_price, model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{t('per 1M tokens')}</p>
              </div>
              <div>
                <p className="text-muted-foreground">{t('Output')}</p>
                <p className="mt-0.5 font-medium">{formatPrice(model.output_price, model.currency, i18n.language)}</p>
                <p className="text-[11px] text-muted-foreground">{t('per 1M tokens')}</p>
              </div>
            </>
          ) : (
            <div className="col-span-2">
              <p className="text-muted-foreground">{t(billingModeLabel(model.billing_mode))}</p>
              <p className="mt-0.5 font-medium">{formatPrice(model.unit_price, model.currency, i18n.language)}</p>
            </div>
          )}
        </div>

        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {model.context_length > 0 ? <span>{t('{{count}} context', { count: formatCompactNumber(model.context_length, i18n.language) })}</span> : null}
          {model.organization_name ? <span>{t('By {{name}}', { name: model.organization_name })}</span> : null}
          <Badge tone="success">{t('Free trial')}</Badge>
        </div>
      </div>

      <div className="flex items-center justify-between gap-3 border-t px-5 py-3">
        <span className="text-xs text-muted-foreground">
          {props.signInRequired ? t('Sign in required') : t('No sign-in required')}
        </span>
        <Button size="sm" asChild>
          <Link to="/models/$modelId" params={{ modelId: String(model.id) }}>
            {props.signInRequired ? t('Sign in to try') : t('Try it')}
            <ArrowRight className="size-4" aria-hidden="true" />
          </Link>
        </Button>
      </div>
    </Card>
  )
}
