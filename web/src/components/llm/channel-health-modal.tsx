import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { errorText } from '@/i18n'
import { formatDateTime } from '@/lib/format'
import { channelProviderOption } from '@/lib/channel-providers'
import type { Channel, ChannelHealth, HealthWindow } from '@/lib/types'
import { Badge, Button, EmptyState, Modal, Select, Spinner, statusTone } from '@/components/ui'
import {
  HEALTH_WINDOWS,
  HEALTH_WINDOW_LABELS,
  HealthModelTable,
  HealthStatGrid,
  HealthStatusBadge,
} from './health-view'

export function ChannelHealthModal(props: {
  apiBase: string
  channel: Channel | null
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const [window, setWindow] = useState<HealthWindow>('1h')
  const channel = props.channel
  const health = useQuery({
    queryKey: queryKeys.channelHealth(channel?.id ?? 0, window),
    queryFn: () => api<ChannelHealth>(`${props.apiBase}/channels/${channel?.id}/health?window=${window}`),
    enabled: channel !== null,
    refetchInterval: 60_000,
    retry: false,
  })

  return (
    <Modal
      open={channel !== null}
      wide
      title={t('Channel details')}
      description={t('Live probe results for every model served by this upstream channel.')}
      onClose={props.onClose}
      footer={<Button onClick={props.onClose}>{t('Close')}</Button>}
    >
      {channel ? (
        <div className="space-y-5">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="min-w-0">
              <p className="font-medium">{channel.display_name || channel.name}</p>
              <p className="font-mono text-xs text-muted-foreground">{channel.name} · {t(channelProviderOption(channel.provider).label)}</p>
              <p className="mt-1 max-w-xl truncate text-xs text-muted-foreground">{channel.base_url}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={statusTone(channel.status)}>{t(channel.status === 'active' ? 'Channel enabled' : 'Channel disabled')}</Badge>
              <Badge tone={channel.probe_enabled ? 'success' : 'neutral'}>
                {t(channel.probe_enabled ? 'Probe enabled' : 'Probe disabled')}
              </Badge>
            </div>
          </div>

          {!channel.probe_enabled || channel.status !== 'active' ? (
            <p className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-muted-foreground">
              {!channel.probe_enabled
                ? t('Health probes are disabled for this channel. Enable them in channel settings to collect latency and success rate.')
                : t('Health probes run only for active channels. Enable this channel to resume measurements.')}
            </p>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm">
              <span className="text-muted-foreground">{t('Status')}</span>
              {health.data ? <HealthStatusBadge status={health.data.status} /> : <span className="text-muted-foreground">—</span>}
            </div>
            <Select
              className="h-8 w-36 text-xs"
              aria-label={t('Time window')}
              value={window}
              onChange={(event) => setWindow(event.target.value as HealthWindow)}
            >
              {HEALTH_WINDOWS.map((value) => (
                <option key={value} value={value}>{t(HEALTH_WINDOW_LABELS[value])}</option>
              ))}
            </Select>
          </div>

          {health.isPending ? (
            <div className="flex justify-center py-10"><Spinner /></div>
          ) : health.isError || !health.data ? (
            <p className="text-sm text-danger">{health.isError ? errorText(health.error) : t('Health data is unavailable right now.')}</p>
          ) : health.data.samples === 0 ? (
            <EmptyState
              icon={<Activity className="size-6" />}
              title={t('No measurements yet')}
              description={t('Health checks run every minute. Check back shortly.')}
            />
          ) : (
            <>
              <HealthStatGrid health={health.data} language={i18n.language} />
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                <span>{t('{{count}} measurements in this window', { count: health.data.samples })}</span>
                <span>
                  {health.data.last_measured_at
                    ? t('Last checked {{time}}', { time: formatDateTime(health.data.last_measured_at, i18n.language) })
                    : t('No measurements yet')}
                </span>
              </div>
            </>
          )}

          <section className="space-y-2">
            <h3 className="text-sm font-semibold">{t('Models')}</h3>
            {health.data ? (
              <HealthModelTable
                rows={health.data.models.map((item) => ({
                  key: String(item.model_id),
                  name: item.name,
                  displayName: item.display_name,
                  health: item.health,
                }))}
                language={i18n.language}
              />
            ) : null}
          </section>
        </div>
      ) : null}
    </Modal>
  )
}
