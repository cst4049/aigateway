package service

import (
	"encoding/base64"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"org-portal/internal/model"
	"org-portal/internal/security"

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
	// settingDefaultModelRoutingStrategy is no longer editable. It is kept so
	// stored rows from before the routing policy rework are ignored quietly
	// instead of failing the numeric parser.
	settingDefaultModelRoutingStrategy = "default_model_routing_strategy"

	// Login security settings. Session lifetimes are stored in minutes and
	// hours so administrators can tune them without a restart; both are
	// enforced by the auth service on every request.
	settingSessionIdleMinutes   = "session_idle_minutes"
	settingSessionAbsoluteHours = "session_absolute_hours"
	settingMFAPolicy            = "mfa_policy"
	// settingCaptchaRequired turns on the graphical captcha on the sign-in
	// form. It is the lightweight sign-in verification option offered next to
	// leaving the extra check off.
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

	// MFAPolicyOptional lets accounts enroll at will. The required policies
	// make enrollment mandatory for staff accounts or for every account.
	MFAPolicyOptional      = "optional"
	MFAPolicyRequiredStaff = "required_staff"
	MFAPolicyRequiredAll   = "required_all"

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
	defaultTenantTPM = 100000
	defaultUserRPM   = 10000
	defaultUserTPM   = 10000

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
	TenantDefaultRPM     int   `json:"tenant_default_rpm"`
	TenantDefaultTPM     int   `json:"tenant_default_tpm"`
	UserDefaultRPM       int   `json:"user_default_rpm"`
	UserDefaultTPM       int   `json:"user_default_tpm"`
}

type SettingsInput struct {
	DefaultMaxOrgs       int64
	TrialDailyLimit      int
	TrialRPM             int
	TrialRequireLogin    bool
	StoreRequestPayloads bool
	// A zero traffic default keeps the current value, so callers written
	// before traffic control existed do not reset it.
	TenantDefaultRPM int
	TenantDefaultTPM int
	UserDefaultRPM   int
	UserDefaultTPM   int
}

// SecurityView is the login-security configuration shared by the settings
// editor and the auth service.
type SecurityView struct {
	SessionIdleMinutes   int    `json:"session_idle_minutes"`
	SessionAbsoluteHours int    `json:"session_absolute_hours"`
	MFAPolicy            string `json:"mfa_policy"`
	CaptchaRequired      bool   `json:"captcha_required"`
}

type SecurityInput struct {
	SessionIdleMinutes   int
	SessionAbsoluteHours int
	MFAPolicy            string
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

// SettingsService holds platform-wide limits that administrators can change at
// runtime. Values live in memory after load; updates are written through to
// the system_settings table and become visible to the running process
// immediately.
type SettingsService struct {
	db       *gorm.DB
	audit    *AuditService
	mu       sync.RWMutex
	values   SettingsView
	security SecurityView
	password PasswordView
	register RegistrationView
	branding BrandingView
	menus    map[string][]string
}

func NewSettingsService(db *gorm.DB, audit *AuditService, maxOrgs, trialDailyLimit, trialRPM int, storeRequestPayloads bool, sessionIdle, sessionAbsolute time.Duration) *SettingsService {
	if maxOrgs < 1 {
		maxOrgs = 3
	}
	if trialDailyLimit < 1 {
		trialDailyLimit = 100
	}
	if trialRPM < 1 {
		trialRPM = 30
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
	service := &SettingsService{
		db:    db,
		audit: audit,
		values: SettingsView{
			DefaultMaxOrgs:       int64(maxOrgs),
			TrialDailyLimit:      trialDailyLimit,
			TrialRPM:             trialRPM,
			TrialRequireLogin:    false,
			StoreRequestPayloads: storeRequestPayloads,
			TenantDefaultRPM:     defaultTenantRPM,
			TenantDefaultTPM:     defaultTenantTPM,
			UserDefaultRPM:       defaultUserRPM,
			UserDefaultTPM:       defaultUserTPM,
		},
		security: SecurityView{
			SessionIdleMinutes:   idleMinutes,
			SessionAbsoluteHours: absoluteHours,
			MFAPolicy:            MFAPolicyOptional,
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
func (s *SettingsService) apply(key, value string, roleMenuVersion int) {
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
	case settingDefaultModelRoutingStrategy:
		// Retained so databases written before the routing policy rework keep
		// loading; automatic routing is now the fixed fallback.
		return
	case settingMFAPolicy:
		policy := strings.TrimSpace(value)
		if !validMFAPolicy(policy) {
			log.Printf("ignore invalid system setting %s=%q", key, value)
			return
		}
		s.security.MFAPolicy = policy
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

func (s *SettingsService) View() SettingsView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.values
}

func (s *SettingsService) MaxOrgs() int64 {
	return s.View().DefaultMaxOrgs
}

func (s *SettingsService) TrialDailyLimit() int {
	return s.View().TrialDailyLimit
}

func (s *SettingsService) TrialRPM() int {
	return s.View().TrialRPM
}

func (s *SettingsService) TrialRequireLogin() bool {
	return s.View().TrialRequireLogin
}

func (s *SettingsService) TenantDefaultRPM() int {
	return s.View().TenantDefaultRPM
}

func (s *SettingsService) TenantDefaultTPM() int {
	return s.View().TenantDefaultTPM
}

func (s *SettingsService) UserDefaultRPM() int {
	return s.View().UserDefaultRPM
}

func (s *SettingsService) UserDefaultTPM() int {
	return s.View().UserDefaultTPM
}

func (s *SettingsService) StoreRequestPayloads() bool {
	return s.View().StoreRequestPayloads
}

// Security returns the login-security configuration. The returned value is a
// copy safe for concurrent readers.
func (s *SettingsService) Security() SecurityView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.security
}

func (s *SettingsService) SessionIdleTTL() time.Duration {
	return time.Duration(s.Security().SessionIdleMinutes) * time.Minute
}

func (s *SettingsService) SessionAbsoluteTTL() time.Duration {
	return time.Duration(s.Security().SessionAbsoluteHours) * time.Hour
}

func (s *SettingsService) MFAPolicy() string {
	return s.Security().MFAPolicy
}

func (s *SettingsService) CaptchaRequired() bool {
	return s.Security().CaptchaRequired
}

// MFARequiredForRole reports whether the current policy makes two-factor
// authentication mandatory for the given platform role.
func (s *SettingsService) MFARequiredForRole(role string) bool {
	switch s.MFAPolicy() {
	case MFAPolicyRequiredAll:
		return true
	case MFAPolicyRequiredStaff:
		return model.IsStaffRole(role)
	default:
		return false
	}
}

func validMFAPolicy(policy string) bool {
	switch policy {
	case MFAPolicyOptional, MFAPolicyRequiredStaff, MFAPolicyRequiredAll:
		return true
	default:
		return false
	}
}

// Password returns the current password policy.
func (s *SettingsService) Password() PasswordView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.password
}

func (s *SettingsService) PasswordPolicy() security.PasswordPolicy {
	view := s.Password()
	return security.PasswordPolicy{
		MinLength:     view.MinLength,
		RequireLetter: view.RequireLetter,
		RequireDigit:  view.RequireDigit,
		RequireSymbol: view.RequireSymbol,
		AllowChinese:  view.AllowChinese,
	}
}

func (s *SettingsService) PasswordExpiryDays() int {
	return s.Password().ExpiryDays
}

// PasswordExpired reports whether the account is past the advisory rotation
// interval. It never blocks access: accounts without a recorded change time
// (created before rotation tracking) are treated as not expired.
func (s *SettingsService) PasswordExpired(user *model.User) bool {
	days := s.PasswordExpiryDays()
	if days <= 0 || user == nil || user.PasswordChangedAt == nil {
		return false
	}
	return time.Now().After(user.PasswordChangedAt.AddDate(0, 0, days))
}

func (s *SettingsService) PasswordExpiresAt(user *model.User) *time.Time {
	days := s.PasswordExpiryDays()
	if days <= 0 || user == nil || user.PasswordChangedAt == nil {
		return nil
	}
	expires := user.PasswordChangedAt.AddDate(0, 0, days)
	return &expires
}

// Registration returns the public sign-up configuration.
func (s *SettingsService) Registration() RegistrationView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.register
}

func (s *SettingsService) EmailSelfRegistration() bool {
	return s.Registration().EmailSelfRegistration
}

// Branding returns the current platform identity. It is safe for unauthenticated
// callers because it contains only administrator-published display values.
func (s *SettingsService) Branding() BrandingView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.branding
}

// Update validates and persists the operational settings shown under
// operations settings. Platform administrators and operations administrators
// both manage these values.
func (s *SettingsService) Update(actor *model.User, input SettingsInput, meta RequestMeta) (*SettingsView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	if input.DefaultMaxOrgs < 1 || input.DefaultMaxOrgs > maxSettingsOrgs {
		return nil, NewFieldError(400, "invalid_max_orgs", "Default organization limit must be between 1 and 100", map[string]string{"default_max_orgs": "Use 1-100"})
	}
	if input.TrialDailyLimit < 1 || input.TrialDailyLimit > maxSettingsDailyLimit {
		return nil, NewFieldError(400, "invalid_trial_daily_limit", "Trial daily limit must be between 1 and 1000000", map[string]string{"trial_daily_limit": "Use 1-1000000"})
	}
	if input.TrialRPM < 1 || input.TrialRPM > maxSettingsTrialRPM {
		return nil, NewFieldError(400, "invalid_trial_rpm", "Trial rate limit must be between 1 and 6000", map[string]string{"trial_rpm": "Use 1-6000 requests per minute"})
	}
	// A zero traffic default preserves the stored value so older clients keep
	// working. Positive values are validated against the shared bounds.
	current := s.View()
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
		return nil, NewFieldError(400, "invalid_tenant_default_rpm", "Tenant default rate limit must be between 1 and 1000000", map[string]string{"tenant_default_rpm": "Use 1-1000000 requests per minute"})
	}
	if input.TenantDefaultTPM < 1 || input.TenantDefaultTPM > MaxTrafficTPM {
		return nil, NewFieldError(400, "invalid_tenant_default_tpm", "Tenant default token limit must be between 1 and 1000000000", map[string]string{"tenant_default_tpm": "Use 1-1000000000 tokens per minute"})
	}
	if input.UserDefaultRPM < 1 || input.UserDefaultRPM > MaxTrafficRPM {
		return nil, NewFieldError(400, "invalid_user_default_rpm", "Personal default rate limit must be between 1 and 1000000", map[string]string{"user_default_rpm": "Use 1-1000000 requests per minute"})
	}
	if input.UserDefaultTPM < 1 || input.UserDefaultTPM > MaxTrafficTPM {
		return nil, NewFieldError(400, "invalid_user_default_tpm", "Personal default token limit must be between 1 and 1000000000", map[string]string{"user_default_tpm": "Use 1-1000000000 tokens per minute"})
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
		{Key: settingTenantDefaultRPM, Value: strconv.Itoa(input.TenantDefaultRPM)},
		{Key: settingTenantDefaultTPM, Value: strconv.Itoa(input.TenantDefaultTPM)},
		{Key: settingUserDefaultRPM, Value: strconv.Itoa(input.UserDefaultRPM)},
		{Key: settingUserDefaultTPM, Value: strconv.Itoa(input.UserDefaultTPM)},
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
		TenantDefaultRPM:     input.TenantDefaultRPM,
		TenantDefaultTPM:     input.TenantDefaultTPM,
		UserDefaultRPM:       input.UserDefaultRPM,
		UserDefaultTPM:       input.UserDefaultTPM,
	}
	view := s.values
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.update", "settings", "global", map[string]any{
		"default_max_orgs":       view.DefaultMaxOrgs,
		"trial_daily_limit":      view.TrialDailyLimit,
		"trial_rpm":              view.TrialRPM,
		"trial_require_login":    view.TrialRequireLogin,
		"store_request_payloads": view.StoreRequestPayloads,
		"tenant_default_rpm":     view.TenantDefaultRPM,
		"tenant_default_tpm":     view.TenantDefaultTPM,
		"user_default_rpm":       view.UserDefaultRPM,
		"user_default_tpm":       view.UserDefaultTPM,
	}, meta)
	return &view, nil
}

// UpdateSecurity validates and persists the login-security settings. Only the
// platform administrator may change them, even if the settings menu was
// delegated to another role.
func (s *SettingsService) UpdateSecurity(actor *model.User, input SecurityInput, meta RequestMeta) (*SecurityView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, ErrForbidden
	}
	if input.SessionIdleMinutes < minSettingsSessionIdleMinutes || input.SessionIdleMinutes > maxSettingsSessionIdleMinutes {
		return nil, NewFieldError(400, "invalid_session_idle", "Idle session timeout must be between 5 minutes and 7 days", map[string]string{"session_idle_minutes": "Use 5-10080 minutes"})
	}
	if input.SessionAbsoluteHours < minSettingsSessionAbsoluteHours || input.SessionAbsoluteHours > maxSettingsSessionAbsoluteHours {
		return nil, NewFieldError(400, "invalid_session_absolute", "Absolute session lifetime must be between 1 hour and 365 days", map[string]string{"session_absolute_hours": "Use 1-8760 hours"})
	}
	if input.SessionIdleMinutes > input.SessionAbsoluteHours*60 {
		return nil, NewFieldError(400, "invalid_session_idle", "The idle timeout cannot be longer than the absolute session lifetime", map[string]string{"session_idle_minutes": "Must not exceed the absolute lifetime"})
	}
	policy := strings.TrimSpace(input.MFAPolicy)
	if !validMFAPolicy(policy) {
		return nil, NewFieldError(400, "invalid_mfa_policy", "Choose a supported multi-factor policy", map[string]string{"mfa_policy": "Choose a supported policy"})
	}
	view := SecurityView{
		SessionIdleMinutes:   input.SessionIdleMinutes,
		SessionAbsoluteHours: input.SessionAbsoluteHours,
		MFAPolicy:            policy,
		CaptchaRequired:      input.CaptchaRequired,
	}
	rows := []model.SystemSetting{
		{Key: settingSessionIdleMinutes, Value: strconv.Itoa(view.SessionIdleMinutes)},
		{Key: settingSessionAbsoluteHours, Value: strconv.Itoa(view.SessionAbsoluteHours)},
		{Key: settingMFAPolicy, Value: view.MFAPolicy},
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
	s.audit.Record(actor, nil, "settings.security_update", "settings", "login_security", map[string]any{
		"session_idle_minutes":   view.SessionIdleMinutes,
		"session_absolute_hours": view.SessionAbsoluteHours,
		"mfa_policy":             view.MFAPolicy,
		"captcha_required":       view.CaptchaRequired,
	}, meta)
	return &view, nil
}

// UpdatePassword validates and persists the password policy. Only the platform
// administrator may change it. The rotation interval is advisory and is never
// used to block a sign-in.
func (s *SettingsService) UpdatePassword(actor *model.User, input PasswordInput, meta RequestMeta) (*PasswordView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, ErrForbidden
	}
	if input.MinLength < minSettingsPasswordLength || input.MinLength > maxSettingsPasswordLength {
		return nil, NewFieldError(400, "invalid_password_length", "Minimum password length must be between 8 and 128 characters", map[string]string{"min_length": "Use 8-128 characters"})
	}
	if input.ExpiryDays < 0 || input.ExpiryDays > maxSettingsPasswordExpiryDay {
		return nil, NewFieldError(400, "invalid_password_expiry", "Password rotation interval must be between 0 and 3650 days", map[string]string{"expiry_days": "Use 0-3650 days"})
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
	s.audit.Record(actor, nil, "settings.password_update", "settings", "password_policy", map[string]any{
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
func (s *SettingsService) UpdateRegistration(actor *model.User, input RegistrationInput, meta RequestMeta) (*RegistrationView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, ErrForbidden
	}
	view := RegistrationView{EmailSelfRegistration: input.EmailSelfRegistration}
	row := model.SystemSetting{Key: settingRegistrationEmailEnabled, Value: strconv.FormatBool(view.EmailSelfRegistration)}
	if err := s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.register = view
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.registration_update", "settings", "registration", map[string]any{
		"email_self_registration": view.EmailSelfRegistration,
	}, meta)
	return &view, nil
}

// UpdateBranding validates and persists the platform identity. Names are
// trimmed and at least one language must be present so headers never render
// blank. The copyright may contain {year} and {name} placeholders.
func (s *SettingsService) UpdateBranding(actor *model.User, input BrandingInput, meta RequestMeta) (*BrandingView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	zh := strings.TrimSpace(input.PlatformNameZh)
	en := strings.TrimSpace(input.PlatformNameEn)
	if zh == "" && en == "" {
		return nil, NewFieldError(400, "invalid_branding_name", "Enter a platform name in Chinese or English", map[string]string{"platform_name_zh": "Enter a platform name"})
	}
	if utf8.RuneCountInString(zh) > maxBrandingNameRunes {
		return nil, NewFieldError(400, "invalid_branding_name", "Platform name must be at most 64 characters", map[string]string{"platform_name_zh": "Use at most 64 characters"})
	}
	if utf8.RuneCountInString(en) > maxBrandingNameRunes {
		return nil, NewFieldError(400, "invalid_branding_name", "Platform name must be at most 64 characters", map[string]string{"platform_name_en": "Use at most 64 characters"})
	}
	copyright := strings.TrimSpace(input.Copyright)
	if utf8.RuneCountInString(copyright) > maxBrandingCopyrightRunes {
		return nil, NewFieldError(400, "invalid_branding_copyright", "Copyright must be at most 200 characters", map[string]string{"copyright": "Use at most 200 characters"})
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
	s.audit.Record(actor, nil, "branding.update", "branding", "global", map[string]any{
		"platform_name_zh": view.PlatformNameZh,
		"platform_name_en": view.PlatformNameEn,
		"has_logo":         view.LogoURL != "",
		"copyright":        view.Copyright,
	}, meta)
	return &view, nil
}

func invalidBrandingLogoError() error {
	return NewFieldError(400, "invalid_branding_logo", "The logo must be an http(s) URL or an uploaded image of at most 256 KB", map[string]string{"logo_url": "Use an http(s) URL or upload an image up to 256 KB"})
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
