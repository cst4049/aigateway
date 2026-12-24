package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

func (a *App) routes() {
	api := a.engine.Group("/api")
	api.GET("/health", func(c *gin.Context) {
		respond(c, http.StatusOK, gin.H{"status": "ok"})
	})
	api.POST("/auth/register", a.handleRegister)
	api.POST("/auth/register/code", a.handleRegisterCode)
	api.POST("/auth/login", a.handleLogin)
	api.GET("/auth/captcha", a.handleCaptcha)

	public := api.Group("/public", a.optionalSession())
	public.GET("/session", a.handlePublicSession)
	public.GET("/branding", a.handleBranding)
	public.GET("/auth-config", a.handleAuthConfig)
	public.GET("/models", a.handleCatalogModels)
	public.GET("/model-series", a.handlePublicModelSeries)
	public.GET("/model-filter-options", a.handlePublicModelFilterOptions)
	public.GET("/routes", a.handleCatalogRoutes)
	public.GET("/routes/:routeId", a.handleCatalogRoute)
	public.GET("/models/:modelId", a.handleCatalogModel)
	public.GET("/models/:modelId/health", a.handleModelHealth)
	public.POST("/trial/chat", a.handleTrialChat)
	public.POST("/trial/image", a.handleTrialImage)
	public.POST("/trial/compare", a.handleTrialModelComparison)

	api.POST("/v1/chat/completions", a.handleTokenChat)
	api.POST("/v1/images/generations", a.handleTokenImage)

	session := api.Group("")
	session.Use(a.sessionAuth(), a.csrfProtect())
	session.GET("/auth/session", a.handleSession)
	session.POST("/auth/logout", a.handleLogout)
	session.POST("/auth/password", a.handleChangePassword)

	secured := session.Group("")
	secured.Use(a.requirePasswordChanged())

	secured.GET("/auth/sessions", a.handleListSessions)
	secured.POST("/auth/sessions/revoke-others", a.handleRevokeOtherSessions)
	secured.DELETE("/auth/sessions/:sessionId", a.handleRevokeSession)

	secured.GET("/me/organizations", a.handleMyOrganizations)
	secured.PATCH("/me/profile", a.handleUpdateProfile)
	secured.GET("/me/applications", a.handleMyApplications)
	secured.POST("/me/applications", a.handleCreateApplication)
	secured.POST("/me/applications/:applicationId/cancel", a.handleCancelApplication)
	secured.POST("/me/join", a.handleJoinOrganization)
	secured.GET("/models", a.handleCatalogModels)
	secured.GET("/routes", a.handleCatalogRoutes)
	secured.GET("/routes/:routeId", a.handleCatalogRoute)
	secured.GET("/me/tokens", a.handleMyTokens)
	secured.POST("/me/tokens", a.handleCreateMyToken)
	secured.PATCH("/me/tokens/:tokenId", a.handleUpdateMyToken)
	secured.PATCH("/me/tokens/:tokenId/traffic", a.handleSetMyTokenTraffic)
	secured.DELETE("/me/tokens/:tokenId/traffic", a.handleDeleteMyTokenTraffic)
	secured.PATCH("/me/tokens/:tokenId/status", a.handleSetMyTokenStatus)
	secured.DELETE("/me/tokens/:tokenId", a.handleDeleteMyToken)
	secured.GET("/me/byok", a.handleGetBYOK)
	secured.POST("/me/byok/routes", a.handleCreateBYOKRoute)
	secured.PATCH("/me/byok/routes/:routeId", a.handleUpdateBYOKRoute)
	secured.PATCH("/me/byok/routes/:routeId/status", a.handleSetBYOKRouteStatus)
	secured.DELETE("/me/byok/routes/:routeId", a.handleDeleteBYOKRoute)
	secured.GET("/me/wallet", a.handleMyWallet)
	secured.GET("/me/usage", a.handleMyUsage)
	secured.GET("/me/overview", a.handleMyOverview)
	secured.GET("/me/trial/models", a.handleMyTrialModels)
	secured.POST("/me/trial/chat", a.handleMyTrialChat)
	secured.POST("/me/trial/image", a.handleMyTrialImage)
	secured.GET("/me/alert-rules", a.handleMyAlertRules)
	secured.POST("/me/alert-rules", a.handleSaveMyAlertRule)
	secured.PATCH("/me/alert-rules/:ruleId", a.handleUpdateMyAlertRule)
	secured.DELETE("/me/alert-rules/:ruleId", a.handleDeleteMyAlertRule)
	secured.GET("/me/alerts", a.handleMyAlerts)
	secured.GET("/me/alerts/unread-count", a.handleMyAlertUnreadCount)
	secured.POST("/me/alerts/read", a.handleMarkMyAlertsRead)
	secured.POST("/me/alerts/:alertId/read", a.handleMarkMyAlertRead)
	secured.DELETE("/me/alerts/:alertId", a.handleDeleteMyAlert)
	secured.GET("/announcements", a.handleListAnnouncements)
	secured.GET("/announcements/history", a.handleAnnouncementHistory)

	org := secured.Group("/orgs/:orgId")
	org.GET("", a.handleOrgView)
	org.PATCH("", a.handleUpdateOrganization)
	org.GET("/members", a.handleListMembers)
	org.PATCH("/members/:userId/role", a.handleSetMemberRole)
	org.PATCH("/members/:userId/unit", a.handleSetMemberUnit)
	org.DELETE("/members/:userId", a.handleRemoveMember)
	org.POST("/leave", a.handleLeaveOrganization)
	org.POST("/transfer-owner", a.handleTransferOwner)
	org.GET("/units", a.handleListUnits)
	org.POST("/units", a.handleCreateUnit)
	org.PATCH("/units/:unitId", a.handleRenameUnit)
	org.DELETE("/units/:unitId", a.handleDeleteUnit)
	org.GET("/invites", a.handleListInvites)
	org.POST("/invites", a.handleCreateInvite)
	org.DELETE("/invites/:inviteId", a.handleRevokeInvite)
	org.GET("/tokens", a.handleListTokens)
	org.POST("/tokens", a.handleCreateToken)
	org.PATCH("/tokens/:tokenId", a.handleUpdateToken)
	org.PATCH("/tokens/:tokenId/traffic", a.handleSetTokenTraffic)
	org.DELETE("/tokens/:tokenId/traffic", a.handleDeleteTokenTraffic)
	org.PATCH("/tokens/:tokenId/status", a.handleSetTokenStatus)
	org.DELETE("/tokens/:tokenId", a.handleDeleteToken)
	org.GET("/quota", a.handleOrgQuota)
	org.PATCH("/quota", a.handleSetOrgQuota)
	org.PATCH("/members/:userId/quota", a.handleSetMemberQuota)
	org.GET("/traffic", a.handleOrgTraffic)
	org.PATCH("/traffic/members/:userId", a.handleSetMemberTraffic)
	org.GET("/usage", a.handleOrgUsage)
	org.GET("/overview", a.handleOrgOverview)
	org.GET("/usage-overview", a.handleOrgUsageOverview)
	// Member view: the caller's own calls, allowance and online chat inside this
	// organization, isolated from every other member's data.
	org.GET("/me/overview", a.handleOrgMemberOverview)
	org.GET("/me/usage", a.handleOrgMemberUsage)
	org.POST("/me/trial/chat", a.handleOrgMemberTrialChat)
	org.POST("/me/trial/image", a.handleOrgMemberTrialImage)

	admin := secured.Group("/admin", a.requireStaff(), a.requireAdminMenu())
	admin.GET("/users", a.handleAdminListUsers)
	admin.POST("/users", a.handleAdminCreateUser)
	admin.GET("/users/:userId", a.handleAdminGetUser)
	admin.PATCH("/users/:userId/status", a.handleAdminSetUserStatus)
	admin.PATCH("/users/:userId/role", a.handleAdminSetUserRole)
	admin.POST("/users/:userId/reset-password", a.handleAdminResetPassword)
	admin.POST("/users/:userId/balance", a.handleAdminAdjustUserBalance)
	admin.POST("/users/:userId/recharge", a.handleAdminRechargeUser)
	admin.GET("/users/:userId/recharges", a.handleAdminUserRecharges)
	admin.GET("/organizations", a.handleAdminListOrganizations)
	admin.POST("/organizations", a.handleAdminCreateOrganization)
	admin.PATCH("/organizations/:orgId/status", a.handleAdminSetOrgStatus)
	admin.POST("/organizations/:orgId/balance", a.handleAdminAdjustOrgBalance)
	admin.POST("/organizations/:orgId/recharge", a.handleAdminRechargeOrg)
	admin.GET("/organizations/:orgId/recharges", a.handleAdminOrgRecharges)
	admin.GET("/recharges", a.handleAdminWalletRecords)
	admin.GET("/recharges/:transactionId/voucher", a.handleAdminRechargeVoucher)
	admin.POST("/organizations/:orgId/members", a.handleAdminAddMember)
	admin.POST("/organizations/:orgId/transfer-owner", a.handleAdminTransferOwner)
	admin.GET("/applications", a.handleAdminListApplications)
	admin.POST("/applications/:applicationId/review", a.handleAdminReviewApplication)
	admin.GET("/announcements", a.handleAdminListAnnouncements)
	admin.POST("/announcements", a.handleAdminCreateAnnouncement)
	admin.PATCH("/announcements/:announcementId", a.handleAdminUpdateAnnouncement)
	admin.PATCH("/announcements/:announcementId/status", a.handleAdminSetAnnouncementStatus)
	admin.PATCH("/announcements/:announcementId/pin", a.handleAdminSetAnnouncementPin)
	admin.DELETE("/announcements/:announcementId", a.handleAdminDeleteAnnouncement)
	admin.GET("/audit", a.handleAdminListAudit)
	admin.GET("/usage", a.handleAdminUsage)
	admin.GET("/usage/:usageId/payload", a.handleAdminUsagePayload)
	admin.GET("/overview", a.handleAdminOverview)
	admin.GET("/ops-settings", a.handleGetOpsSettings)
	admin.PATCH("/ops-settings", a.handleUpdateOpsSettings)
	admin.GET("/login-security", a.handleGetSecuritySettings)
	admin.PATCH("/login-security", a.handleUpdateSecuritySettings)
	admin.GET("/password-policy", a.handleGetPasswordPolicy)
	admin.PATCH("/password-policy", a.handleUpdatePasswordPolicy)
	admin.GET("/registration-settings", a.handleGetRegistrationSettings)
	admin.PATCH("/registration-settings", a.handleUpdateRegistrationSettings)
	admin.GET("/announcement-settings", a.handleGetNotificationSettings)
	admin.PATCH("/announcement-settings", a.handleUpdateNotificationSettings)
	admin.POST("/announcement-settings/test", a.handleTestNotification)
	admin.GET("/license", a.handleGetLicense)
	admin.POST("/license/import", a.handleImportLicense)
	admin.POST("/license/issue", a.handleIssueLicense)
	admin.GET("/branding", a.handleBranding)
	admin.PATCH("/branding", a.handleUpdateBranding)
	admin.GET("/permissions", a.handleMenuPermissions)
	admin.PATCH("/permissions", a.handleUpdateMenuPermissions)
	admin.GET("/channels", a.handleListChannels)
	admin.POST("/channels", a.handleCreateChannel)
	admin.GET("/channels/:channelId/health", a.handleChannelHealth)
	admin.PATCH("/channels/:channelId", a.handleUpdateChannel)
	admin.DELETE("/channels/:channelId", a.handleDeleteChannel)
	admin.GET("/monitor/health", a.handleMonitorHealth)
	admin.GET("/monitor/system", a.handleMonitorSystem)
	admin.GET("/system-alerts", a.handleListSystemAlerts)
	admin.GET("/models", a.handleListModels)
	admin.POST("/models", a.handleCreateModel)
	admin.PATCH("/models/:modelId", a.handleUpdateModel)
	admin.DELETE("/models/:modelId", a.handleDeleteModel)
	admin.GET("/routes", a.handleListSmartRoutes)
	admin.POST("/routes", a.handleCreateSmartRoute)
	admin.PATCH("/routes/:routeId", a.handleUpdateSmartRoute)
	admin.DELETE("/routes/:routeId", a.handleDeleteSmartRoute)
	admin.GET("/scheduling", a.handleListModelScheduling)
	admin.PATCH("/scheduling/:modelId", a.handleUpdateModelScheduling)
	admin.DELETE("/scheduling/:modelId", a.handleDeleteModelScheduling)
	admin.GET("/traffic", a.handleAdminTraffic)
	admin.GET("/traffic/tenants", a.handleAdminTrafficOptions)
	admin.PATCH("/traffic/organizations/:orgId", a.handleSetTenantTraffic)
	admin.GET("/traffic/users", a.handleAdminUserTrafficOptions)
	admin.PATCH("/traffic/users/:userId", a.handleSetUserTraffic)
	admin.GET("/model-series", a.handleListModelSeries)
	admin.POST("/model-series", a.handleCreateModelSeries)
	admin.PATCH("/model-series/:seriesId", a.handleUpdateModelSeries)
	admin.DELETE("/model-series/:seriesId", a.handleDeleteModelSeries)

	a.engine.NoRoute(a.serveWeb())
}

func (a *App) serveWeb() gin.HandlerFunc {
	root, err := filepath.Abs(a.cfg.WebDist)
	if err != nil {
		root = a.cfg.WebDist
	}
	index := filepath.Join(root, "index.html")
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": errorBody{Code: "not_found", Message: "Resource not found"}})
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": errorBody{Code: "not_found", Message: "Resource not found"}})
			return
		}
		if _, statErr := os.Stat(index); statErr != nil {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": errorBody{Code: "not_found", Message: "Resource not found"}})
			return
		}
		cleaned := filepath.Clean("/" + c.Request.URL.Path)
		candidate := filepath.Join(root, cleaned)
		if rel, relErr := filepath.Rel(root, candidate); relErr == nil && !strings.HasPrefix(rel, "..") {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				c.File(candidate)
				return
			}
		}
		// Generated images may be returned as provider URLs, so the image
		// policy allows HTTPS sources in addition to inline data URIs.
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		c.File(index)
	}
}
