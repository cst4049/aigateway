package service

import (
	"encoding/base64"
	"log"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"org-portal/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	settingMaxOrgs           = "default_max_orgs"
	settingTrialDailyLimit   = "trial_daily_limit"
	settingTrialRPM          = "trial_rpm"
	settingTrialRequireLogin = "trial_require_login"
	// settingStoreRequestPayloads controls whether LLM call bodies are stored
	// in usage_payloads. It is deliberately off by default because prompts and
	// completions may contain sensitive user content.
	settingStoreRequestPayloads = "store_request_payloads"

	settingBrandingNameZh    = "branding_name_zh"
	settingBrandingNameEn    = "branding_name_en"
	settingBrandingLogo      = "branding_logo_url"
	settingBrandingCopyright = "branding_copyright"

	maxSettingsOrgs       = 100
	maxSettingsDailyLimit = 1000000
	maxSettingsTrialRPM   = 6000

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
}

type SettingsInput struct {
	DefaultMaxOrgs       int64
	TrialDailyLimit      int
	TrialRPM             int
	TrialRequireLogin    bool
	StoreRequestPayloads bool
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
	branding BrandingView
	menus    map[string][]string
}

func NewSettingsService(db *gorm.DB, audit *AuditService, maxOrgs, trialDailyLimit, trialRPM int, storeRequestPayloads bool) *SettingsService {
	if maxOrgs < 1 {
		maxOrgs = 3
	}
	if trialDailyLimit < 1 {
		trialDailyLimit = 100
	}
	if trialRPM < 1 {
		trialRPM = 30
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

func (s *SettingsService) StoreRequestPayloads() bool {
	return s.View().StoreRequestPayloads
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
	rows := []model.SystemSetting{
		{Key: settingMaxOrgs, Value: strconv.FormatInt(input.DefaultMaxOrgs, 10)},
		{Key: settingTrialDailyLimit, Value: strconv.Itoa(input.TrialDailyLimit)},
		{Key: settingTrialRPM, Value: strconv.Itoa(input.TrialRPM)},
		{Key: settingTrialRequireLogin, Value: strconv.FormatBool(input.TrialRequireLogin)},
		{Key: settingStoreRequestPayloads, Value: strconv.FormatBool(input.StoreRequestPayloads)},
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
	}
	view := s.values
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.update", "settings", "global", map[string]any{
		"default_max_orgs":       view.DefaultMaxOrgs,
		"trial_daily_limit":      view.TrialDailyLimit,
		"trial_rpm":              view.TrialRPM,
		"trial_require_login":    view.TrialRequireLogin,
		"store_request_payloads": view.StoreRequestPayloads,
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
