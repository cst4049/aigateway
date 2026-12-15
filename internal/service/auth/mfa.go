package auth

import (
	"crypto/subtle"
	"errors"
	"log"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	mfaChallengeTTL = 5 * time.Minute
	maxMFAAttempts  = 5
)

// createMFAChallenge issues a short-lived, single-use token after the password
// step of a two-factor sign-in.
func (s *Service) createMFAChallenge(user *model.User, meta common.RequestMeta) (string, error) {
	raw, err := security.RandomToken(32)
	if err != nil {
		return "", err
	}
	now := time.Now()
	challenge := model.MFAChallenge{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TokenHash: security.SHA256Hex(raw),
		ExpiresAt: now.Add(mfaChallengeTTL),
		CreatedAt: now,
	}
	if err := s.db.Create(&challenge).Error; err != nil {
		return "", err
	}
	s.db.Where("expires_at < ?", now).Delete(&model.MFAChallenge{})
	s.audit.Record(user, nil, "auth.mfa_challenge", "user", uuidShort(user.ID), nil, meta)
	return raw, nil
}

// CompleteMFAChallenge verifies the second factor and finishes the sign-in.
// The challenge is single use and expires quickly; the TOTP step is recorded
// so the same code cannot be replayed.
func (s *Service) CompleteMFAChallenge(token, code string, meta common.RequestMeta) (*model.User, error) {
	token = strings.TrimSpace(token)
	code = strings.TrimSpace(code)
	if token == "" || code == "" {
		return nil, common.ErrInvalidMFACode
	}
	var challenge model.MFAChallenge
	if err := s.db.Where("token_hash = ?", security.SHA256Hex(token)).First(&challenge).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrMFAChallengeExpired
		}
		return nil, err
	}
	now := time.Now()
	if challenge.UsedAt != nil || !now.Before(challenge.ExpiresAt) || challenge.Attempts >= maxMFAAttempts {
		return nil, common.ErrMFAChallengeExpired
	}
	var user model.User
	if err := s.db.First(&user, challenge.UserID).Error; err != nil {
		return nil, common.ErrMFAChallengeExpired
	}
	if !user.MFAEnabled || user.Status != model.UserStatusActive {
		return nil, common.ErrMFAChallengeExpired
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.verifyMFACode(tx, &user, code); err != nil {
			return err
		}
		used := tx.Model(&model.MFAChallenge{}).Where("id = ? AND used_at IS NULL", challenge.ID).Update("used_at", now)
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected == 0 {
			return common.ErrMFAChallengeExpired
		}
		return tx.Model(&model.User{}).Where("id = ?", user.ID).Update("last_login_at", now).Error
	})
	if err != nil {
		if errors.Is(err, common.ErrInvalidMFACode) {
			s.db.Model(&model.MFAChallenge{}).Where("id = ? AND used_at IS NULL", challenge.ID).
				UpdateColumn("attempts", gorm.Expr("attempts + 1"))
			s.audit.Record(&user, nil, "auth.mfa_failed", "user", uuidShort(user.ID), nil, meta)
		}
		return nil, err
	}
	user.LastLoginAt = &now
	s.audit.Record(&user, nil, "auth.login", "user", uuidShort(user.ID), map[string]any{"method": "mfa"}, meta)
	return &user, nil
}

// verifyMFACode accepts either a TOTP code or an unused recovery code and
// consumes whichever matched.
func (s *Service) verifyMFACode(tx *gorm.DB, user *model.User, code string) (int64, error) {
	code = strings.TrimSpace(code)
	if len(code) == 6 {
		if s.box == nil || user.MFASecret == "" {
			return 0, common.ErrInvalidMFACode
		}
		secret, err := s.box.Open(user.MFASecret)
		if err != nil {
			log.Printf("open MFA secret for user %d: %v", user.ID, err)
			return 0, common.ErrInvalidMFACode
		}
		step, ok := security.MatchTOTP(secret, code, time.Now(), 1)
		if !ok {
			return 0, common.ErrInvalidMFACode
		}
		result := tx.Model(&model.User{}).Where("id = ? AND mfa_last_used_step < ?", user.ID, step).
			Update("mfa_last_used_step", step)
		if result.Error != nil {
			return 0, result.Error
		}
		if result.RowsAffected == 0 {
			// The code belongs to an already accepted time step.
			return 0, common.ErrInvalidMFACode
		}
		user.MFALastUsedStep = step
		return step, nil
	}
	normalized := security.NormalizeRecoveryCode(code)
	if normalized == "" {
		return 0, common.ErrInvalidMFACode
	}
	hash := security.SHA256Hex(normalized)
	hashes := make([]string, 0)
	for _, line := range strings.Split(user.MFARecoveryHashes, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			hashes = append(hashes, line)
		}
	}
	matched := -1
	for i, stored := range hashes {
		if subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		return 0, common.ErrInvalidMFACode
	}
	remaining := append(hashes[:matched], hashes[matched+1:]...)
	joined := strings.Join(remaining, "\n")
	if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Update("mfa_recovery_hashes", joined).Error; err != nil {
		return 0, err
	}
	user.MFARecoveryHashes = joined
	return 0, nil
}

// BeginMFAEnrollment re-authenticates the account with its password and writes
// a pending TOTP secret. The secret becomes active only after the user proves
// possession by confirming a code.
func (s *Service) BeginMFAEnrollment(user *model.User, password string, meta common.RequestMeta) (string, string, error) {
	ok, err := security.VerifyPassword(user.PasswordHash, password)
	if err != nil || !ok {
		return "", "", common.ErrInvalidCurrentPass
	}
	if user.MFAEnabled {
		return "", "", common.ErrMFAAlreadyEnabled
	}
	if s.box == nil {
		return "", "", errors.New("MFA secret storage is unavailable")
	}
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	sealed, err := s.box.Seal(secret)
	if err != nil {
		return "", "", err
	}
	if err := s.db.Model(&model.User{}).Where("id = ?", user.ID).Update("mfa_secret", sealed).Error; err != nil {
		return "", "", err
	}
	user.MFASecret = sealed
	issuer := "Org Portal"
	if s.settings != nil {
		if name := s.settings.Branding().PlatformNameEn; name != "" {
			issuer = name
		}
	}
	s.audit.Record(user, nil, "auth.mfa_setup_started", "user", uuidShort(user.ID), nil, meta)
	return secret, security.OTPAuthURL(issuer, user.Username, secret), nil
}

// ConfirmMFAEnrollment activates MFA and returns the recovery codes exactly
// once. Only their hashes are stored.
func (s *Service) ConfirmMFAEnrollment(user *model.User, code, currentSessionID string, meta common.RequestMeta) ([]string, error) {
	if user.MFAEnabled {
		return nil, common.ErrMFAAlreadyEnabled
	}
	if s.box == nil || user.MFASecret == "" {
		return nil, common.ErrMFANotEnabled
	}
	secret, err := s.box.Open(user.MFASecret)
	if err != nil {
		log.Printf("open MFA secret for user %d: %v", user.ID, err)
		return nil, common.ErrInvalidMFACode
	}
	step, ok := security.MatchTOTP(secret, code, time.Now(), 1)
	if !ok {
		s.audit.Record(user, nil, "auth.mfa_failed", "user", uuidShort(user.ID), map[string]any{"stage": "enrollment"}, meta)
		return nil, common.ErrInvalidMFACode
	}
	codes, err := security.GenerateRecoveryCodes()
	if err != nil {
		return nil, err
	}
	hashes := make([]string, 0, len(codes))
	for _, item := range codes {
		hashes = append(hashes, security.SHA256Hex(security.NormalizeRecoveryCode(item)))
	}
	joined := strings.Join(hashes, "\n")
	now := time.Now()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"mfa_enabled":         true,
			"mfa_recovery_hashes": joined,
			"mfa_last_used_step":  step,
		}).Error; err != nil {
			return err
		}
		if currentSessionID == "" {
			return nil
		}
		return tx.Model(&model.Session{}).
			Where("user_id = ? AND id <> ? AND revoked_at IS NULL", user.ID, currentSessionID).
			Update("revoked_at", now).Error
	})
	if err != nil {
		return nil, err
	}
	user.MFAEnabled = true
	user.MFARecoveryHashes = joined
	user.MFALastUsedStep = step
	s.audit.Record(user, nil, "auth.mfa_enabled", "user", uuidShort(user.ID), nil, meta)
	return codes, nil
}

// DisableMFA requires the password and a current code. MFA cannot be turned off
// while the platform policy requires it for the account's role.
func (s *Service) DisableMFA(user *model.User, password, code, currentSessionID string, meta common.RequestMeta) error {
	ok, err := security.VerifyPassword(user.PasswordHash, password)
	if err != nil || !ok {
		return common.ErrInvalidCurrentPass
	}
	if !user.MFAEnabled {
		return common.ErrMFANotEnabled
	}
	if s.settings != nil && s.settings.MFARequiredForRole(user.Role) {
		return common.ErrMFARequiredByPolicy
	}
	now := time.Now()
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.verifyMFACode(tx, user, code); err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"mfa_enabled":         false,
			"mfa_secret":          "",
			"mfa_recovery_hashes": "",
			"mfa_last_used_step":  int64(0),
		}).Error; err != nil {
			return err
		}
		if currentSessionID == "" {
			return nil
		}
		return tx.Model(&model.Session{}).
			Where("user_id = ? AND id <> ? AND revoked_at IS NULL", user.ID, currentSessionID).
			Update("revoked_at", now).Error
	})
	if err != nil {
		if errors.Is(err, common.ErrInvalidMFACode) {
			s.audit.Record(user, nil, "auth.mfa_failed", "user", uuidShort(user.ID), map[string]any{"stage": "disable"}, meta)
		}
		return err
	}
	user.MFAEnabled = false
	user.MFASecret = ""
	user.MFARecoveryHashes = ""
	user.MFALastUsedStep = 0
	s.audit.Record(user, nil, "auth.mfa_disabled", "user", uuidShort(user.ID), nil, meta)
	return nil
}
