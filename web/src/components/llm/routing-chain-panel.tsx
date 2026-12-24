import { useTranslation } from 'react-i18next'
import type { RoutingAttempt } from '@/lib/types'
import { Badge } from '@/components/ui'

function attemptStatusTone(status: RoutingAttempt['status']) {
  if (status === 'success') return 'success' as const
  if (status === 'rate_limited') return 'warning' as const
  return 'danger' as const
}

// RoutingChainPanel shows the per-attempt routing chain: BYOK relays tried in
// order, each fallback/retry, and the platform leg that finally served the
// call. The chain is fetched separately when the detail view opens.
export function RoutingChainPanel(props: { attempts: RoutingAttempt[] }) {
  const { t } = useTranslation()
  return (
    <section>
      <h3 className="mb-2 text-sm font-semibold">{t('Routing chain')}</h3>
      <ol className="space-y-2">
        {props.attempts.map((attempt, index) => (
          <li key={`${attempt.stage}-${attempt.name}-${index}`} className="rounded-lg border bg-muted/30 p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono text-muted-foreground">{index + 1}.</span>
              <Badge tone={attempt.stage === 'platform' ? 'neutral' : 'accent'}>
                {attempt.stage === 'platform' ? t('Platform fallback') : t('Custom relay')}
              </Badge>
              <span className="font-medium">{attempt.name || '—'}</span>
              {attempt.provider ? <span className="text-muted-foreground">{attempt.provider}</span> : null}
              {index > 0 ? (
                <span className="text-muted-foreground">
                  {attempt.status === 'rate_limited' ? t('Retried after rate limit') : t('Fallback retry')}
                </span>
              ) : null}
              <Badge tone={attemptStatusTone(attempt.status)}>
                {attempt.status === 'success'
                  ? t('Success')
                  : attempt.status === 'rate_limited'
                    ? t('Rate limited')
                    : t('Failed')}
              </Badge>
              {attempt.latency_millis !== undefined ? (
                <span className="tabular-nums text-muted-foreground">{t('{{count}} ms', { count: attempt.latency_millis })}</span>
              ) : null}
            </div>
            {attempt.error_code ? (
              <p className="mt-1 break-all font-mono text-danger">{attempt.error_code}</p>
            ) : null}
          </li>
        ))}
      </ol>
    </section>
  )
}
