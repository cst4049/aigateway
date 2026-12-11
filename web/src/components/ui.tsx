import { cloneElement, isValidElement, useEffect, useId, useRef, useState, type ComponentProps, type ReactElement, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Copy, Loader2, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

type ButtonVariant = 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger'
type ButtonSize = 'sm' | 'md'

export interface ButtonProps extends ComponentProps<'button'> {
  variant?: ButtonVariant
  size?: ButtonSize
  loading?: boolean
  asChild?: boolean
}

const buttonVariants: Record<ButtonVariant, string> = {
  primary: 'bg-primary text-primary-foreground hover:bg-primary-hover',
  secondary: 'bg-muted text-foreground hover:bg-border',
  outline: 'border bg-card text-foreground hover:bg-muted',
  ghost: 'text-muted-foreground hover:bg-muted hover:text-foreground',
  danger: 'bg-danger text-danger-foreground hover:opacity-90',
}

const buttonSizes: Record<ButtonSize, string> = {
  sm: 'h-8 px-3 text-xs',
  md: 'h-10 px-4 text-sm',
}

export function Button(props: ButtonProps) {
  const { variant = 'primary', size = 'md', loading, asChild, className, children, disabled, ...rest } = props
  const classes = cn(
    'inline-flex shrink-0 items-center justify-center gap-2 whitespace-nowrap rounded-lg font-medium transition-colors disabled:pointer-events-none disabled:opacity-50',
    buttonVariants[variant],
    buttonSizes[size],
    className,
  )
  if (asChild && isValidElement(children)) {
    const child = children as ReactElement<{ className?: string }>
    return cloneElement(child, { className: cn(classes, child.props.className) })
  }
  return (
    <button
      {...rest}
      disabled={disabled || loading}
      className={classes}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden="true" /> : null}
      {children}
    </button>
  )
}

export function Input(props: ComponentProps<'input'>) {
  const { className, ...rest } = props
  return (
    <input
      {...rest}
      className={cn(
        'h-10 w-full rounded-lg border bg-input px-3 text-sm text-foreground placeholder:text-muted-foreground/70 disabled:cursor-not-allowed disabled:opacity-60',
        className,
      )}
    />
  )
}

export function Textarea(props: ComponentProps<'textarea'>) {
  const { className, ...rest } = props
  return (
    <textarea
      {...rest}
      className={cn(
        'min-h-24 w-full rounded-lg border bg-input px-3 py-2 text-sm text-foreground placeholder:text-muted-foreground/70 disabled:cursor-not-allowed disabled:opacity-60',
        className,
      )}
    />
  )
}

export function Select(props: ComponentProps<'select'>) {
  const { className, children, ...rest } = props
  return (
    <div className="relative">
      <select
        {...rest}
        className={cn(
          'h-10 w-full appearance-none rounded-lg border bg-input px-3 pr-9 text-sm text-foreground disabled:cursor-not-allowed disabled:opacity-60',
          className,
        )}
      >
        {children}
      </select>
      <ChevronDown className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
    </div>
  )
}

export function Label(props: ComponentProps<'label'>) {
  const { className, ...rest } = props
  return <label {...rest} className={cn('mb-1.5 block text-sm font-medium text-foreground', className)} />
}

export function FieldError(props: { message?: string }) {
  if (!props.message) return null
  return <p className="mt-1.5 text-xs text-danger">{props.message}</p>
}

export function Field(props: { label: string; htmlFor?: string; error?: string; hint?: string; children: ReactNode }) {
  return (
    <div>
      <Label htmlFor={props.htmlFor}>{props.label}</Label>
      {props.children}
      {props.hint ? <p className="mt-1.5 text-xs text-muted-foreground">{props.hint}</p> : null}
      <FieldError message={props.error} />
    </div>
  )
}

export function Card(props: { className?: string; children: ReactNode }) {
  return <div className={cn('card-shadow rounded-2xl border bg-card text-card-foreground', props.className)}>{props.children}</div>
}

export function CardHeader(props: { title: ReactNode; description?: ReactNode; actions?: ReactNode; className?: string }) {
  return (
    <div className={cn('flex flex-wrap items-start justify-between gap-3 border-b px-5 py-4', props.className)}>
      <div>
        <h2 className="text-base font-semibold">{props.title}</h2>
        {props.description ? <p className="mt-1 text-sm text-muted-foreground">{props.description}</p> : null}
      </div>
      {props.actions ? <div className="flex items-center gap-2">{props.actions}</div> : null}
    </div>
  )
}

export function CardBody(props: { className?: string; children: ReactNode }) {
  return <div className={cn('p-5', props.className)}>{props.children}</div>
}

type BadgeTone = 'neutral' | 'success' | 'warning' | 'danger' | 'accent'

const badgeTones: Record<BadgeTone, string> = {
  neutral: 'bg-muted text-muted-foreground',
  success: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
  warning: 'bg-amber-500/10 text-amber-700 dark:text-amber-400',
  danger: 'bg-red-500/10 text-red-600 dark:text-red-400',
  accent: 'bg-accent text-accent-foreground',
}

export function Badge(props: { tone?: BadgeTone; children: ReactNode; className?: string }) {
  return (
    <span className={cn('inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium', badgeTones[props.tone ?? 'neutral'], props.className)}>
      {props.children}
    </span>
  )
}

export function statusTone(status: string): BadgeTone {
  if (['active', 'approved', 'owner'].includes(status)) return 'success'
  if (['pending', 'suspended', 'warning'].includes(status)) return 'warning'
  if (['rejected', 'disabled', 'revoked', 'expired', 'archived'].includes(status)) return 'danger'
  return 'neutral'
}

export function Spinner(props: { className?: string }) {
  return <Loader2 className={cn('size-5 animate-spin text-muted-foreground', props.className)} aria-hidden="true" />
}

export function EmptyState(props: { icon?: ReactNode; title: string; description?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-6 py-12 text-center">
      {props.icon ? <div className="mb-1 text-muted-foreground">{props.icon}</div> : null}
      <p className="text-sm font-medium">{props.title}</p>
      {props.description ? <p className="max-w-md text-sm text-muted-foreground">{props.description}</p> : null}
      {props.action ? <div className="mt-3">{props.action}</div> : null}
    </div>
  )
}

export function PageHeader(props: { title: string; description?: string; actions?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">{props.title}</h1>
        {props.description ? <p className="mt-1 text-sm text-muted-foreground">{props.description}</p> : null}
      </div>
      {props.actions ? <div className="flex flex-wrap items-center gap-2">{props.actions}</div> : null}
    </div>
  )
}

export function Modal(props: {
  open: boolean
  title: string
  description?: string
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  wide?: boolean
  extraWide?: boolean
}) {
  const titleId = useId()
  const panelRef = useRef<HTMLDivElement>(null)
  // Keep the latest close callback without re-running the open effect: callers
  // usually pass an inline arrow, and re-running it would move focus back to the
  // panel on every keystroke, dropping the input's focus.
  const onCloseRef = useRef(props.onClose)
  useEffect(() => {
    onCloseRef.current = props.onClose
  }, [props.onClose])

  useEffect(() => {
    if (!props.open) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onCloseRef.current()
    }
    window.addEventListener('keydown', onKey)
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    panelRef.current?.focus()
    return () => {
      window.removeEventListener('keydown', onKey)
      document.body.style.overflow = previousOverflow
    }
  }, [props.open])

  if (!props.open) return null

  let widthClass = 'sm:max-w-md'
  if (props.wide) widthClass = 'sm:max-w-2xl'
  if (props.extraWide) widthClass = 'sm:max-w-5xl'

  return createPortal(
    <div className="fixed inset-0 z-50 flex items-end justify-center bg-slate-950/50 p-0 backdrop-blur-[2px] sm:items-center sm:p-4">
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className={cn('max-h-[92vh] w-full overflow-y-auto rounded-t-2xl border bg-card text-card-foreground shadow-2xl sm:rounded-2xl', widthClass)}
      >
        <div className="flex items-start justify-between gap-4 border-b px-5 py-4">
          <div>
            <h2 id={titleId} className="text-base font-semibold">{props.title}</h2>
            {props.description ? <p className="mt-1 text-sm text-muted-foreground">{props.description}</p> : null}
          </div>
          <button
            type="button"
            onClick={props.onClose}
            aria-label="Close"
            className="rounded-lg p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
          >
            <X className="size-4" aria-hidden="true" />
          </button>
        </div>
        <div className="px-5 py-4">{props.children}</div>
        {props.footer ? <div className="flex justify-end gap-2 border-t px-5 py-3">{props.footer}</div> : null}
      </div>
    </div>,
    document.body,
  )
}

export function Pagination(props: { page: number; pageSize: number; total: number; onPage: (page: number) => void }) {
  const { t } = useTranslation()
  const pages = Math.max(1, Math.ceil(props.total / props.pageSize))
  if (props.total === 0) return null
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t px-5 py-3 text-sm text-muted-foreground">
      <span>{t('Total {{total}}', { total: props.total })}</span>
      <div className="flex items-center gap-2">
        <span>{t('Page {{page}} of {{pages}}', { page: props.page, pages })}</span>
        <Button variant="outline" size="sm" disabled={props.page <= 1} onClick={() => props.onPage(props.page - 1)}>
          {t('Previous')}
        </Button>
        <Button variant="outline" size="sm" disabled={props.page >= pages} onClick={() => props.onPage(props.page + 1)}>
          {t('Next')}
        </Button>
      </div>
    </div>
  )
}

export function CopyButton(props: { value: string; label?: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  // The async clipboard API only exists in a secure context, so an installation
  // reached over plain HTTP on a LAN address needs the selection fallback.
  const copy = async () => {
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(props.value)
        return true
      }
    } catch {
      // Fall through to the legacy path below.
    }
    const area = document.createElement('textarea')
    area.value = props.value
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.top = '-1000px'
    document.body.appendChild(area)
    area.select()
    area.setSelectionRange(0, area.value.length)
    try {
      return document.execCommand('copy')
    } catch {
      return false
    } finally {
      document.body.removeChild(area)
    }
  }
  return (
    <Button
      variant="outline"
      size="sm"
      onClick={async () => {
        if (!(await copy())) {
          return
        }
        setCopied(true)
        window.setTimeout(() => setCopied(false), 1500)
      }}
    >
      {copied ? <Check className="size-4" aria-hidden="true" /> : <Copy className="size-4" aria-hidden="true" />}
      {copied ? t('Copied') : (props.label ?? t('Copy'))}
    </Button>
  )
}

export function ConfirmDialog(props: {
  open: boolean
  title: string
  description?: string
  confirmLabel?: string
  pending?: boolean
  destructive?: boolean
  onConfirm: () => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  return (
    <Modal
      open={props.open}
      title={props.title}
      description={props.description}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('Cancel')}</Button>
          <Button variant={props.destructive ? 'danger' : 'primary'} loading={props.pending} onClick={props.onConfirm}>
            {props.confirmLabel ?? t('Confirm')}
          </Button>
        </>
      }
    >
      <p className="text-sm text-muted-foreground">{t('This action cannot be undone.')}</p>
    </Modal>
  )
}
