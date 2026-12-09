import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import en from './locales/en.json'
import zh from './locales/zh.json'
import { ApiError } from '@/lib/api'

const STORAGE_KEY = 'org-portal-language'
const stored = typeof window === 'undefined' ? null : window.localStorage.getItem(STORAGE_KEY)
const initialLanguage = stored === 'en' || stored === 'zh' ? stored : 'zh'

void i18n.use(initReactI18next).init({
  resources: {
    en: { translation: en },
    zh: { translation: zh },
  },
  lng: initialLanguage,
  fallbackLng: 'en',
  interpolation: { escapeValue: false },
  returnNull: false,
})

export function setLanguage(language: 'zh' | 'en') {
  void i18n.changeLanguage(language)
  window.localStorage.setItem(STORAGE_KEY, language)
}

export function intlLocale(language: string | undefined) {
  if (language === 'zh') return 'zh-CN'
  return 'en-US'
}

const errorKeys: Record<string, string> = {
  invalid_credentials: 'Invalid username or password',
  user_disabled: 'This account has been disabled',
  unauthorized: 'Please sign in to continue',
  session_expired: 'Your session has expired. Please sign in again.',
  csrf_invalid: 'Security token is missing or invalid. Refresh the page and try again.',
  password_change_required: 'You must change your password before continuing.',
  rate_limited: 'Too many requests. Please try again later.',
  username_taken: 'Username is already in use',
  email_taken: 'Email address is already in use',
  invite_invalid: 'This invite code is invalid or has expired',
  already_org_member: 'You are already a member of this organization',
  max_orgs_reached: 'You have reached the maximum number of organizations',
  last_owner: 'Transfer ownership before leaving the organization.',
  org_name_taken: 'An organization with this name already exists',
  applicant_max_orgs: 'The applicant has reached the maximum number of organizations',
  not_org_member: 'You do not have permission to perform this action',
  forbidden: 'You do not have permission to perform this action',
  not_found: 'Resource not found',
  network_error: 'Something went wrong. Please try again.',
  trial_unavailable: 'Free trial is not available right now',
  trial_quota_exceeded: "Today's free trial quota has been reached. Try again tomorrow.",
  upstream_error: 'The model provider did not return a usable response',
  channel_credential_invalid: 'The model provider credentials are unavailable. Contact the platform administrator.',
  model_not_found: 'This model is not available',
  invalid_token: 'The API token is invalid or has been revoked',
  token_quota_exceeded: 'This token has reached its daily request limit',
  stream_unsupported: 'Streaming is not supported for this endpoint',
  invalid_request: 'The request body is invalid',
  channel_name_taken: 'A channel with this name already exists',
  invalid_provider: 'Choose an OpenAI or Anthropic compatible channel',
  invalid_channel_name: 'Channel name must be 1-64 characters',
  invalid_base_url: 'Base URL must be an http or https URL',
  invalid_api_key: 'The API key is invalid',
  model_exists: 'A model or smart route with this name already exists',
  invalid_model_name: 'Model name must use letters, numbers or . _ : / @ + -',
  smart_route_exists: 'A model or smart route with this name already exists',
  invalid_smart_route_name: 'Route name must use letters, numbers or . _ : / @ + -',
  invalid_smart_route_strategy: 'Choose a supported smart route strategy',
  invalid_smart_route_target: 'Choose at least one active text model',
  too_many_smart_route_targets: 'A smart route can contain at most 50 models',
  duplicate_smart_route_target: 'A model can only appear once in a route',
  invalid_smart_route_priority: 'Priority must be between 0 and 10000',
  invalid_smart_route_weight: 'Weight must be between 1 and 10000',
  smart_route_target_model_invalid: 'Every target must be an active text model',
  invalid_model_type: 'Choose a supported model type',
  invalid_billing_mode: 'Choose a supported billing mode',
  invalid_unit_price: 'Unit price must be between 0 and 10000000',
  labels_too_long: 'Labels are too long',
  invalid_channel_model: 'Choose an existing model',
  duplicate_channel_model: 'A model can only be linked once',
  too_many_channel_models: 'A channel can serve at most 200 models',
  invalid_priority: 'Priority must be between -1000 and 1000',
  invalid_weight: 'Weight must be between 0 and 1000',
  invalid_display_name: 'Display name must be 1-64 characters',
  description_too_long: 'Description is too long',
  invalid_price: 'Price must be between 0 and 10000000',
  invalid_currency: 'Currency must be CNY or USD',
  invalid_context: 'Context length is out of range',
  invalid_token_name: 'Token name must be 1-64 characters',
  invalid_rpm: 'Rate limit must be between 0 and 6000',
  invalid_daily_limit: 'Daily limit must be between 0 and 1000000',
  invalid_expiry: 'Expiry must be between 0 and 365 days',
  too_many_models: 'At most 50 models can be allowed',
  invalid_allowed_model: 'Allowed model name is invalid',
  invalid_trial_token: 'Only platform tokens can be the trial token',
  invalid_free_token: 'Only platform tokens can be marked free',
  insufficient_quota: 'The account does not have enough balance for this request',
  member_quota_not_assigned: 'The organization has not assigned a spending allowance to this member',
  member_quota_exhausted: 'The quota assigned to this member is used up',
  member_rate_limited: 'This member has reached the request-per-minute limit',
  member_tpm_exceeded: 'This member has reached the token-per-minute limit',
  invalid_routing_strategy: 'Choose a supported channel routing strategy',
  insufficient_balance: 'The balance is too low for this operation',
  insufficient_org_quota: 'The total member allowances cannot exceed the organization wallet',
  invalid_amount: 'Enter a valid amount greater than zero',
  quota_below_used: 'The allowance cannot be lower than the amount already used',
  invalid_tpm: 'Token rate limit must be between 0 and 10000000',
  invalid_title: 'Title must be between 1 and 120 characters',
  invalid_body: 'Message must be between 1 and 2000 characters',
  invalid_level: 'Choose info, warning or critical',
  invalid_status: 'Choose active or disabled',
  note_required: 'Add a note describing the recharge',
  invalid_voucher: 'The voucher must be a PNG, JPEG or WebP image of at most 512 KB',
  invalid_billing_user: 'The selected member is not active in this organization',
  invalid_purchase_discount: 'Purchase discount must be between 0.01 and 1',
  invalid_sale_multiplier: 'Sale multiplier must be between 0.01 and 10',
  series_not_found: 'The selected model series does not exist',
  series_name_taken: 'A model series with this name already exists',
  invalid_series: 'The selected model series is invalid',
  invalid_series_name: 'Series name must be 1-64 characters',
  series_description_too_long: 'Series description is too long',
  invalid_sort_order: 'Sort order must be between 0 and 10000',
  invalid_max_orgs: 'Default organization limit must be between 1 and 100',
  invalid_trial_daily_limit: 'Trial daily limit must be between 1 and 1000000',
  invalid_trial_rpm: 'Trial rate limit must be between 1 and 6000',
  invalid_branding_name: 'Enter a platform name in Chinese or English',
  invalid_branding_logo: 'The logo must be an http(s) URL or an uploaded image of at most 256 KB',
  invalid_branding_copyright: 'Copyright must be at most 200 characters',
  invalid_menu_permission: 'Choose only menus available to that role',
  invalid_window: 'Overview window must be 7d, 30d or 90d',
  invalid_threshold: 'Enter an amount greater than zero',
  invalid_organization: 'Choose an organization',
  invalid_metric: 'Choose a supported alert type',
  invalid_owner_type: 'Choose a user or organization',
  invalid_kind: 'Choose a supported record type',
}

export function errorText(error: unknown): string {
  if (error instanceof ApiError) {
    const key = errorKeys[error.code]
    if (key) return i18n.t(key)
    return error.message
  }
  if (error instanceof Error && error.message) return error.message
  return i18n.t('Something went wrong. Please try again.')
}

export default i18n
