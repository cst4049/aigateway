package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// handleGetNotificationSettings returns the saved notification configuration.
// Saved secrets are represented only by boolean flags.
func (a *App) handleGetNotificationSettings(c *gin.Context) {
	respond(c, http.StatusOK, a.notify.View())
}

type notificationSettingsRequest struct {
	WeComWebhook    *string `json:"wecom_webhook"`
	DingTalkWebhook *string `json:"dingtalk_webhook"`
	DingTalkSecret  *string `json:"dingtalk_secret"`

	SMTPHost        *string `json:"smtp_host"`
	SMTPPort        *int    `json:"smtp_port"`
	SMTPUsername    *string `json:"smtp_username"`
	SMTPPassword    *string `json:"smtp_password"`
	SMTPFromAddress *string `json:"smtp_from_address"`
	SMTPFromName    *string `json:"smtp_from_name"`
	SMTPTLSMode     *string `json:"smtp_tls_mode"`
}

func (a *App) handleUpdateNotificationSettings(c *gin.Context) {
	var req notificationSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.SMTPHost != nil && strings.TrimSpace(*req.SMTPHost) == "" && a.settings.EmailSelfRegistration() {
		fail(c, service.NewError(400, "registration_uses_email", "Disable email self-registration before removing the email server configuration"))
		return
	}
	view, err := a.notify.Update(currentUser(c), service.NotificationInput{
		WeComWebhook:    req.WeComWebhook,
		DingTalkWebhook: req.DingTalkWebhook,
		DingTalkSecret:  req.DingTalkSecret,
		SMTPHost:        req.SMTPHost,
		SMTPPort:        req.SMTPPort,
		SMTPUsername:    req.SMTPUsername,
		SMTPPassword:    req.SMTPPassword,
		SMTPFromAddress: req.SMTPFromAddress,
		SMTPFromName:    req.SMTPFromName,
		SMTPTLSMode:     req.SMTPTLSMode,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

type notificationTestRequest struct {
	Channel string `json:"channel"`
	Email   string `json:"email"`
}

func (a *App) handleTestNotification(c *gin.Context) {
	var req notificationTestRequest
	if !bindJSON(c, &req) {
		return
	}
	user := currentUser(c)
	if !a.limiter.Allow("notification-test:"+strconv.FormatInt(user.ID, 10), 10, 10*time.Minute) {
		fail(c, service.ErrRateLimited)
		return
	}
	platform := strings.TrimSpace(a.settings.Branding().PlatformNameZh)
	if platform == "" {
		platform = strings.TrimSpace(a.settings.Branding().PlatformNameEn)
	}
	if platform == "" {
		platform = "Org Portal"
	}
	if err := a.notify.SendTest(req.Channel, req.Email, platform, user, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}
