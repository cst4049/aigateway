import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LayoutDashboard } from 'lucide-react'
import { usePublicSession } from '@/lib/queries'
import { AccountMenu } from '@/components/account-menu'
import { BrandCopyright, BrandLogo } from '@/components/brand'
import { HeaderControls } from '@/components/header-controls'
import { Button } from '@/components/ui'

export function PublicShell(props: { children: ReactNode }) {
  const { t } = useTranslation()
  const session = usePublicSession()
  const current = session.data

  return (
    <div className="flex min-h-screen flex-col bg-background">
      <header className="sticky top-0 z-20 border-b bg-background/85 backdrop-blur">
        <div className="mx-auto flex h-16 w-full max-w-6xl items-center gap-3 px-4 lg:px-8">
          <Link to="/" className="flex shrink-0 items-center gap-2.5">
            <BrandLogo
              boxClassName="bg-indigo-500/15 text-indigo-600 dark:text-indigo-300"
              nameClassName="hidden sm:inline"
            />
          </Link>

          <nav className="ml-4 hidden items-center gap-1 sm:flex" aria-label={t('Navigation')}>
            <Link
              to="/"
              activeOptions={{ exact: true }}
              className="rounded-lg px-3 py-2 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              activeProps={{ className: 'rounded-lg bg-accent px-3 py-2 text-sm font-medium text-accent-foreground' }}
            >
              {t('Model plaza')}
            </Link>
            <Link
              to="/compare"
              className="rounded-lg px-3 py-2 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              activeProps={{ className: 'rounded-lg bg-accent px-3 py-2 text-sm font-medium text-accent-foreground' }}
            >
              {t('Model comparison')}
            </Link>
          </nav>

          <div className="min-w-0 flex-1" />

          <HeaderControls />

          {current?.authenticated && current.user ? (
            <div className="flex items-center gap-2">
              <Button variant="outline" size="sm" asChild>
                <Link to="/dashboard">
                  <LayoutDashboard className="size-4" aria-hidden="true" />
                  <span className="hidden sm:inline">{t('Console')}</span>
                </Link>
              </Button>
              <AccountMenu
                user={current.user}
                memberships={current.memberships}
                consoleTo="/dashboard"
                logoutTo="/"
              />
            </div>
          ) : session.isPending ? (
            <span className="h-9 w-40 animate-pulse rounded-full bg-muted" aria-hidden="true" />
          ) : (
            <div className="flex items-center gap-2">
              <Button variant="ghost" size="sm" asChild>
                <Link to="/login">{t('Sign in')}</Link>
              </Button>
              <Button size="sm" asChild>
                <Link to="/register">{t('Create an account')}</Link>
              </Button>
            </div>
          )}
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 lg:px-8">{props.children}</main>

      <footer className="border-t px-4 py-6 text-center text-xs text-muted-foreground lg:px-8">
        <BrandCopyright />
        <span className="mx-1.5" aria-hidden="true">·</span>
        {t('Model services for people and organizations.')}
      </footer>
    </div>
  )
}
