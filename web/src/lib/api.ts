import type { ListResult } from './types'

let csrfToken = ''

export function setCSRFToken(token: string) {
  csrfToken = token
}

export function getCSRFToken() {
  return csrfToken
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields?: Record<string, string>

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

interface Envelope<T> {
  data: T
  meta?: { total: number; page: number; page_size: number }
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE'
  body?: unknown
  signal?: AbortSignal
}

async function requestEnvelope<T>(path: string, options: RequestOptions = {}): Promise<Envelope<T>> {
  const method = options.method ?? 'GET'
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  if (method !== 'GET' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }

  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers,
      credentials: 'same-origin',
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: options.signal,
    })
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new ApiError(0, 'network_error', 'Unable to reach the server. Check your connection and try again.')
  }

  let payload: unknown = null
  const text = await response.text()
  if (text) {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = null
    }
  }

  if (!response.ok) {
    const body = payload as { error?: { code?: string; message?: string; fields?: Record<string, string> } } | null
    const error = body?.error
    if (response.status === 401) {
      csrfToken = ''
      // Credential checks on the public auth pages are expected to fail with 401;
      // for every other request the session is gone, so send the user to sign in.
      const publicAuthCall = path === '/auth/login' || path === '/auth/register'
      if (!publicAuthCall && window.location.pathname !== '/login') {
        window.location.assign('/login')
      }
    }
    throw new ApiError(response.status, error?.code ?? 'http_error', error?.message ?? response.statusText, error?.fields)
  }

  return (payload ?? { data: null }) as Envelope<T>
}

export async function api<T>(path: string, options?: RequestOptions): Promise<T> {
  const envelope = await requestEnvelope<T>(path, options)
  return envelope.data
}

export async function apiList<T>(path: string, options?: RequestOptions): Promise<ListResult<T>> {
  const envelope = await requestEnvelope<T[]>(path, options)
  return {
    data: envelope.data ?? [],
    meta: envelope.meta ?? { total: 0, page: 1, page_size: 20 },
  }
}

interface StreamRequestOptions {
  method?: 'POST'
  body?: unknown
  signal?: AbortSignal
  onData: (payload: string) => void
}

function parseErrorPayload(text: string) {
  if (!text) return null
  try {
    return JSON.parse(text) as { error?: { code?: string; message?: string; fields?: Record<string, string> } } | null
  } catch {
    return null
  }
}

function apiErrorFromResponse(response: Response, payload: { error?: { code?: string; message?: string; fields?: Record<string, string> } } | null) {
  const error = payload?.error
  if (response.status === 401) {
    csrfToken = ''
    if (window.location.pathname !== '/login') {
      window.location.assign('/login')
    }
  }
  return new ApiError(response.status, error?.code ?? 'http_error', error?.message ?? response.statusText, error?.fields)
}

// apiStream reads an SSE response, handing each data payload to onData until
// the server sends [DONE] or closes the stream. A non-2xx response is parsed
// with the same error envelope as api().
export async function apiStream(path: string, options: StreamRequestOptions): Promise<void> {
  const method = options.method ?? 'POST'
  const headers: Record<string, string> = { Accept: 'text/event-stream' }
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  if (csrfToken) {
    headers['X-CSRF-Token'] = csrfToken
  }

  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers,
      credentials: 'same-origin',
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: options.signal,
    })
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new ApiError(0, 'network_error', 'Unable to reach the server. Check your connection and try again.')
  }

  if (!response.ok) {
    throw apiErrorFromResponse(response, parseErrorPayload(await response.text()))
  }
  if (!response.body) {
    throw new ApiError(0, 'network_error', 'Unable to reach the server. Check your connection and try again.')
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let finished = false

  function dispatch() {
    while (!finished) {
      const match = /\r?\n\r?\n/.exec(buffer)
      if (!match || match.index === undefined) return
      const raw = buffer.slice(0, match.index)
      buffer = buffer.slice(match.index + match[0].length)
      const data = raw
        .split(/\r?\n/)
        .filter((line) => line.startsWith('data:'))
        .map((line) => line.slice(5).trimStart())
        .join('\n')
      if (!data) continue
      if (data === '[DONE]') {
        finished = true
        return
      }
      options.onData(data)
    }
  }

  try {
    while (!finished) {
      const { value, done } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      dispatch()
    }
    if (!finished) {
      buffer += decoder.decode()
      dispatch()
      if (!finished && buffer.trim()) {
        const data = buffer
          .split(/\r?\n/)
          .filter((line) => line.startsWith('data:'))
          .map((line) => line.slice(5).trimStart())
          .join('\n')
        if (data && data !== '[DONE]') options.onData(data)
      }
    } else {
      await reader.cancel().catch(() => undefined)
    }
  } catch (error) {
    await reader.cancel().catch(() => undefined)
    throw error
  } finally {
    reader.releaseLock()
  }
}
