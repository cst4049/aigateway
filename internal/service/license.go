package service

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
	settingLicensePlatformCode = "license_platform_code"
	settingLicensePublicKey    = "license_public_key"
	settingLicensePrivateKey   = "license_private_key"
	settingLicenseDocument     = "license_document"
	settingLicenseLastSeen     = "license_last_seen_at"

	licenseVersion         = 1
	licenseAlgorithm       = "ed25519"
	licenseClockTolerance  = 10 * time.Minute
	licenseIssueTolerance  = 5 * time.Minute
	licenseMinValidDays    = 1
	licenseMaxValidDays    = 3650
	maxLicenseDocumentSize = 64 << 10
	maxLicenseFeatures     = 32
	maxLicenseFeatureLen   = 64
	maxLicenseCustomerLen  = 128
)

// LicensePayload is the signed part of a platform license. The signature
// covers the canonical JSON encoding of this struct, so adding fields requires
// a new license version rather than silently changing what older signatures
// vouch for.
type LicensePayload struct {
	Version      int       `json:"version"`
	LicenseID    string    `json:"license_id"`
	PlatformCode string    `json:"platform_code"`
	Customer     string    `json:"customer"`
	IssuedAt     time.Time `json:"issued_at"`
	NotBefore    time.Time `json:"not_before"`
	ExpiresAt    time.Time `json:"expires_at"`
	Features     []string  `json:"features,omitempty"`
	MaxUsers     int       `json:"max_users,omitempty"`
}

type LicenseEnvelope struct {
	Algorithm string         `json:"algorithm"`
	KeyID     string         `json:"key_id"`
	Payload   LicensePayload `json:"payload"`
	Signature string         `json:"signature"`
}

// LicenseView is the verified payload plus the derived state. The raw document
// is returned separately so administrators can export exactly what was signed.
type LicenseView struct {
	LicenseID    string    `json:"license_id"`
	PlatformCode string    `json:"platform_code"`
	Customer     string    `json:"customer"`
	IssuedAt     time.Time `json:"issued_at"`
	NotBefore    time.Time `json:"not_before"`
	ExpiresAt    time.Time `json:"expires_at"`
	Features     []string  `json:"features"`
	MaxUsers     int       `json:"max_users"`
	Status       string    `json:"status"`
	Message      string    `json:"message,omitempty"`
}

type LicenseStatusView struct {
	PlatformCode   string       `json:"platform_code"`
	PublicKey      string       `json:"public_key"`
	KeyID          string       `json:"key_id"`
	IssuingEnabled bool         `json:"issuing_enabled"`
	License        *LicenseView `json:"license"`
	Document       string       `json:"document,omitempty"`
	LastSeenAt     *time.Time   `json:"last_seen_at,omitempty"`
	ClockTampered  bool         `json:"clock_tampered"`
	ServerTime     time.Time    `json:"server_time"`
	ExpiresInDays  int          `json:"expires_in_days"`
}

type LicenseIssueInput struct {
	Customer  string
	ValidDays int
	Features  []string
	MaxUsers  int
}

// Service manages signed platform licenses. Validity is decided by the
// Ed25519 signature and the signed dates; the database only remembers the
// document and a last-seen checkpoint used to notice a clock moved backwards.
type LicenseService struct {
	db    *gorm.DB
	audit *common.AuditService
	box   *security.SecretBox

	mu           sync.RWMutex
	platformCode string
	publicKey    ed25519.PublicKey
	privateKey   ed25519.PrivateKey
	keyID        string
	document     string
	lastSeen     time.Time
}

func NewLicenseService(db *gorm.DB, audit *common.AuditService, encryptionKey []byte, publicKeyEnv, privateKeyEnv string) *LicenseService {
	box, err := security.NewSecretBox(encryptionKey)
	if err != nil {
		log.Printf("initialize license secret box: %v", err)
	}
	service := &LicenseService{db: db, audit: audit, box: box}
	service.loadPlatformCode()
	service.loadKeys(strings.TrimSpace(publicKeyEnv), strings.TrimSpace(privateKeyEnv))
	service.loadDocument()
	return service
}

func (s *LicenseService) loadPlatformCode() {
	var row model.SystemSetting
	err := s.db.Where("key = ?", settingLicensePlatformCode).First(&row).Error
	if err == nil && strings.TrimSpace(row.Value) != "" {
		s.platformCode = strings.TrimSpace(row.Value)
		return
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("load license platform code: %v", err)
	}
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		log.Printf("generate license platform code: %v", err)
		return
	}
	code := "PLT-" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	s.platformCode = code
	if err := s.putSetting(settingLicensePlatformCode, code); err != nil {
		log.Printf("save license platform code: %v", err)
	}
}

func (s *LicenseService) loadKeys(publicKeyEnv, privateKeyEnv string) {
	if publicKeyEnv != "" || privateKeyEnv != "" {
		s.loadEnvironmentKeys(publicKeyEnv, privateKeyEnv)
		return
	}

	var rows []model.SystemSetting
	if err := s.db.Where("key IN ?", []string{settingLicensePublicKey, settingLicensePrivateKey}).Find(&rows).Error; err != nil {
		log.Printf("load license keys: %v", err)
		return
	}
	var storedPublic, storedPrivate string
	for _, row := range rows {
		switch row.Key {
		case settingLicensePublicKey:
			storedPublic = strings.TrimSpace(row.Value)
		case settingLicensePrivateKey:
			storedPrivate = s.openSecret(row.Value)
		}
	}
	if storedPublic != "" {
		publicKey, err := decodePublicKey(storedPublic)
		if err != nil {
			log.Printf("stored license public key is invalid: %v", err)
			return
		}
		s.setPublicKey(publicKey)
		if storedPrivate != "" {
			if privateKey, err := decodePrivateKey(storedPrivate); err == nil {
				s.privateKey = privateKey
			} else {
				log.Printf("stored license private key is invalid: %v", err)
			}
		}
		return
	}
	s.generateKeypair(true)
}

func (s *LicenseService) loadEnvironmentKeys(publicKeyEnv, privateKeyEnv string) {
	var publicKey ed25519.PublicKey
	if privateKeyEnv != "" {
		privateKey, err := decodePrivateKey(privateKeyEnv)
		if err != nil {
			log.Printf("ORG_PORTAL_LICENSE_PRIVATE_KEY is invalid: %v", err)
		} else {
			publicKey = privateKey.Public().(ed25519.PublicKey)
			s.privateKey = privateKey
		}
	}
	if publicKeyEnv != "" {
		parsed, err := decodePublicKey(publicKeyEnv)
		if err != nil {
			log.Printf("ORG_PORTAL_LICENSE_PUBLIC_KEY is invalid: %v", err)
			s.privateKey = nil
			return
		}
		if publicKey != nil && !publicKey.Equal(parsed) {
			log.Printf("license public and private keys do not match: issuing disabled")
			s.privateKey = nil
		}
		publicKey = parsed
	}
	if publicKey != nil {
		s.setPublicKey(publicKey)
	}
}

func (s *LicenseService) generateKeypair(persist bool) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		log.Printf("generate license keypair: %v", err)
		return
	}
	s.setPublicKey(publicKey)
	s.privateKey = privateKey
	if !persist {
		return
	}
	sealed, err := s.sealSecret(base64.StdEncoding.EncodeToString(privateKey.Seed()))
	if err != nil {
		log.Printf("seal license private key: %v", err)
		s.privateKey = nil
		return
	}
	rows := []model.SystemSetting{
		{Key: settingLicensePublicKey, Value: base64.StdEncoding.EncodeToString(publicKey)},
		{Key: settingLicensePrivateKey, Value: sealed},
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		log.Printf("save license keypair: %v", err)
		s.privateKey = nil
	}
}

func (s *LicenseService) setPublicKey(publicKey ed25519.PublicKey) {
	if len(publicKey) != ed25519.PublicKeySize {
		return
	}
	s.publicKey = publicKey
	sum := sha256.Sum256(publicKey)
	s.keyID = hex.EncodeToString(sum[:8])
}

func (s *LicenseService) loadDocument() {
	var rows []model.SystemSetting
	if err := s.db.Where("key IN ?", []string{settingLicenseDocument, settingLicenseLastSeen}).Find(&rows).Error; err != nil {
		log.Printf("load license document: %v", err)
		return
	}
	for _, row := range rows {
		switch row.Key {
		case settingLicenseDocument:
			s.document = row.Value
		case settingLicenseLastSeen:
			if parsed, err := time.Parse(time.RFC3339Nano, row.Value); err == nil {
				s.lastSeen = parsed
			}
		}
	}
}

func (s *LicenseService) openSecret(encoded string) string {
	if encoded == "" || s.box == nil {
		return ""
	}
	plaintext, err := s.box.Open(encoded)
	if err != nil {
		log.Printf("cannot decrypt stored license key: %v", err)
		return ""
	}
	return plaintext
}

func (s *LicenseService) sealSecret(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if s.box == nil {
		return "", errors.New("encryption key unavailable")
	}
	return s.box.Seal(plaintext)
}

func (s *LicenseService) putSetting(key, value string) error {
	row := model.SystemSetting{Key: key, Value: value}
	return s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
}

func decodePublicKey(value string) (ed25519.PublicKey, error) {
	raw, err := decodeKeyMaterial(value)
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be %d bytes", ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

func decodePrivateKey(value string) (ed25519.PrivateKey, error) {
	raw, err := decodeKeyMaterial(value)
	if err != nil {
		return nil, err
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("private key must be %d or %d bytes", ed25519.SeedSize, ed25519.PrivateKeySize)
	}
}

func decodeKeyMaterial(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if raw, err := encoding.DecodeString(value); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	return nil, errors.New("key is not valid base64")
}

// Status returns the current license state. It never blocks sign-in; callers
// use it to display licensing information and warnings.
func (s *LicenseService) Status() LicenseStatusView {
	s.mu.RLock()
	document := s.document
	lastSeen := s.lastSeen
	publicKey := s.publicKey
	keyID := s.keyID
	platformCode := s.platformCode
	issuing := s.privateKey != nil
	s.mu.RUnlock()

	now := time.Now()
	view := LicenseStatusView{
		PlatformCode:   platformCode,
		KeyID:          keyID,
		IssuingEnabled: issuing,
		Document:       document,
		ServerTime:     now,
	}
	if len(publicKey) == ed25519.PublicKeySize {
		view.PublicKey = base64.StdEncoding.EncodeToString(publicKey)
	}
	if !lastSeen.IsZero() {
		stored := lastSeen
		view.LastSeenAt = &stored
	}
	if strings.TrimSpace(document) == "" {
		return view
	}

	envelope, payload, err := parseLicenseDocument(document)
	if err != nil {
		view.License = &LicenseView{Status: "invalid", Message: err.Error()}
		return view
	}
	if _, verifyErr := verifyLicenseEnvelope(envelope, payload, publicKey, keyID); verifyErr != nil {
		view.License = &LicenseView{Status: "invalid", Message: verifyErr.Error()}
		return view
	}

	license := licenseViewFromPayload(payload)
	view.License = &license
	if !strings.EqualFold(strings.TrimSpace(payload.PlatformCode), strings.TrimSpace(platformCode)) {
		license.Status = "platform_mismatch"
		license.Message = "This license was issued for a different platform code."
		return view
	}
	if payload.IssuedAt.After(now.Add(licenseIssueTolerance)) {
		license.Status = "not_yet_valid"
		license.Message = "The license issue time is in the future. Check the server clock."
		return view
	}

	if !lastSeen.IsZero() && now.Add(licenseClockTolerance).Before(lastSeen) {
		view.ClockTampered = true
		license.Status = "clock_rollback"
		license.Message = "The server clock moved backwards since the license was last checked. Correct the clock before relying on this license."
		return view
	}

	if now.Before(payload.NotBefore) {
		license.Status = "not_yet_valid"
		license.Message = "The license is not valid yet."
		return view
	}
	if !now.Before(payload.ExpiresAt) {
		license.Status = "expired"
		license.Message = "The license has expired."
		return view
	}

	license.Status = "active"
	view.ExpiresInDays = int(payload.ExpiresAt.Sub(now).Hours() / 24)
	s.mu.Lock()
	s.lastSeen = now
	s.mu.Unlock()
	view.LastSeenAt = &now
	_ = s.putSetting(settingLicenseLastSeen, now.Format(time.RFC3339Nano))
	return view
}

func (s *LicenseService) Import(actor *model.User, document string, meta common.RequestMeta) (*LicenseStatusView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	document = strings.TrimSpace(document)
	if document == "" {
		return nil, common.NewFieldError(400, "invalid_license", "Paste a license or choose a license file", map[string]string{"license": "Required"})
	}
	if len(document) > maxLicenseDocumentSize {
		return nil, common.NewFieldError(400, "invalid_license", "The license file is too large", map[string]string{"license": "Use a license under 64 KB"})
	}

	s.mu.RLock()
	publicKey := s.publicKey
	keyID := s.keyID
	platformCode := s.platformCode
	s.mu.RUnlock()
	envelope, payload, err := parseLicenseDocument(document)
	if err != nil {
		return nil, common.NewFieldError(400, "invalid_license", err.Error(), map[string]string{"license": "The file is not a valid license"})
	}
	if _, err := verifyLicenseEnvelope(envelope, payload, publicKey, keyID); err != nil {
		return nil, common.NewFieldError(400, "invalid_license", err.Error(), map[string]string{"license": "The signature does not match this platform"})
	}
	if !strings.EqualFold(strings.TrimSpace(payload.PlatformCode), strings.TrimSpace(platformCode)) {
		return nil, common.NewFieldError(400, "license_platform_mismatch", "This license was issued for a different platform code", map[string]string{"license": "Platform code does not match"})
	}
	now := time.Now()
	if payload.IssuedAt.After(now.Add(licenseIssueTolerance)) {
		return nil, common.NewFieldError(400, "license_clock_invalid", "The license issue time is in the future. Check the server clock.", map[string]string{"license": "Issue time is in the future"})
	}
	if !payload.ExpiresAt.After(payload.NotBefore) {
		return nil, common.NewFieldError(400, "invalid_license", "The license expiry must be after its start time", map[string]string{"license": "Invalid date range"})
	}

	canonical, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.putSetting(settingLicenseDocument, string(canonical)); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.document = string(canonical)
	if now.After(s.lastSeen) {
		s.lastSeen = now
	}
	s.mu.Unlock()
	_ = s.putSetting(settingLicenseLastSeen, now.Format(time.RFC3339Nano))
	s.audit.Record(actor, nil, "license.import", "license", payload.LicenseID, map[string]any{
		"customer":   payload.Customer,
		"platform":   payload.PlatformCode,
		"expires_at": payload.ExpiresAt.Format(time.RFC3339),
		"license_id": payload.LicenseID,
		"key_id":     keyID,
	}, meta)
	status := s.Status()
	return &status, nil
}

// dropStaleEmailSecrets is intentionally absent: license management never
// touches notification credentials.

func (s *LicenseService) Issue(actor *model.User, input LicenseIssueInput, meta common.RequestMeta) (*LicenseStatusView, error) {
	if actor == nil || !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	customer := strings.TrimSpace(input.Customer)
	if customer == "" || len([]rune(customer)) > maxLicenseCustomerLen {
		return nil, common.NewFieldError(400, "invalid_license_customer", "Enter a customer name of at most 128 characters", map[string]string{"customer": "Enter the licensee name"})
	}
	if input.ValidDays < licenseMinValidDays || input.ValidDays > licenseMaxValidDays {
		return nil, common.NewFieldError(400, "invalid_license_days", "License validity must be between 1 and 3650 days", map[string]string{"valid_days": "Use 1-3650 days"})
	}
	if input.MaxUsers < 0 || input.MaxUsers > 1000000 {
		return nil, common.NewFieldError(400, "invalid_license_users", "User limit must be between 0 and 1000000", map[string]string{"max_users": "Use 0-1000000"})
	}
	features := normalizeLicenseFeatures(input.Features)
	if len(features) > maxLicenseFeatures {
		return nil, common.NewFieldError(400, "invalid_license_features", "A license can list at most 32 features", map[string]string{"features": "Use at most 32 features"})
	}

	s.mu.RLock()
	privateKey := s.privateKey
	publicKey := s.publicKey
	keyID := s.keyID
	platformCode := s.platformCode
	s.mu.RUnlock()
	if privateKey == nil || len(publicKey) != ed25519.PublicKeySize {
		return nil, common.NewError(400, "license_issuing_unavailable", "License signing is not configured on this server")
	}
	licenseID, err := security.RandomToken(18)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	payload := LicensePayload{
		Version:      licenseVersion,
		LicenseID:    licenseID,
		PlatformCode: platformCode,
		Customer:     customer,
		IssuedAt:     now,
		NotBefore:    now.Add(-licenseIssueTolerance),
		ExpiresAt:    now.AddDate(0, 0, input.ValidDays),
		Features:     features,
		MaxUsers:     input.MaxUsers,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	envelope := LicenseEnvelope{
		Algorithm: licenseAlgorithm,
		KeyID:     keyID,
		Payload:   payload,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(privateKey, payloadBytes)),
	}
	document, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := s.putSetting(settingLicenseDocument, string(document)); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.document = string(document)
	if now.After(s.lastSeen) {
		s.lastSeen = now
	}
	s.mu.Unlock()
	_ = s.putSetting(settingLicenseLastSeen, now.Format(time.RFC3339Nano))
	s.audit.Record(actor, nil, "license.issue", "license", licenseID, map[string]any{
		"customer":   customer,
		"platform":   platformCode,
		"expires_at": payload.ExpiresAt.Format(time.RFC3339),
		"valid_days": input.ValidDays,
		"key_id":     keyID,
	}, meta)
	status := s.Status()
	return &status, nil
}

func parseLicenseDocument(document string) (*LicenseEnvelope, *LicensePayload, error) {
	var envelope LicenseEnvelope
	decoder := json.NewDecoder(strings.NewReader(document))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return nil, nil, fmt.Errorf("the file is not a valid license")
	}
	if envelope.Payload.Version != licenseVersion {
		return nil, nil, fmt.Errorf("unsupported license version")
	}
	if envelope.Algorithm != licenseAlgorithm {
		return nil, nil, fmt.Errorf("unsupported license algorithm")
	}
	return &envelope, &envelope.Payload, nil
}

func verifyLicenseEnvelope(envelope *LicenseEnvelope, payload *LicensePayload, publicKey ed25519.PublicKey, keyID string) (bool, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return false, fmt.Errorf("this server has no license verification key")
	}
	if envelope.KeyID != keyID {
		return false, fmt.Errorf("the license was signed by a different key")
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return false, fmt.Errorf("the license signature is malformed")
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	if !ed25519.Verify(publicKey, payloadBytes, signature) {
		return false, fmt.Errorf("the license signature is invalid")
	}
	return true, nil
}

func licenseViewFromPayload(payload *LicensePayload) LicenseView {
	return LicenseView{
		LicenseID:    payload.LicenseID,
		PlatformCode: payload.PlatformCode,
		Customer:     payload.Customer,
		IssuedAt:     payload.IssuedAt,
		NotBefore:    payload.NotBefore,
		ExpiresAt:    payload.ExpiresAt,
		Features:     append([]string(nil), payload.Features...),
		MaxUsers:     payload.MaxUsers,
		Status:       "active",
	}
}

func normalizeLicenseFeatures(features []string) []string {
	result := make([]string, 0, len(features))
	seen := make(map[string]struct{}, len(features))
	for _, feature := range features {
		feature = strings.TrimSpace(feature)
		if feature == "" || len([]rune(feature)) > maxLicenseFeatureLen {
			continue
		}
		if _, ok := seen[feature]; ok {
			continue
		}
		seen[feature] = struct{}{}
		result = append(result, feature)
	}
	return result
}
