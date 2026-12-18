import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown, SlidersHorizontal } from 'lucide-react'
import {
  TRIAL_PARAMETERS,
  emptyTrialParameterValues,
  parseGenerationParameters,
  type TrialParameterKey,
  type TrialParameterValues,
} from '@/lib/trial-parameters'
import { Badge, Button, Input } from '@/components/ui'
import { cn } from '@/lib/utils'

// useTrialParameters keeps the raw field text so blank inputs stay empty and
// are never sent. Parsed values and validation errors update as the visitor
// types.
export function useTrialParameters() {
  const [values, setValues] = useState<TrialParameterValues>(emptyTrialParameterValues)
  const parsed = useMemo(() => parseGenerationParameters(values), [values])
  const hasValues = Object.values(values).some((value) => value.trim() !== '')
  const hasErrors = Object.keys(parsed.errors).length > 0

  function setValue(key: TrialParameterKey, value: string) {
    setValues((current) => ({ ...current, [key]: value }))
  }

  function reset() {
    setValues(emptyTrialParameterValues())
  }

  return {
    values,
    setValue,
    reset,
    hasValues,
    hasErrors,
    parameters: parsed.parameters,
    errors: parsed.errors,
    count: parsed.count,
  }
}

export type TrialParameterState = ReturnType<typeof useTrialParameters>

// TrialParameterPanel exposes optional generation parameters behind a collapsed
// button. Empty fields are omitted from the request, so the provider default
// stays in effect unless the visitor adjusts a value.
export function TrialParameterPanel(props: {
  state: TrialParameterState
  disabled?: boolean
  className?: string
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const panelId = useId()
  const { state } = props

  return (
    <div className={props.className}>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="-ml-2"
        aria-expanded={open}
        aria-controls={panelId}
        disabled={props.disabled}
        onClick={() => setOpen((current) => !current)}
      >
        <SlidersHorizontal className="size-4" aria-hidden="true" />
        {t('Parameter settings')}
        {state.count > 0 ? <Badge tone="accent">{state.count}</Badge> : null}
        {state.hasErrors ? <Badge tone="danger">{t('Invalid')}</Badge> : null}
        <ChevronDown className={cn('size-4 transition-transform', open && 'rotate-180')} aria-hidden="true" />
      </Button>

      {open ? (
        <div id={panelId} className="mt-2 rounded-xl border bg-muted/40 p-3">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-muted-foreground">
              {t('Leave a field empty to use the provider default. Only filled fields are sent.')}
            </p>
            {state.hasValues ? (
              <Button type="button" variant="ghost" size="sm" disabled={props.disabled} onClick={state.reset}>
                {t('Reset')}
              </Button>
            ) : null}
          </div>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {TRIAL_PARAMETERS.map((definition) => {
              const error = state.errors[definition.key]
              const inputId = `${panelId}-${definition.key}`
              return (
                <div key={definition.key}>
                  <label htmlFor={inputId} className="block">
                    <span className="flex items-center justify-between gap-2 text-xs font-medium">
                      <span>{t(definition.label)}</span>
                      <span className="font-mono text-[11px] font-normal text-muted-foreground">
                        {definition.min}–{definition.max}
                      </span>
                    </span>
                    <Input
                      id={inputId}
                      type="number"
                      inputMode={definition.integer ? 'numeric' : 'decimal'}
                      min={definition.min}
                      max={definition.max}
                      step={definition.step}
                      value={state.values[definition.key]}
                      disabled={props.disabled}
                      placeholder={t('Default')}
                      aria-invalid={Boolean(error)}
                      className={cn('mt-1 h-9', error && 'border-danger')}
                      onChange={(event) => state.setValue(definition.key, event.target.value)}
                    />
                  </label>
                  {error ? (
                    <p className="mt-1 text-[11px] text-danger">
                      {error === 'integer'
                        ? t('Enter a whole number')
                        : t('Must be between {{min}} and {{max}}', { min: definition.min, max: definition.max })}
                    </p>
                  ) : null}
                </div>
              )
            })}
          </div>
        </div>
      ) : null}
    </div>
  )
}
