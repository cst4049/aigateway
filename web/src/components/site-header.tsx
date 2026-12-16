import type { ReactNode } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bell } from 'lucide-react'
import { api } from '@/lib/api'
import { queryKeys, usePublicSession } from '@/lib/queries'
import { isStaffRole } from '@/lib/roles'
import type { User } from '@/lib/types'
import { AccountMenu } from '@/components/account-menu'
import { AnnouncementTicker } from '@/components/announcement-ticker'
import { AppTopBar } from '@/components/top-bar'
import { Button } from '@/components/ui'

// SiteHeader is the single header shared by the public site and the console.
// Both shells render it with the same slots in the same order, so moving
// between the home page and the console keeps the navigation and the account
// control in the same place instead of re-laying the header out.
export function SiteHeader(props: { user?: User; leading?: ReactNode }) {
  const user = props.user
  return (
    <>
      {user ? <AnnouncementTicker userID={user.id} /> : null}
      <AppTopBar
        leading={props.leading}
        actions={user && !isStaffRole(user.role) ? <AlertBell /> : null}
        account={user ? <AccountMenu user={user} /> : <PublicAccountControl />}
      />
    </>
  )
}

// PublicAccountControl is the account slot for pages outside the console. It
// shows the signed-in account menu, a placeholder while the session loads, or
// the sign-in and registration actions.
export function PublicAccountControl() {
  const { t } = useTranslation()
  const session = usePublicSession()
  const current = session.data
  if (current?.authenticated && current.user) {
    return <AccountMenu user={current.user} />
  }
  if (session.isPending) {
    return <span className="h-9 w-40 animate-pulse rounded-full bg-muted" aria-hidden="true" />
  }
  return (
    <div className="flex items-center gap-2">
      <Button variant="ghost" size="sm" asChild>
        <Link to="/login">{t('Sign in')}</Link>
      </Button>
      <Button size="sm" asChild>
        <Link to="/register">{t('Create an account')}</Link>
      </Button>
    </div>
  )
}

function AlertBell() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const unread = useQuery({
    queryKey: queryKeys.alertUnread,
    queryFn: () => api<{ count: number }>('/me/alerts/unread-count'),
    staleTime: 30_000,
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  })
  const count = unread.data?.count ?? 0
  return (
    <Button
      variant="ghost"
      size="sm"
      className="relative px-2"
      aria-label={count > 0 ? t('Alerts, {{count}} unread', { count }) : t('Alerts')}
      title={t('Alerts')}
      onClick={() => void navigate({ to: '/notifications' })}
    >
      <Bell className="size-4" aria-hidden="true" />
      {count > 0 ? (
        <span className="absolute -right-0.5 -top-0.5 flex min-w-4 items-center justify-center rounded-full bg-danger px-1 text-[10px] font-semibold leading-4 text-danger-foreground">
          {count > 99 ? '99+' : count}
        </span>
      ) : null}
    </Button>
  )
}
