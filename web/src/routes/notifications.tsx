import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Bell, Megaphone, type LucideIcon } from 'lucide-react'
import { useSession } from '@/lib/queries'
import { MenuKeys } from '@/lib/menus'
import { isStaffRole } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { PageHeader } from '@/components/ui'
import { AlertsPage } from './alerts'
import { SystemAnnouncementsPage } from './system-announcements'

type NotificationTab = 'personal' | 'announcements'

// NotificationsPage combines the caller's personal alerts and the platform
// announcements into one tabbed page opened from the account menu.
export function NotificationsPage(props: { initialTab?: NotificationTab }) {
  const { t } = useTranslation()
  const session = useSession()
  const [tab, setTab] = useState<NotificationTab>(props.initialTab ?? 'personal')
  const canViewPersonal = session.data
    ? !isStaffRole(session.data.user.role) &&
      (session.data.menu_permissions ?? []).includes(MenuKeys.personalAlerts)
    : false
  const tabs: { id: NotificationTab; label: string; icon: LucideIcon }[] = [
    ...(canViewPersonal ? [{ id: 'personal' as const, label: 'Personal notifications', icon: Bell }] : []),
    { id: 'announcements' as const, label: 'System announcements', icon: Megaphone },
  ]
  const activeTab = tabs.some((item) => item.id === tab) ? tab : (tabs[0]?.id ?? 'announcements')

  return (
    <div>
      <PageHeader
        title={t('Notifications')}
        description={t('Personal notifications and platform announcements in one place.')}
      />
      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('Notifications')}>
        {tabs.map((item) => (
          <button
            key={item.id}
            id={`notifications-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={activeTab === item.id}
            aria-controls={`notifications-panel-${item.id}`}
            onClick={() => setTab(item.id)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              activeTab === item.id ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <item.icon className="size-4" aria-hidden="true" />
            {t(item.label)}
          </button>
        ))}
      </div>
      <div
        role="tabpanel"
        id={`notifications-panel-${activeTab}`}
        aria-labelledby={tabs.length > 1 ? `notifications-tab-${activeTab}` : undefined}
      >
        {activeTab === 'personal' ? <AlertsPage embedded /> : <SystemAnnouncementsPage embedded />}
      </div>
    </div>
  )
}
