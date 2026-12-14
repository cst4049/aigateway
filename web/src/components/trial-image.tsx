import { useState } from 'react'
import type { ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Image as ImageIcon } from 'lucide-react'
import { errorText } from '@/i18n'
import type { ImageDataItem, ImageReply } from '@/lib/types'
import { Button, Card, CardHeader, Select, Spinner, Textarea } from '@/components/ui'

// Sizes offered by the trial. An empty value lets the provider use its own
// default, which is the only safe choice for providers with different tables.
const SIZE_OPTIONS = ['', '1024x1024', '1536x1024', '1024x1536', '1792x1024', '1024x1792'] as const
const COUNT_OPTIONS = [1, 2, 3, 4] as const

// imageSource turns one generated image into a browser URL. Providers answer
// with a hosted URL or an inline base64 payload; Imagen and OpenAI both encode
// PNG.
function imageSource(image: ImageDataItem): string {
  if (image.b64_json) return `data:image/png;base64,${image.b64_json}`
  return image.url ?? ''
}

// TrialImage is the prompt-to-image workspace shared by the public model trial
// and the signed-in console trial. The caller supplies the endpoint payload, so
// a public model and a key-bound model differ only in what they send.
export function TrialImage(props: {
  description: string
  send: (prompt: string, options: { n: number; size?: string }) => Promise<ImageReply>
  actions?: ReactNode
  disabled?: boolean
  emptyHint?: string
}) {
  const { t } = useTranslation()
  const [prompt, setPrompt] = useState('')
  const [count, setCount] = useState<number>(1)
  const [size, setSize] = useState<string>('')
  const [lastPrompt, setLastPrompt] = useState('')
  const [reply, setReply] = useState<ImageReply | null>(null)

  const generate = useMutation({
    mutationFn: (input: { prompt: string; n: number; size: string }) =>
      props.send(input.prompt, { n: input.n, size: input.size || undefined }),
    onSuccess: (result, input) => {
      setLastPrompt(input.prompt)
      setReply(result)
    },
  })

  function submit() {
    const content = prompt.trim()
    if (!content || generate.isPending || props.disabled) return
    setReply(null)
    generate.mutate({ prompt: content, n: count, size })
  }

  const images = reply?.data ?? []
  const imageCount = reply?.usage.image_count ?? images.length

  return (
    <Card className="flex min-h-[520px] flex-col">
      <CardHeader title={t('Online trial')} description={props.description} actions={props.actions} />

      <div className="flex-1 space-y-4 overflow-y-auto p-5" aria-live="polite">
        {!reply && !generate.isPending ? (
          <div className="flex h-full min-h-56 flex-col items-center justify-center gap-2 text-center">
            <span className="flex size-12 items-center justify-center rounded-2xl bg-accent text-accent-foreground">
              <ImageIcon className="size-6" aria-hidden="true" />
            </span>
            <p className="text-sm font-medium">{t('Generate an image to try this model')}</p>
            <p className="max-w-sm text-xs text-muted-foreground">
              {props.emptyHint ?? t('Describe the image you want; the model returns generated images in this page.')}
            </p>
          </div>
        ) : null}

        {reply ? (
          <>
            <div className="flex justify-end">
              <div className="max-w-[85%] whitespace-pre-wrap rounded-2xl rounded-br-sm bg-primary px-4 py-2.5 text-sm text-primary-foreground">
                {lastPrompt}
              </div>
            </div>
            {images.length === 0 ? (
              <p className="text-xs text-muted-foreground">{t('The provider returned no image. Try a different prompt.')}</p>
            ) : (
              <div className="grid gap-3 sm:grid-cols-2">
                {images.map((image, index) => {
                  const src = imageSource(image)
                  if (!src) return null
                  return (
                    <a
                      key={index}
                      href={src}
                      target="_blank"
                      rel="noreferrer"
                      className="group overflow-hidden rounded-xl border bg-muted"
                    >
                      <img
                        src={src}
                        alt={t('Generated image {{index}}', { index: index + 1 })}
                        className="aspect-square w-full object-cover transition-transform group-hover:scale-[1.02]"
                      />
                    </a>
                  )
                })}
              </div>
            )}
            <p className="text-xs text-muted-foreground">
              {t('{{count}} images generated', { count: imageCount })}
            </p>
          </>
        ) : null}

        {generate.isPending ? (
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Spinner className="size-4" />
            {t('Generating an image…')}
          </div>
        ) : null}
        {generate.isError ? <p className="text-xs text-danger">{errorText(generate.error)}</p> : null}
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
            value={prompt}
            onChange={(event) => setPrompt(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter' && !event.shiftKey) {
                event.preventDefault()
                submit()
              }
            }}
            placeholder={t('Describe the image you want…')}
            aria-label={t('Prompt')}
          />
          <div className="mt-2 flex flex-wrap items-end justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <label className="text-xs text-muted-foreground">
                <span className="mb-1 block">{t('Size')}</span>
                <Select
                  className="h-8 w-36 text-xs"
                  value={size}
                  onChange={(event) => setSize(event.target.value)}
                  disabled={generate.isPending || props.disabled}
                >
                  {SIZE_OPTIONS.map((value) => (
                    <option key={value || 'auto'} value={value}>
                      {value || t('Automatic')}
                    </option>
                  ))}
                </Select>
              </label>
              <label className="text-xs text-muted-foreground">
                <span className="mb-1 block">{t('Images')}</span>
                <Select
                  className="h-8 w-20 text-xs"
                  value={count}
                  onChange={(event) => setCount(Number(event.target.value))}
                  disabled={generate.isPending || props.disabled}
                >
                  {COUNT_OPTIONS.map((value) => (
                    <option key={value} value={value}>{value}</option>
                  ))}
                </Select>
              </label>
            </div>
            <Button type="submit" size="sm" loading={generate.isPending} disabled={props.disabled || !prompt.trim()}>
              <ImageIcon className="size-4" aria-hidden="true" />
              {t('Generate')}
            </Button>
          </div>
        </form>
      </div>
    </Card>
  )
}
