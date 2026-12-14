import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowDownWideNarrow,
  ArrowRight,
  ArrowUpNarrowWide,
  Boxes,
  Search,
  SlidersHorizontal,
} from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, usePublicSession } from '@/lib/queries'
import { billingModeLabel, billingModeOptions, formatCompactNumber, formatPrice, modelTypeLabel, modelTypeOptions } from '@/lib/format'
import { channelProviderOption } from '@/lib/channel-providers'
import { cn } from '@/lib/utils'
import type { CatalogModel } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Input, Spinner } from '@/components/ui'

type SortKey = 'price' | 'tpm' | 'rpm' | 'context_length'
type SortDirection = 'asc' | 'desc'

// sortOptions are rendered as flat text buttons; the active one carries the
// current direction arrow instead of hiding the choice in a dropdown.
const sortOptions: { key: SortKey; label: string }[] = [
  { key: 'price', label: 'Price' },
  { key: 'tpm', label: 'TPM' },
  { key: 'rpm', label: 'RPM' },
  { key: 'context_length', label: 'Context length' },
]

interface FilterOption {
  value: string
  label: string
  count: number
}

// toggleValue adds or removes one tag from a multi-select filter group.
function toggleValue(values: string[], value: string) {
  return values.includes(value) ? values.filter((item) => item !== value) : [...values, value]
}

function modelLabels(model: CatalogModel) {
  return model.labels
    .split(',')
    .map((label) => label.trim())
    .filter(Boolean)
}

// Token models publish per-million-token prices, while image and duration
// models publish a unit price. The price sort compares the number the card
// actually shows for each billing mode.
function sortMetric(model: CatalogModel, sort: SortKey) {
  switch (sort) {
    case 'price':
      return model.billing_mode === 'token' ? model.input_price : model.unit_price
    case 'tpm':
      return model.tpm
    case 'rpm':
      return model.rpm
    case 'context_length':
      return model.context_length
  }
}

// compareModels keeps models without a value at the end in both directions;
// reversing the sort should not surface unknown limits above real ones.
function compareModels(a: CatalogModel, b: CatalogModel, sort: SortKey, direction: SortDirection, language: string) {
  const valueA = sortMetric(a, sort)
  const valueB = sortMetric(b, sort)
  const missingA = valueA <= 0
  const missingB = valueB <= 0
  if (missingA !== missingB) return missingA ? 1 : -1
  if (missingA && missingB) return (a.display_name || a.name).localeCompare(b.display_name || b.name, language)
  const result = valueA - valueB
  if (result !== 0) return direction === 'asc' ? result : -result
  return (a.display_name || a.name).localeCompare(b.display_name || b.name, language)
}

export function ModelPlazaPage() {
  const { t, i18n } = useTranslation()
  const session = usePublicSession()
  const catalog = useQuery({
    queryKey: queryKeys.catalog,
    queryFn: () => api<CatalogModel[]>('/public/models'),
  })
  const [search, setSearch] = useState('')
  const [typeFilter, setTypeFilter] = useState<string[]>([])
  const [seriesFilter, setSeriesFilter] = useState<string[]>([])
  const [providerFilter, setProviderFilter] = useState<string[]>([])
  const [labelFilter, setLabelFilter] = useState<string[]>([])
  const [billingFilter, setBillingFilter] = useState<string[]>([])
  const [sort, setSort] = useState<SortKey>('price')
  const [direction, setDirection] = useState<SortDirection>('asc')
  // The public session reports whether the administrator requires an account
  // for trial calls. Anonymous visitors see the sign-in wording instead of the
  // anonymous-trial wording so the page never promises access it will refuse.
  const signInRequired = Boolean(session.data?.trial_require_login) && !session.data?.authenticated

  // The search box matches model names only, so an administrator's series or
  // tag never turns a name search into an unexpected hit.
  const searched = useMemo(() => {
    const term = search.trim().toLowerCase()
    const items = catalog.data ?? []
    if (!term) return items
    return items.filter((model) =>
      model.display_name.toLowerCase().includes(term) || model.name.toLowerCase().includes(term),
    )
  }, [catalog.data, search])

  // Facet counts describe the catalog after search, so a filter never offers a
  // value with no matching model left.
  const typeOptions = useMemo<FilterOption[]>(() => {
    const counts = new Map<number, number>()
    for (const model of searched) counts.set(model.type, (counts.get(model.type) ?? 0) + 1)
    return modelTypeOptions
      .filter((option) => counts.has(option.value))
      .map((option) => ({ value: String(option.value), label: t(option.label), count: counts.get(option.value) ?? 0 }))
  }, [searched, t])

  const seriesOptions = useMemo<FilterOption[]>(() => {
    const groups = new Map<number, { name: string; count: number }>()
    for (const model of searched) {
      const group = groups.get(model.series_id)
      if (group) group.count++
      else groups.set(model.series_id, { name: model.series_name, count: 1 })
    }
    return [...groups.entries()]
      .sort(([idA, a], [idB, b]) => {
        if (idA === 0) return 1
        if (idB === 0) return -1
        return a.name.localeCompare(b.name, i18n.language)
      })
      .map(([id, group]) => ({
        value: String(id),
        label: id === 0 ? t('Ungrouped') : (group.name || `#${id}`),
        count: group.count,
      }))
  }, [searched, i18n.language, t])

  const providerOptions = useMemo<FilterOption[]>(() => {
    const counts = new Map<string, number>()
    for (const model of searched) counts.set(model.provider, (counts.get(model.provider) ?? 0) + 1)
    return [...counts.entries()]
      .map(([provider, count]) => ({ value: provider, label: t(channelProviderOption(provider).label), count }))
      .sort((a, b) => a.label.localeCompare(b.label, i18n.language))
  }, [searched, i18n.language, t])

  const labelOptions = useMemo<FilterOption[]>(() => {
    const counts = new Map<string, number>()
    for (const model of searched) {
      for (const label of modelLabels(model)) counts.set(label, (counts.get(label) ?? 0) + 1)
    }
    return [...counts.entries()]
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], i18n.language))
      .map(([label, count]) => ({ value: label, label, count }))
  }, [searched, i18n.language])

  const billingOptions = useMemo<FilterOption[]>(() => {
    const counts = new Map<string, number>()
    for (const model of searched) counts.set(model.billing_mode, (counts.get(model.billing_mode) ?? 0) + 1)
    return billingModeOptions
      .filter((option) => counts.has(option.value))
      .map((option) => ({ value: option.value, label: t(option.label), count: counts.get(option.value) ?? 0 }))
  }, [searched, t])

  const models = useMemo(() => {
    const filtered = searched.filter((model) =>
      (typeFilter.length === 0 || typeFilter.includes(String(model.type))) &&
      (seriesFilter.length === 0 || seriesFilter.includes(String(model.series_id))) &&
      (providerFilter.length === 0 || providerFilter.includes(model.provider)) &&
      (billingFilter.length === 0 || billingFilter.includes(model.billing_mode)) &&
      (labelFilter.length === 0 || labelFilter.every((label) => modelLabels(model).includes(label))),
    )
    return filtered.sort((a, b) => compareModels(a, b, sort, direction, i18n.language))
  }, [searched, typeFilter, seriesFilter, providerFilter, billingFilter, labelFilter, sort, direction, i18n.language])

  const hasFilters =
    typeFilter.length > 0 ||
    seriesFilter.length > 0 ||
    providerFilter.length > 0 ||
    labelFilter.length > 0 ||
    billingFilter.length > 0

  const clearFilters = () => {
    setTypeFilter([])
    setSeriesFilter([])
    setProviderFilter([])
    setLabelFilter([])
    setBillingFilter([])
  }

  // Clicking the active sort toggles its direction; choosing another field
  // starts in the direction that answers the usual question: the cheapest
  // price ascends, while larger TPM, RPM and context length come first.
  const chooseSort = (value: SortKey) => {
    if (value === sort) {
      setDirection((current) => (current === 'asc' ? 'desc' : 'asc'))
      return
    }
    setSort(value)
    setDirection(value === 'price' ? 'asc' : 'desc')
  }

  return (
    <div>
      <div className="relative">
        <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
        <Input
          className="h-11 pl-9"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('Search models')}
          aria-label={t('Search models')}
        />
      </div>

      {catalog.isPending ? (
        <div className="flex justify-center py-20"><Spinner /></div>
      ) : catalog.isError ? (
        <Card className="mt-6">
          <EmptyState
            icon={<Boxes className="size-6" />}
            title={t('The model catalog is unavailable')}
            description={t('Refresh the page to try again.')}
            action={<Button variant="outline" size="sm" onClick={() => { void catalog.refetch() }}>{t('Refresh')}</Button>}
          />
        </Card>
      ) : (catalog.data?.length ?? 0) === 0 ? (
        <Card className="mt-6">
          <EmptyState
            icon={<Search className="size-6" />}
            title={search ? t('No models match your search') : t('No models are available yet')}
            description={search ? t('Try a different name or provider.') : t('An administrator has not published any models yet.')}
          />
        </Card>
      ) : (
        <div className="mt-6 grid items-start gap-4 lg:grid-cols-[260px_minmax(0,1fr)]">
            <Card className="h-fit lg:sticky lg:top-20">
              <CardHeader
                title={(
                  <span className="inline-flex items-center gap-2">
                    <SlidersHorizontal className="size-4" aria-hidden="true" />
                    {t('Filters')}
                  </span>
                )}
                actions={hasFilters ? (
                  <Button variant="ghost" size="sm" onClick={clearFilters}>{t('Clear all')}</Button>
                ) : undefined}
              />
              <CardBody className="space-y-5 lg:max-h-[calc(100vh-11rem)] lg:overflow-y-auto">
                {typeOptions.length > 0 ? (
                  <FilterGroup
                    title="Model type"
                    options={typeOptions}
                    selected={typeFilter}
                    onToggle={(value) => setTypeFilter((current) => toggleValue(current, value))}
                  />
                ) : null}
                {seriesOptions.length > 0 ? (
                  <FilterGroup
                    title="Series"
                    options={seriesOptions}
                    selected={seriesFilter}
                    onToggle={(value) => setSeriesFilter((current) => toggleValue(current, value))}
                  />
                ) : null}
                {providerOptions.length > 0 ? (
                  <FilterGroup
                    title="Provider"
                    options={providerOptions}
                    selected={providerFilter}
                    onToggle={(value) => setProviderFilter((current) => toggleValue(current, value))}
                  />
                ) : null}
                {billingOptions.length > 0 ? (
                  <FilterGroup
                    title="Billing mode"
                    options={billingOptions}
                    selected={billingFilter}
                    onToggle={(value) => setBillingFilter((current) => toggleValue(current, value))}
                  />
                ) : null}
                {labelOptions.length > 0 ? (
                  <FilterGroup
                    title="Tags"
                    options={labelOptions}
                    selected={labelFilter}
                    onToggle={(value) => setLabelFilter((current) => toggleValue(current, value))}
                  />
                ) : null}
              </CardBody>
            </Card>

            <section>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  {sortOptions.map((option) => {
                    const active = sort === option.key
                    return (
                      <Button
                        key={option.key}
                        type="button"
                        size="sm"
                        variant={active ? 'primary' : 'outline'}
                        aria-pressed={active}
                        onClick={() => chooseSort(option.key)}
                      >
                        {t(option.label)}
                        {active ? (
                          direction === 'asc'
                            ? <ArrowUpNarrowWide className="size-4" aria-hidden="true" />
                            : <ArrowDownWideNarrow className="size-4" aria-hidden="true" />
                        ) : null}
                      </Button>
                    )
                  })}
                </div>
                <span className="text-sm text-muted-foreground">{t('{{count}} models', { count: models.length })}</span>
              </div>
              {sort === 'price' ? (
                <p className="mt-2 text-xs text-muted-foreground">
                  {t('Token models sort by input price; other models by unit price.')}
                </p>
              ) : null}

              {models.length === 0 ? (
                <Card className="mt-3">
                  <EmptyState
                    icon={<Search className="size-6" />}
                    title={hasFilters ? t('No models match your filters') : t('No models match your search')}
                    description={hasFilters
                      ? t('Clear the filters or choose a different combination.')
                      : t('Try a different name or provider.')}
                    action={hasFilters ? (
                      <Button variant="outline" size="sm" onClick={clearFilters}>{t('Clear all')}</Button>
                    ) : undefined}
                  />
                </Card>
              ) : (
                <div className="mt-3 grid gap-4 sm:grid-cols-2 2xl:grid-cols-3">
                  {models.map((model) => (
                    <ModelCard key={`model-${model.id}`} model={model} signInRequired={signInRequired} />
                  ))}
                </div>
              )}
            </section>
          </div>
      )}
    </div>
  )
}

function FilterGroup(props: {
  title: string
  options: FilterOption[]
  selected: string[]
  onToggle: (value: string) => void
}) {
  const { t } = useTranslation()
  return (
    <div>
      <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t(props.title)}</p>
      <div className="space-y-0.5">
        {props.options.map((option) => {
          const active = props.selected.includes(option.value)
          return (
            <button
              key={option.value}
              type="button"
              aria-pressed={active}
              onClick={() => props.onToggle(option.value)}
              className={cn(
                'flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-sm transition-colors',
                active ? 'bg-accent font-medium text-accent-foreground' : 'text-foreground hover:bg-muted',
              )}
            >
              <span className="truncate">{option.label}</span>
              <span className={cn('shrink-0 text-xs tabular-nums', active ? 'text-accent-foreground/80' : 'text-muted-foreground')}>
                {option.count}
              </span>
            </button>
          )
        })}
      </div>
    </div>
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
          {model.series_name ? <Badge tone="neutral">{model.series_name}</Badge> : null}
          {modelLabels(model)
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
          {model.tpm > 0 ? <span>{t('{{count}} TPM', { count: formatCompactNumber(model.tpm, i18n.language) })}</span> : null}
          {model.rpm > 0 ? <span>{t('{{count}} RPM', { count: formatCompactNumber(model.rpm, i18n.language) })}</span> : null}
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
