import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { usePublicSession } from '@/lib/queries'
import { BrandCopyright } from '@/components/brand'
import { SiteHeader } from '@/components/site-header'

export function PublicShell(props: { children: ReactNode }) {
  const { t } = useTranslation()
  const session = usePublicSession()
  const user = session.data?.authenticated ? session.data.user : undefined

  return (
    <div className="flex min-h-screen flex-col bg-background">
      <SiteHeader user={user} />

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 lg:px-8">{props.children}</main>

      <footer className="border-t px-4 py-6 text-center text-xs text-muted-foreground lg:px-8">
        <BrandCopyright />
        <span className="mx-1.5" aria-hidden="true">·</span>
        {t('Model services for people and organizations.')}
      </footer>
    </div>
  )
}
