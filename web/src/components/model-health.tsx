import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Activity } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys } from '@/lib/queries'
import { errorText } from '@/i18n'
import { formatDateTime } from '@/lib/format'
import type { HealthWindow, ModelHealth } from '@/lib/types'
import { Card, CardBody, CardHeader, Select, Spinner } from '@/components/ui'
import {
  HEALTH_WINDOWS,
  HEALTH_WINDOW_LABELS,
  HealthStatGrid,
  HealthStatusBadge,
  HealthTrendCharts,
} from '@/components/llm/health-view'

export function ModelHealthPanel(props: { modelId: number }) {
  const { t, i18n } = useTranslation()
  const [window, setWindow] = useState<HealthWindow>('24h')
  const health = useQuery({
    queryKey: queryKeys.modelHealth(props.modelId, window),
    queryFn: () => api<ModelHealth>(`/public/models/${props.modelId}/health?window=${window}`),
    refetchInterval: 60_000,
    retry: false,
  })

  return (
    <Card>
      <CardHeader
        title={t('Health and latency')}
        description={t('Checks run every minute and do not use your trial quota.')}
        actions={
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
        }
      />
      <CardBody className="space-y-5">
        {health.isPending ? (
          <div className="flex justify-center py-10"><Spinner /></div>
        ) : health.isError || !health.data ? (
          <p className="text-sm text-danger">{health.isError ? errorText(health.error) : t('Health data is unavailable right now.')}</p>
        ) : (
          <HealthBody health={health.data} language={i18n.language} />
        )}
      </CardBody>
    </Card>
  )
}

function HealthBody(props: { health: ModelHealth; language: string | undefined }) {
  const { t, i18n } = useTranslation()
  const { health } = props

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <HealthStatusBadge status={health.status} />
        <p className="text-xs text-muted-foreground">
          {health.last_measured_at
            ? t('Last checked {{time}}', { time: formatDateTime(health.last_measured_at, i18n.language) })
            : t('No measurements yet')}
        </p>
      </div>

      {health.samples === 0 ? (
        <div className="flex flex-col items-center gap-1.5 rounded-xl border border-dashed px-4 py-10 text-center">
          <Activity className="size-5 text-muted-foreground" aria-hidden="true" />
          <p className="text-sm font-medium">{t('No measurements yet')}</p>
          <p className="max-w-sm text-xs text-muted-foreground">{t('Health checks run every minute. Check back shortly.')}</p>
        </div>
      ) : (
        <>
          <HealthStatGrid health={health} language={props.language} />

          {health.series.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('No measurements yet')}</p>
          ) : (
            <>
              <HealthTrendCharts series={health.series} window={health.window} language={props.language} />
              <p className="text-[11px] text-muted-foreground">
                {t('{{count}} measurements in this window', { count: health.samples })}
              </p>
            </>
          )}
        </>
      )}
    </>
  )
}
