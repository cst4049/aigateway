package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemory      = 64 * 1024
	argonIterations  = 3
	argonParallelism = 4
	argonSaltLength  = 16
	argonKeyLength   = 32
)

var (
	dummyOnce sync.Once
	dummyHash string
)

func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("read salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonIterations,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

func VerifyPassword(encoded, password string) (bool, error) {
	memory, iterations, parallelism, salt, expected, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func VerifyDummy(password string) {
	dummyOnce.Do(func() {
		dummyHash, _ = HashPassword("org-portal-timing-dummy-password")
	})
	_, _ = VerifyPassword(dummyHash, password)
}

// PasswordPolicy describes the administrator-configurable password rules.
// Character-class requirements are off by default so existing deployments keep
// their behaviour until the policy is enabled.
type PasswordPolicy struct {
	MinLength     int
	RequireLetter bool
	RequireDigit  bool
	RequireSymbol bool
	AllowChinese  bool
}

func DefaultPasswordPolicy() PasswordPolicy {
	return PasswordPolicy{MinLength: 8, AllowChinese: true}
}

func (p PasswordPolicy) normalized() PasswordPolicy {
	if p.MinLength < 8 {
		p.MinLength = 8
	}
	if p.MinLength > 128 {
		p.MinLength = 128
	}
	return p
}

// ValidatePasswordWithPolicy checks length and character-class rules. Length is
// counted in Unicode code points so a Chinese password is measured the way a
// person reads it, not by its byte size.
func ValidatePasswordWithPolicy(password string, policy PasswordPolicy) error {
	policy = policy.normalized()
	if !utf8.ValidString(password) {
		return errors.New("Password contains invalid characters")
	}
	length := utf8.RuneCountInString(password)
	if length < policy.MinLength {
		return fmt.Errorf("Password must be at least %d characters", policy.MinLength)
	}
	if length > 128 {
		return errors.New("Password must be at most 128 characters")
	}
	if strings.TrimSpace(password) == "" {
		return errors.New("Password cannot be empty")
	}
	hasLetter, hasDigit, hasSymbol := false, false, false
	for _, r := range password {
		if unicode.IsControl(r) {
			return errors.New("Password cannot contain control characters")
		}
		if !policy.AllowChinese && unicode.Is(unicode.Han, r) {
			return errors.New("Chinese characters are not allowed in passwords")
		}
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSymbol = true
		}
	}
	if policy.RequireLetter && !hasLetter {
		return errors.New("Password must include at least one letter")
	}
	if policy.RequireDigit && !hasDigit {
		return errors.New("Password must include at least one number")
	}
	if policy.RequireSymbol && !hasSymbol {
		return errors.New("Password must include at least one symbol")
	}
	return nil
}

func ValidatePassword(password string) error {
	return ValidatePasswordWithPolicy(password, DefaultPasswordPolicy())
}

const (
	tempPasswordUpper  = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	tempPasswordLower  = "abcdefghijkmnopqrstuvwxyz"
	tempPasswordDigits = "23456789"
	tempPasswordSymbol = "!@#$%^&*-_=+"
)

// GenerateTemporaryPassword creates a cryptographically random password that
// satisfies every supported class requirement. The caller shows it once and
// must never persist the plaintext.
func GenerateTemporaryPassword(length int) (string, error) {
	if length < 12 {
		length = 12
	}
	if length > 128 {
		length = 128
	}
	sets := []string{tempPasswordUpper, tempPasswordLower, tempPasswordDigits, tempPasswordSymbol}
	all := strings.Join(sets, "")
	chars := make([]byte, 0, length)
	for _, set := range sets {
		index, err := randomIndex(len(set))
		if err != nil {
			return "", err
		}
		chars = append(chars, set[index])
	}
	for len(chars) < length {
		index, err := randomIndex(len(all))
		if err != nil {
			return "", err
		}
		chars = append(chars, all[index])
	}
	for i := len(chars) - 1; i > 0; i-- {
		j, err := randomIndex(i + 1)
		if err != nil {
			return "", err
		}
		chars[i], chars[j] = chars[j], chars[i]
	}
	return string(chars), nil
}

func randomIndex(limit int) (int, error) {
	if limit <= 0 {
		return 0, errors.New("invalid random range")
	}
	value, err := rand.Int(rand.Reader, big.NewInt(int64(limit)))
	if err != nil {
		return 0, err
	}
	return int(value.Int64()), nil
}

// RandomDigits returns a cryptographically random numeric code with the given
// number of digits, preserving leading zeros.
func RandomDigits(length int) (string, error) {
	if length < 4 || length > 12 {
		return "", errors.New("invalid numeric code length")
	}
	digits := make([]byte, length)
	for i := range digits {
		value, err := randomIndex(10)
		if err != nil {
			return "", err
		}
		digits[i] = byte('0' + value)
	}
	return string(digits), nil
}

func parseHash(encoded string) (uint32, uint32, uint8, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, errors.New("invalid password hash")
	}
	version, err := strconv.Atoi(strings.TrimPrefix(parts[2], "v="))
	if err != nil || version != argon2.Version {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2 version")
	}

	var memory, iterations uint32
	var parallelism uint8
	for _, param := range strings.Split(parts[3], ",") {
		key, value, ok := strings.Cut(param, "=")
		if !ok {
			return 0, 0, 0, nil, nil, errors.New("invalid password hash parameters")
		}
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return 0, 0, 0, nil, nil, errors.New("invalid password hash parameters")
		}
		switch key {
		case "m":
			memory = uint32(parsed)
		case "t":
			iterations = uint32(parsed)
		case "p":
			parallelism = uint8(parsed)
		default:
			return 0, 0, 0, nil, nil, errors.New("invalid password hash parameters")
		}
	}
	if memory < 8*1024 || memory > 256*1024 || iterations < 1 || iterations > 10 || parallelism < 1 || parallelism > 16 {
		return 0, 0, 0, nil, nil, errors.New("password hash parameters out of range")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return 0, 0, 0, nil, nil, errors.New("invalid password salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 {
		return 0, 0, 0, nil, nil, errors.New("invalid password hash")
	}
	return memory, iterations, parallelism, salt, expected, nil
}
