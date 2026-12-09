package service

import (
	"errors"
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

type AuthService struct {
	db    *gorm.DB
	cfg   config.Config
	audit *AuditService
}

func NewAuthService(db *gorm.DB, cfg config.Config, audit *AuditService) *AuthService {
	return &AuthService{db: db, cfg: cfg, audit: audit}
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
	if err := security.ValidatePassword(password); err != nil {
		return nil, NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}

	user := model.User{
		Username:     username,
		PasswordHash: hash,
		DisplayName:  displayName,
		Email:        emailValue,
		Role:         model.RoleNormal,
		Status:       model.UserStatusActive,
		AuthVersion:  1,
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

func (s *AuthService) Login(username, password string, meta RequestMeta) (*model.User, error) {
	username = NormalizeUsername(username)
	var user model.User
	err := s.db.Where("username = ?", username).First(&user).Error
	if err != nil {
		security.VerifyDummy(password)
		s.audit.Record(nil, nil, "auth.login_failed", "user", "", map[string]any{"username": username}, meta)
		return nil, ErrInvalidCredentials
	}
	ok, verifyErr := security.VerifyPassword(user.PasswordHash, password)
	if verifyErr != nil || !ok {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), nil, meta)
		return nil, ErrInvalidCredentials
	}
	if user.Status != model.UserStatusActive {
		s.audit.Record(&user, nil, "auth.login_failed", "user", uuidShort(user.ID), map[string]any{"reason": "disabled"}, meta)
		return nil, NewError(403, "user_disabled", "This account has been disabled")
	}
	now := time.Now()
	if err := s.db.Model(&user).Update("last_login_at", now).Error; err != nil {
		return nil, err
	}
	user.LastLoginAt = &now
	s.audit.Record(&user, nil, "auth.login", "user", uuidShort(user.ID), nil, meta)
	return &user, nil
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
		ExpiresAt:       now.Add(s.cfg.SessionAbsoluteTTL),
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
	if now.Sub(session.LastSeenAt) > s.cfg.SessionIdleTTL {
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
	if err := security.ValidatePassword(newPassword); err != nil {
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
