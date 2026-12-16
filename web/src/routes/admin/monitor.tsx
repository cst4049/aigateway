import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity, Boxes, Database, HardDrive, MemoryStick, Network, TrendingUp } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { errorText } from '@/i18n'
import { formatBytes, formatDateTime } from '@/lib/format'
import { channelProviderOption } from '@/lib/channel-providers'
import type { HealthStatus, HealthWindow, SystemMetricSample, SystemMonitor, SystemResources } from '@/lib/types'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, PageHeader, Select, Spinner, statusTone } from '@/components/ui'
import {
  HEALTH_STATUS_META,
  HEALTH_WINDOWS,
  HEALTH_WINDOW_LABELS,
  HealthModelTable,
  HealthStatGrid,
  HealthStatusBadge,
  HealthTrendCharts,
} from '@/components/llm/health-view'

export function AdminMonitorPage() {
  const { t } = useTranslation()
  return (
    <div>
      <PageHeader
        title={t('System monitoring')}
        description={t('Probe results for every channel and model, including success rate and latency trends.')}
      />
      <AdminMonitorPanel />
    </div>
  )
}

// AdminMonitorPanel is embedded in the combined Monitoring & alerts page.
export function AdminMonitorPanel() {
  const { t, i18n } = useTranslation()
  const [window, setWindow] = useState<HealthWindow>('24h')
  const [expanded, setExpanded] = useState<string | null>(null)
  const monitor = useQuery({
    queryKey: queryKeys.monitorHealth(window),
    queryFn: () => api<SystemMonitor>(`/admin/monitor/health?window=${window}`),
    refetchInterval: 60_000,
    retry: false,
  })
  const system = useQuery({
    queryKey: queryKeys.monitorSystem(window),
    queryFn: () => api<SystemResources>(`/admin/monitor/system?window=${window}`),
    refetchInterval: 60_000,
    retry: false,
  })

  const data = monitor.data
  const modelStatuses = data ? data.channels.flatMap((channel) => channel.models.map((item) => item.health.status)) : []
  const statusCounts = modelStatuses.reduce<Record<HealthStatus, number>>(
    (counts, status) => ({ ...counts, [status]: counts[status] + 1 }),
    { operational: 0, degraded: 0, outage: 0, unknown: 0 },
  )

  const toggle = (key: string) => setExpanded((current) => current === key ? null : key)

  return (
    <div>
      <div className="mb-4 flex justify-end">
        <Select
          className="h-9 w-40 text-sm"
          aria-label={t('Time window')}
          value={window}
          onChange={(event) => setWindow(event.target.value as HealthWindow)}
        >
          {HEALTH_WINDOWS.map((value) => (
            <option key={value} value={value}>{t(HEALTH_WINDOW_LABELS[value])}</option>
          ))}
        </Select>
      </div>

      <SystemResourcesCard
        resources={system.data}
        loading={system.isPending}
        error={system.isError}
        language={i18n.language}
      />

      {monitor.isPending ? (
        <div className="flex justify-center py-16"><Spinner /></div>
      ) : monitor.isError || !data ? (
        <Card>
          <CardBody>
            <p className="text-sm text-danger">{monitor.isError ? errorText(monitor.error) : t('Health data is unavailable right now.')}</p>
          </CardBody>
        </Card>
      ) : (
        <div className="space-y-6">
          <Card>
            <CardHeader
              title={t('Platform health')}
              description={t('Aggregated probe results across every channel in this time window.')}
              actions={
                data.last_measured_at ? (
                  <span className="text-xs text-muted-foreground">
                    {t('Last checked {{time}}', { time: formatDateTime(data.last_measured_at, i18n.language) })}
                  </span>
                ) : undefined
              }
            />
            <CardBody className="space-y-4">
              <div className="flex flex-wrap items-center gap-2">
                <HealthStatusBadge status={data.status} />
                <Badge tone="neutral">{t('{{count}} channels', { count: data.channel_count })}</Badge>
                <Badge tone="neutral">{t('{{count}} models', { count: data.model_count })}</Badge>
                {(Object.keys(HEALTH_STATUS_META) as HealthStatus[]).map((status) =>
                  statusCounts[status] > 0 ? (
                    <Badge key={status} tone={HEALTH_STATUS_META[status].tone}>
                      {t(HEALTH_STATUS_META[status].label)} · {statusCounts[status]}
                    </Badge>
                  ) : null,
                )}
              </div>
              <HealthStatGrid health={data} language={i18n.language} />
              <p className="text-xs text-muted-foreground">
                {t('{{count}} measurements in this window', { count: data.samples })}
              </p>
            </CardBody>
          </Card>

          {data.channels.length === 0 ? (
            <Card>
              <EmptyState
                icon={<Network className="size-6" />}
                title={t('No channels yet')}
                description={t('Add an upstream channel, then choose the catalog models it serves.')}
              />
            </Card>
          ) : (
            <div className="space-y-4">
              {data.channels.map((channel) => {
                const channelKey = `${channel.channel_id}:channel`
                return (
                  <Card key={channel.channel_id}>
                    <CardHeader
                      title={channel.channel_display_name || channel.channel_name}
                      description={`${channel.channel_name} · ${t(channelProviderOption(channel.provider).label)}`}
                      actions={
                        <div className="flex flex-wrap items-center justify-end gap-2">
                          <Badge tone={statusTone(channel.channel_status)}>
                            {t(channel.channel_status === 'active' ? 'Channel enabled' : 'Channel disabled')}
                          </Badge>
                          {channel.probe_enabled ? null : <Badge tone="neutral">{t('Probe disabled')}</Badge>}
                          <HealthStatusBadge status={channel.status} />
                          <Button variant="outline" size="sm" onClick={() => toggle(channelKey)}>
                            <TrendingUp className="size-4" aria-hidden="true" />
                            {t(expanded === channelKey ? 'Hide channel trend' : 'Channel trend')}
                          </Button>
                        </div>
                      }
                    />
                    <CardBody className="space-y-4">
                      {!channel.probe_enabled || channel.channel_status !== 'active' ? (
                        <p className="rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-muted-foreground">
                          {!channel.probe_enabled
                            ? t('Health probes are disabled for this channel. Enable them in channel settings to collect latency and success rate.')
                            : t('Health probes run only for active channels. Enable this channel to resume measurements.')}
                        </p>
                      ) : null}

                      <HealthStatGrid health={channel} language={i18n.language} />
                      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                        <span>{t('{{count}} measurements in this window', { count: channel.samples })}</span>
                        <span>
                          {channel.last_measured_at
                            ? t('Last checked {{time}}', { time: formatDateTime(channel.last_measured_at, i18n.language) })
                            : t('No measurements yet')}
                        </span>
                      </div>

                      {expanded === channelKey ? (
                        <div className="rounded-xl border bg-muted/20 p-3">
                          <div className="mb-2 flex flex-wrap items-center gap-2">
                            <Activity className="size-4 text-muted-foreground" aria-hidden="true" />
                            <h3 className="text-sm font-medium">{t('Channel trend')}</h3>
                          </div>
                          <HealthTrendCharts series={channel.series} window={data.window} language={i18n.language} />
                        </div>
                      ) : null}

                      <HealthModelTable
                        rows={channel.models.map((item) => ({
                          key: `${channel.channel_id}:${item.model_id}`,
                          name: item.name,
                          displayName: item.display_name,
                          health: item.health,
                        }))}
                        language={i18n.language}
                        expandedKey={expanded}
                        onToggle={toggle}
                        renderExpanded={(row) => (
                          <HealthTrendCharts series={row.health.series} window={data.window} language={i18n.language} />
                        )}
                      />
                    </CardBody>
                  </Card>
                )
              })}
            </div>
          )}

          <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Boxes className="size-3.5" aria-hidden="true" />
            {data.channel_interval_minutes === 1
              ? t('Health probes run every minute and do not consume customer balance or quotas.')
              : t('Health probes run every {{count}} minutes and do not consume customer balance or quotas.', { count: data.channel_interval_minutes })}
          </p>
        </div>
      )}
    </div>
  )
}

function SystemResourcesCard(props: { resources?: SystemResources; loading: boolean; error: boolean; language: string }) {
  const { t } = useTranslation()
  const data = props.resources
  const latest = data?.latest
  return (
    <Card className="mb-6">
      <CardHeader
        title={t('System resources')}
        description={t('Disk, database, memory and network usage sampled at the configured interval.')}
        actions={
          latest ? (
            <span className="text-xs text-muted-foreground">
              {t('Last sampled {{time}}', { time: formatDateTime(latest.sampled_at, props.language) })}
            </span>
          ) : undefined
        }
      />
      <CardBody>
        {props.loading ? (
          <div className="flex justify-center py-8"><Spinner /></div>
        ) : props.error ? (
          <p className="text-sm text-danger">{t('System resource data is unavailable right now.')}</p>
        ) : !data || !latest ? (
          <p className="text-sm text-muted-foreground">
            {t('No system metrics yet. The first sample is collected when the service starts.')}
          </p>
        ) : (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <Badge tone="neutral">{latest.containerized ? t('Container') : t('Host')}</Badge>
              <span className="font-mono">{latest.hostname || '—'}</span>
              <span aria-hidden="true">·</span>
              <span>
                {data.interval_minutes === 1
                  ? t('Sampled every minute')
                  : t('Sampled every {{count}} minutes', { count: data.interval_minutes })}
              </span>
            </div>

            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <ResourceTile
                icon={<HardDrive className="size-4" aria-hidden="true" />}
                label={t('Disk usage')}
                value={`${latest.disk.used_percent.toFixed(1)}%`}
                hint={t('{{used}} of {{total}} used', {
                  used: formatBytes(latest.disk.used_bytes),
                  total: formatBytes(latest.disk.total_bytes),
                })}
                percent={latest.disk.used_percent}
              />
              <ResourceTile
                icon={<Database className="size-4" aria-hidden="true" />}
                label={t('Database size')}
                value={formatBytes(latest.database.size_bytes)}
                hint={latest.database.name ? t('Database {{name}}', { name: latest.database.name }) : '—'}
              />
              <ResourceTile
                icon={<MemoryStick className="size-4" aria-hidden="true" />}
                label={t('Memory usage')}
                value={`${latest.memory.used_percent.toFixed(1)}%`}
                hint={t('{{used}} of {{total}} used', {
                  used: formatBytes(latest.memory.used_bytes),
                  total: formatBytes(latest.memory.total_bytes),
                })}
                percent={latest.memory.used_percent}
              />
              <ResourceTile
                icon={<Network className="size-4" aria-hidden="true" />}
                label={t('Network traffic')}
                value={`↓ ${formatRate(latest.network.received_rate_bytes_per_second)}`}
                hint={`↑ ${formatRate(latest.network.sent_rate_bytes_per_second)} · ${t('{{received}} received / {{sent}} sent', {
                  received: formatBytes(latest.network.received_bytes),
                  sent: formatBytes(latest.network.sent_bytes),
                })}`}
              />
            </div>

            {latest.containerized ? (
              <p className="rounded-lg border border-sky-500/30 bg-sky-500/5 px-3 py-2 text-xs text-muted-foreground">
                {t("Containerized deployment: disk reflects the filesystem mounted in the container; memory uses its cgroup limit when one is set, and network reflects its network namespace.")}
              </p>
            ) : null}

            {data.history.length > 1 ? (
              <details className="rounded-xl border bg-muted/20 p-3">
                <summary className="cursor-pointer text-sm font-medium">{t('Recent samples')}</summary>
                <div className="mt-3 overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead className="text-muted-foreground">
                      <tr>
                        <th className="py-1 pr-4 font-medium">{t('Time')}</th>
                        <th className="py-1 pr-4 font-medium">{t('Disk')}</th>
                        <th className="py-1 pr-4 font-medium">{t('Database')}</th>
                        <th className="py-1 pr-4 font-medium">{t('Memory')}</th>
                        <th className="py-1 font-medium">{t('Network')}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y">
                      {data.history.slice(-12).reverse().map((sample: SystemMetricSample) => (
                        <tr key={sample.sampled_at}>
                          <td className="whitespace-nowrap py-2 pr-4 text-muted-foreground">
                            {formatDateTime(sample.sampled_at, props.language)}
                          </td>
                          <td className="py-2 pr-4 tabular-nums">{sample.disk.used_percent.toFixed(1)}%</td>
                          <td className="py-2 pr-4 tabular-nums">{formatBytes(sample.database.size_bytes)}</td>
                          <td className="py-2 pr-4 tabular-nums">{sample.memory.used_percent.toFixed(1)}%</td>
                          <td className="whitespace-nowrap py-2 tabular-nums">
                            ↓ {formatRate(sample.network.received_rate_bytes_per_second)} / ↑ {formatRate(sample.network.sent_rate_bytes_per_second)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </details>
            ) : null}
          </div>
        )}
      </CardBody>
    </Card>
  )
}

function ResourceTile(props: { icon: ReactNode; label: string; value: string; hint: string; percent?: number }) {
  return (
    <div className="rounded-xl border bg-muted/20 p-4">
      <div className="flex items-center gap-2 text-xs font-medium text-muted-foreground">
        {props.icon}
        <span>{props.label}</span>
      </div>
      <div className="mt-2 text-2xl font-semibold tabular-nums">{props.value}</div>
      <div className="mt-1 break-words text-xs text-muted-foreground">{props.hint}</div>
      {props.percent !== undefined ? (
        <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-muted">
          <div
            className="h-full rounded-full bg-primary"
            style={{ width: `${Math.min(100, Math.max(0, props.percent))}%` }}
          />
        </div>
      ) : null}
    </div>
  )
}

function formatRate(value: number | undefined) {
  return `${formatBytes(value)}/s`
}
