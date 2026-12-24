package settings

import (
	"encoding/base64"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	settingMaxOrgs           = "default_max_orgs"
	settingTrialDailyLimit   = "trial_daily_limit"
	settingTrialRPM          = "trial_rpm"
	settingTrialRequireLogin = "trial_require_login"
	// Traffic-control defaults fill in when a tenant, member or personal
	// account has no explicit limit of its own. Zero never means unlimited for
	// these defaults; they are always positive.
	settingTenantDefaultRPM = "tenant_default_rpm"
	settingTenantDefaultTPM = "tenant_default_tpm"
	settingUserDefaultRPM   = "user_default_rpm"
	settingUserDefaultTPM   = "user_default_tpm"
	// settingStoreRequestPayloads controls whether LLM call bodies are stored
	// in usage_payloads. It is deliberately off by default because prompts and
	// completions may contain sensitive user content.
	settingStoreRequestPayloads = "store_request_payloads"
	// settingBYOKEnabled turns personal BYOK relays on or off for the whole
	// platform. It is on by default so an upgrade keeps the feature working;
	// when off, personal model names route to the platform as before and the
	// wallet page hides the relay manager.
	settingBYOKEnabled = "byok_enabled"
	// Monitoring intervals control how often the channel health probes and the
	// host/container resource sampler run. They are editable at runtime so a
	// deployment can trade freshness for probe traffic without a restart.
	settingChannelMonitorIntervalMinutes = "channel_monitor_interval_minutes"
	settingSystemMonitorIntervalMinutes  = "system_monitor_interval_minutes"
	// Alert thresholds feed the system alert evaluator. Percent values are
	// 0-100 and the latency value is milliseconds; 0 disables that check so a
	// deployment can turn off a noisy alert without removing the others.
	settingAlertChannelSuccessRatePercent = "alert_channel_success_rate_percent"
	settingAlertChannelLatencyMS          = "alert_channel_latency_ms"
	settingAlertDiskUsagePercent          = "alert_disk_usage_percent"
	settingAlertMemoryUsagePercent        = "alert_memory_usage_percent"

	// Login security settings. Session lifetimes are stored in minutes and
	// hours so administrators can tune them without a restart; both are
	// enforced by the auth service on every request.
	settingSessionIdleMinutes   = "session_idle_minutes"
	settingSessionAbsoluteHours = "session_absolute_hours"
	// settingCaptchaRequired turns on the graphical captcha on the sign-in
	// form. It is the only additional sign-in verification this platform
	// offers.
	settingCaptchaRequired = "login_captcha_required"

	// Password policy settings. Character-class requirements are off by
	// default; the expiry value is advisory and never blocks sign-in.
	settingPasswordMinLength     = "password_min_length"
	settingPasswordRequireLetter = "password_require_letter"
	settingPasswordRequireDigit  = "password_require_digit"
	settingPasswordRequireSymbol = "password_require_symbol"
	settingPasswordAllowChinese  = "password_allow_chinese"
	settingPasswordExpiryDays    = "password_expiry_days"

	// Public email self-registration is off by default. It requires a working
	// SMTP configuration before it can be enabled.
	settingRegistrationEmailEnabled = "registration_email_enabled"

	settingBrandingNameZh    = "branding_name_zh"
	settingBrandingNameEn    = "branding_name_en"
	settingBrandingLogo      = "branding_logo_url"
	settingBrandingCopyright = "branding_copyright"

	maxSettingsOrgs       = 100
	maxSettingsDailyLimit = 1000000
	maxSettingsTrialRPM   = 6000

	// MaxTrafficRPM and MaxTrafficTPM bound every configurable traffic limit:
	// the global defaults, tenant limits, member limits and API-key limits.
	// They are deliberately higher than the operations defaults so a tenant
	// can be granted more than the default.
	MaxTrafficRPM = 1_000_000
	MaxTrafficTPM = 1_000_000_000

	defaultTenantRPM = 10000
	defaultTenantTPM = 1000000
	defaultUserRPM   = 300
	defaultUserTPM   = 30000

	defaultChannelMonitorMinutes = 1
	defaultSystemMonitorMinutes  = 5
	minSettingsMonitorMinutes    = 1
	maxSettingsMonitorMinutes    = 1440

	defaultAlertChannelSuccessRatePercent = 80
	defaultAlertChannelLatencyMS          = 10000
	defaultAlertDiskUsagePercent          = 90
	defaultAlertMemoryUsagePercent        = 90
	maxAlertPercent                       = 100
	maxAlertLatencyMS                     = 3_600_000

	minSettingsSessionIdleMinutes   = 5
	maxSettingsSessionIdleMinutes   = 10080
	minSettingsSessionAbsoluteHours = 1
	maxSettingsSessionAbsoluteHours = 8760

	minSettingsPasswordLength    = 8
	maxSettingsPasswordLength    = 128
	maxSettingsPasswordExpiryDay = 3650

	maxBrandingNameRunes      = 64
	maxBrandingCopyrightRunes = 200
	maxBrandingLogoBytes      = 256 << 10
	maxBrandingLogoURL        = 2048
)

// SettingsView is the administrator-editable global configuration.
type SettingsView struct {
	DefaultMaxOrgs       int64 `json:"default_max_orgs"`
	TrialDailyLimit      int   `json:"trial_daily_limit"`
	TrialRPM             int   `json:"trial_rpm"`
	TrialRequireLogin    bool  `json:"trial_require_login"`
	StoreRequestPayloads bool  `json:"store_request_payloads"`
	BYOKEnabled          bool  `json:"byok_enabled"`
	TenantDefaultRPM     int   `json:"tenant_default_rpm"`
	TenantDefaultTPM     int   `json:"tenant_default_tpm"`
	UserDefaultRPM       int   `json:"user_default_rpm"`
	UserDefaultTPM       int   `json:"user_default_tpm"`
	// The monitoring intervals are expressed in minutes so the settings page
	// and the persisted values read exactly as an administrator enters them.
	ChannelMonitorIntervalMinutes int `json:"channel_monitor_interval_minutes"`
	SystemMonitorIntervalMinutes  int `json:"system_monitor_interval_minutes"`
	// Alert thresholds; a zero value disables that alert check.
	AlertChannelSuccessRatePercent int `json:"alert_channel_success_rate_percent"`
	AlertChannelLatencyMS          int `json:"alert_channel_latency_ms"`
	AlertDiskUsagePercent          int `json:"alert_disk_usage_percent"`
	AlertMemoryUsagePercent        int `json:"alert_memory_usage_percent"`
}

// AlertThresholds is the alert configuration consumed by the system alert
// evaluator. A zero value disables the corresponding check.
type AlertThresholds struct {
	ChannelSuccessRatePercent int
	ChannelLatencyMS          int
	DiskUsagePercent          int
	MemoryUsagePercent        int
}

type SettingsInput struct {
	DefaultMaxOrgs       int64
	TrialDailyLimit      int
	TrialRPM             int
	TrialRequireLogin    bool
	StoreRequestPayloads bool
	BYOKEnabled          bool
	// A zero traffic default keeps the current value, so callers written
	// before traffic control existed do not reset it.
	TenantDefaultRPM int
	TenantDefaultTPM int
	UserDefaultRPM   int
	UserDefaultTPM   int
	// Zero keeps the current monitoring interval so older callers do not reset
	// it when they omit the new fields.
	ChannelMonitorIntervalMinutes int
	SystemMonitorIntervalMinutes  int
	// Alert thresholds use pointers so omitted fields keep the current value;
	// an explicit zero disables the corresponding check.
	AlertChannelSuccessRatePercent *int
	AlertChannelLatencyMS          *int
	AlertDiskUsagePercent          *int
	AlertMemoryUsagePercent        *int
}

// SecurityView is the login-security configuration shared by the settings
// editor and the auth service.
type SecurityView struct {
	SessionIdleMinutes   int  `json:"session_idle_minutes"`
	SessionAbsoluteHours int  `json:"session_absolute_hours"`
	CaptchaRequired      bool `json:"captcha_required"`
}

type SecurityInput struct {
	SessionIdleMinutes   int
	SessionAbsoluteHours int
	CaptchaRequired      bool
}

// PasswordView is the administrator-editable password policy. ExpiryDays is
// advisory: an account past the interval is prompted but never blocked.
type PasswordView struct {
	MinLength     int  `json:"min_length"`
	RequireLetter bool `json:"require_letter"`
	RequireDigit  bool `json:"require_digit"`
	RequireSymbol bool `json:"require_symbol"`
	AllowChinese  bool `json:"allow_chinese"`
	ExpiryDays    int  `json:"expiry_days"`
}

type PasswordInput struct {
	MinLength     int
	RequireLetter bool
	RequireDigit  bool
	RequireSymbol bool
	AllowChinese  bool
	ExpiryDays    int
}

// RegistrationView covers the public sign-up options shown under System
// settings. Only email self-registration is supported today.
type RegistrationView struct {
	EmailSelfRegistration bool `json:"email_self_registration"`
}

type RegistrationInput struct {
	EmailSelfRegistration bool
}

// BrandingView is the administrator-editable platform identity shown on the
// public site, the sign-in page and the console.
type BrandingView struct {
	PlatformNameZh string `json:"platform_name_zh"`
	PlatformNameEn string `json:"platform_name_en"`
	LogoURL        string `json:"logo_url"`
	Copyright      string `json:"copyright"`
}

type BrandingInput struct {
	PlatformNameZh string
	PlatformNameEn string
	LogoURL        string
	Copyright      string
}

// Service holds platform-wide limits that administrators can change at
// runtime. Values live in memory after load; updates are written through to
// the system_settings table and become visible to the running process
// immediately.
type Service struct {
	db       *gorm.DB
	audit    *common.AuditService
	mu       sync.RWMutex
	values   SettingsView
	security SecurityView
	password PasswordView
	register RegistrationView
	branding BrandingView
	menus    map[string][]string
}

func New(db *gorm.DB, audit *common.AuditService, maxOrgs, trialDailyLimit, trialRPM int, storeRequestPayloads bool, sessionIdle, sessionAbsolute, channelMonitorInterval time.Duration) *Service {
	if maxOrgs < 1 {
		maxOrgs = 3
	}
	if trialDailyLimit < 1 {
		trialDailyLimit = 100
	}
	if trialRPM < 1 {
		trialRPM = 30
	}
	channelMonitorMinutes := int(math.Round(channelMonitorInterval.Minutes()))
	if channelMonitorMinutes < minSettingsMonitorMinutes {
		channelMonitorMinutes = defaultChannelMonitorMinutes
	}
	if channelMonitorMinutes > maxSettingsMonitorMinutes {
		channelMonitorMinutes = maxSettingsMonitorMinutes
	}
	idleMinutes := int(sessionIdle / time.Minute)
	if idleMinutes < minSettingsSessionIdleMinutes {
		idleMinutes = 24 * 60
	}
	absoluteHours := int(sessionAbsolute / time.Hour)
	if absoluteHours < minSettingsSessionAbsoluteHours {
		absoluteHours = 168
	}
	if idleMinutes > absoluteHours*60 {
		idleMinutes = absoluteHours * 60
	}
	service := &Service{
		db:    db,
		audit: audit,
		values: SettingsView{
			DefaultMaxOrgs:       int64(maxOrgs),
			TrialDailyLimit:      trialDailyLimit,
			TrialRPM:             trialRPM,
			TrialRequireLogin:    false,
			StoreRequestPayloads: storeRequestPayloads,
			BYOKEnabled:          true,
			TenantDefaultRPM:     defaultTenantRPM,
			TenantDefaultTPM:     defaultTenantTPM,
			UserDefaultRPM:       defaultUserRPM,
			UserDefaultTPM:       defaultUserTPM,

			ChannelMonitorIntervalMinutes: channelMonitorMinutes,
			SystemMonitorIntervalMinutes:  defaultSystemMonitorMinutes,

			AlertChannelSuccessRatePercent: defaultAlertChannelSuccessRatePercent,
			AlertChannelLatencyMS:          defaultAlertChannelLatencyMS,
			AlertDiskUsagePercent:          defaultAlertDiskUsagePercent,
			AlertMemoryUsagePercent:        defaultAlertMemoryUsagePercent,
		},
		security: SecurityView{
			SessionIdleMinutes:   idleMinutes,
			SessionAbsoluteHours: absoluteHours,
			CaptchaRequired:      false,
		},
		password: PasswordView{
			MinLength:    minSettingsPasswordLength,
			AllowChinese: true,
		},
		register: RegistrationView{
			EmailSelfRegistration: false,
		},
		branding: BrandingView{
			PlatformNameZh: "组织门户",
			PlatformNameEn: "Org Portal",
		},
		menus: defaultRoleMenus(),
	}
	var rows []model.SystemSetting
	if err := db.Find(&rows).Error; err != nil {
		log.Printf("load system settings: %v", err)
		return service
	}
	storedMenuVersion := 0
	for _, row := range rows {
		if row.Key != settingRoleMenusVersion {
			continue
		}
		if parsed, err := strconv.Atoi(row.Value); err == nil {
			storedMenuVersion = parsed
		}
	}
	for _, row := range rows {
		service.apply(row.Key, row.Value, storedMenuVersion)
	}
	if service.security.SessionIdleMinutes > service.security.SessionAbsoluteHours*60 {
		service.security.SessionIdleMinutes = service.security.SessionAbsoluteHours * 60
	}
	return service
}

// apply overlays one stored value, ignoring values that no longer validate so
// a bad database row cannot make the platform unusable.
func (s *Service) apply(key, value string, roleMenuVersion int) {
	switch key {
	case settingRoleMenusVersion:
		return
	case settingStoreRequestPayloads:
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			log.Printf("ignore invalid system setting %s=%q", key, value)
			return
		}
		s.values.StoreRequestPayloads = parsed
		return
	case settingBYOKEnabled:
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			log.Printf("ignore invalid system setting %s=%q", key, value)
			return
		}
		s.values.BYOKEnabled = parsed
		return
	case settingBrandingNameZh:
		if name := strings.TrimSpace(value); utf8.RuneCountInString(name) <= maxBrandingNameRunes {
			s.branding.PlatformNameZh = name
		}
		return
	case settingBrandingNameEn:
		if name := strings.TrimSpace(value); utf8.RuneCountInString(name) <= maxBrandingNameRunes {
			s.branding.PlatformNameEn = name
		}
		return
	case settingBrandingLogo:
		logo, err := normalizeBrandingLogo(value)
		if err != nil {
			log.Printf("ignore invalid system setting %s", key)
			return
		}
		s.branding.LogoURL = logo
		return
	case settingBrandingCopyright:
		if copyright := strings.TrimSpace(value); utf8.RuneCountInString(copyright) <= maxBrandingCopyrightRunes {
			s.branding.Copyright = copyright
		}
		return
	case settingRoleMenus:
		s.menus = loadRoleMenus(value, roleMenuVersion)
		return
	case settingTrialRequireLogin:
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			log.Printf("ignore invalid system setting %s=%q", key, value)
			return
		}
		s.values.TrialRequireLogin = parsed
		return
	case settingPasswordRequireLetter, settingPasswordRequireDigit, settingPasswordRequireSymbol,
		settingPasswordAllowChinese, settingRegistrationEmailEnabled, settingCaptchaRequired:
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			log.Printf("ignore invalid system setting %s=%q", key, value)
			return
		}
		switch key {
		case settingPasswordRequireLetter:
			s.password.RequireLetter = parsed
		case settingPasswordRequireDigit:
			s.password.RequireDigit = parsed
		case settingPasswordRequireSymbol:
			s.password.RequireSymbol = parsed
		case settingPasswordAllowChinese:
			s.password.AllowChinese = parsed
		case settingRegistrationEmailEnabled:
			s.register.EmailSelfRegistration = parsed
		case settingCaptchaRequired:
			s.security.CaptchaRequired = parsed
		}
		return
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		log.Printf("ignore invalid system setting %s=%q", key, value)
		return
	}
	switch key {
	case settingMaxOrgs:
		if parsed >= 1 && parsed <= maxSettingsOrgs {
			s.values.DefaultMaxOrgs = int64(parsed)
		}
	case settingTrialDailyLimit:
		if parsed >= 1 && parsed <= maxSettingsDailyLimit {
			s.values.TrialDailyLimit = parsed
		}
	case settingTrialRPM:
		if parsed >= 1 && parsed <= maxSettingsTrialRPM {
			s.values.TrialRPM = parsed
		}
	case settingTenantDefaultRPM:
		if parsed >= 1 && parsed <= MaxTrafficRPM {
			s.values.TenantDefaultRPM = parsed
		}
	case settingTenantDefaultTPM:
		if parsed >= 1 && parsed <= MaxTrafficTPM {
			s.values.TenantDefaultTPM = parsed
		}
	case settingUserDefaultRPM:
		if parsed >= 1 && parsed <= MaxTrafficRPM {
			s.values.UserDefaultRPM = parsed
		}
	case settingUserDefaultTPM:
		if parsed >= 1 && parsed <= MaxTrafficTPM {
			s.values.UserDefaultTPM = parsed
		}
	case settingChannelMonitorIntervalMinutes:
		if parsed >= minSettingsMonitorMinutes && parsed <= maxSettingsMonitorMinutes {
			s.values.ChannelMonitorIntervalMinutes = parsed
		}
	case settingSystemMonitorIntervalMinutes:
		if parsed >= minSettingsMonitorMinutes && parsed <= maxSettingsMonitorMinutes {
			s.values.SystemMonitorIntervalMinutes = parsed
		}
	case settingAlertChannelSuccessRatePercent:
		if parsed >= 0 && parsed <= maxAlertPercent {
			s.values.AlertChannelSuccessRatePercent = parsed
		}
	case settingAlertChannelLatencyMS:
		if parsed >= 0 && parsed <= maxAlertLatencyMS {
			s.values.AlertChannelLatencyMS = parsed
		}
	case settingAlertDiskUsagePercent:
		if parsed >= 0 && parsed <= maxAlertPercent {
			s.values.AlertDiskUsagePercent = parsed
		}
	case settingAlertMemoryUsagePercent:
		if parsed >= 0 && parsed <= maxAlertPercent {
			s.values.AlertMemoryUsagePercent = parsed
		}
	case settingSessionIdleMinutes:
		if parsed >= minSettingsSessionIdleMinutes && parsed <= maxSettingsSessionIdleMinutes {
			s.security.SessionIdleMinutes = parsed
		}
	case settingSessionAbsoluteHours:
		if parsed >= minSettingsSessionAbsoluteHours && parsed <= maxSettingsSessionAbsoluteHours {
			s.security.SessionAbsoluteHours = parsed
		}
	case settingPasswordMinLength:
		if parsed >= minSettingsPasswordLength && parsed <= maxSettingsPasswordLength {
			s.password.MinLength = parsed
		}
	case settingPasswordExpiryDays:
		if parsed >= 0 && parsed <= maxSettingsPasswordExpiryDay {
			s.password.ExpiryDays = parsed
		}
	}
}

func (s *Service) View() SettingsView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.values
}

func (s *Service) MaxOrgs() int64 {
	return s.View().DefaultMaxOrgs
}

func (s *Service) TrialDailyLimit() int {
	return s.View().TrialDailyLimit
}

func (s *Service) TrialRPM() int {
	return s.View().TrialRPM
}

func (s *Service) TrialRequireLogin() bool {
	return s.View().TrialRequireLogin
}

func (s *Service) TenantDefaultRPM() int {
	return s.View().TenantDefaultRPM
}

func (s *Service) TenantDefaultTPM() int {
	return s.View().TenantDefaultTPM
}

func (s *Service) UserDefaultRPM() int {
	return s.View().UserDefaultRPM
}

func (s *Service) UserDefaultTPM() int {
	return s.View().UserDefaultTPM
}

// ChannelMonitorInterval is the runtime interval between channel health
// probes. The value is at least one minute.
func (s *Service) ChannelMonitorInterval() time.Duration {
	return time.Duration(s.View().ChannelMonitorIntervalMinutes) * time.Minute
}

// SystemMonitorInterval is the runtime interval between host/container
// resource samples. The value is at least one minute.
func (s *Service) SystemMonitorInterval() time.Duration {
	return time.Duration(s.View().SystemMonitorIntervalMinutes) * time.Minute
}

func (s *Service) ChannelMonitorIntervalMinutes() int {
	return s.View().ChannelMonitorIntervalMinutes
}

func (s *Service) SystemMonitorIntervalMinutes() int {
	return s.View().SystemMonitorIntervalMinutes
}

// AlertThresholds returns the system alert configuration. A zero value
// disables the corresponding check.
func (s *Service) AlertThresholds() AlertThresholds {
	view := s.View()
	return AlertThresholds{
		ChannelSuccessRatePercent: view.AlertChannelSuccessRatePercent,
		ChannelLatencyMS:          view.AlertChannelLatencyMS,
		DiskUsagePercent:          view.AlertDiskUsagePercent,
		MemoryUsagePercent:        view.AlertMemoryUsagePercent,
	}
}

func (s *Service) StoreRequestPayloads() bool {
	return s.View().StoreRequestPayloads
}

// BYOKEnabled reports whether personal BYOK relays are enabled platform-wide.
func (s *Service) BYOKEnabled() bool {
	return s.View().BYOKEnabled
}

// Security returns the login-security configuration. The returned value is a
// copy safe for concurrent readers.
func (s *Service) Security() SecurityView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.security
}

func (s *Service) SessionIdleTTL() time.Duration {
	return time.Duration(s.Security().SessionIdleMinutes) * time.Minute
}

func (s *Service) SessionAbsoluteTTL() time.Duration {
	return time.Duration(s.Security().SessionAbsoluteHours) * time.Hour
}

func (s *Service) CaptchaRequired() bool {
	return s.Security().CaptchaRequired
}

// Password returns the current password policy.
func (s *Service) Password() PasswordView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.password
}

func (s *Service) PasswordPolicy() security.PasswordPolicy {
	view := s.Password()
	return security.PasswordPolicy{
		MinLength:     view.MinLength,
		RequireLetter: view.RequireLetter,
		RequireDigit:  view.RequireDigit,
		RequireSymbol: view.RequireSymbol,
		AllowChinese:  view.AllowChinese,
	}
}

func (s *Service) PasswordExpiryDays() int {
	return s.Password().ExpiryDays
}

// PasswordExpired reports whether the account is past the advisory rotation
// interval. It never blocks access: accounts without a recorded change time
// (created before rotation tracking) are treated as not expired.
func (s *Service) PasswordExpired(user *model.User) bool {
	days := s.PasswordExpiryDays()
	if days <= 0 || user == nil || user.PasswordChangedAt == nil {
		return false
	}
	return time.Now().After(user.PasswordChangedAt.AddDate(0, 0, days))
}

func (s *Service) PasswordExpiresAt(user *model.User) *time.Time {
	days := s.PasswordExpiryDays()
	if days <= 0 || user == nil || user.PasswordChangedAt == nil {
		return nil
	}
	expires := user.PasswordChangedAt.AddDate(0, 0, days)
	return &expires
}

// Registration returns the public sign-up configuration.
func (s *Service) Registration() RegistrationView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.register
}

func (s *Service) EmailSelfRegistration() bool {
	return s.Registration().EmailSelfRegistration
}

// Branding returns the current platform identity. It is safe for unauthenticated
// callers because it contains only administrator-published display values.
func (s *Service) Branding() BrandingView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.branding
}

// Update validates and persists the operational settings shown under
// operations settings. Platform administrators and operations administrators
// both manage these values.
func (s *Service) Update(actor *model.User, input SettingsInput, meta common.RequestMeta) (*SettingsView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if input.DefaultMaxOrgs < 1 || input.DefaultMaxOrgs > maxSettingsOrgs {
		return nil, common.NewFieldError(400, "invalid_max_orgs", "Default organization limit must be between 1 and 100", map[string]string{"default_max_orgs": "Use 1-100"})
	}
	if input.TrialDailyLimit < 1 || input.TrialDailyLimit > maxSettingsDailyLimit {
		return nil, common.NewFieldError(400, "invalid_trial_daily_limit", "Trial daily limit must be between 1 and 1000000", map[string]string{"trial_daily_limit": "Use 1-1000000"})
	}
	if input.TrialRPM < 1 || input.TrialRPM > maxSettingsTrialRPM {
		return nil, common.NewFieldError(400, "invalid_trial_rpm", "Trial rate limit must be between 1 and 6000", map[string]string{"trial_rpm": "Use 1-6000 requests per minute"})
	}
	// A zero traffic default preserves the stored value so older clients keep
	// working. Positive values are validated against the shared bounds.
	current := s.View()
	// Monitoring intervals follow the same preserve-on-zero rule as the newer
	// traffic defaults.
	if input.ChannelMonitorIntervalMinutes == 0 {
		input.ChannelMonitorIntervalMinutes = current.ChannelMonitorIntervalMinutes
	}
	if input.SystemMonitorIntervalMinutes == 0 {
		input.SystemMonitorIntervalMinutes = current.SystemMonitorIntervalMinutes
	}
	if input.ChannelMonitorIntervalMinutes < minSettingsMonitorMinutes || input.ChannelMonitorIntervalMinutes > maxSettingsMonitorMinutes {
		return nil, common.NewFieldError(400, "invalid_channel_monitor_interval", "Channel monitoring interval must be between 1 and 1440 minutes", map[string]string{"channel_monitor_interval_minutes": "Use 1-1440 minutes"})
	}
	if input.SystemMonitorIntervalMinutes < minSettingsMonitorMinutes || input.SystemMonitorIntervalMinutes > maxSettingsMonitorMinutes {
		return nil, common.NewFieldError(400, "invalid_system_monitor_interval", "System monitoring interval must be between 1 and 1440 minutes", map[string]string{"system_monitor_interval_minutes": "Use 1-1440 minutes"})
	}
	// An omitted alert threshold keeps the current value; an explicit zero
	// disables that check. Percent values are 0-100, latency 0-3600000 ms.
	alertFields := []struct {
		name     string
		code     string
		value    *int
		current  int
		maxValue int
	}{
		{"alert_channel_success_rate_percent", "invalid_channel_alert_threshold", input.AlertChannelSuccessRatePercent, current.AlertChannelSuccessRatePercent, maxAlertPercent},
		{"alert_channel_latency_ms", "invalid_channel_alert_threshold", input.AlertChannelLatencyMS, current.AlertChannelLatencyMS, maxAlertLatencyMS},
		{"alert_disk_usage_percent", "invalid_disk_alert_threshold", input.AlertDiskUsagePercent, current.AlertDiskUsagePercent, maxAlertPercent},
		{"alert_memory_usage_percent", "invalid_memory_alert_threshold", input.AlertMemoryUsagePercent, current.AlertMemoryUsagePercent, maxAlertPercent},
	}
	resolvedAlerts := map[string]int{}
	for _, field := range alertFields {
		if field.value == nil {
			resolvedAlerts[field.name] = field.current
			continue
		}
		if *field.value < 0 || *field.value > field.maxValue {
			return nil, common.NewFieldError(400, field.code, "Alert thresholds accept 0-100 percent or 0-3600000 ms; zero disables the alert", map[string]string{field.name: "Use 0-100 percent or 0-3600000 ms"})
		}
		resolvedAlerts[field.name] = *field.value
	}
	if input.TenantDefaultRPM == 0 {
		input.TenantDefaultRPM = current.TenantDefaultRPM
	}
	if input.TenantDefaultTPM == 0 {
		input.TenantDefaultTPM = current.TenantDefaultTPM
	}
	if input.UserDefaultRPM == 0 {
		input.UserDefaultRPM = current.UserDefaultRPM
	}
	if input.UserDefaultTPM == 0 {
		input.UserDefaultTPM = current.UserDefaultTPM
	}
	if input.TenantDefaultRPM < 1 || input.TenantDefaultRPM > MaxTrafficRPM {
		return nil, common.NewFieldError(400, "invalid_tenant_default_rpm", "Tenant default rate limit must be between 1 and 1000000", map[string]string{"tenant_default_rpm": "Use 1-1000000 requests per minute"})
	}
	if input.TenantDefaultTPM < 1 || input.TenantDefaultTPM > MaxTrafficTPM {
		return nil, common.NewFieldError(400, "invalid_tenant_default_tpm", "Tenant default token limit must be between 1 and 1000000000", map[string]string{"tenant_default_tpm": "Use 1-1000000000 tokens per minute"})
	}
	if input.UserDefaultRPM < 1 || input.UserDefaultRPM > MaxTrafficRPM {
		return nil, common.NewFieldError(400, "invalid_user_default_rpm", "Personal default rate limit must be between 1 and 1000000", map[string]string{"user_default_rpm": "Use 1-1000000 requests per minute"})
	}
	if input.UserDefaultTPM < 1 || input.UserDefaultTPM > MaxTrafficTPM {
		return nil, common.NewFieldError(400, "invalid_user_default_tpm", "Personal default token limit must be between 1 and 1000000000", map[string]string{"user_default_tpm": "Use 1-1000000000 tokens per minute"})
	}
	if err := s.validateTrafficDefaults(input.TenantDefaultRPM, input.TenantDefaultTPM, input.UserDefaultRPM, input.UserDefaultTPM); err != nil {
		return nil, err
	}
	rows := []model.SystemSetting{
		{Key: settingMaxOrgs, Value: strconv.FormatInt(input.DefaultMaxOrgs, 10)},
		{Key: settingTrialDailyLimit, Value: strconv.Itoa(input.TrialDailyLimit)},
		{Key: settingTrialRPM, Value: strconv.Itoa(input.TrialRPM)},
		{Key: settingTrialRequireLogin, Value: strconv.FormatBool(input.TrialRequireLogin)},
		{Key: settingStoreRequestPayloads, Value: strconv.FormatBool(input.StoreRequestPayloads)},
		{Key: settingBYOKEnabled, Value: strconv.FormatBool(input.BYOKEnabled)},
		{Key: settingTenantDefaultRPM, Value: strconv.Itoa(input.TenantDefaultRPM)},
		{Key: settingTenantDefaultTPM, Value: strconv.Itoa(input.TenantDefaultTPM)},
		{Key: settingUserDefaultRPM, Value: strconv.Itoa(input.UserDefaultRPM)},
		{Key: settingUserDefaultTPM, Value: strconv.Itoa(input.UserDefaultTPM)},
		{Key: settingChannelMonitorIntervalMinutes, Value: strconv.Itoa(input.ChannelMonitorIntervalMinutes)},
		{Key: settingSystemMonitorIntervalMinutes, Value: strconv.Itoa(input.SystemMonitorIntervalMinutes)},
		{Key: settingAlertChannelSuccessRatePercent, Value: strconv.Itoa(resolvedAlerts["alert_channel_success_rate_percent"])},
		{Key: settingAlertChannelLatencyMS, Value: strconv.Itoa(resolvedAlerts["alert_channel_latency_ms"])},
		{Key: settingAlertDiskUsagePercent, Value: strconv.Itoa(resolvedAlerts["alert_disk_usage_percent"])},
		{Key: settingAlertMemoryUsagePercent, Value: strconv.Itoa(resolvedAlerts["alert_memory_usage_percent"])},
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.values = SettingsView{
		DefaultMaxOrgs:       input.DefaultMaxOrgs,
		TrialDailyLimit:      input.TrialDailyLimit,
		TrialRPM:             input.TrialRPM,
		TrialRequireLogin:    input.TrialRequireLogin,
		StoreRequestPayloads: input.StoreRequestPayloads,
		BYOKEnabled:          input.BYOKEnabled,
		TenantDefaultRPM:     input.TenantDefaultRPM,
		TenantDefaultTPM:     input.TenantDefaultTPM,
		UserDefaultRPM:       input.UserDefaultRPM,
		UserDefaultTPM:       input.UserDefaultTPM,

		ChannelMonitorIntervalMinutes: input.ChannelMonitorIntervalMinutes,
		SystemMonitorIntervalMinutes:  input.SystemMonitorIntervalMinutes,

		AlertChannelSuccessRatePercent: resolvedAlerts["alert_channel_success_rate_percent"],
		AlertChannelLatencyMS:          resolvedAlerts["alert_channel_latency_ms"],
		AlertDiskUsagePercent:          resolvedAlerts["alert_disk_usage_percent"],
		AlertMemoryUsagePercent:        resolvedAlerts["alert_memory_usage_percent"],
	}
	view := s.values
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.update", map[string]any{
		"default_max_orgs":                   view.DefaultMaxOrgs,
		"trial_daily_limit":                  view.TrialDailyLimit,
		"trial_rpm":                          view.TrialRPM,
		"trial_require_login":                view.TrialRequireLogin,
		"store_request_payloads":             view.StoreRequestPayloads,
		"byok_enabled":                       view.BYOKEnabled,
		"tenant_default_rpm":                 view.TenantDefaultRPM,
		"tenant_default_tpm":                 view.TenantDefaultTPM,
		"user_default_rpm":                   view.UserDefaultRPM,
		"user_default_tpm":                   view.UserDefaultTPM,
		"channel_monitor_interval_minutes":   view.ChannelMonitorIntervalMinutes,
		"system_monitor_interval_minutes":    view.SystemMonitorIntervalMinutes,
		"alert_channel_success_rate_percent": view.AlertChannelSuccessRatePercent,
		"alert_channel_latency_ms":           view.AlertChannelLatencyMS,
		"alert_disk_usage_percent":           view.AlertDiskUsagePercent,
		"alert_memory_usage_percent":         view.AlertMemoryUsagePercent,
	}, meta)
	return &view, nil
}

// UpdateSecurity validates and persists the login-security settings. Only the
// platform administrator may change them, even if the settings menu was
// delegated to another role.
func (s *Service) UpdateSecurity(actor *model.User, input SecurityInput, meta common.RequestMeta) (*SecurityView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	if input.SessionIdleMinutes < minSettingsSessionIdleMinutes || input.SessionIdleMinutes > maxSettingsSessionIdleMinutes {
		return nil, common.NewFieldError(400, "invalid_session_idle", "Idle session timeout must be between 5 minutes and 7 days", map[string]string{"session_idle_minutes": "Use 5-10080 minutes"})
	}
	if input.SessionAbsoluteHours < minSettingsSessionAbsoluteHours || input.SessionAbsoluteHours > maxSettingsSessionAbsoluteHours {
		return nil, common.NewFieldError(400, "invalid_session_absolute", "Absolute session lifetime must be between 1 hour and 365 days", map[string]string{"session_absolute_hours": "Use 1-8760 hours"})
	}
	if input.SessionIdleMinutes > input.SessionAbsoluteHours*60 {
		return nil, common.NewFieldError(400, "invalid_session_idle", "The idle timeout cannot be longer than the absolute session lifetime", map[string]string{"session_idle_minutes": "Must not exceed the absolute lifetime"})
	}
	view := SecurityView{
		SessionIdleMinutes:   input.SessionIdleMinutes,
		SessionAbsoluteHours: input.SessionAbsoluteHours,
		CaptchaRequired:      input.CaptchaRequired,
	}
	rows := []model.SystemSetting{
		{Key: settingSessionIdleMinutes, Value: strconv.Itoa(view.SessionIdleMinutes)},
		{Key: settingSessionAbsoluteHours, Value: strconv.Itoa(view.SessionAbsoluteHours)},
		{Key: settingCaptchaRequired, Value: strconv.FormatBool(view.CaptchaRequired)},
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.security = view
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.security_update", map[string]any{
		"session_idle_minutes":   view.SessionIdleMinutes,
		"session_absolute_hours": view.SessionAbsoluteHours,
		"captcha_required":       view.CaptchaRequired,
	}, meta)
	return &view, nil
}

// UpdatePassword validates and persists the password policy. Only the platform
// administrator may change it. The rotation interval is advisory and is never
// used to block a sign-in.
func (s *Service) UpdatePassword(actor *model.User, input PasswordInput, meta common.RequestMeta) (*PasswordView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	if input.MinLength < minSettingsPasswordLength || input.MinLength > maxSettingsPasswordLength {
		return nil, common.NewFieldError(400, "invalid_password_length", "Minimum password length must be between 8 and 128 characters", map[string]string{"min_length": "Use 8-128 characters"})
	}
	if input.ExpiryDays < 0 || input.ExpiryDays > maxSettingsPasswordExpiryDay {
		return nil, common.NewFieldError(400, "invalid_password_expiry", "Password rotation interval must be between 0 and 3650 days", map[string]string{"expiry_days": "Use 0-3650 days"})
	}
	view := PasswordView{
		MinLength:     input.MinLength,
		RequireLetter: input.RequireLetter,
		RequireDigit:  input.RequireDigit,
		RequireSymbol: input.RequireSymbol,
		AllowChinese:  input.AllowChinese,
		ExpiryDays:    input.ExpiryDays,
	}
	rows := []model.SystemSetting{
		{Key: settingPasswordMinLength, Value: strconv.Itoa(view.MinLength)},
		{Key: settingPasswordRequireLetter, Value: strconv.FormatBool(view.RequireLetter)},
		{Key: settingPasswordRequireDigit, Value: strconv.FormatBool(view.RequireDigit)},
		{Key: settingPasswordRequireSymbol, Value: strconv.FormatBool(view.RequireSymbol)},
		{Key: settingPasswordAllowChinese, Value: strconv.FormatBool(view.AllowChinese)},
		{Key: settingPasswordExpiryDays, Value: strconv.Itoa(view.ExpiryDays)},
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.password = view
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.password_update", map[string]any{
		"min_length":     view.MinLength,
		"require_letter": view.RequireLetter,
		"require_digit":  view.RequireDigit,
		"require_symbol": view.RequireSymbol,
		"allow_chinese":  view.AllowChinese,
		"expiry_days":    view.ExpiryDays,
	}, meta)
	return &view, nil
}

// UpdateRegistration persists the public registration options. Enabling email
// self-registration is also checked against the SMTP configuration by the API
// so users are never shown a sign-up form that cannot send a code.
func (s *Service) UpdateRegistration(actor *model.User, input RegistrationInput, meta common.RequestMeta) (*RegistrationView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	view := RegistrationView{EmailSelfRegistration: input.EmailSelfRegistration}
	row := model.SystemSetting{Key: settingRegistrationEmailEnabled, Value: strconv.FormatBool(view.EmailSelfRegistration)}
	if err := s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.register = view
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.registration_update", map[string]any{
		"email_self_registration": view.EmailSelfRegistration,
	}, meta)
	return &view, nil
}

// UpdateBranding validates and persists the platform identity. Names are
// trimmed and at least one language must be present so headers never render
// blank. The copyright may contain {year} and {name} placeholders.
func (s *Service) UpdateBranding(actor *model.User, input BrandingInput, meta common.RequestMeta) (*BrandingView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	zh := strings.TrimSpace(input.PlatformNameZh)
	en := strings.TrimSpace(input.PlatformNameEn)
	if zh == "" && en == "" {
		return nil, common.NewFieldError(400, "invalid_branding_name", "Enter a platform name in Chinese or English", map[string]string{"platform_name_zh": "Enter a platform name"})
	}
	if utf8.RuneCountInString(zh) > maxBrandingNameRunes {
		return nil, common.NewFieldError(400, "invalid_branding_name", "Platform name must be at most 64 characters", map[string]string{"platform_name_zh": "Use at most 64 characters"})
	}
	if utf8.RuneCountInString(en) > maxBrandingNameRunes {
		return nil, common.NewFieldError(400, "invalid_branding_name", "Platform name must be at most 64 characters", map[string]string{"platform_name_en": "Use at most 64 characters"})
	}
	copyright := strings.TrimSpace(input.Copyright)
	if utf8.RuneCountInString(copyright) > maxBrandingCopyrightRunes {
		return nil, common.NewFieldError(400, "invalid_branding_copyright", "Copyright must be at most 200 characters", map[string]string{"copyright": "Use at most 200 characters"})
	}
	logo, err := normalizeBrandingLogo(input.LogoURL)
	if err != nil {
		return nil, err
	}
	view := BrandingView{
		PlatformNameZh: zh,
		PlatformNameEn: en,
		LogoURL:        logo,
		Copyright:      copyright,
	}
	rows := []model.SystemSetting{
		{Key: settingBrandingNameZh, Value: view.PlatformNameZh},
		{Key: settingBrandingNameEn, Value: view.PlatformNameEn},
		{Key: settingBrandingLogo, Value: view.LogoURL},
		{Key: settingBrandingCopyright, Value: view.Copyright},
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.branding = view
	s.mu.Unlock()
	s.audit.Record(actor, nil, "branding.update", map[string]any{
		"platform_name_zh": view.PlatformNameZh,
		"platform_name_en": view.PlatformNameEn,
		"has_logo":         view.LogoURL != "",
		"copyright":        view.Copyright,
	}, meta)
	return &view, nil
}

func invalidBrandingLogoError() error {
	return common.NewFieldError(400, "invalid_branding_logo", "The logo must be an http(s) URL or an uploaded image of at most 256 KB", map[string]string{"logo_url": "Use an http(s) URL or upload an image up to 256 KB"})
}

// normalizeBrandingLogo accepts an empty value, a self-hosted or remote image
// URL, or a base64 image data URL. Only image MIME types are allowed so the
// value can be rendered safely in an <img> tag.
func normalizeBrandingLogo(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, "data:") {
		header, encoded, ok := strings.Cut(value, ",")
		if !ok {
			return "", invalidBrandingLogoError()
		}
		mime, _, _ := strings.Cut(strings.TrimPrefix(header, "data:"), ";")
		switch mime {
		case "image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml":
		default:
			return "", invalidBrandingLogoError()
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) == 0 || len(data) > maxBrandingLogoBytes {
			return "", invalidBrandingLogoError()
		}
		return value, nil
	}
	if len(value) > maxBrandingLogoURL {
		return "", invalidBrandingLogoError()
	}
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(value, "/") {
		return "", invalidBrandingLogoError()
	}
	return value, nil
}
