import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { useTranslation } from 'react-i18next'
import { CheckCircle2, MessageCircle, ScanLine, XCircle } from 'lucide-react'
import { api } from '@/lib/api'
import { formatMicros, yuanToMicros } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { RechargeOptions, RechargeOrder } from '@/lib/types'
import { Button, Field, Input, Modal, Spinner } from '@/components/ui'
import { cn } from '@/lib/utils'

// Poll interval for order status while the QR is on screen.
const POLL_MS = 2500

// channelIcon picks the brand mark for one payment channel.
function channelIcon(channel: string) {
  if (channel === 'wechat') return <MessageCircle className="size-4" aria-hidden="true" />
  return <ScanLine className="size-4" aria-hidden="true" />
}

// channelName translates the channel id into the dialog label.
function channelName(channel: string, t: (key: string) => string) {
  if (channel === 'wechat') return t('WeChat Pay')
  return t('Alipay')
}

// RechargeModal runs one self-service recharge against a wallet. It loads the
// options itself, places the order, renders the QR code and polls until the
// payment reaches a terminal state; the parent refreshes the balance through
// the invalidations in onSuccess.
export function RechargeModal(props: {
  open: boolean
  onClose: () => void
  apiBase: string
  invalidateKeys: readonly (readonly unknown[])[]
}) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [channel, setChannel] = useState('')
  const [amount, setAmount] = useState('')
  const [order, setOrder] = useState<RechargeOrder | null>(null)
  const [creating, setCreating] = useState(false)
  const canvasRef = useRef<HTMLCanvasElement>(null)

  const options = useQuery({
    enabled: props.open && !order,
    queryKey: ['recharge-options', props.apiBase],
    queryFn: () => api<RechargeOptions>(`${props.apiBase}/wallet/recharge/options`),
    // Older payloads may carry JSON null for the list fields.
    select: (data) => ({ ...data, channels: data.channels ?? [], presets: data.presets ?? [] }),
  })

  // Clear the dialog state on every open/close toggle: the paid order and the
  // success view must never leak into the next run, and resetting on close
  // keeps the next open from flashing the previous result first.
  useEffect(() => {
    setChannel('')
    setAmount('')
    setOrder(null)
    setCreating(false)
  }, [props.open])

  const effectiveChannel = channel || options.data?.channels[0] || ''

  // Poll the pending order until it is paid or closed. The query stops when
  // the order leaves the pending state or the dialog closes.
  const status = useQuery({
    enabled: props.open && order?.status === 'pending',
    refetchInterval: POLL_MS,
    queryKey: ['recharge-order', props.apiBase, order?.payment_no],
    queryFn: () => api<RechargeOrder>(`${props.apiBase}/wallet/recharge/${order?.payment_no ?? ''}`),
  })

  // The success side effects must run once per order: the poll can deliver
  // the paid state several times and the invalidate keys array gets a new
  // identity on every parent render, both of which re-run this effect.
  const notifiedRef = useRef<string | null>(null)
  useEffect(() => {
    if (!status.data || status.data.status === 'pending') {
      return
    }
    setOrder(status.data)
    if (status.data.status === 'paid' && notifiedRef.current !== status.data.payment_no) {
      notifiedRef.current = status.data.payment_no
      notifySuccess(t('Payment received. The balance has been credited.'))
      for (const key of props.invalidateKeys) {
        void queryClient.invalidateQueries({ queryKey: key })
      }
    }
  }, [status.data, t, queryClient, props.invalidateKeys])

  // Render the QR payload onto the canvas whenever it changes.
  useEffect(() => {
    if (!order?.qr_code || order.status !== 'pending' || !canvasRef.current) {
      return
    }
    QRCode.toCanvas(canvasRef.current, order.qr_code, { width: 208, margin: 1 }).catch(() => {
      // A render failure keeps the raw payload visible below as a fallback.
    })
  }, [order?.qr_code, order?.status])

  const amountMicros = useMemo(() => {
    const value = Number(amount)
    return Number.isFinite(value) && value > 0 ? yuanToMicros(value) : 0
  }, [amount])

  const amountInvalid = useMemo(() => {
    if (!options.data || amountMicros <= 0) {
      return false
    }
    if (amountMicros % 10_000 !== 0) {
      return true
    }
    if (options.data.custom_enabled) {
      if (options.data.custom_min_micros > 0 && amountMicros < options.data.custom_min_micros) {
        return true
      }
      if (options.data.custom_max_micros > 0 && amountMicros > options.data.custom_max_micros) {
        return true
      }
      return false
    }
    return !options.data.presets.includes(amountMicros)
  }, [options.data, amountMicros])

  async function submit() {
    if (!options.data || amountMicros <= 0 || amountInvalid) {
      return
    }
    setCreating(true)
    try {
      const created = await api<RechargeOrder>(`${props.apiBase}/wallet/recharge`, {
        method: 'POST',
        body: { channel: effectiveChannel, amount_micros: amountMicros },
      })
      setOrder(created)
    } catch (error) {
      notifyError(error)
    } finally {
      setCreating(false)
    }
  }

  if (!props.open) {
    return null
  }

  if (options.isPending) {
    return (
      <Modal open title={t('Recharge')} onClose={props.onClose}>
        <div className="flex justify-center py-10"><Spinner /></div>
      </Modal>
    )
  }
  if (options.isError || !options.data || !options.data.enabled || options.data.channels.length === 0) {
    return (
      <Modal open title={t('Recharge')} onClose={props.onClose}>
        <p className="py-6 text-sm text-muted-foreground">{t('Self-service recharge is not available. Contact an operations administrator to top up.')}</p>
      </Modal>
    )
  }

  // Terminal states replace the form with the payment result.
  if (order && order.status !== 'pending') {
    const paid = order.status === 'paid'
    return (
      <Modal open title={t('Recharge')} onClose={props.onClose}>
        <div className="flex flex-col items-center gap-3 py-8">
          {paid ? (
            <CheckCircle2 className="size-12 text-success" aria-hidden="true" />
          ) : (
            <XCircle className="size-12 text-muted-foreground" aria-hidden="true" />
          )}
          <p className="text-lg font-semibold">{paid ? t('Recharge successful') : t('Order closed')}</p>
          <p className="text-sm text-muted-foreground">
            {formatMicros(order.amount_micros, i18n.language)} · {channelName(order.channel, t)} · {order.payment_no}
          </p>
          <Button className="mt-4" onClick={props.onClose}>{t('Close')}</Button>
        </div>
      </Modal>
    )
  }

  // The QR view: order placed, waiting for the payer to scan.
  if (order) {
    return (
      <Modal open title={t('Recharge')} onClose={props.onClose}>
        <div className="flex flex-col items-center gap-3 py-4">
          <p className="text-2xl font-semibold tabular-nums">{formatMicros(order.amount_micros, i18n.language)}</p>
          <div className="rounded-lg border bg-white p-3">
            {order.qr_code ? (
              <canvas ref={canvasRef} />
            ) : (
              <div className="flex size-[208px] items-center justify-center"><Spinner /></div>
            )}
          </div>
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <span aria-hidden="true">{channelIcon(order.channel)}</span>
            {t('Open {{channel}} and scan the code to pay.', { channel: channelName(order.channel, t) })}
          </p>
          <div className="mt-2 flex items-center gap-2 text-xs text-muted-foreground">
            <Spinner className="size-3" />
            {t('Waiting for payment…')}
          </div>
          <Button variant="outline" className="mt-2" onClick={props.onClose}>{t('Cancel')}</Button>
        </div>
      </Modal>
    )
  }

  const presets = options.data.presets
  return (
    <Modal
      open
      title={t('Recharge')}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('Cancel')}</Button>
          <Button loading={creating} disabled={amountMicros <= 0 || amountInvalid} onClick={submit}>
            {t('Generate QR code')}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        {options.data.channels.length > 1 ? (
          <div role="radiogroup" aria-label={t('Payment channel')} className="grid grid-cols-2 gap-2">
            {options.data.channels.map((item) => (
              <button
                key={item}
                type="button"
                role="radio"
                aria-checked={effectiveChannel === item}
                onClick={() => setChannel(item)}
                className={cn(
                  'flex items-center justify-center gap-2 rounded-lg border px-3 py-2.5 text-sm transition-colors',
                  effectiveChannel === item ? 'border-primary bg-primary/5 font-medium' : 'hover:bg-muted/50',
                )}
              >
                <span className="text-[#07C160]" aria-hidden="true">{channelIcon(item)}</span>
                {channelName(item, t)}
              </button>
            ))}
          </div>
        ) : null}
        {presets.length > 0 ? (
          <div className="grid grid-cols-3 gap-2">
            {presets.map((preset) => (
              <button
                key={preset}
                type="button"
                onClick={() => setAmount(String(preset / 1_000_000))}
                className={cn(
                  'rounded-lg border px-3 py-2.5 text-sm font-medium tabular-nums transition-colors',
                  amountMicros === preset ? 'border-primary bg-primary/5' : 'hover:bg-muted/50',
                )}
              >
                {formatMicros(preset, i18n.language)}
              </button>
            ))}
          </div>
        ) : null}
        {options.data.custom_enabled ? (
          <Field
            label={t('Custom amount (CNY)')}
            htmlFor="recharge-custom-amount"
            hint={t('Enter a whole-fen amount inside the configured bounds.')}
          >
            <Input
              id="recharge-custom-amount"
              type="number"
              min="0"
              step="0.01"
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
            />
          </Field>
        ) : null}
        {amountInvalid ? (
          <p className="text-sm text-danger">{t('Enter a whole-fen amount inside the configured bounds.')}</p>
        ) : null}
      </div>
    </Modal>
  )
}
