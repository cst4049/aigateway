import { ClipboardCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge, Card, CardBody, PageHeader } from '@/components/ui'

function AdminPlaceholderPage(props: {
  title: string
  description: string
  planned?: string[]
}) {
  const { t } = useTranslation()
  return (
    <div>
      <PageHeader title={t(props.title)} description={t(props.description)} />
      <Card>
        <CardBody className="flex flex-col items-center gap-3 py-14 text-center">
          <span className="flex size-12 items-center justify-center rounded-2xl bg-accent text-accent-foreground" aria-hidden="true">
            <ClipboardCheck className="size-6" />
          </span>
          <Badge tone="accent">{t('Coming soon')}</Badge>
          <p className="max-w-md text-sm text-muted-foreground">
            {t('This area is reserved for a later iteration. The navigation and permissions are in place; the feature will be implemented next.')}
          </p>
          {props.planned && props.planned.length > 0 ? (
            <div className="mt-2 w-full max-w-md rounded-xl border bg-muted/30 p-4 text-left">
              <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t('Planned')}</p>
              <ul className="mt-2 space-y-1 text-sm">
                {props.planned.map((item) => (
                  <li key={item} className="flex gap-2">
                    <span className="text-muted-foreground" aria-hidden="true">•</span>
                    <span>{t(item)}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </CardBody>
      </Card>
    </div>
  )
}

export function AdminModelComparisonPage() {
  return (
    <AdminPlaceholderPage
      title="Model comparison"
      description="Compare model quality, latency and cost before choosing a route."
      planned={['Side-by-side quality and latency comparison', 'Cost per thousand tokens', 'Route recommendation from live measurements']}
    />
  )
}

export function AdminMonitorPage() {
  return (
    <AdminPlaceholderPage
      title="System monitoring"
      description="Watch platform health, capacity and upstream availability."
      planned={['Service and database health', 'Request latency and error rates', 'Channel availability and capacity trends']}
    />
  )
}

export function AdminSystemAlertsPage() {
  return (
    <AdminPlaceholderPage
      title="System alerts"
      description="Configure and review alerts for platform and channel health."
      planned={['Alert rules and thresholds', 'Notification channels', 'Open and acknowledged alert history']}
    />
  )
}

export function AdminAnnouncementSettingsPage() {
  return (
    <AdminPlaceholderPage
      title="Announcement settings"
      description="Choose how platform and operations announcements reach users."
      planned={['WeChat notifications', 'Email notifications', 'Delivery rules and announcement templates']}
    />
  )
}

export function AdminOpsSettingsPage() {
  return (
    <AdminPlaceholderPage
      title="System settings"
      description="Operations-level defaults for organizations, recharge and announcements."
      planned={['Operations defaults', 'Recharge and quota rules', 'Announcement delivery defaults']}
    />
  )
}
