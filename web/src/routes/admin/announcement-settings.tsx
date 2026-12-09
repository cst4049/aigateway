import { useTranslation } from 'react-i18next'
import { NotificationSettingsPanel } from '@/components/notification-settings'
import { PageHeader } from '@/components/ui'

export function AdminAnnouncementSettingsPage() {
  const { t } = useTranslation()
  return (
    <div>
      <PageHeader
        title={t('Announcement settings')}
        description={t('Choose how platform and operations announcements reach users, and verify each channel before relying on it.')}
      />
      <NotificationSettingsPanel compact />
    </div>
  )
}
