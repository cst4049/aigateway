import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { usePublicSession } from '@/lib/queries'
import { AccountMenu } from '@/components/account-menu'
import { BrandCopyright } from '@/components/brand'
import { AppTopBar } from '@/components/top-bar'
import { Button } from '@/components/ui'

export function PublicShell(props: { children: ReactNode }) {
  const { t } = useTranslation()
  const session = usePublicSession()
  const current = session.data

  return (
    <div className="flex min-h-screen flex-col bg-background">
      <AppTopBar
        account={
          current?.authenticated && current.user ? (
            <AccountMenu
              user={current.user}
              memberships={current.memberships}
              consoleTo="/dashboard"
              logoutTo="/"
            />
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
          )
        }
      />

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 lg:px-8">{props.children}</main>

      <footer className="border-t px-4 py-6 text-center text-xs text-muted-foreground lg:px-8">
        <BrandCopyright />
        <span className="mx-1.5" aria-hidden="true">·</span>
        {t('Model services for people and organizations.')}
      </footer>
    </div>
  )
}
