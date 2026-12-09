package service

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

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSessionExpired = NewError(401, "session_expired", "Your session has expired")
	ErrUsernameTaken  = NewError(409, "username_taken", "Username is already in use")
	ErrEmailTaken     = NewError(409, "email_taken", "Email address is already in use")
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

type AuthService struct {
	db       *gorm.DB
	cfg      config.Config
	audit    *AuditService
	settings *SettingsService
	box      *security.SecretBox
	mailer   Mailer
}

func NewAuthService(db *gorm.DB, cfg config.Config, audit *AuditService, settings *SettingsService, mailer Mailer) *AuthService {
	box, err := security.NewSecretBox(cfg.EncryptionKey)
	if err != nil {
		log.Printf("initialize MFA secret box: %v", err)
	}
	return &AuthService{db: db, cfg: cfg, audit: audit, settings: settings, box: box, mailer: mailer}
}

func (s *AuthService) sessionIdleTTL() time.Duration {
	if s.settings != nil {
		return s.settings.SessionIdleTTL()
	}
	return s.cfg.SessionIdleTTL
}

func (s *AuthService) sessionAbsoluteTTL() time.Duration {
	if s.settings != nil {
		return s.settings.SessionAbsoluteTTL()
	}
	return s.cfg.SessionAbsoluteTTL
}

func (s *AuthService) passwordPolicy() security.PasswordPolicy {
	if s.settings != nil {
		return s.settings.PasswordPolicy()
	}
	return security.DefaultPasswordPolicy()
}

// platformName returns the operator-configured display name for transactional
// email. It falls back to a neutral label when branding has not been set.
func (s *AuthService) platformName() string {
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

func (s *AuthService) EnsureBootstrapAdmin() error {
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

func (s *AuthService) Register(username, displayName, email, password string, meta RequestMeta) (*model.User, error) {
	username = NormalizeUsername(username)
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if displayName = NormalizeDisplayName(displayName); displayName == "" {
		displayName = username
	}
	if err := ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	emailValue := NormalizeEmail(email)
	if err := ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	if err := security.ValidatePasswordWithPolicy(password, s.passwordPolicy()); err != nil {
		return nil, NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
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
		if err := uniqueUserCheck(tx, username, emailValue, 0); err != nil {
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
func (s *AuthService) RequestRegistrationCode(email string, meta RequestMeta) error {
	if s.settings == nil || !s.settings.EmailSelfRegistration() {
		return ErrRegistrationDisabled
	}
	emailValue := NormalizeEmail(email)
	if emailValue == nil || *emailValue == "" {
		return NewFieldError(400, "invalid_email", "Email address is required", map[string]string{"email": "Enter your email address"})
	}
	if err := ValidateEmail(emailValue); err != nil {
		return err
	}
	if s.mailer == nil || !s.mailer.SMTPConfigured() {
		return ErrEmailNotConfigured
	}
	now := time.Now()
	var recent model.EmailVerificationCode
	err := s.db.Where("email = ? AND purpose = ? AND created_at > ?", *emailValue, emailPurposeRegistration, now.Add(-emailCodeResendCooldown)).
		Order("id DESC").First(&recent).Error
	if err == nil {
		return ErrRateLimited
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
		return ErrNotificationSendFailed
	}
	s.audit.Record(nil, nil, "auth.registration_code", "email", "", map[string]any{"success": true}, meta)
	return nil
}

// RegisterWithEmailCode completes public self-registration after the email
// verification code is checked. The code is single-use and bound to the email
// address. Admin-created accounts use Register/CreateUser instead.
func (s *AuthService) RegisterWithEmailCode(username, displayName, email, password, code string, meta RequestMeta) (*model.User, error) {
	if s.settings == nil || !s.settings.EmailSelfRegistration() {
		return nil, ErrRegistrationDisabled
	}
	emailValue := NormalizeEmail(email)
	if emailValue == nil || *emailValue == "" {
		return nil, NewFieldError(400, "invalid_email", "Email address is required", map[string]string{"email": "Enter your email address"})
	}
	if err := ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	username = NormalizeUsername(username)
	if err := ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := security.ValidatePasswordWithPolicy(password, s.passwordPolicy()); err != nil {
		return nil, NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
	}
	if strings.TrimSpace(code) == "" {
		return nil, NewFieldError(400, "invalid_email_code", "Enter the email verification code", map[string]string{"email_code": "Enter the code from the email"})
	}
	if s.mailer == nil || !s.mailer.SMTPConfigured() {
		return nil, ErrEmailNotConfigured
	}
	if err := s.consumeRegistrationCode(*emailValue, code); err != nil {
		return nil, err
	}
	return s.Register(username, displayName, *emailValue, password, meta)
}

func (s *AuthService) consumeRegistrationCode(email, code string) error {
	code = strings.TrimSpace(code)
	now := time.Now()
	var row model.EmailVerificationCode
	err := s.db.Where("email = ? AND purpose = ? AND used_at IS NULL AND expires_at > ?", email, emailPurposeRegistration, now).
		Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrInvalidEmailCode
	}
	if err != nil {
		return err
	}
	if row.Attempts >= maxEmailCodeAttempts {
		s.db.Model(&row).Update("used_at", now)
		return ErrInvalidEmailCode
	}
	expected := emailCodeHash(code)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(row.CodeHash)) != 1 {
		s.db.Model(&row).Update("attempts", gorm.Expr("attempts + 1"))
		s.db.Model(&model.EmailVerificationCode{}).Where("id = ? AND attempts >= ?", row.ID, maxEmailCodeAttempts).Update("used_at", now)
		return ErrInvalidEmailCode
	}
	result := s.db.Model(&model.EmailVerificationCode{}).Where("id = ? AND used_at IS NULL", row.ID).Update("used_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrInvalidEmailCode
	}
	return nil
}

func emailCodeHash(code string) string {
	return security.SHA256Hex("email-code:" + strings.TrimSpace(code))
}

// CreateCaptcha returns a one-time graphical captcha. The answer is stored only
// as a hash and the challenge is consumed after a successful sign-in attempt.
func (s *AuthService) CreateCaptcha() (string, string, int, error) {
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

func (s *AuthService) VerifyCaptcha(id, answer string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.TrimSpace(answer) == "" {
		return ErrCaptchaRequired
	}
	now := time.Now()
	var row model.CaptchaChallenge
	err := s.db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrInvalidCaptcha
	}
	if err != nil {
		return err
	}
	if row.UsedAt != nil || now.After(row.ExpiresAt) {
		return ErrInvalidCaptcha
	}
	if row.Attempts >= maxCaptchaAttempts {
		s.db.Model(&row).Update("used_at", now)
		return ErrInvalidCaptcha
	}
	expected := security.SHA256Hex("captcha:" + security.NormalizeCaptchaAnswer(answer))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(row.AnswerHash)) != 1 {
		s.db.Model(&row).Update("attempts", gorm.Expr("attempts + 1"))
		s.db.Model(&model.CaptchaChallenge{}).Where("id = ? AND attempts >= ?", row.ID, maxCaptchaAttempts).Update("used_at", now)
		return ErrInvalidCaptcha
	}
	result := s.db.Model(&model.CaptchaChallenge{}).Where("id = ? AND used_at IS NULL", row.ID).Update("used_at", now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrInvalidCaptcha
	}
	return nil
}

// Login verifies the password. When the account has two-factor authentication
// enabled it returns a single-use challenge token instead of completing the
// sign-in; the caller must then call CompleteMFAChallenge. An empty challenge
// token means authentication is complete.
func (s *AuthService) Login(username, password string, meta RequestMeta) (*model.User, string, error) {
	username = NormalizeUsername(username)
	var user model.User
	err := s.db.Where("username = ?", username).First(&user).Error
	if err != nil {
		security.VerifyDummy(password)
		s.audit.Record(nil, nil, "auth.login_failed", "user", "", map[string]any{"username": username}, meta)
		return nil, "", ErrInvalidCredentials
	}
	ok, verifyErr := security.VerifyPassword(user.PasswordHash, password)
	if verifyErr != nil || !ok {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), nil, meta)
		return nil, "", ErrInvalidCredentials
	}
	if user.Status != model.UserStatusActive {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), map[string]any{"reason": "disabled"}, meta)
		return nil, "", NewError(403, "user_disabled", "This account has been disabled")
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

func (s *AuthService) CreateSession(user *model.User, meta RequestMeta) (string, *model.Session, error) {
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
		IP:              truncate(meta.IP, 64),
		UserAgent:       truncate(meta.UserAgent, 512),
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

func (s *AuthService) ResolveSession(raw string) (*model.User, *model.Session, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil, ErrUnauthorized
	}
	var session model.Session
	if err := s.db.Where("token_hash = ?", security.SHA256Hex(raw)).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrUnauthorized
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
		return nil, nil, ErrUnauthorized
	}
	if user.Status != model.UserStatusActive || session.UserAuthVersion != user.AuthVersion {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("revoked_at", now)
		return nil, nil, ErrUnauthorized
	}
	if now.Sub(session.LastSeenAt) > time.Minute {
		s.db.Model(&model.Session{}).Where("id = ?", session.ID).Update("last_seen_at", now)
		session.LastSeenAt = now
	}
	return &user, &session, nil
}

func (s *AuthService) Logout(sessionID string, actor *model.User, meta RequestMeta) error {
	now := time.Now()
	if err := s.db.Model(&model.Session{}).Where("id = ?", sessionID).Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.audit.Record(actor, nil, "auth.logout", "session", sessionID, nil, meta)
	return nil
}

func (s *AuthService) ChangePassword(user *model.User, currentPassword, newPassword string, meta RequestMeta) (*model.User, string, *model.Session, error) {
	ok, err := security.VerifyPassword(user.PasswordHash, currentPassword)
	if err != nil || !ok {
		return nil, "", nil, ErrInvalidCurrentPass
	}
	if currentPassword == newPassword {
		return nil, "", nil, NewFieldError(400, "password_reused", "New password must be different from the current password", map[string]string{"new_password": "Choose a different password"})
	}
	if err := security.ValidatePasswordWithPolicy(newPassword, s.passwordPolicy()); err != nil {
		return nil, "", nil, NewFieldError(400, "invalid_password", err.Error(), map[string]string{"new_password": err.Error()})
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

func (s *AuthService) UpdateProfile(user *model.User, displayName, email string, meta RequestMeta) (*model.User, error) {
	displayName = NormalizeDisplayName(displayName)
	if err := ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	emailValue := NormalizeEmail(email)
	if err := ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := uniqueUserCheck(tx, "", emailValue, user.ID); err != nil {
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

func (s *AuthService) ListSessions(userID int64, currentID string) ([]SessionView, error) {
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

func (s *AuthService) RevokeSession(userID int64, sessionID, currentID string, meta RequestMeta) error {
	var session model.Session
	if err := s.db.Where("id = ? AND user_id = ?", sessionID, userID).First(&session).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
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

func (s *AuthService) RevokeOtherSessions(userID int64, currentID string, meta RequestMeta) error {
	now := time.Now()
	if err := s.db.Model(&model.Session{}).
		Where("user_id = ? AND id <> ? AND revoked_at IS NULL", userID, currentID).
		Update("revoked_at", now).Error; err != nil {
		return err
	}
	s.audit.Record(nil, nil, "auth.sessions_revoke_others", "user", uuidShort(userID), nil, meta)
	return nil
}

func (s *AuthService) Memberships(userID int64) ([]MembershipView, error) {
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
	views := make([]MembershipView, 0, len(rows))
	for _, item := range rows {
		views = append(views, MembershipView{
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

func ActiveOrgCount(tx *gorm.DB, userID int64) (int64, error) {
	var count int64
	err := tx.Model(&model.OrganizationMember{}).
		Where("user_id = ? AND status = ?", userID, model.MemberStatusActive).
		Count(&count).Error
	return count, err
}

func lockUser(tx *gorm.DB, userID int64) error {
	var user model.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&user, userID).Error
}

func uniqueUserCheck(tx *gorm.DB, username string, email *string, excludeID int64) error {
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

func itoa(id int64) string {
	return strconv.FormatInt(id, 10)
}
