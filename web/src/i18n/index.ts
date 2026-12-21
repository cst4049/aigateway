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
  invalid_current_password: 'Current password is incorrect',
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
  trial_quota_exceeded: "Today's free trial quota has been reached. Try again tomorrow.",
  trial_login_required: 'Sign in to use the free trial',
  upstream_error: 'The model provider did not return a usable response',
  channel_credential_invalid: 'The model provider credentials are unavailable. Contact the platform administrator.',
  model_not_found: 'This model is not available',
  invalid_token: 'The API token is invalid or has been revoked',
  stream_unsupported: 'Streaming is not supported for this endpoint',
  invalid_request: 'The request body is invalid',
  channel_name_taken: 'A channel with this name already exists',
  invalid_provider: 'Choose a supported channel provider',
  invalid_protocol: 'Choose a supported channel protocol',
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
  invalid_rpm: 'Rate limit must be between 0 and 1000000',
  invalid_expiry: 'Expiry must be between 0 and 365 days',
  too_many_models: 'At most 50 models can be allowed',
  invalid_allowed_model: 'Allowed model name is invalid',
  invalid_byok_strategy: 'Choose a supported BYOK strategy',
  invalid_byok_name: 'Relay name must be 1-64 characters',
  invalid_byok_priority: 'Priority must be between 0 and 10000',
  invalid_byok_weight: 'Weight must be between 1 and 10000',
  invalid_byok_model_name: 'Model names may use letters, numbers or . _ : / @ + -',
  invalid_byok_rpm: 'RPM must be between 0 and 1000000',
  invalid_byok_tpm: 'TPM must be between 0 and 1000000000',
  duplicate_byok_model: 'Each model can appear only once on a relay',
  invalid_byok_target: 'Choose one of your BYOK relays',
  duplicate_byok_target: 'A relay can only appear once in the scheduling strategy',
  too_many_byok_targets: 'You can select at most 20 BYOK relays',
  byok_models_required: 'Add at least one model',
  too_many_byok_models: 'A relay can serve at most 100 models',
  too_many_byok_routes: 'You can configure at most 20 BYOK relays',
  byok_name_taken: 'A relay with this name already exists',
  byok_fallback_required: 'Map every BYOK model to a platform model',
  invalid_byok_fallback_model: 'Choose an active platform text model for every mapping',
  byok_model_mapping_conflict: 'The same custom model must map to the same platform model on every relay',
  insufficient_quota: 'The account does not have enough balance for this request',
  member_quota_not_assigned: 'The organization has not assigned a spending allowance to this member',
  member_quota_exhausted: 'The quota assigned to this member is used up',
  api_key_rate_limited: 'This API key has reached the request-per-minute limit',
  api_key_tpm_exceeded: 'This API key has reached the token-per-minute limit',
  user_rate_limited: 'This user has reached the request-per-minute limit',
  user_tpm_exceeded: 'This user has reached the token-per-minute limit',
  organization_rate_limited: 'This organization has reached the request-per-minute limit',
  organization_tpm_exceeded: 'This organization has reached the token-per-minute limit',
  invalid_routing_strategy: 'Choose a supported model routing strategy',
  invalid_scheduling_channel: 'Configure only channels that serve this model',
  scheduling_channel_required: 'Select at least one channel',
  duplicate_scheduling_channel: 'A channel can only be configured once',
  insufficient_balance: 'The balance is too low for this operation',
  insufficient_org_quota: 'The total member allowances cannot exceed the organization wallet',
  invalid_amount: 'Enter a valid amount greater than zero',
  quota_below_used: 'The allowance cannot be lower than the amount already used',
  invalid_tpm: 'Token rate limit must be between 0 and 1000000000',
  invalid_tenant_rpm: 'Rate limit cannot be negative',
  invalid_tenant_tpm: 'Token rate limit cannot be negative',
  member_limits_exceed_tenant: 'Member limits cannot exceed the tenant limits.',
  token_limits_exceed_parent: 'API key limits cannot exceed the limits of the member or account that bills for them.',
  traffic_defaults_exceed_children: 'Existing member or API-key limits exceed the new default. Lower them first.',
  invalid_title: 'Title must be between 1 and 120 characters',
  invalid_body: 'Message must be between 1 and 4000 characters',
  invalid_level: 'Choose info, warning or critical',
  invalid_status: 'Choose pending, published or hidden',
  invalid_dismiss_rule: 'Choose never or daily',
  note_required: 'Add a note describing the recharge',
  invalid_voucher: 'The voucher must be a PNG, JPEG or WebP image of at most 512 KB',
  invalid_billing_user: 'The selected member is not active in this organization',
  series_not_found: 'The selected model series does not exist',
  series_name_taken: 'A model series with this name already exists',
  invalid_series: 'The selected model series is invalid',
  invalid_series_name: 'Series name must be 1-64 characters',
  series_description_too_long: 'Series description is too long',
  invalid_sort_order: 'Sort order must be between 0 and 10000',
  invalid_max_orgs: 'Default organization limit must be between 1 and 100',
  invalid_trial_daily_limit: 'Trial daily limit must be between 1 and 1000000',
  invalid_trial_rpm: 'Trial rate limit must be between 1 and 6000',
  invalid_tenant_default_rpm: 'Tenant default rate limit must be between 1 and 1000000',
  invalid_tenant_default_tpm: 'Tenant default token limit must be between 1 and 1000000000',
  invalid_user_default_rpm: 'Personal default rate limit must be between 1 and 1000000',
  invalid_user_default_tpm: 'Personal default token limit must be between 1 and 1000000000',
  invalid_session_idle: 'Idle session timeout must be between 5 minutes and 7 days',
  invalid_session_absolute: 'Absolute session lifetime must be between 1 hour and 365 days',
  invalid_branding_name: 'Enter a platform name in Chinese or English',
  invalid_branding_logo: 'The logo must be an http(s) URL or an uploaded image of at most 256 KB',
  invalid_branding_copyright: 'Copyright must be at most 200 characters',
  invalid_menu_permission: 'Choose only menus available to that role',
  invalid_window: 'Overview window must be 7d, 30d or 90d',
  invalid_range: 'Choose a valid date range within 366 days',
  invalid_granularity: 'Choose a supported aggregation interval for this range',
  invalid_threshold: 'Enter an amount greater than zero',
  invalid_organization: 'Choose an organization',
  invalid_metric: 'Choose a supported alert type',
  invalid_owner_type: 'Choose a user or organization',
  invalid_kind: 'Choose a supported record type',
  invalid_captcha: 'The verification code is invalid or has expired. Try again.',
  captcha_required: 'Complete the verification code to sign in.',
  registration_disabled: 'Self-registration is not available.',
  invalid_email_code: 'The email verification code is invalid or has expired.',
  email_not_configured: 'Email delivery is not configured. Contact the platform administrator.',
  notification_not_configured: 'Save the channel configuration before sending a test.',
  notification_send_failed: 'The notification could not be sent. Check the configuration and try again.',
  invalid_notification_target: 'Enter a valid address for the selected channel.',
  invalid_password_length: 'Password length is outside the allowed range.',
  invalid_password_expiry: 'Choose a supported password rotation interval.',
  invalid_wecom_webhook: 'Enter a WeCom group robot webhook from qyapi.weixin.qq.com.',
  invalid_dingtalk_webhook: 'Enter a DingTalk group robot webhook from oapi.dingtalk.com.',
  invalid_smtp_host: 'Enter a valid SMTP hostname.',
  invalid_smtp_port: 'Enter a valid SMTP port.',
  invalid_smtp_tls: 'Choose a supported SMTP encryption mode.',
  invalid_smtp_from: 'Enter a valid sender address.',
  invalid_smtp_from_name: 'Sender name is too long.',
  invalid_smtp_credentials: 'SMTP username and password must be provided together.',
  smtp_host_required: 'Enter the SMTP host.',
  registration_uses_email: 'Self-registration requires email delivery to be configured.',
  invalid_notification_channel: 'Choose WeCom, DingTalk or email.',
  invalid_dingtalk_secret: 'The DingTalk signing secret is invalid.',
  invalid_license: 'The license is invalid.',
  license_platform_mismatch: 'This license was issued for a different platform code.',
  license_clock_invalid: 'The server clock moved backwards. Synchronize the time and try again.',
  license_issuing_unavailable: 'This server cannot sign licenses.',
  invalid_license_customer: 'Enter a customer name of 1-128 characters.',
  invalid_license_days: 'Validity must be between 1 and 3650 days.',
  invalid_license_users: 'User limit must be between 0 and 1000000.',
  invalid_license_features: 'At most 32 license features are allowed.',
  invalid_comparison_prompt: 'Enter a question of at most 8000 characters.',
  invalid_comparison_models: 'Choose two different models to compare.',
  invalid_comparison_tokens: 'Choose an output budget of at most 200000 tokens.',
  invalid_model_comparison: 'Only text models can be compared.',
  invalid_temperature: 'Temperature must be between 0 and 2',
  invalid_top_p: 'Top P must be between 0 and 1',
  invalid_frequency_penalty: 'Frequency penalty must be between -2 and 2',
  invalid_presence_penalty: 'Presence penalty must be between -2 and 2',
  invalid_seed: 'Seed must be a whole number between 0 and 2147483647',
  invalid_max_tokens: 'Max tokens must be between 1 and 200000',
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

// codeText translates a stable API error code while keeping the server's
// message as the fallback for codes the console does not know yet.
export function codeText(code: string | undefined, fallback: string): string {
  if (code) {
    const key = errorKeys[code]
    if (key) return i18n.t(key)
  }
  return fallback ? i18n.t(fallback) : i18n.t('Something went wrong. Please try again.')
}

export default i18n
