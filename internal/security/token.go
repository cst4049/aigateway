package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

func RandomToken(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func SHA256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func DeriveCSRF(secret []byte, sessionToken string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("csrf:"))
	mac.Write([]byte(sessionToken))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// NormalizeInviteCode makes user input forgiving about case and separators.
func NormalizeInviteCode(code string) string {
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

// GenerateInviteCode returns a display code, its hash, and a short prefix for listings.
func GenerateInviteCode() (code string, hash string, prefix string, err error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", err
	}
	normalized := "ORG" + base32NoPad.EncodeToString(raw)
	hash = SHA256Hex(normalized)
	prefix = normalized[:7]
	return formatInviteCode(normalized), hash, prefix, nil
}

func formatInviteCode(normalized string) string {
	var b strings.Builder
	b.WriteString("ORG-")
	for i, r := range normalized[3:] {
		if i > 0 && i%5 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return b.String()
}
