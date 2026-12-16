import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellRing, Lock, Monitor } from 'lucide-react'
import { useSession } from '@/lib/queries'
import { MenuKeys } from '@/lib/menus'
import { Card, CardBody, PageHeader } from '@/components/ui'
import { cn } from '@/lib/utils'
import { AdminMonitorPanel } from './monitor'
import { AdminSystemAlertsPanel } from './system-alerts'

type MonitoringTab = 'monitor' | 'alerts'

export function AdminMonitoringPage(props: { initialTab?: MonitoringTab }) {
  const { t } = useTranslation()
  const session = useSession()
  const [tab, setTab] = useState<MonitoringTab>(props.initialTab ?? 'monitor')
  const permissions = session.data?.menu_permissions ?? []
  const canMonitor = permissions.includes(MenuKeys.adminMonitor)
  const canAlerts = permissions.includes(MenuKeys.adminSystemAlerts)

  const tabs: { id: MonitoringTab; label: string; icon: typeof Monitor; allowed: boolean }[] = [
    { id: 'monitor', label: t('System monitoring'), icon: Monitor, allowed: canMonitor },
    { id: 'alerts', label: t('System alerts'), icon: BellRing, allowed: canAlerts },
  ]

  return (
    <div>
      <PageHeader
        title={t('Monitoring & alerts')}
        description={t('System resource and channel health monitoring together with threshold alerts.')}
      />

      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Monitoring & alerts')}>
        {tabs.map((item) => (
          <button
            key={item.id}
            id={`monitoring-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={tab === item.id}
            aria-controls={`monitoring-panel-${item.id}`}
            onClick={() => setTab(item.id)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              tab === item.id ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <item.icon className="size-4" aria-hidden="true" />
            {item.label}
          </button>
        ))}
      </div>

      <div role="tabpanel" id={`monitoring-panel-${tab}`} aria-labelledby={`monitoring-tab-${tab}`}>
        {tab === 'monitor' ? (
          canMonitor ? (
            <AdminMonitorPanel />
          ) : (
            <PermissionNotice message={t('You do not have permission to view system monitoring.')} />
          )
        ) : null}
        {tab === 'alerts' ? (
          canAlerts ? (
            <AdminSystemAlertsPanel />
          ) : (
            <PermissionNotice message={t('You do not have permission to view system alerts.')} />
          )
        ) : null}
      </div>
    </div>
  )
}

function PermissionNotice(props: { message: string }) {
  return (
    <Card>
      <CardBody className="flex items-center gap-3 py-8 text-sm text-muted-foreground">
        <Lock className="size-4 shrink-0" aria-hidden="true" />
        <span>{props.message}</span>
      </CardBody>
    </Card>
  )
}
