package api

import (
	"net/http"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

type userView struct {
	ID                 int64      `json:"id"`
	Username           string     `json:"username"`
	DisplayName        string     `json:"display_name"`
	Email              *string    `json:"email,omitempty"`
	Role               string     `json:"role"`
	Status             int        `json:"status"`
	BalanceMicros      int64      `json:"balance_micros"`
	MustChangePassword bool       `json:"must_change_password"`
	CreatedAt          time.Time  `json:"created_at"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	PasswordChangedAt  *time.Time `json:"password_changed_at,omitempty"`
}

type sessionResponse struct {
	User               userView                 `json:"user"`
	Memberships        []service.MembershipView `json:"memberships"`
	CSRFToken          string                   `json:"csrf_token"`
	MaxOrgs            int                      `json:"max_orgs"`
	MenuPermissions    []string                 `json:"menu_permissions"`
	OrgMenuPermissions []string                 `json:"org_menu_permissions"`
	// PasswordExpired is advisory only: the console shows a reminder to change
	// the password, but the account is never blocked on this basis.
	PasswordExpired bool `json:"password_expired"`
}

func toUserView(user *model.User) userView {
	return userView{
		ID:                 user.ID,
		Username:           user.Username,
		DisplayName:        user.DisplayName,
		Email:              user.Email,
		Role:               user.Role,
		Status:             user.Status,
		BalanceMicros:      user.BalanceMicros,
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt,
		LastLoginAt:        user.LastLoginAt,
		PasswordChangedAt:  user.PasswordChangedAt,
	}
}

func (a *App) buildSessionResponse(user *model.User, raw string) (*sessionResponse, error) {
	memberships, err := a.auth.Memberships(user.ID)
	if err != nil {
		return nil, err
	}
	return &sessionResponse{
		User:               toUserView(user),
		Memberships:        memberships,
		CSRFToken:          security.DeriveCSRF(a.cfg.CSRFSecret, raw),
		MaxOrgs:            int(a.settings.MaxOrgs()),
		MenuPermissions:    a.settings.MenuPermissionsForRole(user.Role),
		OrgMenuPermissions: a.settings.OrgMenuPermissions(),
		PasswordExpired:    a.settings.PasswordExpired(user),
	}, nil
}

func (a *App) handleRegister(c *gin.Context) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		EmailCode   string `json:"email_code"`
	}
	if !bindJSON(c, &req) {
		return
	}
	meta := requestMeta(c)
	if !a.limiter.Allow("register:"+meta.IP, 10, time.Hour) {
		fail(c, service.ErrRateLimited)
		return
	}
	user, err := a.auth.RegisterWithEmailCode(req.Username, req.DisplayName, req.Email, req.Password, req.EmailCode, meta)
	if err != nil {
		fail(c, err)
		return
	}
	raw, session, err := a.auth.CreateSession(user, meta)
	if err != nil {
		fail(c, err)
		return
	}
	a.setSessionCookie(c, raw, session.ExpiresAt)
	payload, err := a.buildSessionResponse(user, raw)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, payload)
}

// handleAuthConfig tells the sign-in and registration pages which optional
// challenges they must render. It contains no secret configuration.
func (a *App) handleAuthConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	respond(c, http.StatusOK, gin.H{
		"registration_enabled":         a.settings.EmailSelfRegistration(),
		"registration_smtp_configured": a.notify.SMTPConfigured(),
		"captcha_required":             a.settings.CaptchaRequired(),
	})
}

// handleCaptcha issues a one-time graphical captcha for the sign-in form.
func (a *App) handleCaptcha(c *gin.Context) {
	meta := requestMeta(c)
	if !a.limiter.Allow("captcha-ip:"+meta.IP, 60, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	id, image, expiresIn, err := a.auth.CreateCaptcha()
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	respond(c, http.StatusOK, gin.H{"captcha_id": id, "image": image, "expires_in": expiresIn})
}

// handleRegisterCode sends an email verification code for self-registration.
// The response is the same whether or not the address already has an account.
func (a *App) handleRegisterCode(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if !bindJSON(c, &req) {
		return
	}
	meta := requestMeta(c)
	if !a.limiter.Allow("register-code-ip:"+meta.IP, 10, time.Hour) {
		fail(c, service.ErrRateLimited)
		return
	}
	emailKey := "register-code-email:" + strings.ToLower(strings.TrimSpace(req.Email))
	if !a.limiter.Allow(emailKey, 5, time.Hour) {
		fail(c, service.ErrRateLimited)
		return
	}
	if err := a.auth.RequestRegistrationCode(req.Email, meta); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true, "expires_in": 600, "resend_after": 60})
}

func (a *App) handleLogin(c *gin.Context) {
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		CaptchaID   string `json:"captcha_id"`
		CaptchaCode string `json:"captcha_code"`
	}
	if !bindJSON(c, &req) {
		return
	}
	meta := requestMeta(c)
	username := service.NormalizeUsername(req.Username)
	if req.Username == "" || req.Password == "" {
		fail(c, service.NewFieldError(400, "invalid_request", "Username and password are required", map[string]string{"username": "Required", "password": "Required"}))
		return
	}
	if !a.limiter.Allow("login-ip:"+meta.IP, 40, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	if a.settings.CaptchaRequired() {
		if strings.TrimSpace(req.CaptchaID) == "" || strings.TrimSpace(req.CaptchaCode) == "" {
			fail(c, service.ErrCaptchaRequired)
			return
		}
		if err := a.auth.VerifyCaptcha(req.CaptchaID, req.CaptchaCode); err != nil {
			fail(c, err)
			return
		}
	}
	userKey := "login-user:" + username
	if !a.limiter.Allow(userKey, 12, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	user, err := a.auth.Login(req.Username, req.Password, meta)
	if err != nil {
		fail(c, err)
		return
	}
	a.limiter.Reset(userKey)
	raw, session, err := a.auth.CreateSession(user, meta)
	if err != nil {
		fail(c, err)
		return
	}
	a.setSessionCookie(c, raw, session.ExpiresAt)
	payload, err := a.buildSessionResponse(user, raw)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, payload)
}

func (a *App) handleSession(c *gin.Context) {
	user := currentUser(c)
	payload, err := a.buildSessionResponse(user, sessionToken(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, payload)
}

func (a *App) handleLogout(c *gin.Context) {
	session := currentSession(c)
	if err := a.auth.Logout(session.ID, currentUser(c), requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	a.clearSessionCookie(c)
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleChangePassword(c *gin.Context) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !bindJSON(c, &req) {
		return
	}
	user, raw, session, err := a.auth.ChangePassword(currentUser(c), req.CurrentPassword, req.NewPassword, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	a.setSessionCookie(c, raw, session.ExpiresAt)
	payload, err := a.buildSessionResponse(user, raw)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, payload)
}

func (a *App) handleUpdateProfile(c *gin.Context) {
	var req struct {
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if !bindJSON(c, &req) {
		return
	}
	user, err := a.auth.UpdateProfile(currentUser(c), req.DisplayName, req.Email, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, toUserView(user))
}

func (a *App) handleListSessions(c *gin.Context) {
	session := currentSession(c)
	views, err := a.auth.ListSessions(currentUser(c).ID, session.ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleRevokeSession(c *gin.Context) {
	sessionID := strings.TrimSpace(c.Param("sessionId"))
	if sessionID == "" {
		fail(c, service.ErrNotFound)
		return
	}
	current := currentSession(c)
	user := currentUser(c)
	if err := a.auth.RevokeSession(user.ID, sessionID, current.ID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	if sessionID == current.ID {
		a.clearSessionCookie(c)
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleRevokeOtherSessions(c *gin.Context) {
	current := currentSession(c)
	if err := a.auth.RevokeOtherSessions(currentUser(c).ID, current.ID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}
