import { useTranslation } from 'react-i18next'
import { TokenTrafficControl } from '@/components/llm/token-traffic'

// PersonalTrafficPage is the unified entry for personal traffic rules. A rule
// limits one of the caller's API keys; keys without a rule inherit the personal
// default. Organization keys are controlled inside the organization's member
// view.
export function PersonalTrafficPage() {
  const { t } = useTranslation()
  return (
    <TokenTrafficControl
      apiBase="/me"
      context="personal"
      tokensPath="/personal/tokens"
      title={t('Traffic control')}
      description={t('Set request and token limits for your personal API keys. Keys without a rule inherit the personal default.')}
    />
  )
}
