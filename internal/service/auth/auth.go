package auth

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/config"
	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrSessionExpired = common.NewError(401, "session_expired", "Your session has expired")
	ErrUsernameTaken  = common.NewError(409, "username_taken", "Username is already in use")
	ErrEmailTaken     = common.NewError(409, "email_taken", "Email address is already in use")
)

const (
	emailPurposeRegistration = "register"
	emailCodeTTL             = 10 * time.Minute
	emailCodeResendCooldown  = 60 * time.Second
	maxEmailCodeAttempts     = 5
	emailCodeDigits          = 6

	captchaTTL         = 5 * time.Minute
	maxCaptchaAttempts = 3
)

type Service struct {
	db       *gorm.DB
	cfg      config.Config
	audit    *common.AuditService
	settings *settingspkg.Service
	box      *security.SecretBox
	mailer   common.Mailer
}

func New(db *gorm.DB, cfg config.Config, audit *common.AuditService, settings *settingspkg.Service, mailer common.Mailer) *Service {
	box, err := security.NewSecretBox(cfg.EncryptionKey)
	if err != nil {
		log.Printf("initialize MFA secret box: %v", err)
	}
	return &Service{db: db, cfg: cfg, audit: audit, settings: settings, box: box, mailer: mailer}
}

func (s *Service) sessionIdleTTL() time.Duration {
	if s.settings != nil {
		return s.settings.SessionIdleTTL()
	}
	return s.cfg.SessionIdleTTL
}

func (s *Service) sessionAbsoluteTTL() time.Duration {
	if s.settings != nil {
		return s.settings.SessionAbsoluteTTL()
	}
	return s.cfg.SessionAbsoluteTTL
}

func (s *Service) passwordPolicy() security.PasswordPolicy {
	if s.settings != nil {
		return s.settings.PasswordPolicy()
	}
	return security.DefaultPasswordPolicy()
}

// platformName returns the operator-configured display name for transactional
// email. It falls back to a neutral label when branding has not been set.
func (s *Service) platformName() string {
	if s.settings != nil {
		branding := s.settings.Branding()
		if name := strings.TrimSpace(branding.PlatformNameZh); name != "" {
			return name
		}
		if name := strings.TrimSpace(branding.PlatformNameEn); name != "" {
			return name
		}
	}
	return "Org Portal"
}

func (s *Service) EnsureBootstrapAdmin() error {
	var count int64
	if err := s.db.Model(&model.User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	hash, err := security.HashPassword(s.cfg.AdminPassword)
	if err != nil {
		return err
	}
	admin := model.User{
		Username:           s.cfg.AdminUsername,
		PasswordHash:       hash,
		DisplayName:        "Administrator",
		Role:               model.RoleAdmin,
		Status:             model.UserStatusActive,
		MustChangePassword: true,
		AuthVersion:        1,
	}
	return s.db.Create(&admin).Error
}

func (s *Service) Register(username, displayName, email, password string, meta common.RequestMeta) (*model.User, error) {
	username = common.NormalizeUsername(username)
	if err := common.ValidateUsername(username); err != nil {
		return nil, err
	}
	if displayName = common.NormalizeDisplayName(displayName); displayName == "" {
		displayName = username
	}
	if err := common.ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	emailValue := common.NormalizeEmail(email)
	if err := common.ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	if err := security.ValidatePasswordWithPolicy(password, s.passwordPolicy()); err != nil {
		return nil, common.NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	user := model.User{
		Username:          username,
		PasswordHash:      hash,
		DisplayName:       displayName,
		Email:             emailValue,
		Role:              model.RoleNormal,
		Status:            model.UserStatusActive,
		AuthVersion:       1,
		PasswordChangedAt: &now,
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := UniqueUserCheck(tx, username, emailValue, 0); err != nil {
			return err
		}
		return tx.Create(&user).Error
	})
	if err != nil {
		if errors.Is(err, ErrUsernameTaken) || errors.Is(err, ErrEmailTaken) {
			return nil, err
		}
		return nil, err
	}
	s.audit.Record(&user, nil, "auth.register", "user", uuidShort(user.ID), map[string]any{"username": user.Username}, meta)
	return &user, nil
}

// RequestRegistrationCode sends a single-use email verification code for
// public self-registration. The response is intentionally generic so the
// endpoint does not reveal whether an address already has an account.
func (s *Service) RequestRegistrationCode(email string, meta common.RequestMeta) error {
	if s.settings == nil || !s.settings.EmailSelfRegistration() {
		return common.ErrRegistrationDisabled
	}
	emailValue := common.NormalizeEmail(email)
	if emailValue == nil || *emailValue == "" {
		return common.NewFieldError(400, "invalid_email", "Email address is required", map[string]string{"email": "Enter your email address"})
	}
	if err := common.ValidateEmail(emailValue); err != nil {
		return err
	}
	if s.mailer == nil || !s.mailer.SMTPConfigured() {
		return common.ErrEmailNotConfigured
	}
	now := time.Now()
	var recent model.EmailVerificationCode
	err := s.db.Where("email = ? AND purpose = ? AND created_at > ?", *emailValue, emailPurposeRegistration, now.Add(-emailCodeResendCooldown)).
		Order("id DESC").First(&recent).Error
	if err == nil {
		return common.ErrRateLimited
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	code, err := security.RandomDigits(emailCodeDigits)
	if err != nil {
		return err
	}
	if err := s.db.Model(&model.EmailVerificationCode{}).
		Where("email = ? AND purpose = ? AND used_at IS NULL", *emailValue, emailPurposeRegistration).
		Update("used_at", now).Error; err != nil {
		return err
	}
	row := model.EmailVerificationCode{
		Email:     *emailValue,
		Purpose:   emailPurposeRegistration,
		CodeHash:  emailCodeHash(code),
		ExpiresAt: now.Add(emailCodeTTL),
	}
	if err := s.db.Create(&row).Error; err != nil {
		return err
	}
	platform := s.platformName()
	subject := platform + " 注册验证码"
	body := fmt.Sprintf("您的注册验证码是：%s\n\n验证码在 %d 分钟内有效，仅可使用一次。\n如果这不是您本人的操作，请忽略此邮件。\n\n-- %s", code, int(emailCodeTTL/time.Minute), platform)
	if err := s.mailer.SendMail(*emailValue, subject, body); err != nil {
		log.Printf("send registration code: %v", err)
		s.db.Model(&row).Update("used_at", now)
		return common.ErrNotificationSendFailed
	}
	s.audit.Record(nil, nil, "auth.registration_code", "email", "", map[string]any{"success": true}, meta)
	return nil
}

// RegisterWithEmailCode completes public self-registration after the email
// verification code is checked. The code is single-use and bound to the email
// address. Admin-created accounts use Register/CreateUser instead.
func (s *Service) RegisterWithEmailCode(username, displayName, email, password, code string, meta common.RequestMeta) (*model.User, error) {
	if s.settings == nil || !s.settings.EmailSelfRegistration() {
		return nil, common.ErrRegistrationDisabled
	}
	emailValue := common.NormalizeEmail(email)
	if emailValue == nil || *emailValue == "" {
		return nil, common.NewFieldError(400, "invalid_email", "Email address is required", map[string]string{"email": "Enter your email address"})
	}
	if err := common.ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	username = common.NormalizeUsername(username)
	if err := common.ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := security.ValidatePasswordWithPolicy(password, s.passwordPolicy()); err != nil {
		return nil, common.NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
	}
	if strings.TrimSpace(code) == "" {
		return nil, common.NewFieldError(400, "invalid_email_code", "Enter the email verification code", map[string]string{"email_code": "Enter the code from the email"})
	}
	if s.mailer == nil || !s.mailer.SMTPConfigured() {
		return nil, common.ErrEmailNotConfigured
	}
	if err := s.consumeRegistrationCode(*emailValue, code); err != nil {
		return nil, err
	}
	return s.Register(username, displayName, *emailValue, password, meta)
}

func (s *Service) consumeRegistrationCode(email, code string) error {
	code = strings.TrimSpace(code)
	now := time.Now()
	var row model.EmailVerificationCode
	err := s.db.Where("email = ? AND purpose = ? AND used_at IS NULL AND expires_at > ?", email, emailPurposeRegistration, now).
		Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return common.ErrInvalidEmailCode
	}
	if err != nil {
		return err
	}
	if row.Attempts >= maxEmailCodeAttempts {
		s.db.Model(&row).Update("used_at", now)
		return common.ErrInvalidEmailCode
	}
	expected := emailCodeHash(code)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(row.CodeHash)) != 1 {
		s.db.Model(&row).Update("attempts", gorm.Expr("attempts + 1"))
		s.db.Model(&model.EmailVerificationCode{}).Where("id = ? AND attempts >= ?", row.ID, maxEmailCodeAttempts).Update("used_at", now)
		return common.ErrInvalidEmailCode
	}
	result := s.db.Model(&model.EmailVerificationCode{}).Where("id = ? AND used_at IS NULL", row.ID).Update("used_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return common.ErrInvalidEmailCode
	}
	return nil
}

func emailCodeHash(code string) string {
	return security.SHA256Hex("email-code:" + strings.TrimSpace(code))
}

// CreateCaptcha returns a one-time graphical captcha. The answer is stored only
// as a hash and the challenge is consumed after a successful sign-in attempt.
func (s *Service) CreateCaptcha() (string, string, int, error) {
	answer, image, err := security.GenerateCaptcha()
	if err != nil {
		return "", "", 0, err
	}
	id, err := security.RandomToken(24)
	if err != nil {
		return "", "", 0, err
	}
	now := time.Now()
	row := model.CaptchaChallenge{
		ID:         id,
		AnswerHash: security.SHA256Hex("captcha:" + security.NormalizeCaptchaAnswer(answer)),
		ExpiresAt:  now.Add(captchaTTL),
	}
	if err := s.db.Create(&row).Error; err != nil {
		return "", "", 0, err
	}
	// Opportunistic cleanup; the table only ever holds outstanding challenges
	// and a short tail of expired rows.
	s.db.Where("expires_at < ?", now.Add(-time.Hour)).Delete(&model.CaptchaChallenge{})
	return id, image, int(captchaTTL / time.Second), nil
}

func (s *Service) VerifyCaptcha(id, answer string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.TrimSpace(answer) == "" {
		return common.ErrCaptchaRequired
	}
	now := time.Now()
	var row model.CaptchaChallenge
	err := s.db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return common.ErrInvalidCaptcha
	}
	if err != nil {
		return err
	}
	if row.UsedAt != nil || now.After(row.ExpiresAt) {
		return common.ErrInvalidCaptcha
	}
	if row.Attempts >= maxCaptchaAttempts {
		s.db.Model(&row).Update("used_at", now)
		return common.ErrInvalidCaptcha
	}
	expected := security.SHA256Hex("captcha:" + security.NormalizeCaptchaAnswer(answer))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(row.AnswerHash)) != 1 {
		s.db.Model(&row).Update("attempts", gorm.Expr("attempts + 1"))
		s.db.Model(&model.CaptchaChallenge{}).Where("id = ? AND attempts >= ?", row.ID, maxCaptchaAttempts).Update("used_at", now)
		return common.ErrInvalidCaptcha
	}
	result := s.db.Model(&model.CaptchaChallenge{}).Where("id = ? AND used_at IS NULL", row.ID).Update("used_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return common.ErrInvalidCaptcha
	}
	return nil
}

// Login verifies the password. When the account has two-factor authentication
// enabled it returns a single-use challenge token instead of completing the
// sign-in; the caller must then call CompleteMFAChallenge. An empty challenge
// token means authentication is complete.
func (s *Service) Login(username, password string, meta common.RequestMeta) (*model.User, string, error) {
	username = common.NormalizeUsername(username)
	var user model.User
	err := s.db.Where("username = ?", username).First(&user).Error
	if err != nil {
		security.VerifyDummy(password)
		s.audit.Record(nil, nil, "auth.login_failed", "user", "", map[string]any{"username": username}, meta)
		return nil, "", common.ErrInvalidCredentials
	}
	ok, verifyErr := security.VerifyPassword(user.PasswordHash, password)
	if verifyErr != nil || !ok {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), nil, meta)
		return nil, "", common.ErrInvalidCredentials
	}
	if user.Status != model.UserStatusActive {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), map[string]any{"reason": "disabled"}, meta)
		return nil, "", common.NewError(403, "user_disabled", "This account has been disabled")
	}
	if user.MFAEnabled {
		challenge, err := s.createMFAChallenge(&user, meta)
		if err != nil {
			return nil, "", err
		}
		return &user, challenge, nil
	}
	now := time.Now()
	if err := s.db.Model(&user).Update("last_login_at", now).Error; err != nil {
		return nil, "", err
	}
	user.LastLoginAt = &now
	s.audit.Record(&user, nil, "auth.login", "user", uuidShort(user.ID), map[string]any{"method": "password"}, meta)
	return &user, "", nil
}

func (s *Service) CreateSession(user *model.User, meta common.RequestMeta) (string, *model.Session, error) {
	raw, err := security.RandomToken(32)
	if err != nil {
		return "", nil, err
	}
	now := time.Now()
	session := model.Session{
		ID:              uuid.NewString(),
		UserID:          user.ID,
		TokenHash:       security.SHA256Hex(raw),
		UserAuthVersion: user.AuthVersion,
		IP:              common.TruncateBytes(meta.IP, 64),
		UserAgent:       common.TruncateBytes(meta.UserAgent, 512),
		CreatedAt:       now,
		LastSeenAt:      now,
		ExpiresAt:       now.Add(s.sessionAbsoluteTTL()),
	}
	if err := s.db.Create(&session).Error; err != nil {
		return "", nil, err
	}
	// Keep a bounded number of active sessions per user.
	var oldIDs []string
	s.db.Model(&model.Session{}).
		Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", user.ID, now).
		Order("created_at DESC").Offset(20).Limit(100).Pluck("id", &oldIDs)
	if len(oldIDs) > 0 {
		s.db.Model(&model.Session{}).Where("id IN ?", oldIDs).Update("revoked_at", now)
	}
	return raw, &session, nil
}

func (s *Service) ResolveSession(raw string) (*model.User, *model.Session, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil, common.ErrUnauthorized
	}
	var session model.Session
	if err := s.db.Where("token_hash = ?", security.SHA256Hex(raw)).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, common.ErrUnauthorized
		}
		return nil, nil, err
	}
	now := time.Now()
	if !session.Active(now) {
		return nil, nil, ErrSessionExpired
	}
	// The absolute lifetime is re-evaluated on every request so a shortened
	// setting also retires sessions created before the change.
	if now.Sub(session.LastSeenAt) > s.sessionIdleTTL() || now.After(session.CreatedAt.Add(s.sessionAbsoluteTTL())) {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("revoked_at", now)
		return nil, nil, ErrSessionExpired
	}
	var user model.User
	if err := s.db.First(&user, session.UserID).Error; err != nil {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("revoked_at", now)
		return nil, nil, common.ErrUnauthorized
	}
	if user.Status != model.UserStatusActive || session.UserAuthVersion != user.AuthVersion {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("revoked_at", now)
		return nil, nil, common.ErrUnauthorized
	}
	if now.Sub(session.LastSeenAt) > time.Minute {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("last_seen_at", now)
		session.LastSeenAt = now
	}
	return &user, &session, nil
}

func (s *Service) Logout(sessionID string, actor *model.User, meta common.RequestMeta) error {
	now := time.Now()
	if err := s.db.Model(&model.Session{}).Where("id = ?", sessionID).Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.audit.Record(actor, nil, "auth.logout", "session", sessionID, nil, meta)
	return nil
}

func (s *Service) ChangePassword(user *model.User, currentPassword, newPassword string, meta common.RequestMeta) (*model.User, string, *model.Session, error) {
	ok, err := security.VerifyPassword(user.PasswordHash, currentPassword)
	if err != nil || !ok {
		return nil, "", nil, common.ErrInvalidCurrentPass
	}
	if currentPassword == newPassword {
		return nil, "", nil, common.NewFieldError(400, "password_reused", "New password must be different from the current password", map[string]string{"new_password": "Choose a different password"})
	}
	if err := security.ValidatePasswordWithPolicy(newPassword, s.passwordPolicy()); err != nil {
		return nil, "", nil, common.NewFieldError(400, "invalid_password", err.Error(), map[string]string{"new_password": err.Error()})
	}
	hash, err := security.HashPassword(newPassword)
	if err != nil {
		return nil, "", nil, err
	}
	now := time.Now()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"password_hash":        hash,
			"must_change_password": false,
			"password_changed_at":  now,
			"auth_version":         gorm.Expr("auth_version + 1"),
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Session{}).Where("user_id = ? AND revoked_at IS NULL", user.ID).Update("revoked_at", now).Error
	})
	if err != nil {
		return nil, "", nil, err
	}
	if err := s.db.First(user, user.ID).Error; err != nil {
		return nil, "", nil, err
	}
	raw, session, err := s.CreateSession(user, meta)
	if err != nil {
		return nil, "", nil, err
	}
	s.audit.Record(user, nil, "auth.password_change", "user", uuidShort(user.ID), nil, meta)
	return user, raw, session, nil
}

func (s *Service) UpdateProfile(user *model.User, displayName, email string, meta common.RequestMeta) (*model.User, error) {
	displayName = common.NormalizeDisplayName(displayName)
	if err := common.ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	emailValue := common.NormalizeEmail(email)
	if err := common.ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := UniqueUserCheck(tx, "", emailValue, user.ID); err != nil {
			return err
		}
		return tx.Model(user).Updates(map[string]any{
			"display_name": displayName,
			"email":        emailValue,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	user.DisplayName = displayName
	user.Email = emailValue
	s.audit.Record(user, nil, "user.update_profile", "user", uuidShort(user.ID), nil, meta)
	return user, nil
}

func (s *Service) ListSessions(userID int64, currentID string) ([]SessionView, error) {
	var sessions []model.Session
	now := time.Now()
	if err := s.db.Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, now).
		Order("created_at DESC").Limit(50).Find(&sessions).Error; err != nil {
		return nil, err
	}
	views := make([]SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, SessionView{
			ID:         session.ID,
			Current:    session.ID == currentID,
			IP:         session.IP,
			UserAgent:  session.UserAgent,
			CreatedAt:  session.CreatedAt,
			LastSeenAt: session.LastSeenAt,
			ExpiresAt:  session.ExpiresAt,
		})
	}
	return views, nil
}

func (s *Service) RevokeSession(userID int64, sessionID, currentID string, meta common.RequestMeta) error {
	var session model.Session
	if err := s.db.Where("id = ? AND user_id = ?", sessionID, userID).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	now := time.Now()
	if err := s.db.Model(&session).Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.audit.Record(nil, nil, "auth.session_revoke", "session", sessionID, map[string]any{"current": sessionID == currentID, "user_id": userID}, meta)
	return nil
}

func (s *Service) RevokeOtherSessions(userID int64, currentID string, meta common.RequestMeta) error {
	now := time.Now()
	if err := s.db.Model(&model.Session{}).
		Where("user_id = ? AND id <> ? AND revoked_at IS NULL", userID, currentID).
		Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.audit.Record(nil, nil, "auth.sessions_revoke_others", "user", uuidShort(userID), nil, meta)
	return nil
}

func (s *Service) Memberships(userID int64) ([]common.MembershipView, error) {
	type row struct {
		OrganizationID int64
		Name           string
		Role           string
		Status         string
		UnitID         *int64
		JoinedAt       time.Time
	}
	var rows []row
	err := s.db.Table("organization_members AS m").
		Select("m.organization_id, o.name, m.role, o.status, m.unit_id, m.joined_at").
		Joins("JOIN organizations AS o ON o.id = m.organization_id").
		Where("m.user_id = ? AND m.status = ?", userID, model.MemberStatusActive).
		Order("o.name ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	views := make([]common.MembershipView, 0, len(rows))
	for _, item := range rows {
		views = append(views, common.MembershipView{
			OrganizationID: item.OrganizationID,
			Name:           item.Name,
			Role:           item.Role,
			Status:         item.Status,
			UnitID:         item.UnitID,
			JoinedAt:       item.JoinedAt,
		})
	}
	return views, nil
}

func UniqueUserCheck(tx *gorm.DB, username string, email *string, excludeID int64) error {
	if username != "" {
		var count int64
		query := tx.Model(&model.User{}).Where("username = ?", username)
		if excludeID > 0 {
			query = query.Where("id <> ?", excludeID)
		}
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrUsernameTaken
		}
	}
	if email != nil {
		var count int64
		query := tx.Model(&model.User{}).Where("email = ?", *email)
		if excludeID > 0 {
			query = query.Where("id <> ?", excludeID)
		}
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrEmailTaken
		}
	}
	return nil
}

func uuidShort(id int64) string {
	return strconv.FormatInt(id, 10)
}

// SessionView is one signed-in browser session shown to its owner.
type SessionView struct {
	ID         string    `json:"id"`
	Current    bool      `json:"current"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}
