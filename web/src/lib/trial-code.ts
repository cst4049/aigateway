import type { ChatMessage } from './types'
import type { GenerationParameters } from './trial-parameters'

// TrialRequestPreview is the live request the trial chat would send: the
// conversation so far, whatever is currently typed, the filled generation
// parameters and whether streaming is selected.
export interface TrialRequestPreview {
  messages: ChatMessage[]
  input: string
  parameters: GenerationParameters
  stream: boolean
}

export const emptyTrialRequestPreview: TrialRequestPreview = {
  messages: [],
  input: '',
  parameters: {},
  stream: false,
}

const PARAMETER_KEYS: (keyof GenerationParameters)[] = [
  'temperature',
  'top_p',
  'frequency_penalty',
  'presence_penalty',
  'max_tokens',
  'seed',
]

export function buildTrialRequestBody(modelName: string, preview: TrialRequestPreview): Record<string, unknown> {
  const draft = preview.input.trim()
  const messages: ChatMessage[] = draft
    ? [...preview.messages, { role: 'user', content: draft }]
    : preview.messages.length > 0
      ? preview.messages
      : [{ role: 'user', content: 'Hello!' }]
  const body: Record<string, unknown> = { model: modelName, messages }
  for (const key of PARAMETER_KEYS) {
    const value = preview.parameters[key]
    if (value !== undefined) body[key] = value
  }
  if (preview.stream) body.stream = true
  return body
}

export type TrialSnippetLanguage = 'curl' | 'python' | 'node'

// buildTrialSnippets renders the same request as curl and as OpenAI SDK calls.
// The API key is always left as YOUR_API_KEY so visitors paste their own key.
export function buildTrialSnippets(
  baseURL: string,
  body: Record<string, unknown>,
): Record<TrialSnippetLanguage, string> {
  const model = String(body.model ?? '')
  const messages = (body.messages as ChatMessage[] | undefined) ?? []
  const stream = body.stream === true
  const params = PARAMETER_KEYS
    .filter((key) => body[key] !== undefined)
    .map((key) => [key, body[key]] as const)
  const json = JSON.stringify(body, null, 2)
  const curlBody = json.replace(/'/g, `'\\''`)

  const curl = `curl ${baseURL}/chat/completions \\
  -H "Authorization: Bearer YOUR_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '${curlBody}'`

  const pythonArgs = [
    `    model=${JSON.stringify(model)},`,
    '    messages=[',
    ...messages.map((message) => `        {"role": ${JSON.stringify(message.role)}, "content": ${JSON.stringify(message.content)}},`),
    '    ],',
    ...params.map(([key, value]) => `    ${key}=${String(value)},`),
    ...(stream ? ['    stream=True,'] : []),
  ]
  const pythonCall = `client.chat.completions.create(\n${pythonArgs.join('\n')}\n)`
  const python = `from openai import OpenAI

client = OpenAI(
    base_url=${JSON.stringify(baseURL)},
    api_key="YOUR_API_KEY",
)

${stream
    ? `stream = ${pythonCall}
for chunk in stream:
    delta = chunk.choices[0].delta.content if chunk.choices else None
    if delta:
        print(delta, end="", flush=True)
print()`
    : `response = ${pythonCall}
print(response.choices[0].message.content)`}`

  const nodeBody = json
    .split('\n')
    .map((line) => `  ${line}`)
    .join('\n')
  const nodeCall = `client.chat.completions.create(\n${nodeBody},\n)`
  const node = `import OpenAI from "openai";

const client = new OpenAI({
  baseURL: ${JSON.stringify(baseURL)},
  apiKey: "YOUR_API_KEY",
});

${stream
    ? `const stream = await ${nodeCall};
for await (const chunk of stream) {
  const delta = chunk.choices[0]?.delta?.content;
  if (delta) process.stdout.write(delta);
}
process.stdout.write("\\n");`
    : `const response = await ${nodeCall};
console.log(response.choices[0]?.message?.content ?? "");`}`

  return { curl, python, node }
}
