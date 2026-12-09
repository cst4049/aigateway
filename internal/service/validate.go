package service

import (
	"net/mail"
	"regexp"
	"strings"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)

func NormalizeUsername(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return NewFieldError(400, "invalid_username", "Username must be 3-32 characters using letters, numbers or underscores", map[string]string{"username": "Use 3-32 lowercase letters, numbers or underscores"})
	}
	return nil
}

func NormalizeDisplayName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return value
	}
	if len([]rune(value)) > 64 {
		value = string([]rune(value)[:64])
	}
	return value
}

func ValidateDisplayName(value string) error {
	length := len([]rune(strings.TrimSpace(value)))
	if length < 1 || length > 64 {
		return NewFieldError(400, "invalid_display_name", "Display name must be 1-64 characters", map[string]string{"display_name": "Display name must be 1-64 characters"})
	}
	return nil
}

func NormalizeEmail(value string) *string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	return &value
}

func ValidateEmail(value *string) error {
	if value == nil {
		return nil
	}
	if len(*value) > 255 {
		return NewFieldError(400, "invalid_email", "Email address is too long", map[string]string{"email": "Email address is too long"})
	}
	if _, err := mail.ParseAddress(*value); err != nil {
		return NewFieldError(400, "invalid_email", "Email address is invalid", map[string]string{"email": "Enter a valid email address"})
	}
	return nil
}

func NormalizeOrgName(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func OrgNameKey(value string) string {
	return strings.ToLower(NormalizeOrgName(value))
}

func ValidateOrgName(value string) error {
	length := len([]rune(NormalizeOrgName(value)))
	if length < 2 || length > 64 {
		return NewFieldError(400, "invalid_org_name", "Organization name must be 2-64 characters", map[string]string{"name": "Organization name must be 2-64 characters"})
	}
	return nil
}

func ValidateDescription(value string, max int) error {
	if len([]rune(value)) > max {
		return NewFieldError(400, "description_too_long", "Description is too long", map[string]string{"description": "Description is too long"})
	}
	return nil
}
