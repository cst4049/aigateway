import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Building2, ChevronDown, ChevronRight, LayoutDashboard, LogOut, Mail, UserRound } from 'lucide-react'
import { api } from '@/lib/api'
import type { Membership, User } from '@/lib/types'
import { capitalize, cn, initials } from '@/lib/utils'
import { isStaffRole, platformRoleLabel, platformRoleTone } from '@/lib/roles'
import { notifyError } from '@/lib/notify'
import { Badge } from '@/components/ui'

interface AccountMenuProps {
  user: User
  memberships: Membership[]
  currentOrgId?: number
  consoleTo?: '/dashboard'
  logoutTo?: '/login' | '/'
}

export function AccountMenu(props: AccountMenuProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  const user = props.user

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
        aria-label={open ? t('Close account menu') : t('Open account menu')}
        onClick={() => setOpen((value) => !value)}
      >
        <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-indigo-500/15 text-xs font-semibold text-indigo-600 dark:text-indigo-300">
          {initials(user.display_name)}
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
            <Link
              to="/profile"
              role="menuitem"
              className="mt-3 flex items-center gap-2 rounded-lg border px-3 py-2 text-sm transition-colors hover:bg-muted"
            >
              <UserRound className="size-4 text-muted-foreground" aria-hidden="true" />
              <span className="flex-1">{t('Personal information')}</span>
              <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
            </Link>
          </div>

          {isStaffRole(props.user.role) ? null : (
            <div className="border-b p-2">
              <p className="px-2 py-1 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground">{t('My organizations')}</p>
              {props.memberships.length === 0 ? (
                <p className="px-2 py-1.5 text-xs text-muted-foreground">
                  {t('No organizations yet. Join one with an invite code or apply to create one.')}
                </p>
              ) : (
                props.memberships.map((membership) => (
                  <Link
                    key={membership.organization_id}
                    to="/orgs/$orgId"
                    params={{ orgId: String(membership.organization_id) }}
                    role="menuitem"
                    aria-current={membership.organization_id === props.currentOrgId ? 'page' : undefined}
                    className={cn(
                      'flex items-center gap-2 rounded-lg px-2 py-2 text-sm transition-colors hover:bg-muted',
                      membership.organization_id === props.currentOrgId && 'bg-muted',
                    )}
                  >
                    <Building2 className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{membership.name}</span>
                    <Badge tone={membership.role === 'owner' ? 'success' : membership.role === 'admin' ? 'accent' : 'neutral'}>
                      {t(capitalize(membership.role))}
                    </Badge>
                  </Link>
                ))
              )}
              <Link
                to="/organizations"
                role="menuitem"
                className="mt-1 flex items-center gap-2 rounded-lg px-2 py-2 text-sm text-primary transition-colors hover:bg-muted"
              >
                <span className="flex-1">{t('View all organizations')}</span>
                <ChevronRight className="size-4" aria-hidden="true" />
              </Link>
            </div>
          )}
          <div className="p-2">
            {props.consoleTo ? (
              <Link
                to={props.consoleTo}
                role="menuitem"
                className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors hover:bg-muted"
              >
                <LayoutDashboard className="size-4 text-muted-foreground" aria-hidden="true" />
                <span className="flex-1">{t('Console')}</span>
                <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
              </Link>
            ) : null}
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
