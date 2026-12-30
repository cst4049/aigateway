export type OrgRole = 'owner' | 'admin' | 'unit_admin' | 'member'

// Platform roles are an enum of named capabilities. Store and compare them by
// name; they carry no ordering.
export type PlatformRole = 'normal' | 'ops_admin' | 'admin'

export interface User {
  id: number
  username: string
  display_name: string
  email?: string
  role: PlatformRole
  status: number
  balance_micros: number
  must_change_password: boolean
  created_at: string
  last_login_at?: string
  password_changed_at?: string
}

export interface Membership {
  organization_id: number
  name: string
  role: OrgRole
  status: string
  unit_id?: number
  unit_code?: string
  joined_at: string
}

export interface SessionResponse {
  user: User
  memberships: Membership[]
  csrf_token: string
  max_orgs: number
  menu_permissions: string[]
  org_menu_permissions: string[]
  password_expired: boolean
}

export interface SessionInfo {
  id: string
  current: boolean
  ip: string
  user_agent: string
  created_at: string
  last_seen_at: string
  expires_at: string
}

export interface OrgView {
  id: number
  name: string
  description: string
  status: string
  owner_user_id: number
  my_role: OrgRole
  my_unit_id?: number
  my_unit_code?: string
  my_unit_name?: string
  unit_admin_manage_subtree: boolean
  member_count: number
  unit_count: number
  // The caller's own daily and monthly quotas in this organization. Other
  // members' allocations are never included. Null means unlimited, zero
  // means no allowance.
  daily_quota_micros: number | null
  daily_used_micros: number
  monthly_quota_micros: number | null
  monthly_used_micros: number
  created_at: string
  updated_at: string
}

export interface OrgMember {
  user_id: number
  username: string
  display_name: string
  email?: string
  role: OrgRole
  unit_id?: number
  unit_code?: string
  unit_name?: string
  status: string
  rpm: number
  tpm: number
  quota_note: string
  joined_at: string
  invited_by?: number
}

export interface Unit {
  id: number
  parent_id: number
  code: string
  name: string
  path: string
  depth: number
  created_at: string
}

export interface Invite {
  id: number
  code_prefix: string
  unit_id?: number
  max_uses: number
  used_count: number
  expires_at: string
  status: string
  created_by: number
  created_at: string
}

export interface Application {
  id: number
  applicant_user_id: number
  applicant_name?: string
  proposed_name: string
  description: string
  status: 'pending' | 'approved' | 'rejected' | 'cancelled'
  reviewer_id?: number
  review_note?: string
  organization_id?: number
  created_at: string
  reviewed_at?: string
}

export interface AdminUser {
  id: number
  username: string
  display_name: string
  email?: string
  role: PlatformRole
  status: number
  balance_micros: number
  must_change_password: boolean
  organization_count: number
  created_at: string
  last_login_at?: string
}

export interface AdminOrg extends Omit<OrgView, 'my_role' | 'my_unit_id'> {
  balance_micros: number
  created_by: number
  owner_name: string
  owner_username: string
}

export interface AuditEntry {
  id: number
  actor_user_id?: number
  actor_username?: string
  actor_display_name?: string
  actor_role?: string
  organization_id?: number
  organization_name?: string
  unit_id?: number
  unit_name?: string
  action: string
  ip: string
  user_agent: string
  metadata?: string
  created_at: string
}

export interface ListResult<T> {
  data: T[]
  meta: { total: number; page: number; page_size: number }
}

export type ResourceStatus = 'active' | 'disabled'
export type ResourceScope = 'platform' | 'org' | 'user'
export type Currency = 'CNY' | 'USD'
export type ModelType = 1 | 2 | 3 | 4 | 5
export type BillingMode = 'token' | 'image' | 'duration'

export interface ChannelModel {
  model_id: number
  name: string
  display_name: string
  type: ModelType
  upstream_model: string
  // Null inherits the catalog model's own limit; zero blocks the link.
  rpm: number | null
  tpm: number | null
  context_length: number
  effective_upstream_model: string
  // Null means no upstream limit; zero blocks the link.
  effective_rpm: number | null
  effective_tpm: number | null
  effective_context_length: number
}

export interface Channel {
  id: number
  scope: ResourceScope
  owner_user_id: number
  organization_id: number
  name: string
  display_name: string
  description: string
  provider: string
  protocol: string
  base_url: string
  api_key_suffix: string
  status: ResourceStatus
  probe_enabled: boolean
  model_count: number
  models: ChannelModel[]
  created_at: string
  updated_at: string
}

export interface ModelChannel {
  channel_id: number
  channel_name: string
  channel_display_name: string
  ratio: number
  status: ResourceStatus
  priority: number
  weight: number
}

export interface ModelSeries {
  id: number
  name: string
  description: string
  sort_order: number
  model_count: number
}

export interface ManagedModel {
  id: number
  scope: ResourceScope
  owner_user_id: number
  organization_id: number
  type: ModelType
  series_id: number
  series_name: string
  labels: string
  name: string
  display_name: string
  description: string
  input_price: number
  output_price: number
  billing_mode: BillingMode
  unit_price: number
  currency: Currency
  context_length: number
  max_output: number
  // Null means no model-specific limit; zero blocks calls.
  rpm: number | null
  tpm: number | null
  status: ResourceStatus
  channels: ModelChannel[]
  created_at: string
  updated_at: string
}

export interface CatalogModel {
  id: number
  scope: ResourceScope
  name: string
  display_name: string
  description: string
  type: ModelType
  series_id: number
  series_name: string
  labels: string
  provider: string
  provider_category: string
  protocol: string
  input_price: number
  output_price: number
  billing_mode: BillingMode
  unit_price: number
  currency: Currency
  context_length: number
  max_output: number
  // Null means no model-specific limit; zero blocks calls.
  rpm: number | null
  tpm: number | null
  channel_count: number
  organization_id: number
  organization_name?: string
}

export interface ModelFilterOption {
  value: string | number
  label: string
}

export interface ModelFilterOptions {
  types: ModelFilterOption[]
  providers: ModelFilterOption[]
  billing_modes: ModelFilterOption[]
}

export type SmartRouteStrategy = 'priority' | 'round_robin' | 'weight' | 'stability'
export type ModelRoutingStrategy = 'auto' | 'priority' | 'round_robin' | 'weight' | 'stability'

export interface SchedulingChannel {
  channel_id: number
  channel_name: string
  channel_display_name: string
  channel_status: ResourceStatus
  scheduled: boolean
  priority: number
  weight: number
}

export interface ModelScheduling {
  model_id: number
  model_name: string
  model_display_name: string
  strategy: ModelRoutingStrategy
  has_policy: boolean
  enabled: boolean
  channels: SchedulingChannel[]
}

export interface SmartRouteTarget {
  model_id: number
  name: string
  display_name: string
  type: ModelType
  status: ResourceStatus
  priority: number
  weight: number
}

export interface SmartRoute {
  id: number
  name: string
  display_name: string
  description: string
  strategy: SmartRouteStrategy
  status: ResourceStatus
  targets: SmartRouteTarget[]
  created_at: string
  updated_at: string
}

export interface CatalogRouteTarget {
  model_id: number
  name: string
  display_name: string
}

export interface CatalogRoute {
  id: number
  name: string
  display_name: string
  description: string
  strategy: SmartRouteStrategy
  targets: CatalogRouteTarget[]
}

export type HealthWindow = '1h' | '6h' | '24h' | '7d'
export type HealthStatus = 'operational' | 'degraded' | 'outage' | 'unknown'

export interface HealthPoint {
  at: string
  samples: number
  success_rate: number
  avg_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
}

export interface ModelHealth {
  model_id: number
  window: HealthWindow
  status: HealthStatus
  samples: number
  success_samples: number
  success_rate: number
  avg_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
  last_measured_at?: string
  last_success_at?: string
  last_error_class?: string
  series: HealthPoint[]
}

export interface ChannelHealthModel {
  model_id: number
  name: string
  display_name: string
  type: ModelType
  health: ModelHealth
}

export interface ChannelHealth {
  channel_id: number
  channel_name: string
  channel_display_name: string
  provider: string
  protocol: string
  channel_status: ResourceStatus
  probe_enabled: boolean
  window: HealthWindow
  status: HealthStatus
  samples: number
  success_samples: number
  success_rate: number
  avg_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
  last_measured_at?: string
  last_success_at?: string
  last_error_class?: string
  models: ChannelHealthModel[]
  series: HealthPoint[]
}

export interface SystemMonitor {
  window: HealthWindow
  generated_at: string
  status: HealthStatus
  samples: number
  success_samples: number
  success_rate: number
  avg_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
  last_measured_at?: string
  last_success_at?: string
  channel_count: number
  model_count: number
  channel_interval_minutes: number
  channels: ChannelHealth[]
}

export interface SystemDiskUsage {
  path: string
  total_bytes: number
  used_bytes: number
  free_bytes: number
  used_percent: number
}

export interface SystemDatabaseUsage {
  name: string
  size_bytes: number
}

export interface SystemMemoryUsage {
  total_bytes: number
  used_bytes: number
  available_bytes: number
  used_percent: number
}

export interface SystemNetworkUsage {
  received_bytes: number
  sent_bytes: number
  received_rate_bytes_per_second: number
  sent_rate_bytes_per_second: number
}

export interface SystemMetricSample {
  sampled_at: string
  hostname: string
  containerized: boolean
  disk: SystemDiskUsage
  database: SystemDatabaseUsage
  memory: SystemMemoryUsage
  network: SystemNetworkUsage
}

export interface SystemResources {
  generated_at: string
  window: HealthWindow
  interval_minutes: number
  latest?: SystemMetricSample
  history: SystemMetricSample[]
}

export interface APIToken {
  id: number
  organization_id: number
  unit_id: number
  unit_code?: string
  unit_name?: string
  user_id: number
  user_name?: string
  user_display_name?: string
  name: string
  key_prefix: string
  key?: string
  // Null means no key rule and the limit above applies; zero blocks the key.
  rpm: number | null
  tpm: number | null
  effective_rpm: number
  effective_tpm: number
  allowed_models: string[]
  status: 'active' | 'disabled' | 'revoked'
  expires_at?: string
  created_at: string
}

export interface TokenCreated {
  token: APIToken
  key: string
}

export interface BYOKModel {
  id: number
  name: string
  fallback_model_id: number
  fallback_model_name?: string
  fallback_model_display_name?: string
  // Null means no BYOK limit; zero blocks BYOK calls to this model.
  rpm: number | null
  tpm: number | null
  billing_mode: BillingMode
  input_price: number
  output_price: number
  unit_price: number
  currency: Currency
}

export interface BYOKRoute {
  id: number
  name: string
  provider: string
  protocol: string
  base_url: string
  api_key_suffix: string
  enabled: boolean
  models: BYOKModel[]
  created_at: string
  updated_at: string
}

export interface BYOKView {
  platform_enabled: boolean
  routes: BYOKRoute[]
}

// One leg of a routed call, stored on the usage log so the detail view can
// show every retry and the platform fallback separately.
export interface RoutingAttempt {
  stage: 'byok' | 'platform'
  name: string
  provider?: string
  status: 'success' | 'error' | 'rate_limited'
  error_code?: string
  latency_millis?: number
}

// The routing chain of one call, fetched separately when the detail view
// opens so usage lists never carry the full chain JSON.
export interface UsageChainView {
  request_id: string
  routing_chain: RoutingAttempt[]
}

export interface PublicSession {
  authenticated: boolean
  user?: User
  memberships: Membership[]
  csrf_token?: string
  trial_require_login?: boolean
}

export interface ChatMessage {
  role: 'system' | 'user' | 'assistant'
  content: string
}

export interface ChatReply {
  content: string
  model: string
  usage: {
    prompt_tokens: number
    completion_tokens: number
    total_tokens: number
    image_count?: number
    duration_millis?: number
  }
}

// ImageDataItem is one generated image. Providers return either a URL or an
// inline base64 payload; the trial console renders whichever is present.
export interface ImageDataItem {
  url?: string
  b64_json?: string
  revised_prompt?: string
}

export interface ImageReply {
  model: string
  data: ImageDataItem[]
  usage: ChatReply['usage']
}

export interface ModelComparisonModel {
  id: number
  name: string
  display_name: string
  provider: string
  type: ModelType
  billing_mode: BillingMode
  input_price: number
  output_price: number
  unit_price: number
  currency: Currency
  context_length: number
  max_output: number
}

export interface ModelComparisonRun {
  model: ModelComparisonModel
  content: string
  usage: ChatReply['usage']
  latency_millis: number
  cost_micros: number
  error_code?: string
  error?: string
}

export type ModelComparisonRecommendation = 'only_success' | 'lower_cost' | 'lower_latency' | 'balanced' | 'none'

export interface ModelComparisonResult {
  prompt: string
  runs: ModelComparisonRun[]
  recommended_model_id: number
  recommendation: ModelComparisonRecommendation
}


export interface UsageEntry {
  id: number
  request_id: string
  upstream_request_id?: string
  user_id: number
  username?: string
  caller_username?: string
  caller_display_name?: string
  organization_id: number
  organization_name?: string
  unit_id: number
  unit_code?: string
  unit_name?: string
  token_id: number
  token_name?: string
  token_prefix?: string
  model_name: string
  model_display_name?: string
  requested_model?: string
  routing_attempts: number
  channel_id: number
  channel_name?: string
  channel_provider?: string
  prompt_tokens: number
  completion_tokens: number
  image_count: number
  duration_millis: number
  latency_millis: number
  ttft_millis: number
  tpot_millis: number
  e2e_millis: number
  cache_hit_tokens: number
  cache_write_tokens: number
  cost_micros: number
  charged_micros: number
  billing_source: string
  status: string
  error_code?: string
  http_status: number
  upstream_status: number
  is_stream: boolean
  client_ip?: string
  user_agent?: string
  has_payload: boolean
  created_at: string
}

export interface UsagePayload {
  request_id: string
  input: string
  output: string
  input_bytes: number
  output_bytes: number
  input_truncated: boolean
  output_truncated: boolean
  stream: boolean
  created_at: string
}

export type AlertMetric = 'balance' | 'member_quota' | 'org_balance'

export interface AlertRule {
  id: number
  scope: 'user' | 'org'
  owner_id: number
  organization_id: number
  organization_name?: string
  metric: AlertMetric
  threshold_micros: number
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface AlertEntry {
  id: number
  rule_id: number
  metric: AlertMetric
  organization_id: number
  organization_name?: string
  threshold_micros: number
  value_micros: number
  read: boolean
  created_at: string
}

export type SystemAlertMetric = 'channel_success_rate' | 'channel_latency' | 'disk_usage' | 'memory_usage'

export interface SystemAlertEntry {
  id: number
  metric: SystemAlertMetric
  channel_id: number
  channel_name: string
  threshold_value: number
  value: number
  resolved: boolean
  created_at: string
  resolved_at?: string
}

export interface Wallet {
  balance_micros: number
  currency: string
  usage: UsageEntry[]
}

export interface MemberQuota {
  user_id: number
  username: string
  display_name: string
  role: OrgRole
  unit_id?: number
  unit_code?: string
  unit_name?: string
  // Null means unlimited, zero means no allowance, positive is the CNY cap.
  daily_quota_micros: number | null
  daily_used_micros: number
  monthly_quota_micros: number | null
  monthly_used_micros: number
  note: string
}

export interface OrgQuota {
  organization_id: number
  currency: string
  can_manage: boolean
  balance_visible: boolean
  balance_micros: number
  // Consumption that still counts in the current day and month. Managers see
  // every active member; a member sees only their own counters.
  total_daily_used_micros: number
  total_monthly_used_micros: number
  members: MemberQuota[]
  usage: UsageEntry[]
}

export interface MemberUsage {
  user_id: number
  username: string
  display_name: string
  role: OrgRole
  unit_id?: number
  unit_code?: string
  unit_name?: string
  calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
  daily_quota_micros: number | null
  daily_used_micros: number
  monthly_quota_micros: number | null
  monthly_used_micros: number
}

export interface OrgUsageOverview {
  window: OverviewWindow
  period_start: string
  period_end: string
  calls: number
  prompt_tokens: number
  completion_tokens: number
  cost_micros: number
  charged_micros: number
  distinct_models: number
  series: UsagePoint[]
  members: MemberUsage[]
}

// Traffic control limits are inherited down a chain: null inherits the level
// above, zero blocks, a positive value caps. The defaults themselves are
// always positive.
export interface TrafficDefaults {
  tenant_rpm: number
  tenant_tpm: number
  user_rpm: number
  user_tpm: number
}

export interface TenantTraffic {
  id: number
  name: string
  status: string
  member_count: number
  // Null inherits the global default; zero blocks the tenant.
  rpm: number | null
  tpm: number | null
  effective_rpm: number
  effective_tpm: number
}

export interface UserTraffic {
  user_id: number
  username: string
  display_name: string
  // Null inherits the global default; zero blocks the account.
  rpm: number | null
  tpm: number | null
  effective_rpm: number
  effective_tpm: number
}

export interface AdminTraffic {
  defaults: TrafficDefaults
  tenants: TenantTraffic[]
  users: UserTraffic[]
}

export interface TenantTrafficOption {
  id: number
  name: string
}

export interface UserTrafficOption {
  id: number
  username: string
  display_name: string
}

export interface MemberTraffic {
  user_id: number
  username: string
  display_name: string
  role: OrgRole
  // Null inherits the tenant limit; zero blocks the member.
  rpm: number | null
  tpm: number | null
  effective_rpm: number
  effective_tpm: number
}

export interface OrgTraffic {
  organization_id: number
  name: string
  // Null inherits the tenant limit; zero blocks the organization.
  rpm: number | null
  tpm: number | null
  effective_rpm: number
  effective_tpm: number
  can_manage: boolean
  members: MemberTraffic[]
}

export type AnnouncementDismissRule = 'never' | 'daily'
export type AnnouncementStatus = 'pending' | 'published' | 'hidden'

export interface Announcement {
  id: number
  title: string
  body: string
  level: 'info' | 'warning' | 'critical'
  dismiss_rule: AnnouncementDismissRule
  status: AnnouncementStatus
  pinned: boolean
  published_at: string | null
  created_by: number
  created_at: string
  updated_at: string
}

export interface AnnouncementHistory {
  items: Announcement[]
  has_more: boolean
}

export interface WalletRecord {
  id: number
  owner_type: 'user' | 'org'
  owner_id: number
  amount_micros: number
  balance_after_micros: number
  kind: string
  channel?: string
  note: string
  voucher_name?: string
  has_voucher: boolean
  created_by: number
  created_at: string
}

// RechargeRecord is the owner-facing view of one wallet top-up, sharing the
// administrator recharge table's fields without the wallet owner columns.
export interface RechargeRecord {
  id: number
  kind: string
  channel?: string
  amount_micros: number
  balance_after_micros: number
  note: string
  created_by_name?: string
  created_at: string
}

export interface AdminWalletRecord extends WalletRecord {
  owner_name: string
  owner_username?: string
  created_by_name?: string
}

export type OverviewWindow = '7d' | '30d' | '90d'

export interface UsagePoint {
  date: string
  calls: number
  prompt_tokens: number
  completion_tokens: number
  cost_micros: number
  charged_micros: number
  avg_latency_millis?: number
}

export interface ModelUsage {
  model_name: string
  calls: number
  success_calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
}

export interface TokenUsage {
  token_id: number
  token_name: string
  calls: number
  success_calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
}

export interface ChannelUsage {
  channel_id: number
  channel_name: string
  channel_provider: string
  calls: number
  success_calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
}

export interface OrganizationUsage {
  organization_id: number
  organization_name: string
  calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
}

export interface UserUsage {
  user_id: number
  username: string
  display_name: string
  calls: number
  success_calls: number
  tokens: number
  cost_micros: number
  charged_micros: number
}

export interface OverviewCompare {
  calls: number
  prompt_tokens: number
  completion_tokens: number
  charged_micros: number
  recharge_amount_micros: number
  recharge_count: number
  active_org_count: number
  active_user_count: number
  active_channel_count: number
  active_model_count: number
  success_calls: number
  success_rate: number
}

export interface ChannelHealthSummary {
  total: number
  operational: number
  degraded: number
  outage: number
  unknown: number
}

export interface ProbeLatency {
  channel_id: number
  channel_name: string
  model_id: number
  model_name: string
  avg_latency_ms: number
  probes: number
  success_rate: number
}

export interface Overview {
  window: string
  calls: number
  prompt_tokens: number
  completion_tokens: number
  cost_micros: number
  charged_micros: number
  distinct_models: number
  series: UsagePoint[]
  top_models: ModelUsage[]
  top_models_by_amount?: ModelUsage[]
  top_tokens?: TokenUsage[]
  top_channels?: ChannelUsage[]
  top_channels_by_amount?: ChannelUsage[]
  top_organizations?: OrganizationUsage[]
  top_organizations_by_amount?: OrganizationUsage[]
  top_organizations_by_tokens?: OrganizationUsage[]
  top_organizations_by_calls?: OrganizationUsage[]
  top_users?: UserUsage[]
  top_users_by_amount?: UserUsage[]
  top_users_by_tokens?: UserUsage[]
  top_users_by_calls?: UserUsage[]
  top_members?: UserUsage[]
  top_members_by_amount?: UserUsage[]
  top_members_by_tokens?: UserUsage[]
  top_members_by_calls?: UserUsage[]
  range_start?: string
  range_end?: string
  granularity?: string
  success_calls?: number
  success_rate?: number
  recharge_amount_micros?: number
  recharge_count?: number
  active_org_count?: number
  active_user_count?: number
  active_channel_count?: number
  active_model_count?: number
  previous?: OverviewCompare
  channel_health?: ChannelHealthSummary
  top_channel_model_latency?: ProbeLatency[]
  balance_micros?: number
  daily_quota_micros?: number | null
  daily_used_micros?: number
  monthly_quota_micros?: number | null
  monthly_used_micros?: number
  member_count?: number
  unit_count?: number
  user_count?: number
  org_count?: number
  channel_count?: number
  model_count?: number
}

export interface Settings {
  default_max_orgs: number
  trial_daily_limit: number
  trial_rpm: number
  trial_require_login: boolean
  store_request_payloads: boolean
  byok_enabled: boolean
  tenant_default_rpm: number
  tenant_default_tpm: number
  user_default_rpm: number
  user_default_tpm: number
  channel_monitor_interval_minutes: number
  system_monitor_interval_minutes: number
  alert_channel_success_rate_percent: number
  alert_channel_latency_ms: number
  alert_disk_usage_percent: number
  alert_memory_usage_percent: number
}

export interface Branding {
  platform_name_zh: string
  platform_name_en: string
  logo_url: string
  copyright: string
}

export interface SecuritySettings {
  session_idle_minutes: number
  session_absolute_hours: number
  captcha_required: boolean
}

export interface PasswordPolicySettings {
  min_length: number
  require_letter: boolean
  require_digit: boolean
  require_symbol: boolean
  allow_chinese: boolean
  expiry_days: number
}

export interface RegistrationSettings {
  email_self_registration: boolean
  smtp_configured: boolean
}

export interface AuthConfig {
  registration_enabled: boolean
  registration_smtp_configured: boolean
  captcha_required: boolean
}

export interface CaptchaChallenge {
  captcha_id: string
  image: string
  expires_in: number
}

export interface EmailNotificationSettings {
  configured: boolean
  host: string
  port: number
  username: string
  from_address: string
  from_name: string
  tls_mode: 'starttls' | 'ssl' | 'none'
  password_set: boolean
}

export interface NotificationSettings {
  wecom_configured: boolean
  dingtalk_configured: boolean
  email: EmailNotificationSettings
}

export type NotificationChannel = 'wecom' | 'dingtalk' | 'email'

export interface PasswordResetResult {
  temporary_password: string
  email_sent: boolean
}

export type LicenseStatus =
  | 'active'
  | 'expired'
  | 'not_yet_valid'
  | 'invalid'
  | 'platform_mismatch'
  | 'clock_rollback'

export interface LicenseInfo {
  license_id: string
  platform_code: string
  customer: string
  issued_at: string
  not_before: string
  expires_at: string
  features: string[]
  max_users: number
  status: LicenseStatus
  message?: string
}

export interface LicenseState {
  platform_code: string
  public_key: string
  key_id: string
  issuing_enabled: boolean
  license: LicenseInfo | null
  document?: string
  last_seen_at?: string
  clock_tampered: boolean
  server_time: string
  expires_in_days: number
}

export interface RechargeOptions {
  enabled: boolean
  channels: string[]
  presets: number[]
  custom_enabled: boolean
  custom_min_micros: number
  custom_max_micros: number
  timeout_minutes: number
}

export interface RechargeOrder {
  payment_no: string
  channel: string
  owner_type: string
  owner_id: number
  amount_micros: number
  status: string
  qr_code?: string
  trade_no?: string
  paid_at?: string | null
  expires_at: string
  created_at: string
}

export interface PaymentConfig {
  enabled: boolean
  wechat_enabled: boolean
  wechat_app_id: string
  wechat_mch_id: string
  wechat_serial_no: string
  wechat_private_key: string
  wechat_api_v3_key: string
  wechat_notify_url: string
  alipay_enabled: boolean
  alipay_app_id: string
  alipay_private_key: string
  alipay_public_key: string
  alipay_notify_url: string
  alipay_sandbox: boolean
  presets: number[]
  custom_enabled: boolean
  custom_min_micros: number
  custom_max_micros: number
  timeout_minutes: number
}
