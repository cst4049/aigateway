import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Languages, Moon, Sun } from 'lucide-react'
import { applyTheme, initialTheme, type Theme } from '@/lib/theme'
import { setLanguage } from '@/i18n'
import { Button } from '@/components/ui'

export function HeaderControls() {
  const { t, i18n } = useTranslation()
  const [theme, setTheme] = useState<Theme>(() => initialTheme())

  function toggleTheme() {
    const next = theme === 'dark' ? 'light' : 'dark'
    setTheme(next)
    applyTheme(next)
  }

  function toggleLanguage() {
    setLanguage(i18n.language.startsWith('zh') ? 'en' : 'zh')
  }

  return (
    <>
      <Button variant="ghost" size="sm" onClick={toggleLanguage} aria-label={t('Language')} title={t('Language')}>
        <Languages className="size-4" aria-hidden="true" />
        <span className="hidden sm:inline">{i18n.language.startsWith('zh') ? '中文' : 'EN'}</span>
      </Button>
      <Button variant="ghost" size="sm" onClick={toggleTheme} aria-label={t('Theme')} title={t('Theme')}>
        {theme === 'dark' ? <Sun className="size-4" aria-hidden="true" /> : <Moon className="size-4" aria-hidden="true" />}
      </Button>
    </>
  )
}
