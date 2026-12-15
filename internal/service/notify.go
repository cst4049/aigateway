package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	settingNotifyWeComWebhook = "notify_wecom_webhook"
	settingNotifyDingTalkURL  = "notify_dingtalk_webhook"
	settingNotifyDingTalkKey  = "notify_dingtalk_secret"
	settingSMTPHost           = "smtp_host"
	settingSMTPPort           = "smtp_port"
	settingSMTPUsername       = "smtp_username"
	settingSMTPPassword       = "smtp_password"
	settingSMTPFromAddress    = "smtp_from_address"
	settingSMTPFromName       = "smtp_from_name"
	settingSMTPTLSMode        = "smtp_tls_mode"
)

const (
	EmailTLSStartTLS = "starttls"
	EmailTLSSSL      = "ssl"
	EmailTLSNone     = "none"

	defaultSMTPPort    = 587
	maxWebhookURLLen   = 2048
	maxSMTPHostLen     = 255
	maxSMTPUsernameLen = 255
	maxSMTPPasswordLen = 512
	maxSMTPFromNameLen = 128
	smtpDialTimeout    = 10 * time.Second
	smtpIOTimeout      = 20 * time.Second
	webhookTimeout     = 10 * time.Second
	maxWebhookResponse = 8 << 10
)

type emailConfig struct {
	host        string
	port        int
	username    string
	password    string
	fromAddress string
	fromName    string
	tlsMode     string
}

type notificationState struct {
	wecomWebhook    string
	dingtalkWebhook string
	dingtalkSecret  string
	email           emailConfig
}

// EmailNotificationView exposes the non-secret email configuration. The SMTP
// password and both webhook URLs are never returned once saved.
type EmailNotificationView struct {
	Configured  bool   `json:"configured"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
	TLSMode     string `json:"tls_mode"`
	PasswordSet bool   `json:"password_set"`
}

type NotificationView struct {
	WeComConfigured    bool                  `json:"wecom_configured"`
	DingTalkConfigured bool                  `json:"dingtalk_configured"`
	Email              EmailNotificationView `json:"email"`
}

// NotificationInput uses pointers so an omitted field keeps its stored value.
// Sending an empty string explicitly clears a saved secret or address.
type NotificationInput struct {
	WeComWebhook    *string
	DingTalkWebhook *string
	DingTalkSecret  *string

	SMTPHost        *string
	SMTPPort        *int
	SMTPUsername    *string
	SMTPPassword    *string
	SMTPFromAddress *string
	SMTPFromName    *string
	SMTPTLSMode     *string
}

// Service stores and delivers WeCom, DingTalk and email
// notifications. Secrets are sealed with the deployment encryption key and are
// never exposed by the read API or written to the audit log.
type NotificationService struct {
	db     *gorm.DB
	audit  *common.AuditService
	box    *security.SecretBox
	client *http.Client

	mu    sync.RWMutex
	state notificationState
}

func NewNotificationService(db *gorm.DB, audit *common.AuditService, encryptionKey []byte) *NotificationService {
	box, err := security.NewSecretBox(encryptionKey)
	if err != nil {
		log.Printf("initialize notification secret box: %v", err)
	}
	service := &NotificationService{
		db:    db,
		audit: audit,
		box:   box,
		client: &http.Client{
			Timeout: webhookTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				// Webhook targets are fixed validated hosts; never follow a
				// redirect to anywhere else.
				return http.ErrUseLastResponse
			},
		},
		state: notificationState{email: emailConfig{tlsMode: EmailTLSStartTLS}},
	}
	var rows []model.SystemSetting
	if err := db.Find(&rows).Error; err != nil {
		log.Printf("load notification settings: %v", err)
		return service
	}
	for _, row := range rows {
		service.applyStored(row.Key, row.Value)
	}
	if service.state.email.tlsMode == "" {
		service.state.email.tlsMode = EmailTLSStartTLS
	}
	return service
}

func (s *NotificationService) applyStored(key, value string) {
	switch key {
	case settingNotifyWeComWebhook:
		s.state.wecomWebhook = s.openSecret(value)
	case settingNotifyDingTalkURL:
		s.state.dingtalkWebhook = s.openSecret(value)
	case settingNotifyDingTalkKey:
		s.state.dingtalkSecret = s.openSecret(value)
	case settingSMTPHost:
		s.state.email.host = strings.TrimSpace(value)
	case settingSMTPPort:
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 && parsed <= 65535 {
			s.state.email.port = parsed
		}
	case settingSMTPUsername:
		s.state.email.username = strings.TrimSpace(value)
	case settingSMTPPassword:
		s.state.email.password = s.openSecret(value)
	case settingSMTPFromAddress:
		s.state.email.fromAddress = strings.TrimSpace(value)
	case settingSMTPFromName:
		s.state.email.fromName = strings.TrimSpace(value)
	case settingSMTPTLSMode:
		mode := strings.TrimSpace(value)
		if validEmailTLSMode(mode) {
			s.state.email.tlsMode = mode
		}
	}
}

func (s *NotificationService) openSecret(encoded string) string {
	if encoded == "" {
		return ""
	}
	if s.box == nil {
		log.Printf("cannot decrypt a stored notification secret: encryption key unavailable")
		return ""
	}
	plaintext, err := s.box.Open(encoded)
	if err != nil {
		log.Printf("cannot decrypt a stored notification secret: %v", err)
		return ""
	}
	return plaintext
}

func (s *NotificationService) sealSecret(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if s.box == nil {
		return "", fmt.Errorf("encryption key unavailable")
	}
	return s.box.Seal(plaintext)
}

func (s *NotificationService) View() NotificationView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	email := s.state.email
	return NotificationView{
		WeComConfigured:    s.state.wecomWebhook != "",
		DingTalkConfigured: s.state.dingtalkWebhook != "",
		Email: EmailNotificationView{
			Configured:  email.host != "" && email.port > 0 && email.fromAddress != "",
			Host:        email.host,
			Port:        email.port,
			Username:    email.username,
			FromAddress: email.fromAddress,
			FromName:    email.fromName,
			TLSMode:     email.tlsMode,
			PasswordSet: email.password != "",
		},
	}
}

func (s *NotificationService) SMTPConfigured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.smtpConfiguredLocked()
}

func (s *NotificationService) smtpConfiguredLocked() bool {
	email := s.state.email
	return email.host != "" && email.port > 0 && email.fromAddress != ""
}

func (s *NotificationService) WeComConfigured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.wecomWebhook != ""
}

func (s *NotificationService) DingTalkConfigured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.dingtalkWebhook != ""
}

func (s *NotificationService) Update(actor *model.User, input NotificationInput, meta common.RequestMeta) (*NotificationView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	s.mu.RLock()
	next := s.state
	s.mu.RUnlock()

	if input.WeComWebhook != nil {
		value := strings.TrimSpace(*input.WeComWebhook)
		if value == "" {
			next.wecomWebhook = ""
		} else {
			if err := validateWeComWebhook(value); err != nil {
				return nil, err
			}
			next.wecomWebhook = value
		}
	}
	if input.DingTalkWebhook != nil {
		value := strings.TrimSpace(*input.DingTalkWebhook)
		if value == "" {
			next.dingtalkWebhook = ""
		} else {
			if err := validateDingTalkWebhook(value); err != nil {
				return nil, err
			}
			next.dingtalkWebhook = value
		}
	}
	if input.DingTalkSecret != nil {
		value := strings.TrimSpace(*input.DingTalkSecret)
		if len(value) > 256 || strings.ContainsAny(value, "\r\n") {
			return nil, common.NewFieldError(400, "invalid_dingtalk_secret", "The DingTalk secret is invalid", map[string]string{"dingtalk_secret": "Use the secret shown in the robot settings"})
		}
		next.dingtalkSecret = value
	}

	if input.SMTPHost != nil {
		host := strings.TrimSpace(*input.SMTPHost)
		if host == "" {
			next.email = emailConfig{tlsMode: EmailTLSStartTLS}
		} else {
			next.email.host = host
			if input.SMTPPort != nil {
				next.email.port = *input.SMTPPort
			}
			if input.SMTPTLSMode != nil {
				next.email.tlsMode = strings.TrimSpace(*input.SMTPTLSMode)
			}
			if input.SMTPFromAddress != nil {
				next.email.fromAddress = strings.TrimSpace(*input.SMTPFromAddress)
			}
			if input.SMTPFromName != nil {
				next.email.fromName = strings.TrimSpace(*input.SMTPFromName)
			}
			if input.SMTPUsername != nil {
				next.email.username = strings.TrimSpace(*input.SMTPUsername)
			}
			if input.SMTPPassword != nil {
				next.email.password = *input.SMTPPassword
			}
			if next.email.port == 0 {
				next.email.port = defaultSMTPPort
			}
			if next.email.tlsMode == "" {
				next.email.tlsMode = EmailTLSStartTLS
			}
			if err := validateEmailConfig(next.email); err != nil {
				return nil, err
			}
		}
	} else if input.SMTPPort != nil || input.SMTPUsername != nil || input.SMTPPassword != nil ||
		input.SMTPFromAddress != nil || input.SMTPFromName != nil || input.SMTPTLSMode != nil {
		return nil, common.NewFieldError(400, "smtp_host_required", "Send the email server host with the other email fields", map[string]string{"host": "Email server host is required"})
	}

	wecom, err := s.sealSecret(next.wecomWebhook)
	if err != nil {
		return nil, err
	}
	dingtalkURL, err := s.sealSecret(next.dingtalkWebhook)
	if err != nil {
		return nil, err
	}
	dingtalkSecret, err := s.sealSecret(next.dingtalkSecret)
	if err != nil {
		return nil, err
	}
	smtpPassword, err := s.sealSecret(next.email.password)
	if err != nil {
		return nil, err
	}
	rows := []model.SystemSetting{
		{Key: settingNotifyWeComWebhook, Value: wecom},
		{Key: settingNotifyDingTalkURL, Value: dingtalkURL},
		{Key: settingNotifyDingTalkKey, Value: dingtalkSecret},
		{Key: settingSMTPHost, Value: next.email.host},
		{Key: settingSMTPPort, Value: strconv.Itoa(next.email.port)},
		{Key: settingSMTPUsername, Value: next.email.username},
		{Key: settingSMTPPassword, Value: smtpPassword},
		{Key: settingSMTPFromAddress, Value: next.email.fromAddress},
		{Key: settingSMTPFromName, Value: next.email.fromName},
		{Key: settingSMTPTLSMode, Value: next.email.tlsMode},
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
	s.state = next
	s.mu.Unlock()
	s.audit.Record(actor, nil, "settings.notification_update", "settings", "notifications", map[string]any{
		"wecom_configured":    next.wecomWebhook != "",
		"dingtalk_configured": next.dingtalkWebhook != "",
		"email_configured":    next.email.host != "" && next.email.fromAddress != "",
		"email_host":          next.email.host,
		"email_port":          next.email.port,
		"email_tls_mode":      next.email.tlsMode,
	}, meta)
	view := s.View()
	return &view, nil
}

func (s *NotificationService) SendTest(channel, to, platformName string, actor *model.User, meta common.RequestMeta) error {
	channel = strings.ToLower(strings.TrimSpace(channel))
	content := fmt.Sprintf("%s notification test. If you received this message, the channel is configured correctly.", strings.TrimSpace(platformName))
	var err error
	switch channel {
	case "wecom":
		if !s.WeComConfigured() {
			err = common.ErrNotificationNotConfigured
			break
		}
		err = s.SendWeCom(content)
	case "dingtalk":
		if !s.DingTalkConfigured() {
			err = common.ErrNotificationNotConfigured
			break
		}
		err = s.SendDingTalk(content)
	case "email":
		target := strings.TrimSpace(to)
		if target == "" && actor != nil && actor.Email != nil {
			target = strings.TrimSpace(*actor.Email)
		}
		if target == "" {
			err = common.ErrInvalidNotificationTarget
			break
		}
		if _, parseErr := mail.ParseAddress(target); parseErr != nil {
			err = common.ErrInvalidNotificationTarget
			break
		}
		if !s.SMTPConfigured() {
			err = common.ErrEmailNotConfigured
			break
		}
		subject := strings.TrimSpace(platformName) + " email test"
		body := content + "\n\n--\n" + strings.TrimSpace(platformName)
		err = s.SendMail(target, subject, body)
	default:
		err = common.NewFieldError(400, "invalid_notification_channel", "Choose wecom, dingtalk or email", map[string]string{"channel": "Choose a supported channel"})
	}
	s.audit.Record(actor, nil, "settings.notification_test", "notifications", channel, map[string]any{
		"channel": channel,
		"success": err == nil,
	}, meta)
	return err
}

func (s *NotificationService) SendWeCom(content string) error {
	s.mu.RLock()
	webhook := s.state.wecomWebhook
	s.mu.RUnlock()
	if webhook == "" {
		return common.ErrNotificationNotConfigured
	}
	payload := map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": common.TruncateBytes(content, 2000)},
	}
	return s.postWebhook(webhook, payload)
}

func (s *NotificationService) SendDingTalk(content string) error {
	s.mu.RLock()
	webhook := s.state.dingtalkWebhook
	secret := s.state.dingtalkSecret
	s.mu.RUnlock()
	if webhook == "" {
		return common.ErrNotificationNotConfigured
	}
	target, err := signDingTalkURL(webhook, secret, time.Now())
	if err != nil {
		return common.ErrNotificationSendFailed
	}
	payload := map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": common.TruncateBytes(content, 2000)},
	}
	return s.postWebhook(target, payload)
}

func (s *NotificationService) postWebhook(rawURL string, payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return common.ErrNotificationSendFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(string(body)))
	if err != nil {
		return common.ErrNotificationSendFailed
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		log.Printf("notification webhook request failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxWebhookResponse))
	if err != nil {
		log.Printf("notification webhook response read failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		log.Printf("notification webhook returned status %d", response.StatusCode)
		return common.ErrNotificationSendFailed
	}
	var result struct {
		ErrCode int `json:"errcode"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		log.Printf("notification webhook returned an unreadable response")
		return common.ErrNotificationSendFailed
	}
	if result.ErrCode != 0 {
		log.Printf("notification webhook returned errcode %d", result.ErrCode)
		return common.ErrNotificationSendFailed
	}
	return nil
}

// SendMail delivers a plain-text UTF-8 message using the saved SMTP settings.
// Authentication errors and server responses are logged without the password.
func (s *NotificationService) SendMail(to, subject, body string) error {
	s.mu.RLock()
	email := s.state.email
	configured := s.smtpConfiguredLocked()
	s.mu.RUnlock()
	if !configured {
		return common.ErrEmailNotConfigured
	}
	to = strings.TrimSpace(to)
	if _, err := mail.ParseAddress(to); err != nil {
		return common.ErrInvalidNotificationTarget
	}
	if _, err := mail.ParseAddress(email.fromAddress); err != nil {
		return common.ErrEmailNotConfigured
	}
	message, err := buildMailMessage(email.fromAddress, email.fromName, to, subject, body)
	if err != nil {
		return err
	}

	address := net.JoinHostPort(email.host, strconv.Itoa(email.port))
	dialer := &net.Dialer{Timeout: smtpDialTimeout}
	var conn net.Conn
	if email.tlsMode == EmailTLSSSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{
			ServerName: email.host,
			MinVersion: tls.VersionTLS12,
		})
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		log.Printf("smtp dial %s failed: %v", address, err)
		return common.ErrNotificationSendFailed
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(smtpIOTimeout)); err != nil {
		return common.ErrNotificationSendFailed
	}
	client, err := smtp.NewClient(conn, email.host)
	if err != nil {
		log.Printf("smtp handshake failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	defer client.Close()

	if email.tlsMode == EmailTLSStartTLS {
		if supported, _ := client.Extension("STARTTLS"); !supported {
			log.Printf("smtp server does not support STARTTLS")
			return common.ErrNotificationSendFailed
		}
		if err := client.StartTLS(&tls.Config{ServerName: email.host, MinVersion: tls.VersionTLS12}); err != nil {
			log.Printf("smtp STARTTLS failed: %v", err)
			return common.ErrNotificationSendFailed
		}
	}
	if email.username != "" {
		auth := smtp.PlainAuth("", email.username, email.password, email.host)
		if err := client.Auth(auth); err != nil {
			log.Printf("smtp authentication failed: %v", err)
			return common.ErrNotificationSendFailed
		}
	}
	if err := client.Mail(email.fromAddress); err != nil {
		log.Printf("smtp MAIL FROM failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	if err := client.Rcpt(to); err != nil {
		log.Printf("smtp RCPT TO failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	writer, err := client.Data()
	if err != nil {
		log.Printf("smtp DATA failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	if _, err := writer.Write(message); err != nil {
		writer.Close()
		log.Printf("smtp message write failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	if err := writer.Close(); err != nil {
		log.Printf("smtp message close failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	if err := client.Quit(); err != nil {
		log.Printf("smtp quit failed: %v", err)
		return common.ErrNotificationSendFailed
	}
	return nil
}

func buildMailMessage(fromAddress, fromName, to, subject, body string) ([]byte, error) {
	if strings.ContainsAny(fromName+to+subject, "\r\n") {
		return nil, common.ErrNotificationSendFailed
	}
	var builder strings.Builder
	builder.WriteString("From: ")
	if fromName != "" {
		builder.WriteString(mime.QEncoding.Encode("UTF-8", fromName))
		builder.WriteString(" ")
	}
	builder.WriteString("<")
	builder.WriteString(fromAddress)
	builder.WriteString(">\r\nTo: <")
	builder.WriteString(to)
	builder.WriteString(">\r\nSubject: ")
	builder.WriteString(mime.QEncoding.Encode("UTF-8", subject))
	builder.WriteString("\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	for len(encoded) > 76 {
		builder.WriteString(encoded[:76])
		builder.WriteString("\r\n")
		encoded = encoded[76:]
	}
	builder.WriteString(encoded)
	builder.WriteString("\r\n")
	return []byte(builder.String()), nil
}

func signDingTalkURL(rawURL, secret string, now time.Time) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if secret == "" {
		return parsed.String(), nil
	}
	timestamp := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	query := parsed.Query()
	query.Set("timestamp", timestamp)
	query.Set("sign", signature)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func validateWeComWebhook(raw string) error {
	if len(raw) > maxWebhookURLLen {
		return invalidWeComWebhookError()
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" {
		return invalidWeComWebhookError()
	}
	if !strings.EqualFold(parsed.Host, "qyapi.weixin.qq.com") || parsed.Path != "/cgi-bin/webhook/send" {
		return invalidWeComWebhookError()
	}
	if strings.TrimSpace(parsed.Query().Get("key")) == "" {
		return invalidWeComWebhookError()
	}
	return nil
}

func invalidWeComWebhookError() error {
	return common.NewFieldError(400, "invalid_wecom_webhook", "Use the WeCom group robot webhook that starts with https://qyapi.weixin.qq.com/cgi-bin/webhook/send", map[string]string{"wecom_webhook": "Enter the group robot webhook URL"})
}

func validateDingTalkWebhook(raw string) error {
	if len(raw) > maxWebhookURLLen {
		return invalidDingTalkWebhookError()
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" {
		return invalidDingTalkWebhookError()
	}
	if !strings.EqualFold(parsed.Host, "oapi.dingtalk.com") || parsed.Path != "/robot/send" {
		return invalidDingTalkWebhookError()
	}
	if strings.TrimSpace(parsed.Query().Get("access_token")) == "" {
		return invalidDingTalkWebhookError()
	}
	return nil
}

func invalidDingTalkWebhookError() error {
	return common.NewFieldError(400, "invalid_dingtalk_webhook", "Use the DingTalk group robot webhook that starts with https://oapi.dingtalk.com/robot/send", map[string]string{"dingtalk_webhook": "Enter the group robot webhook URL"})
}

func validateEmailConfig(email emailConfig) error {
	if email.host == "" || len(email.host) > maxSMTPHostLen || strings.ContainsAny(email.host, " \t\r\n/:") {
		return common.NewFieldError(400, "invalid_smtp_host", "Enter a valid SMTP server hostname without a scheme or port", map[string]string{"host": "Enter a valid hostname"})
	}
	if email.port < 1 || email.port > 65535 {
		return common.NewFieldError(400, "invalid_smtp_port", "SMTP port must be between 1 and 65535", map[string]string{"port": "Use 1-65535"})
	}
	if !validEmailTLSMode(email.tlsMode) {
		return common.NewFieldError(400, "invalid_smtp_tls", "Choose STARTTLS, TLS or no encryption", map[string]string{"tls_mode": "Choose a supported TLS mode"})
	}
	if email.fromAddress == "" {
		return common.NewFieldError(400, "invalid_smtp_from", "Enter the sender address", map[string]string{"from_address": "Enter a sender address"})
	}
	if _, err := mail.ParseAddress(email.fromAddress); err != nil {
		return common.NewFieldError(400, "invalid_smtp_from", "Enter a valid sender email address", map[string]string{"from_address": "Enter a valid email address"})
	}
	if len(email.fromName) > maxSMTPFromNameLen || strings.ContainsAny(email.fromName, "\r\n") {
		return common.NewFieldError(400, "invalid_smtp_from_name", "The sender name must be at most 128 characters", map[string]string{"from_name": "Use at most 128 characters"})
	}
	if len(email.username) > maxSMTPUsernameLen || len(email.password) > maxSMTPPasswordLen {
		return common.NewFieldError(400, "invalid_smtp_credentials", "The SMTP credentials are too long", map[string]string{"username": "Use shorter credentials"})
	}
	if email.username != "" && email.password == "" {
		return common.NewFieldError(400, "invalid_smtp_credentials", "Enter the SMTP password for this username", map[string]string{"password": "Password is required when a username is set"})
	}
	if email.username != "" && email.tlsMode == EmailTLSNone {
		return common.NewFieldError(400, "invalid_smtp_tls", "SMTP authentication requires STARTTLS or TLS", map[string]string{"tls_mode": "Authentication cannot be sent without encryption"})
	}
	return nil
}

func validEmailTLSMode(mode string) bool {
	switch mode {
	case EmailTLSStartTLS, EmailTLSSSL, EmailTLSNone:
		return true
	default:
		return false
	}
}
