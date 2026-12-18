import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowUp, LogIn, MessageSquare, Square } from 'lucide-react'
import { errorText } from '@/i18n'
import type { ChatMessage, ChatReply } from '@/lib/types'
import type { ChatStreamReply } from '@/lib/chat-stream'
import type { GenerationParameters } from '@/lib/trial-parameters'
import type { TrialRequestPreview } from '@/lib/trial-code'
import { Button, Card, CardHeader, Spinner, Textarea } from '@/components/ui'
import { TrialParameterPanel, useTrialParameters } from '@/components/trial-parameters'

// TrialSignInRequired replaces the conversation when the administrator requires
// an account for the free trial. The server enforces the same rule, so the
// prompt is a convenience rather than the access control.
export function TrialSignInRequired() {
  const { t } = useTranslation()
  return (
    <Card className="flex min-h-[520px] items-center justify-center">
      <div className="max-w-sm space-y-4 p-6 text-center">
        <span className="mx-auto flex size-12 items-center justify-center rounded-2xl bg-accent text-accent-foreground">
          <LogIn className="size-6" aria-hidden="true" />
        </span>
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('Sign in to use the free trial')}</p>
          <p className="text-xs text-muted-foreground">
            {t('The platform requires an account for trial calls. Sign in to continue; the trial is still free of charge.')}
          </p>
        </div>
        <Button asChild>
          <Link to="/login">{t('Sign in')}</Link>
        </Button>
      </div>
    </Card>
  )
}

// TrialChat is the online conversation shared by the public model trial, the
// public smart route trial and the signed-in console trial. The caller supplies
// the endpoint payload, so a route and a model differ only in what they send.
export function TrialChat(props: {
  description: string
  send: (
    messages: ChatMessage[],
    parameters: GenerationParameters,
    options: { signal: AbortSignal; onDelta: (delta: string) => void; stream: boolean },
  ) => Promise<ChatStreamReply>
  actions?: ReactNode
  disabled?: boolean
  emptyHint?: string
  onRequestChange?: (preview: TrialRequestPreview) => void
}) {
  const { t } = useTranslation()
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [input, setInput] = useState('')
  const [usage, setUsage] = useState<ChatReply['usage'] | null>(null)
  const [streamEnabled, setStreamEnabled] = useState(false)
  const [streamingContent, setStreamingContent] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const abortRef = useRef<AbortController | null>(null)
  const parameters = useTrialParameters()

  useEffect(() => {
    props.onRequestChange?.({
      messages,
      input,
      parameters: parameters.parameters,
      stream: streamEnabled,
    })
  }, [messages, input, parameters.parameters, streamEnabled, props.onRequestChange])

  useEffect(() => () => abortRef.current?.abort(), [])

  async function submit() {
    const content = input.trim()
    if (!content || pending || props.disabled || parameters.hasErrors) return
    const next: ChatMessage[] = [...messages, { role: 'user', content }]
    setMessages(next)
    setInput('')
    setUsage(null)
    setError(null)
    setStreamingContent('')
    setPending(true)

    const controller = new AbortController()
    abortRef.current = controller
    let accumulated = ''
    try {
      const reply = await props.send(next, parameters.parameters, {
        signal: controller.signal,
        stream: streamEnabled,
        onDelta: (delta) => {
          accumulated += delta
          setStreamingContent(accumulated)
        },
      })
      const finalContent = reply.content || accumulated
      if (finalContent) {
        setMessages((current) => [...current, { role: 'assistant', content: finalContent }])
      }
      setUsage(reply.usage && reply.usage.total_tokens > 0 ? reply.usage : null)
    } catch (err) {
      if (accumulated) {
        setMessages((current) => [...current, { role: 'assistant', content: accumulated }])
      }
      if (!controller.signal.aborted) {
        setError(err)
      }
    } finally {
      setStreamingContent('')
      setPending(false)
      if (abortRef.current === controller) {
        abortRef.current = null
      }
    }
  }

  function stop() {
    abortRef.current?.abort()
  }

  return (
    <Card className="flex min-h-[520px] flex-col">
      <CardHeader title={t('Online trial')} description={props.description} actions={props.actions} />

      <div className="flex-1 space-y-4 overflow-y-auto p-5" aria-live="polite">
        {messages.length === 0 ? (
          <div className="flex h-full min-h-56 flex-col items-center justify-center gap-2 text-center">
            <span className="flex size-12 items-center justify-center rounded-2xl bg-accent text-accent-foreground">
              <MessageSquare className="size-6" aria-hidden="true" />
            </span>
            <p className="text-sm font-medium">{t('Send a message to try this model')}</p>
            <p className="max-w-sm text-xs text-muted-foreground">
              {props.emptyHint ?? t('The model answers directly. Your conversation stays in this page only.')}
            </p>
          </div>
        ) : (
          messages.map((message, index) => (
            <div key={index} className={message.role === 'user' ? 'flex justify-end' : 'flex justify-start'}>
              <div
                className={
                  message.role === 'user'
                    ? 'max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-br-sm bg-primary px-4 py-2.5 text-sm text-primary-foreground'
                    : 'max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-bl-sm bg-muted px-4 py-2.5 text-sm'
                }
              >
                {message.content}
              </div>
            </div>
          ))
        )}
        {pending && streamingContent ? (
          <div className="flex justify-start">
            <div className="max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-bl-sm bg-muted px-4 py-2.5 text-sm">
              {streamingContent}
            </div>
          </div>
        ) : null}
        {pending ? (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Spinner className="size-4" />
            {t('Generating a response…')}
          </div>
        ) : null}
        {error ? <p className="text-xs text-danger">{errorText(error)}</p> : null}
      </div>

      <div className="border-t p-4">
        <form
          onSubmit={(event) => {
            event.preventDefault()
            submit()
          }}
        >
          <Textarea
            rows={2}
            value={input}
            onChange={(event) => setInput(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && !event.shiftKey) {
                event.preventDefault()
                submit()
              }
            }}
            placeholder={t('Ask the model anything…')}
            aria-label={t('Message')}
          />
          <TrialParameterPanel state={parameters} disabled={pending || props.disabled} className="mt-2" />
          <div className="mt-2 flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <p className="text-xs text-muted-foreground">
                {usage ? t('{{count}} tokens used', { count: usage.total_tokens }) : t('Enter to send, Shift+Enter for a new line')}
              </p>
              <label className="flex cursor-pointer select-none items-center gap-1.5 text-xs text-muted-foreground has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-50">
                <input
                  type="checkbox"
                  className="size-3.5 accent-primary"
                  checked={streamEnabled}
                  disabled={pending || props.disabled}
                  onChange={(event) => setStreamEnabled(event.target.checked)}
                />
                {t('Stream response')}
              </label>
            </div>
            {pending ? (
              <Button type="button" variant="outline" size="sm" onClick={stop}>
                <Square className="size-3.5" aria-hidden="true" />
                {t('Stop')}
              </Button>
            ) : (
              <Button type="submit" size="sm" disabled={props.disabled || !input.trim() || parameters.hasErrors}>
                <ArrowUp className="size-4" aria-hidden="true" />
                {t('Send')}
              </Button>
            )}
          </div>
        </form>
      </div>
    </Card>
  )
}
