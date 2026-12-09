import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { BadgeCheck, Bell, KeyRound, ShieldCheck, UserPlus } from 'lucide-react'
import { Card, CardBody, CardHeader, Badge, PageHeader } from '@/components/ui'
import { cn } from '@/lib/utils'

type SettingsTab = 'login' | 'password' | 'registration' | 'notifications' | 'license'

const settingsTabs: { value: SettingsTab; label: string; icon: ReactNode }[] = [
  { value: 'login', label: 'Login security', icon: <ShieldCheck className="size-4" /> },
  { value: 'password', label: 'Password policy', icon: <KeyRound className="size-4" /> },
  { value: 'registration', label: 'Registration', icon: <UserPlus className="size-4" /> },
  { value: 'notifications', label: 'Notifications', icon: <Bell className="size-4" /> },
  { value: 'license', label: 'License management', icon: <BadgeCheck className="size-4" /> },
]

const settingsPlaceholders: Record<SettingsTab, {
  title: string
  description: string
  planned: string[]
}> = {
  login: {
    title: 'Login security',
    description: 'Session, multi-factor authentication and sign-in restrictions.',
    planned: ['Session lifetime and idle timeout', 'Two-factor authentication', 'Trusted sign-in policies'],
  },
  password: {
    title: 'Password policy',
    description: 'Password strength, rotation and reuse rules.',
    planned: ['Minimum length and complexity', 'Password reuse limits', 'Forced reset policy'],
  },
  registration: {
    title: 'Registration',
    description: 'Self-registration, invitation and new-account defaults.',
    planned: ['Open or invite-only registration', 'Email verification', 'Default role and quota'],
  },
  notifications: {
    title: 'Notifications',
    description: 'WeChat and email delivery for platform announcements.',
    planned: ['WeChat notifications', 'Email notifications', 'Delivery templates'],
  },
  license: {
    title: 'License management',
    description: 'Platform license and entitlement details.',
    planned: ['License status', 'Seat and usage limits', 'Renewal information'],
  },
}

export function AdminSettingsPage() {
  const { t } = useTranslation()
  const [tab, setTab] = useState<SettingsTab>('login')

  return (
    <div>
      <PageHeader
        title={t('System settings')}
        description={t('Platform security, registration, notifications and license settings.')}
      />

      <div className="mb-6 flex gap-1 overflow-x-auto border-b" role="tablist" aria-label={t('System settings')}>
        {settingsTabs.map((item) => (
          <button
            key={item.value}
            type="button"
            role="tab"
            id={`settings-tab-${item.value}`}
            aria-selected={tab === item.value}
            aria-controls={`settings-panel-${item.value}`}
            onClick={() => setTab(item.value)}
            className={cn(
              '-mb-px inline-flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2 text-sm transition-colors',
              tab === item.value ? 'border-primary font-medium text-primary' : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            <span aria-hidden="true">{item.icon}</span>
            {t(item.label)}
          </button>
        ))}
      </div>

      <div role="tabpanel" id={`settings-panel-${tab}`} aria-labelledby={`settings-tab-${tab}`}>
        <SettingsPlaceholder {...settingsPlaceholders[tab]} />
      </div>
    </div>
  )
}

function SettingsPlaceholder(props: { title: string; description: string; planned: string[] }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader
        title={t(props.title)}
        description={t(props.description)}
        actions={<Badge tone="accent">{t('Coming soon')}</Badge>}
      />
      <CardBody className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('This tab is reserved for a later iteration. The page layout and permission entry are in place; the settings will be implemented next.')}
        </p>
        <div className="rounded-xl border bg-muted/30 p-4">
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
      </CardBody>
    </Card>
  )
}
