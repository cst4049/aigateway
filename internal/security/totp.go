package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpSecretBytes = 20
	totpDigits      = 6
	totpPeriodSecs  = 30
	// RecoveryCodeCount is the number of single-use recovery codes issued when
	// two-factor authentication is enabled.
	RecoveryCodeCount = 10
	recoveryCodeBytes = 10
)

// GenerateTOTPSecret returns a new base32-encoded secret for RFC 6238 TOTP.
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, totpSecretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate totp secret: %w", err)
	}
	return base32NoPad.EncodeToString(raw), nil
}

// TOTPCode returns the six-digit code for the 30-second step containing t.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	return totpCodeForKey(key, uint64(t.Unix()/totpPeriodSecs)), nil
}

// MatchTOTP reports whether code is valid for the step containing t or one of
// the configured neighbouring steps. It returns the matching step so callers
// can reject a code that was already used.
func MatchTOTP(secret, code string, t time.Time, window int) (int64, bool) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return 0, false
	}
	code = normalizeDigits(code)
	if len(code) != totpDigits {
		return 0, false
	}
	base := t.Unix() / totpPeriodSecs
	for offset := -window; offset <= window; offset++ {
		step := base + int64(offset)
		if step < 0 {
			continue
		}
		expected := totpCodeForKey(key, uint64(step))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// OTPAuthURL builds the otpauth:// provisioning URI understood by
// authenticator applications.
func OTPAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	query := url.Values{}
	query.Set("secret", secret)
	query.Set("issuer", issuer)
	query.Set("algorithm", "SHA1")
	query.Set("digits", "6")
	query.Set("period", "30")
	return "otpauth://totp/" + label + "?" + query.Encode()
}

// GenerateRecoveryCodes returns human-readable single-use recovery codes. Each
// code carries 80 bits of randomness; callers must store only their hashes.
func GenerateRecoveryCodes() ([]string, error) {
	codes := make([]string, 0, RecoveryCodeCount)
	for range RecoveryCodeCount {
		raw := make([]byte, recoveryCodeBytes)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("generate recovery code: %w", err)
		}
		encoded := base32NoPad.EncodeToString(raw)
		codes = append(codes, fmt.Sprintf("%s-%s-%s-%s", encoded[0:4], encoded[4:8], encoded[8:12], encoded[12:16]))
	}
	return codes, nil
}

// NormalizeRecoveryCode makes user input forgiving about case, spaces and
// separators. The returned value is what gets hashed.
func NormalizeRecoveryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	var b strings.Builder
	b.Grow(len(code))
	for _, r := range code {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	normalized := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32NoPad.DecodeString(normalized)
	if err != nil || len(key) == 0 {
		return nil, errors.New("totp secret is invalid")
	}
	return key, nil
}

func totpCodeForKey(key []byte, step uint64) string {
	message := make([]byte, 8)
	binary.BigEndian.PutUint64(message, step)
	mac := hmac.New(sha1.New, key)
	mac.Write(message)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", value%1_000_000)
}

func normalizeDigits(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range strings.TrimSpace(value) {
		if r < '0' || r > '9' {
			return ""
		}
		b.WriteRune(r)
	}
	return b.String()
}
