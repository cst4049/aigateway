package api

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

const (
	sessionCookie       = "org_portal_session"
	csrfHeader          = "X-CSRF-Token"
	ctxUserKey          = "current_user"
	ctxSessionKey       = "current_session"
	ctxSessionTokenKey  = "current_session_token"
	maxRequestBodyBytes = 1 << 20
)

func (a *App) securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		c.Header("Cross-Origin-Opener-Policy", "same-origin")
		if a.cfg.Production() {
			c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
	}
}

func (a *App) cors() gin.HandlerFunc {
	allowed := a.cfg.AllowedOrigins
	safeMethods := map[string]bool{http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		_, permitted := allowed[origin]
		if permitted {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, "+csrfHeader)
			c.Header("Access-Control-Expose-Headers", "X-Request-Id")
			c.Header("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			if !permitted {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		if safeMethods[c.Request.Method] {
			c.Next()
			return
		}
		if !permitted && !sameOrigin(origin, c.Request) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": errorBody{
				Code:    "origin_forbidden",
				Message: "Request origin is not allowed",
			}})
			return
		}
		c.Next()
	}
}

func (a *App) bodyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
		}
		c.Next()
	}
}

func (a *App) sessionAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(sessionCookie)
		if err != nil || raw == "" {
			fail(c, service.ErrUnauthorized)
			return
		}
		user, session, err := a.auth.ResolveSession(raw)
		if err != nil {
			a.clearSessionCookie(c)
			fail(c, err)
			return
		}
		c.Set(ctxUserKey, user)
		c.Set(ctxSessionKey, session)
		c.Set(ctxSessionTokenKey, raw)
		c.Next()
	}
}

// optionalSession attaches the session when present but lets anonymous
// requests through, for public pages that personalize their content.
func (a *App) optionalSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := c.Cookie(sessionCookie)
		if err != nil || raw == "" {
			c.Next()
			return
		}
		user, session, err := a.auth.ResolveSession(raw)
		if err != nil {
			a.clearSessionCookie(c)
			c.Next()
			return
		}
		c.Set(ctxUserKey, user)
		c.Set(ctxSessionKey, session)
		c.Set(ctxSessionTokenKey, raw)
		c.Next()
	}
}

func (a *App) csrfProtect() gin.HandlerFunc {
	safe := map[string]bool{http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true}
	return func(c *gin.Context) {
		if safe[c.Request.Method] {
			c.Next()
			return
		}
		raw := sessionToken(c)
		expected := security.DeriveCSRF(a.cfg.CSRFSecret, raw)
		provided := c.GetHeader(csrfHeader)
		if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": errorBody{
				Code:    "csrf_invalid",
				Message: "Security token is missing or invalid. Refresh the page and try again.",
			}})
			return
		}
		c.Next()
	}
}

// requireCSRF validates the double-submit token for session-authenticated
// unsafe requests handled outside the session group.
func (a *App) requireCSRF(c *gin.Context) bool {
	raw := sessionToken(c)
	expected := security.DeriveCSRF(a.cfg.CSRFSecret, raw)
	provided := c.GetHeader(csrfHeader)
	if expected == "" || provided == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		fail(c, service.NewError(403, "csrf_invalid", "Security token is missing or invalid. Refresh the page and try again."))
		return false
	}
	return true
}

func (a *App) requirePasswordChanged() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		if user != nil && user.MustChangePassword {
			fail(c, service.ErrPasswordChangeNeeded)
			return
		}
		c.Next()
	}
}

// requireMFAEnrolled keeps an account that must use two-factor authentication
// inside the session-level endpoints until enrollment is complete. The
// enrollment endpoints live outside this guard so they stay reachable.
func (a *App) requireMFAEnrolled() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		if user != nil && !user.MFAEnabled && a.settings.MFARequiredForRole(user.Role) {
			fail(c, service.ErrMFAEnrollmentNeeded)
			return
		}
		c.Next()
	}
}

func (a *App) requireStaff() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		if user == nil || !user.IsStaff() {
			fail(c, service.ErrForbidden)
			return
		}
		c.Next()
	}
}

// adminMenuPaths maps admin API routes to the sidebar menu that owns them.
// Applications and model series share a page with another menu, so they map to
// the menu whose screen edits them.
var adminMenuPaths = []struct {
	prefix string
	key    string
}{
	{"/admin/overview", service.MenuAdminOverview},
	{"/admin/branding", service.MenuAdminBranding},
	{"/admin/permissions", service.MenuAdminPermissions},
	{"/admin/models", service.MenuAdminModels},
	{"/admin/model-series", service.MenuAdminModels},
	{"/admin/channels", service.MenuAdminChannels},
	{"/admin/routes", service.MenuAdminRoutes},
	{"/admin/scheduling", service.MenuAdminScheduling},
	{"/admin/traffic", service.MenuAdminTraffic},
	{"/admin/organizations", service.MenuAdminOrganizations},
	{"/admin/applications", service.MenuAdminOrganizations},
	{"/admin/users", service.MenuAdminUsers},
	{"/admin/recharges", service.MenuAdminRecharges},
	{"/admin/announcements", service.MenuAdminAnnouncements},
	{"/admin/audit", service.MenuAdminAudit},
	{"/admin/usage", service.MenuAdminUsage},
	{"/admin/settings", service.MenuAdminSettings},
	{"/admin/login-security", service.MenuAdminSettings},
	{"/admin/password-policy", service.MenuAdminSettings},
	{"/admin/registration-settings", service.MenuAdminSettings},
	{"/admin/license", service.MenuAdminSettings},
	{"/admin/ops-settings", service.MenuAdminOpsSettings},
	{"/admin/announcement-settings", service.MenuAdminAnnouncementSettings},
	{"/admin/monitor", service.MenuAdminMonitor},
	{"/admin/system-alerts", service.MenuAdminSystemAlerts},
	{"/admin/tokens", service.MenuAdminSettings},
}

func adminMenuKey(requestPath string) string {
	path := strings.TrimPrefix(requestPath, "/api")
	for _, item := range adminMenuPaths {
		if path == item.prefix || strings.HasPrefix(path, item.prefix+"/") {
			return item.key
		}
	}
	return ""
}

// requireAdminMenu enforces the same role-to-menu matrix the console uses to
// build its sidebar. Unknown paths are left to the handler's own authorization.
func (a *App) requireAdminMenu() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		key := adminMenuKey(c.Request.URL.Path)
		if user != nil && key != "" && !a.settings.MenuAllowed(user.Role, key) {
			fail(c, service.ErrForbidden)
			return
		}
		c.Next()
	}
}

func currentUser(c *gin.Context) *model.User {
	value, ok := c.Get(ctxUserKey)
	if !ok {
		return nil
	}
	user, _ := value.(*model.User)
	return user
}

func currentSession(c *gin.Context) *model.Session {
	value, ok := c.Get(ctxSessionKey)
	if !ok {
		return nil
	}
	session, _ := value.(*model.Session)
	return session
}

func sessionToken(c *gin.Context) string {
	value, ok := c.Get(ctxSessionTokenKey)
	if !ok {
		return ""
	}
	token, _ := value.(string)
	return token
}

func sameOrigin(origin string, request *http.Request) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, request.Host)
}

func (a *App) setSessionCookie(c *gin.Context, raw string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge <= 0 {
		maxAge = int(a.settings.SessionAbsoluteTTL().Seconds())
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(sessionCookie, raw, maxAge, "/", "", a.cfg.CookieSecure, true)
}

func (a *App) clearSessionCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(sessionCookie, "", -1, "/", "", a.cfg.CookieSecure, true)
}
