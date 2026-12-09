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
    // The policy requires two-factor authentication but this account has not
    // enrolled yet. Every secured call returns this until enrollment finishes.
    if (error?.code === 'mfa_enrollment_required' && window.location.pathname !== '/mfa-setup') {
      window.location.assign('/mfa-setup')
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
