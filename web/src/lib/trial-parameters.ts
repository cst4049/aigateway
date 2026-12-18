// Trial and comparison generation parameters. A blank field is omitted from the
// request so the provider applies its own default; only values the visitor
// entered are sent.

export interface GenerationParameters {
  temperature?: number
  top_p?: number
  frequency_penalty?: number
  presence_penalty?: number
  max_tokens?: number
  seed?: number
}

export type TrialParameterKey = keyof GenerationParameters

export type TrialParameterValues = Record<TrialParameterKey, string>

export type TrialParameterError = 'range' | 'integer'

export interface TrialParameterDefinition {
  key: TrialParameterKey
  label: string
  min: number
  max: number
  step: number
  integer?: boolean
}

export const TRIAL_PARAMETERS: TrialParameterDefinition[] = [
  { key: 'temperature', label: 'Temperature', min: 0, max: 2, step: 0.1 },
  { key: 'top_p', label: 'Top P', min: 0, max: 1, step: 0.1 },
  { key: 'frequency_penalty', label: 'Frequency penalty', min: -2, max: 2, step: 0.1 },
  { key: 'presence_penalty', label: 'Presence penalty', min: -2, max: 2, step: 0.1 },
  { key: 'max_tokens', label: 'Max tokens', min: 1, max: 200000, step: 1, integer: true },
  { key: 'seed', label: 'Seed', min: 0, max: 2147483647, step: 1, integer: true },
]

export function emptyTrialParameterValues(): TrialParameterValues {
  return {
    temperature: '',
    top_p: '',
    frequency_penalty: '',
    presence_penalty: '',
    max_tokens: '',
    seed: '',
  }
}

export function parseGenerationParameters(values: TrialParameterValues): {
  parameters: GenerationParameters
  errors: Partial<Record<TrialParameterKey, TrialParameterError>>
  count: number
} {
  const parameters: GenerationParameters = {}
  const errors: Partial<Record<TrialParameterKey, TrialParameterError>> = {}
  let count = 0
  for (const definition of TRIAL_PARAMETERS) {
    const raw = values[definition.key].trim()
    if (raw === '') continue
    const value = Number(raw)
    if (!Number.isFinite(value) || (definition.integer && !Number.isInteger(value))) {
      errors[definition.key] = definition.integer ? 'integer' : 'range'
      continue
    }
    if (value < definition.min || value > definition.max) {
      errors[definition.key] = 'range'
      continue
    }
    ;(parameters as Record<TrialParameterKey, number>)[definition.key] = value
    count += 1
  }
  return { parameters, errors, count }
}
