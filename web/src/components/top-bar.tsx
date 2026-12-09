import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BrandLogo } from '@/components/brand'
import { HeaderControls } from '@/components/header-controls'
import { TopNavigation } from '@/components/top-nav'
import { cn } from '@/lib/utils'

// AppTopBar is the single top bar used by the public site and the console.
// Both shells render the same brand, navigation, language, theme and account
// controls in the same order, so the header does not shift between pages. The
// leading and actions slots hold console-only controls (menu toggle, balance,
// recharge and alerts) without changing the shared layout.
export function AppTopBar(props: {
  leading?: ReactNode
  actions?: ReactNode
  account: ReactNode
  navClassName?: string
}) {
  const { t } = useTranslation()
  return (
    <header className="sticky top-0 z-20 flex h-16 items-center gap-2 border-b bg-background/85 px-4 backdrop-blur lg:px-8">
      {props.leading}
      <Link to="/" aria-label={t('Home')} title={t('Home')} className="flex shrink-0 items-center gap-2.5">
        <BrandLogo
          boxClassName="bg-indigo-500/15 text-indigo-600 dark:text-indigo-300"
          nameClassName="hidden sm:inline"
        />
      </Link>

      <div className="min-w-0 flex-1" />

      <TopNavigation className={cn('hidden lg:flex', props.navClassName)} />

      {props.actions}

      <HeaderControls />

      {props.account}
    </header>
  )
}
