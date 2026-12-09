import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

// TopNavigation is the shared public navigation. The public shell and the
// console header both render it, so the top-level destinations stay identical
// wherever a visitor or member is in the product.
export function TopNavigation(props: { className?: string }) {
  const { t } = useTranslation()
  return (
    <nav className={cn('flex items-center gap-0.5', props.className)} aria-label={t('Navigation')}>
      <TopNavLink to="/" exact>
        {t('Home')}
      </TopNavLink>
      <TopNavLink to="/dashboard">{t('Console')}</TopNavLink>
      <TopNavLink to="/models">{t('Model plaza')}</TopNavLink>
      <TopNavLink to="/compare">{t('Model comparison')}</TopNavLink>
      <TopNavLink to="/docs">{t('Docs')}</TopNavLink>
    </nav>
  )
}

function TopNavLink(props: {
  to: '/' | '/dashboard' | '/models' | '/compare' | '/docs'
  exact?: boolean
  children: ReactNode
}) {
  return (
    <Link
      to={props.to}
      activeOptions={{ exact: props.exact }}
      className="inline-flex h-8 items-center whitespace-nowrap rounded-lg px-3 text-sm text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
      activeProps={{ className: 'inline-flex h-8 items-center whitespace-nowrap rounded-lg px-3 text-sm font-medium text-foreground' }}
    >
      {props.children}
    </Link>
  )
}
