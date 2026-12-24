package api

import (
	"net/http"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// handleGetOpsSettings returns the operational settings edited from the
// operations settings page.
func (a *App) handleGetOpsSettings(c *gin.Context) {
	respond(c, http.StatusOK, a.settings.View())
}

type settingsRequest struct {
	DefaultMaxOrgs                int64 `json:"default_max_orgs"`
	TrialDailyLimit               int   `json:"trial_daily_limit"`
	TrialRPM                      int   `json:"trial_rpm"`
	TrialRequireLogin             bool  `json:"trial_require_login"`
	StoreRequestPayloads          bool  `json:"store_request_payloads"`
	BYOKEnabled                   bool  `json:"byok_enabled"`
	TenantDefaultRPM              int   `json:"tenant_default_rpm"`
	TenantDefaultTPM              int   `json:"tenant_default_tpm"`
	UserDefaultRPM                int   `json:"user_default_rpm"`
	UserDefaultTPM                int   `json:"user_default_tpm"`
	ChannelMonitorIntervalMinutes int   `json:"channel_monitor_interval_minutes"`
	SystemMonitorIntervalMinutes  int   `json:"system_monitor_interval_minutes"`
	// Alert thresholds are pointers so an omitted field keeps the current
	// value, while an explicit zero disables that check.
	AlertChannelSuccessRatePercent *int `json:"alert_channel_success_rate_percent"`
	AlertChannelLatencyMS          *int `json:"alert_channel_latency_ms"`
	AlertDiskUsagePercent          *int `json:"alert_disk_usage_percent"`
	AlertMemoryUsagePercent        *int `json:"alert_memory_usage_percent"`
}

func (a *App) handleUpdateOpsSettings(c *gin.Context) {
	var req settingsRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.settings.Update(currentUser(c), service.SettingsInput{
		DefaultMaxOrgs:                 req.DefaultMaxOrgs,
		TrialDailyLimit:                req.TrialDailyLimit,
		TrialRPM:                       req.TrialRPM,
		TrialRequireLogin:              req.TrialRequireLogin,
		StoreRequestPayloads:           req.StoreRequestPayloads,
		BYOKEnabled:                    req.BYOKEnabled,
		TenantDefaultRPM:               req.TenantDefaultRPM,
		TenantDefaultTPM:               req.TenantDefaultTPM,
		UserDefaultRPM:                 req.UserDefaultRPM,
		UserDefaultTPM:                 req.UserDefaultTPM,
		ChannelMonitorIntervalMinutes:  req.ChannelMonitorIntervalMinutes,
		SystemMonitorIntervalMinutes:   req.SystemMonitorIntervalMinutes,
		AlertChannelSuccessRatePercent: req.AlertChannelSuccessRatePercent,
		AlertChannelLatencyMS:          req.AlertChannelLatencyMS,
		AlertDiskUsagePercent:          req.AlertDiskUsagePercent,
		AlertMemoryUsagePercent:        req.AlertMemoryUsagePercent,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleGetSecuritySettings returns the login-security configuration shown in
// the System settings page.
func (a *App) handleGetSecuritySettings(c *gin.Context) {
	respond(c, http.StatusOK, a.settings.Security())
}

type securitySettingsRequest struct {
	SessionIdleMinutes   int  `json:"session_idle_minutes"`
	SessionAbsoluteHours int  `json:"session_absolute_hours"`
	CaptchaRequired      bool `json:"captcha_required"`
}

func (a *App) handleUpdateSecuritySettings(c *gin.Context) {
	var req securitySettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.settings.UpdateSecurity(currentUser(c), service.SecurityInput{
		SessionIdleMinutes:   req.SessionIdleMinutes,
		SessionAbsoluteHours: req.SessionAbsoluteHours,
		CaptchaRequired:      req.CaptchaRequired,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleGetPasswordPolicy returns the password rules edited under System
// settings.
func (a *App) handleGetPasswordPolicy(c *gin.Context) {
	respond(c, http.StatusOK, a.settings.Password())
}

type passwordPolicyRequest struct {
	MinLength     int  `json:"min_length"`
	RequireLetter bool `json:"require_letter"`
	RequireDigit  bool `json:"require_digit"`
	RequireSymbol bool `json:"require_symbol"`
	AllowChinese  bool `json:"allow_chinese"`
	ExpiryDays    int  `json:"expiry_days"`
}

func (a *App) handleUpdatePasswordPolicy(c *gin.Context) {
	var req passwordPolicyRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.settings.UpdatePassword(currentUser(c), service.PasswordInput{
		MinLength:     req.MinLength,
		RequireLetter: req.RequireLetter,
		RequireDigit:  req.RequireDigit,
		RequireSymbol: req.RequireSymbol,
		AllowChinese:  req.AllowChinese,
		ExpiryDays:    req.ExpiryDays,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleGetRegistrationSettings returns the public sign-up configuration and
// whether email delivery is ready.
func (a *App) handleGetRegistrationSettings(c *gin.Context) {
	view := a.settings.Registration()
	respond(c, http.StatusOK, gin.H{
		"email_self_registration": view.EmailSelfRegistration,
		"smtp_configured":         a.notify.SMTPConfigured(),
	})
}

type registrationSettingsRequest struct {
	EmailSelfRegistration bool `json:"email_self_registration"`
}

func (a *App) handleUpdateRegistrationSettings(c *gin.Context) {
	var req registrationSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.EmailSelfRegistration && !a.notify.SMTPConfigured() {
		fail(c, service.ErrEmailNotConfigured)
		return
	}
	view, err := a.settings.UpdateRegistration(currentUser(c), service.RegistrationInput{
		EmailSelfRegistration: req.EmailSelfRegistration,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{
		"email_self_registration": view.EmailSelfRegistration,
		"smtp_configured":         a.notify.SMTPConfigured(),
	})
}

// handleBranding returns the administrator-published platform identity. The
// same payload serves the public site and the admin editor.
func (a *App) handleBranding(c *gin.Context) {
	respond(c, http.StatusOK, a.settings.Branding())
}

type brandingRequest struct {
	PlatformNameZh string `json:"platform_name_zh"`
	PlatformNameEn string `json:"platform_name_en"`
	LogoURL        string `json:"logo_url"`
	Copyright      string `json:"copyright"`
}

func (a *App) handleUpdateBranding(c *gin.Context) {
	var req brandingRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.settings.UpdateBranding(currentUser(c), service.BrandingInput{
		PlatformNameZh: req.PlatformNameZh,
		PlatformNameEn: req.PlatformNameEn,
		LogoURL:        req.LogoURL,
		Copyright:      req.Copyright,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

type menuPermissionsResponse struct {
	Roles map[string][]string `json:"roles"`
}

// handleMenuPermissions returns the role-to-menu matrix. The platform
// administrator is included with every admin menu so the editor can display it
// as read-only.
func (a *App) handleMenuPermissions(c *gin.Context) {
	respond(c, http.StatusOK, menuPermissionsResponse{Roles: a.settings.MenuPermissions()})
}

type menuPermissionsRequest struct {
	Roles map[string][]string `json:"roles"`
}

func (a *App) handleUpdateMenuPermissions(c *gin.Context) {
	var req menuPermissionsRequest
	if !bindJSON(c, &req) {
		return
	}
	roles, err := a.settings.UpdateMenuPermissions(currentUser(c), req.Roles, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, menuPermissionsResponse{Roles: roles})
}
