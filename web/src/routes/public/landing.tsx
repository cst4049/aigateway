import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowRight,
  BarChart3,
  BookOpen,
  Boxes,
  Check,
  GitCompare,
  KeyRound,
  Layers,
  Route as RouteIcon,
  ShieldCheck,
  Sparkles,
  Users,
  Wallet,
  Zap,
} from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, usePublicSession } from '@/lib/queries'
import type { CatalogModel, CatalogRoute } from '@/lib/types'
import { buildTrialSnippets, type TrialSnippetLanguage } from '@/lib/trial-code'
import { Badge, Button, Card } from '@/components/ui'
import { cn } from '@/lib/utils'

// HomePage is the public landing page. It mirrors the new-api home layout:
// a hero with a live request preview, platform statistics, capability cards,
// a short getting-started sequence and a final call to action. All numbers come
// from the published catalog so the page never advertises models that are not
// actually available.
export function HomePage() {
  const session = usePublicSession()
  const models = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/public/models'),
  })
  const routes = useQuery({
    queryKey: queryKeys.catalogRoutes,
    queryFn: () => api<CatalogRoute[]>('/public/routes'),
  })

  const modelItems = models.data ?? []
  const routeItems = routes.data ?? []
  const providerCount = new Set(modelItems.map((item) => item.provider).filter(Boolean)).size
  const authenticated = Boolean(session.data?.authenticated)

  return (
    <div className="space-y-16 sm:space-y-20">
      <Hero
        authenticated={authenticated}
        modelCount={modelItems.length}
        routeCount={routeItems.length}
        providerCount={providerCount}
      />
      <Features />
      <HowItWorks />
      <CallToAction authenticated={authenticated} />
    </div>
  )
}

function Hero(props: {
  authenticated: boolean
  modelCount: number
  routeCount: number
  providerCount: number
}) {
  const { t } = useTranslation()
  return (
    <section className="relative isolate overflow-hidden rounded-3xl border bg-card px-6 py-14 sm:px-10 sm:py-18 lg:px-14 lg:py-20">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 -z-10 opacity-70 dark:opacity-40"
        style={{
          background: [
            'radial-gradient(ellipse 55% 50% at 15% 10%, color-mix(in oklab, var(--primary) 28%, transparent) 0%, transparent 70%)',
            'radial-gradient(ellipse 45% 40% at 85% 15%, color-mix(in oklab, var(--primary) 16%, transparent) 0%, transparent 70%)',
            'radial-gradient(ellipse 45% 40% at 45% 95%, color-mix(in oklab, var(--primary) 12%, transparent) 0%, transparent 70%)',
          ].join(', '),
        }}
      />
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 -z-10 opacity-[0.05]"
        style={{
          backgroundImage:
            'linear-gradient(to right, var(--border) 1px, transparent 1px), linear-gradient(to bottom, var(--border) 1px, transparent 1px)',
          backgroundSize: '4rem 4rem',
          maskImage: 'radial-gradient(ellipse 60% 55% at 50% 30%, black 20%, transparent 100%)',
        }}
      />

      <div className="grid items-center gap-12 lg:grid-cols-2 lg:gap-10">
        <div className="flex flex-col items-start">
          <span className="inline-flex items-center gap-1.5 rounded-full border border-primary/20 bg-primary/5 px-3 py-1.5 text-[11px] font-medium text-primary">
            <span className="relative flex size-1.5">
              <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-primary opacity-75" />
              <span className="relative inline-flex size-1.5 rounded-full bg-primary" />
            </span>
            {t('AI application infrastructure')}
          </span>

          <h1 className="mt-5 text-[clamp(2.1rem,4.5vw,3.25rem)] font-bold leading-[1.15] tracking-tight">
            {t('One gateway for')}
            <br />
            <span className="bg-gradient-to-r from-indigo-500 via-violet-500 to-cyan-500 bg-clip-text text-transparent dark:from-indigo-300 dark:via-violet-300 dark:to-cyan-300">
              {t('every model')}
            </span>
          </h1>

          <p className="mt-5 max-w-xl text-sm leading-7 text-muted-foreground sm:text-base">
            {t(
              'Access every published model through a single OpenAI-compatible API, try them free of charge, compare answers side by side, and manage cost and access from one console.',
            )}
          </p>

          <div className="mt-8 flex flex-wrap items-center gap-3">
            <Button asChild>
              <Link to="/models">
                {t('Start exploring')}
                <ArrowRight className="size-4" aria-hidden="true" />
              </Link>
            </Button>
            <Button variant="outline" asChild>
              <Link to="/compare">
                <GitCompare className="size-4" aria-hidden="true" />
                {t('Model comparison')}
              </Link>
            </Button>
            <Button variant="ghost" asChild>
              <Link to="/docs">
                <BookOpen className="size-4" aria-hidden="true" />
                {t('Read the docs')}
              </Link>
            </Button>
          </div>

          <div className="mt-10 grid w-full max-w-xl grid-cols-2 gap-6 border-t pt-6 sm:grid-cols-4">
            <Stat value={props.modelCount} label={t('Models available')} />
            <Stat value={props.routeCount} label={t('Smart routes')} />
            <Stat value={props.providerCount} label={t('Providers')} />
            <Stat value={t('Free')} label={t('Try before you integrate')} />
          </div>
        </div>

        <RequestPreview authenticated={props.authenticated} />
      </div>
    </section>
  )
}

function Stat(props: { value: string | number; label: string }) {
  return (
    <div>
      <p className="text-2xl font-bold tracking-tight tabular-nums">{props.value}</p>
      <p className="mt-1 text-xs text-muted-foreground">{props.label}</p>
    </div>
  )
}

// LandingPreviewLanguages mirrors the trial page's language tabs: the same
// generator produces complete curl, Python and Node examples.
const PREVIEW_LANGUAGES: { value: TrialSnippetLanguage; label: string }[] = [
  { value: 'curl', label: 'curl' },
  { value: 'python', label: 'Python' },
  { value: 'node', label: 'Node' },
]

function RequestPreview(props: { authenticated: boolean }) {
  const { t } = useTranslation()
  const [language, setLanguage] = useState<TrialSnippetLanguage>('curl')
  // The hero example is static: one chat request against this deployment's
  // OpenAI-compatible endpoint, with the API key left as a placeholder.
  const snippets = useMemo(
    () =>
      buildTrialSnippets(`${window.location.origin}/api/v1`, {
        model: 'your-model',
        messages: [{ role: 'user', content: 'Hello!' }],
      }),
    [],
  )
  const snippet = snippets[language]

  return (
    <div className="relative">
      <div
        aria-hidden="true"
        className="absolute -inset-4 -z-10 rounded-3xl bg-primary/10 blur-2xl"
      />
      <div className="overflow-hidden rounded-2xl border border-white/10 bg-sidebar text-white shadow-2xl">
        <div className="flex items-center gap-1.5 border-b border-white/10 px-4 py-3">
          <span className="size-2.5 rounded-full bg-rose-400/80" aria-hidden="true" />
          <span className="size-2.5 rounded-full bg-amber-400/80" aria-hidden="true" />
          <span className="size-2.5 rounded-full bg-emerald-400/80" aria-hidden="true" />
          <span className="ml-2 truncate font-mono text-[11px] text-slate-400">POST /api/v1/chat/completions</span>
        </div>
        <div className="flex gap-1 px-5 pt-3" role="tablist" aria-label={t('Code language')}>
          {PREVIEW_LANGUAGES.map((item) => (
            <button
              key={item.value}
              type="button"
              role="tab"
              aria-selected={language === item.value}
              onClick={() => setLanguage(item.value)}
              className={cn(
                'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                language === item.value ? 'bg-white/15 text-white' : 'text-slate-400 hover:text-slate-200',
              )}
            >
              {item.label}
            </button>
          ))}
        </div>
        <pre className="max-h-80 overflow-auto px-5 py-4 font-mono text-[11px] leading-6 text-slate-300">
          <code>{snippet}</code>
        </pre>
        <div className="space-y-3 border-t border-white/10 px-5 py-4">
          <div className="flex items-center gap-2 text-[11px] font-medium uppercase tracking-wider text-slate-400">
            <Sparkles className="size-3.5 text-indigo-300" aria-hidden="true" />
            {t('One compatible API')}
          </div>
          <div className="flex items-start gap-2">
            <span className="mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-full bg-white/10 text-[10px] font-semibold">You</span>
            <p className="rounded-xl rounded-tl-sm bg-white/10 px-3 py-2 text-xs leading-5 text-slate-200">
              {t('Try any published model without changing your client code.')}
            </p>
          </div>
          <div className="flex items-start gap-2">
            <span className="mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-full bg-indigo-500/30 text-indigo-200">
              <Zap className="size-3" aria-hidden="true" />
            </span>
            <p className="rounded-xl rounded-tl-sm bg-indigo-500/20 px-3 py-2 text-xs leading-5 text-indigo-100">
              {t('Smart routes pick a healthy target and fall back automatically.')}
            </p>
          </div>
          {props.authenticated ? (
            <Button size="sm" className="w-full" asChild>
              <Link to="/dashboard">{t('Go to console')}</Link>
            </Button>
          ) : (
            <Button size="sm" className="w-full" asChild>
              <Link to="/register">{t('Create an account')}</Link>
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}

function Features() {
  const { t } = useTranslation()
  const items = [
    {
      icon: <Layers className="size-5" aria-hidden="true" />,
      title: t('One compatible API'),
      description: t(
        'Call every published model through the same OpenAI-compatible endpoint and keep your client code unchanged.',
      ),
    },
    {
      icon: <RouteIcon className="size-5" aria-hidden="true" />,
      title: t('Smart routing'),
      description: t(
        'Routes pick a healthy target and fall back automatically when a provider is unavailable.',
      ),
    },
    {
      icon: <GitCompare className="size-5" aria-hidden="true" />,
      title: t('Free trial and comparison'),
      description: t(
        'Try a model before integrating it and compare two answers, latency and cost side by side.',
      ),
    },
    {
      icon: <Users className="size-5" aria-hidden="true" />,
      title: t('Organizations and roles'),
      description: t(
        'Invite members, group them by department and grant only the menus and quotas each role needs.',
      ),
    },
    {
      icon: <Wallet className="size-5" aria-hidden="true" />,
      title: t('Usage and billing'),
      description: t(
        'Track per-token usage and cost in real time, with balances and recharge records for every account.',
      ),
    },
    {
      icon: <ShieldCheck className="size-5" aria-hidden="true" />,
      title: t('Security and audit'),
      description: t(
        'Session controls, password policy, image captcha and an audit trail protect the platform.',
      ),
    },
  ]

  return (
    <section>
      <div className="mx-auto max-w-2xl text-center">
        <p className="text-xs font-medium uppercase tracking-widest text-muted-foreground">{t('Platform capabilities')}</p>
        <h2 className="mt-3 text-2xl font-bold tracking-tight sm:text-3xl">
          {t('Everything you need to run models in production')}
        </h2>
        <p className="mt-3 text-sm leading-6 text-muted-foreground">
          {t('From the first trial call to organization-wide billing, the platform covers the full model lifecycle.')}
        </p>
      </div>

      <div className="mt-10 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {items.map((item) => (
          <Card key={item.title} className="p-5 transition-colors hover:border-primary/40">
            <div className="flex size-10 items-center justify-center rounded-xl bg-primary/10 text-primary">
              {item.icon}
            </div>
            <h3 className="mt-4 text-base font-semibold">{item.title}</h3>
            <p className="mt-2 text-sm leading-6 text-muted-foreground">{item.description}</p>
          </Card>
        ))}
      </div>
    </section>
  )
}

function HowItWorks() {
  const { t } = useTranslation()
  const steps = [
    {
      icon: <Boxes className="size-6" aria-hidden="true" />,
      title: t('Browse models'),
      description: t('Open the model plaza and try any published model without writing code.'),
    },
    {
      icon: <BarChart3 className="size-6" aria-hidden="true" />,
      title: t('Compare and decide'),
      description: t('Send the same question to two models and compare answer quality, latency and cost.'),
    },
    {
      icon: <KeyRound className="size-6" aria-hidden="true" />,
      title: t('Connect your application'),
      description: t('Create an API token in the console and point your OpenAI-compatible client at the platform.'),
    },
  ]

  return (
    <section className="border-y px-6 py-14 sm:px-10 sm:py-16">
      <div className="mx-auto max-w-2xl text-center">
        <p className="text-xs font-medium uppercase tracking-widest text-muted-foreground">{t('How it works')}</p>
        <h2 className="mt-3 text-2xl font-bold tracking-tight sm:text-3xl">{t('From first look to production')}</h2>
      </div>

      <div className="mt-10 grid gap-8 md:grid-cols-3 md:gap-10">
        {steps.map((step, index) => (
          <div key={step.title} className="relative flex flex-col items-center text-center">
            <div className="relative mb-5">
              <div className="flex size-16 items-center justify-center rounded-2xl border bg-muted/40 text-muted-foreground">
                {step.icon}
              </div>
              <div className="absolute -right-2 -top-2 flex size-6 items-center justify-center rounded-full bg-foreground text-xs font-bold text-background">
                {index + 1}
              </div>
            </div>
            <h3 className="text-base font-semibold">{step.title}</h3>
            <p className="mt-2 max-w-[260px] text-sm leading-6 text-muted-foreground">{step.description}</p>
          </div>
        ))}
      </div>
    </section>
  )
}

function CallToAction(props: { authenticated: boolean }) {
  const { t } = useTranslation()
  return (
    <section className="relative isolate overflow-hidden rounded-3xl border bg-card px-6 py-14 text-center sm:px-10 sm:py-16">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 -z-10 opacity-60 dark:opacity-30"
        style={{
          background:
            'radial-gradient(ellipse 50% 60% at 30% 40%, color-mix(in oklab, var(--primary) 24%, transparent) 0%, transparent 70%), radial-gradient(ellipse 45% 55% at 72% 55%, color-mix(in oklab, var(--primary) 16%, transparent) 0%, transparent 70%)',
        }}
      />
      <h2 className="text-2xl font-bold tracking-tight sm:text-3xl">
        {t('Ready to get started?')}
      </h2>
      <p className="mx-auto mt-4 max-w-md text-sm leading-6 text-muted-foreground">
        {t('Create an account to keep your trial, tokens and usage together in the console.')}
      </p>
      <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
        {props.authenticated ? (
          <Button asChild>
            <Link to="/dashboard">
              {t('Go to console')}
              <ArrowRight className="size-4" aria-hidden="true" />
            </Link>
          </Button>
        ) : (
          <Button asChild>
            <Link to="/register">
              {t('Create an account')}
              <ArrowRight className="size-4" aria-hidden="true" />
            </Link>
          </Button>
        )}
        <Button variant="outline" asChild>
          <Link to="/models">
            <Boxes className="size-4" aria-hidden="true" />
            {t('Browse models')}
          </Link>
        </Button>
      </div>
      <div className="mt-8 flex flex-wrap items-center justify-center gap-x-5 gap-y-2 text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1.5"><Check className="size-3.5 text-emerald-500" aria-hidden="true" />{t('Free trial')}</span>
        <span className="inline-flex items-center gap-1.5"><Check className="size-3.5 text-emerald-500" aria-hidden="true" />{t('OpenAI-compatible API')}</span>
        <span className="inline-flex items-center gap-1.5"><Badge tone="success">{t('No credit card required')}</Badge></span>
      </div>
    </section>
  )
}
