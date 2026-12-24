import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bell, ChevronDown, LogOut, Mail, Route as RouteIcon, UserRound, Wallet } from 'lucide-react'
import { api } from '@/lib/api'
import { alertUnreadQuery, queryKeys } from '@/lib/queries'
import type { BYOKView, User } from '@/lib/types'
import { cn, initials } from '@/lib/utils'
import { isStaffRole, platformRoleLabel, platformRoleTone } from '@/lib/roles'
import { notifyError } from '@/lib/notify'
import { Badge } from '@/components/ui'

interface AccountMenuProps {
  user: User
  logoutTo?: '/login' | '/'
}

export function AccountMenu(props: AccountMenuProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  const user = props.user
  const unread = useQuery(alertUnreadQuery)
  const unreadCount = unread.data?.count ?? 0
  // BYOK lives in the account menu, not the sidebar. The link is offered only
  // while the operations-side byok_enabled setting is on.
  const byok = useQuery({
    queryKey: queryKeys.byok,
    queryFn: () => api<BYOKView>('/me/byok'),
    enabled: !isStaffRole(props.user.role),
  })
  const byokEnabled = byok.data?.platform_enabled === true

  useEffect(() => {
    if (!open) return
    function handlePointerDown(event: PointerEvent) {
      if (ref.current && !ref.current.contains(event.target as Node)) {
        setOpen(false)
      }
    }
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [open])

  const logout = useMutation({
    mutationFn: () => api<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
    onSuccess: () => {
      queryClient.clear()
      void navigate({ to: props.logoutTo ?? '/login' })
    },
    onError: (error) => notifyError(error),
  })

  return (
    <div className="relative" ref={ref}>
      <button
        type="button"
        className="flex items-center gap-2 rounded-full border bg-card p-1 pr-2 text-left transition-colors hover:bg-muted"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={
          open
            ? t('Close account menu')
            : unreadCount > 0
              ? t('Open account menu, {{count}} unread', { count: unreadCount })
              : t('Open account menu')
        }
        onClick={() => setOpen((value) => !value)}
      >
        <span className="relative flex size-8 shrink-0 items-center justify-center rounded-full bg-indigo-500/15 text-xs font-semibold text-indigo-600 dark:text-indigo-300">
          {initials(user.display_name)}
          {unreadCount > 0 ? (
            <span
              aria-hidden="true"
              className="absolute -right-1 -top-1 flex min-w-4 items-center justify-center rounded-full bg-danger px-1 text-[10px] font-semibold leading-4 text-danger-foreground"
            >
              {unreadCount > 99 ? '99+' : unreadCount}
            </span>
          ) : null}
        </span>
        <span className="hidden min-w-0 sm:block">
          <span className="block max-w-40 truncate text-sm font-medium">{user.display_name}</span>
          <span className="block max-w-40 truncate text-[11px] text-muted-foreground">@{user.username}</span>
        </span>
        <ChevronDown className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-180')} aria-hidden="true" />
      </button>

      {open ? (
        <div
          role="menu"
          aria-label={t('Account')}
          className="absolute right-0 z-30 mt-2 w-72 overflow-hidden rounded-xl border bg-popover text-popover-foreground shadow-xl"
        >
          <div className="border-b p-4">
            <div className="flex items-center gap-3">
              <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-indigo-500/15 text-sm font-semibold text-indigo-600 dark:text-indigo-300">
                {initials(user.display_name)}
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-semibold">{user.display_name}</p>
                <p className="truncate text-xs text-muted-foreground">@{user.username}</p>
              </div>
              <Badge tone={platformRoleTone(user.role)}>
                {t(platformRoleLabel(user.role))}
              </Badge>
            </div>
            {user.email ? (
              <p className="mt-2 flex items-center gap-1.5 truncate text-xs text-muted-foreground">
                <Mail className="size-3.5 shrink-0" aria-hidden="true" />
                {user.email}
              </p>
            ) : null}
          </div>

          <div className="space-y-1 p-2">
            <Link
              to="/profile"
              role="menuitem"
              className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors hover:bg-muted"
            >
              <UserRound className="size-4 text-muted-foreground" aria-hidden="true" />
              <span className="flex-1">{t('Personal center')}</span>
            </Link>
            {isStaffRole(props.user.role) ? null : (
              <>
                {byokEnabled ? (
                  <Link
                    to="/personal/byok"
                    role="menuitem"
                    className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors hover:bg-muted"
                  >
                    <RouteIcon className="size-4 text-muted-foreground" aria-hidden="true" />
                    <span className="flex-1">{t('BYOK')}</span>
                  </Link>
                ) : null}
                <Link
                  to="/personal/wallet"
                  role="menuitem"
                  className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors hover:bg-muted"
                >
                  <Wallet className="size-4 text-muted-foreground" aria-hidden="true" />
                  <span className="flex-1">{t('Wallet')}</span>
                </Link>
              </>
            )}
            <Link
              to="/notifications"
              role="menuitem"
              className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors hover:bg-muted"
            >
              <Bell className="size-4 text-muted-foreground" aria-hidden="true" />
              <span className="flex-1">{t('Notifications')}</span>
              {unreadCount > 0 ? (
                <span className="flex min-w-4 items-center justify-center rounded-full bg-danger px-1 text-[10px] font-semibold leading-4 text-danger-foreground">
                  {unreadCount > 99 ? '99+' : unreadCount}
                </span>
              ) : null}
            </Link>
          </div>

          <div className="border-t p-2">
            <button
              type="button"
              role="menuitem"
              disabled={logout.isPending}
              onClick={() => logout.mutate()}
              className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-sm text-danger transition-colors hover:bg-danger/10 disabled:pointer-events-none disabled:opacity-50"
            >
              <LogOut className="size-4" aria-hidden="true" />
              {t('Sign out')}
            </button>
          </div>
        </div>
      ) : null}
    </div>
  )
}
