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
	DefaultMaxOrgs       int64 `json:"default_max_orgs"`
	TrialDailyLimit      int   `json:"trial_daily_limit"`
	TrialRPM             int   `json:"trial_rpm"`
	TrialRequireLogin    bool  `json:"trial_require_login"`
	StoreRequestPayloads bool  `json:"store_request_payloads"`
}

func (a *App) handleUpdateOpsSettings(c *gin.Context) {
	var req settingsRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.settings.Update(currentUser(c), service.SettingsInput{
		DefaultMaxOrgs:       req.DefaultMaxOrgs,
		TrialDailyLimit:      req.TrialDailyLimit,
		TrialRPM:             req.TrialRPM,
		TrialRequireLogin:    req.TrialRequireLogin,
		StoreRequestPayloads: req.StoreRequestPayloads,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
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
