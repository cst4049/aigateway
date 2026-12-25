import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Save, ShieldCheck } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { PaymentConfig } from '@/lib/types'
import { Button, Card, CardBody, CardHeader, Field, Input, Select, Spinner } from '@/components/ui'

// emptyConfig is the form state before the server returns anything.
function emptyConfig(): PaymentConfig {
  return {
    enabled: false,
    wechat_enabled: false,
    wechat_app_id: '',
    wechat_mch_id: '',
    wechat_serial_no: '',
    wechat_private_key: '',
    wechat_api_v3_key: '',
    wechat_notify_url: '',
    alipay_enabled: false,
    alipay_app_id: '',
    alipay_private_key: '',
    alipay_public_key: '',
    alipay_notify_url: '',
    alipay_sandbox: false,
    presets: [],
    custom_enabled: false,
    custom_min_micros: 0,
    custom_max_micros: 0,
    timeout_minutes: 30,
  }
}

// microsInput bridges the micro-yuan stored values and the yuan text inputs.
function microsInput(micros: number): string {
  return micros === 0 ? '' : String(micros / 1_000_000)
}

// presetsInput joins the quick amounts as a yuan list for one text field.
function presetsInput(presets: number[]): string {
  return (presets ?? []).map((preset) => preset / 1_000_000).join(', ')
}

// PaymentPanel edits the single JSON payment configuration. The masked secret
// fields are sent back unchanged unless the administrator types a new value.
export function PaymentPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [form, setForm] = useState<PaymentConfig>(emptyConfig())
  const [presetText, setPresetText] = useState('')
  const [minText, setMinText] = useState('')
  const [maxText, setMaxText] = useState('')

  const config = useQuery({
    queryKey: ['admin', 'payment-config'],
    queryFn: () => api<PaymentConfig>('/admin/payment-config'),
  })

  useEffect(() => {
    if (!config.data) return
    setForm({ ...emptyConfig(), ...config.data })
    setPresetText(presetsInput(config.data.presets))
    setMinText(microsInput(config.data.custom_min_micros))
    setMaxText(microsInput(config.data.custom_max_micros))
  }, [config.data])

  const save = useMutation({
    mutationFn: (values: PaymentConfig) => api<PaymentConfig>('/admin/payment-config', { method: 'PATCH', body: values }),
    onSuccess: (result) => {
      queryClient.setQueryData(['admin', 'payment-config'], result)
      notifySuccess(t('Recharge settings saved'))
    },
    onError: (error) => notifyError(error),
  })

  // Verification always probes the SAVED configuration, not the unsaved form.
  const verifyWechat = useMutation({
    mutationFn: () => api<{ ok: boolean; message: string }>('/admin/payment-config/verify/wechat', { method: 'POST' }),
    onSuccess: (result) => {
      if (result.ok) notifySuccess(t('Verification passed'))
      else notifyError(result.message)
    },
    onError: (error) => notifyError(error),
  })
  const verifyAlipay = useMutation({
    mutationFn: () => api<{ ok: boolean; message: string }>('/admin/payment-config/verify/alipay', { method: 'POST' }),
    onSuccess: (result) => {
      if (result.ok) notifySuccess(t('Verification passed'))
      else notifyError(result.message)
    },
    onError: (error) => notifyError(error),
  })

  function set<K extends keyof PaymentConfig>(key: K, value: PaymentConfig[K]) {
    setForm((prev) => ({ ...prev, [key]: value }))
  }

  function submit() {
    const presets = presetText
      .split(/[,，\s]+/)
      .map((item) => Number(item.trim()))
      .filter((value) => Number.isFinite(value) && value > 0)
      .map((yuan) => Math.round(yuan * 1_000_000))
    const payload: PaymentConfig = {
      ...form,
      presets,
      custom_min_micros: minText.trim() === '' ? 0 : Math.round(Number(minText) * 1_000_000),
      custom_max_micros: maxText.trim() === '' ? 0 : Math.round(Number(maxText) * 1_000_000),
      timeout_minutes: form.timeout_minutes < 1 ? 30 : form.timeout_minutes,
    }
    save.mutate(payload)
  }

  if (config.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }

  const invalid =
    save.error instanceof ApiError && save.error.fields ? save.error.fields : undefined

  return (
    <Card>
      <CardHeader
        title={t('Self-service recharge')}
        description={t('Enable the feature and fill in every credential of at least one channel. The callback URL must be publicly reachable over HTTPS.')}
        actions={
          <Button loading={save.isPending} onClick={submit}>
            <Save className="size-4" aria-hidden="true" />
            {t('Save')}
          </Button>
        }
      />
      <CardBody className="space-y-6">
        {invalid ? (
          <p className="rounded-lg border border-danger/40 bg-danger/5 px-4 py-3 text-sm text-danger">
            {t('The configuration is incomplete. Check the highlighted sections.')}
          </p>
        ) : null}

        <div className="grid gap-4 sm:grid-cols-3">
          <Field label={t('Feature status')} htmlFor="payment-enabled">
            <Select
              id="payment-enabled"
              value={form.enabled ? 'on' : 'off'}
              onChange={(event) => set('enabled', event.target.value === 'on')}
            >
              <option value="off">{t('Disabled')}</option>
              <option value="on">{t('Enabled')}</option>
            </Select>
          </Field>
          <Field label={t('Order timeout (minutes)')} htmlFor="payment-timeout" hint={t('Between 1 and 120 minutes.')}>
            <Input
              id="payment-timeout"
              type="number"
              min="1"
              max="120"
              value={form.timeout_minutes}
              onChange={(event) => set('timeout_minutes', Number(event.target.value))}
            />
          </Field>
        </div>

        <section className="space-y-3 rounded-lg border p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label className="flex items-center gap-2 text-sm font-medium">
              <input type="checkbox" checked={form.wechat_enabled} onChange={(event) => set('wechat_enabled', event.target.checked)} />
              {t('WeChat Pay V3 (Native)')}
            </label>
            <div className="flex items-center gap-2">
              <span className="text-xs text-muted-foreground">{t('Verification uses the saved configuration.')}</span>
              <Button variant="outline" loading={verifyWechat.isPending} onClick={() => verifyWechat.mutate()}>
                <ShieldCheck className="size-4" aria-hidden="true" />
                {t('Verify credentials')}
              </Button>
            </div>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('App ID')} htmlFor="wechat-app-id">
              <Input id="wechat-app-id" value={form.wechat_app_id} onChange={(event) => set('wechat_app_id', event.target.value)} />
            </Field>
            <Field label={t('Merchant ID')} htmlFor="wechat-mch-id">
              <Input id="wechat-mch-id" value={form.wechat_mch_id} onChange={(event) => set('wechat_mch_id', event.target.value)} />
            </Field>
            <Field label={t('Certificate serial')} htmlFor="wechat-serial">
              <Input id="wechat-serial" value={form.wechat_serial_no} onChange={(event) => set('wechat_serial_no', event.target.value)} />
            </Field>
            <Field label={t('APIv3 key')} htmlFor="wechat-apiv3">
              <Input id="wechat-apiv3" type="password" value={form.wechat_api_v3_key} onChange={(event) => set('wechat_api_v3_key', event.target.value)} placeholder="********" />
            </Field>
            <Field label={t('Callback URL')} htmlFor="wechat-notify" hint={t('For example https://pay.example.com/api/payment/wechat/notify.')}>
              <Input id="wechat-notify" value={form.wechat_notify_url} onChange={(event) => set('wechat_notify_url', event.target.value)} />
            </Field>
            <Field label={t('Merchant private key')} htmlFor="wechat-key" hint={t('The merchant certificate key in PEM form.')}>
              <Input id="wechat-key" type="password" value={form.wechat_private_key} onChange={(event) => set('wechat_private_key', event.target.value)} placeholder="********" />
            </Field>
          </div>
        </section>

        <section className="space-y-3 rounded-lg border p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label className="flex items-center gap-2 text-sm font-medium">
              <input type="checkbox" checked={form.alipay_enabled} onChange={(event) => set('alipay_enabled', event.target.checked)} />
              {t('Alipay 当面付')}
            </label>
            <div className="flex items-center gap-2">
              <span className="text-xs text-muted-foreground">{t('Verification uses the saved configuration.')}</span>
              <Button variant="outline" loading={verifyAlipay.isPending} onClick={() => verifyAlipay.mutate()}>
                <ShieldCheck className="size-4" aria-hidden="true" />
                {t('Verify credentials')}
              </Button>
            </div>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('App ID')} htmlFor="alipay-app-id">
              <Input id="alipay-app-id" value={form.alipay_app_id} onChange={(event) => set('alipay_app_id', event.target.value)} />
            </Field>
            <Field label={t('Callback URL')} htmlFor="alipay-notify" hint={t('For example https://pay.example.com/api/payment/alipay/notify.')}>
              <Input id="alipay-notify" value={form.alipay_notify_url} onChange={(event) => set('alipay_notify_url', event.target.value)} />
            </Field>
            <Field label={t('Application private key')} htmlFor="alipay-key" hint={t('Signs the precreate requests, RSA2.')}>
              <Input id="alipay-key" type="password" value={form.alipay_private_key} onChange={(event) => set('alipay_private_key', event.target.value)} placeholder="********" />
            </Field>
            <Field label={t('Alipay public key')} htmlFor="alipay-public-key" hint={t('Verifies the asynchronous notifications.')}>
              <Input id="alipay-public-key" type="password" value={form.alipay_public_key} onChange={(event) => set('alipay_public_key', event.target.value)} placeholder="********" />
            </Field>
          </div>
          <label className="flex items-start gap-3 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 rounded border" checked={form.alipay_sandbox} onChange={(event) => set('alipay_sandbox', event.target.checked)} />
            <span>
              <span className="font-medium">{t('Alipay sandbox')}</span>
              <span className="mt-1 block text-xs text-muted-foreground">
                {t('Uses the open-platform sandbox gateway with sandbox credentials and the sandbox wallet app. Turn it off once the real merchant credentials are in place.')}
              </span>
            </span>
          </label>
        </section>

        <section className="space-y-3 rounded-lg border p-4">
          <p className="text-sm font-medium">{t('Amounts')}</p>
          <div className="grid gap-4 sm:grid-cols-3">
            <Field label={t('Preset amounts (CNY)')} htmlFor="payment-presets" hint={t('Comma-separated quick amounts, for example 10, 50, 100.')}>
              <Input id="payment-presets" value={presetText} onChange={(event) => setPresetText(event.target.value)} />
            </Field>
            <Field label={t('Custom minimum (CNY)')} htmlFor="payment-min">
              <Input id="payment-min" type="number" min="0" step="0.01" value={minText} onChange={(event) => setMinText(event.target.value)} />
            </Field>
            <Field label={t('Custom maximum (CNY)')} htmlFor="payment-max">
              <Input id="payment-max" type="number" min="0" step="0.01" value={maxText} onChange={(event) => setMaxText(event.target.value)} />
            </Field>
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={form.custom_enabled} onChange={(event) => set('custom_enabled', event.target.checked)} />
            {t('Allow custom amounts')}
          </label>
          <p className="text-xs text-muted-foreground">
            {t('Without custom amounts only the preset amounts above can be paid. Amounts are always whole fen.')}
          </p>
        </section>
      </CardBody>
    </Card>
  )
}
