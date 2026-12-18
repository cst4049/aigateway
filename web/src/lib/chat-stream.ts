import { ApiError, api, apiStream } from '@/lib/api'
import type { ChatReply } from '@/lib/types'

export interface ChatStreamReply {
  content: string
  model: string
  usage?: ChatReply['usage']
}

export interface ChatStreamOptions {
  signal: AbortSignal
  onDelta: (delta: string) => void
  stream: boolean
}

interface StreamChunk {
  model?: string
  choices?: {
    delta?: { content?: string | null }
    message?: { content?: string | null }
  }[]
  usage?: ChatReply['usage']
  error?: { code?: string; message?: string }
}

// sendTrialChat sends a trial chat request. Non-streaming is the default and
// omits the stream flag so the server answers with one JSON reply; setting
// stream switches to the SSE path and falls back to apiStream.
export async function sendTrialChat(
  path: string,
  body: Record<string, unknown>,
  options: ChatStreamOptions,
): Promise<ChatStreamReply> {
  if (!options.stream) {
    return api<ChatReply>(path, {
      method: 'POST',
      body,
      signal: options.signal,
    })
  }
  return streamTrialChat(path, body, options)
}

// streamTrialChat posts a trial chat request with stream enabled and assembles
// the OpenAI-style chunks into the final reply. Passing an AbortSignal stops the
// stream and preserves the partial reply collected so far.
export async function streamTrialChat(
  path: string,
  body: Record<string, unknown>,
  options: ChatStreamOptions,
): Promise<ChatStreamReply> {
  let content = ''
  let model = ''
  let usage: ChatReply['usage'] | undefined

  await apiStream(path, {
    method: 'POST',
    body: { ...body, stream: true },
    signal: options.signal,
    onData: (payload) => {
      let chunk: StreamChunk
      try {
        chunk = JSON.parse(payload) as StreamChunk
      } catch {
        return
      }
      if (chunk.error) {
        throw new ApiError(0, chunk.error.code ?? 'upstream_error', chunk.error.message ?? 'Something went wrong')
      }
      if (chunk.model) model = chunk.model
      if (chunk.usage) usage = chunk.usage
      for (const choice of chunk.choices ?? []) {
        const delta = choice.delta?.content ?? choice.message?.content
        if (typeof delta === 'string' && delta) {
          content += delta
          options.onDelta(delta)
        }
      }
    },
  })

  return { content, model, usage }
}
