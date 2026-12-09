import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Building2 } from 'lucide-react'
import { useBranding } from '@/lib/queries'
import type { Branding } from '@/lib/types'
import { cn } from '@/lib/utils'

// brandName picks the administrator-configured name for the active language and
// falls back to the other language before the built-in project name.
export function brandName(branding: Branding | undefined, language: string | undefined, fallback: string) {
  if (language === 'zh') {
    return branding?.platform_name_zh.trim() || branding?.platform_name_en.trim() || fallback
  }
  return branding?.platform_name_en.trim() || branding?.platform_name_zh.trim() || fallback
}

export function useBrandName() {
  const { t, i18n } = useTranslation()
  const branding = useBranding()
  return brandName(branding.data, i18n.resolvedLanguage ?? i18n.language, t('Org Portal'))
}

export function BrandIcon(props: { boxClassName?: string; glyphClassName?: string }) {
  const branding = useBranding()
  const [failed, setFailed] = useState(false)
  const logo = branding.data?.logo_url.trim() ?? ''
  useEffect(() => {
    setFailed(false)
  }, [logo])
  return (
    <span className={cn('flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-xl', props.boxClassName)}>
      {logo && !failed ? (
        <img src={logo} alt="" className="size-full object-cover" onError={() => setFailed(true)} />
      ) : (
        <Building2 className={cn('size-5', props.glyphClassName)} aria-hidden="true" />
      )}
    </span>
  )
}

export function BrandLogo(props: {
  className?: string
  boxClassName?: string
  glyphClassName?: string
  nameClassName?: string
  showName?: boolean
}) {
  const name = useBrandName()
  return (
    <span className={cn('flex items-center gap-2.5', props.className)}>
      <BrandIcon boxClassName={props.boxClassName} glyphClassName={props.glyphClassName} />
      {props.showName === false ? null : (
        <span className={cn('text-sm font-semibold tracking-wide', props.nameClassName)}>{name}</span>
      )}
    </span>
  )
}

// BrandCopyright renders the administrator text with {year} and {name}
// placeholders, or a sensible default when it is left empty.
export function BrandCopyright(props: { className?: string }) {
  const { t, i18n } = useTranslation()
  const branding = useBranding()
  const name = brandName(branding.data, i18n.resolvedLanguage ?? i18n.language, t('Org Portal'))
  const year = String(new Date().getFullYear())
  const configured = branding.data?.copyright.trim()
  const text = configured
    ? configured.split('{year}').join(year).split('{name}').join(name)
    : `© ${year} ${name}`
  return <span className={props.className}>{text}</span>
}

export function BrandDocumentTitle() {
  const name = useBrandName()
  useEffect(() => {
    document.title = name
  }, [name])
  return null
}
