package service

import "fmt"

type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
	// UpstreamStatus carries the model provider's HTTP status when it answered
	// with a non-2xx code. It is recorded on the call log and is zero when no
	// upstream response was received.
	UpstreamStatus int
	// UpstreamRequestID is the provider's request id from the failed response.
	UpstreamRequestID string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func NewFieldError(status int, code, message string, fields map[string]string) *Error {
	return &Error{Status: status, Code: code, Message: message, Fields: fields}
}

var (
	ErrUnauthorized         = NewError(401, "unauthorized", "Authentication required")
	ErrForbidden            = NewError(403, "forbidden", "You do not have permission to perform this action")
	ErrNotFound             = NewError(404, "not_found", "Resource not found")
	ErrInvalidCredentials   = NewError(401, "invalid_credentials", "Invalid username or password")
	ErrPasswordChangeNeeded = NewError(403, "password_change_required", "You must change your password before continuing")
	ErrInvalidCurrentPass   = NewError(400, "invalid_current_password", "Current password is incorrect")
	ErrOrgUnavailable       = NewError(403, "organization_unavailable", "This organization is not available")
	ErrMaxOrgsReached       = NewError(400, "max_orgs_reached", "You have reached the maximum number of organizations")
	ErrLastOwner            = NewError(400, "last_owner", "Transfer ownership before leaving or removing the owner")
	ErrRateLimited          = NewError(429, "rate_limited", "Too many requests. Please try again later")
	ErrPayloadUnavailable   = NewError(404, "payload_not_found", "Input and output were not recorded for this call")
	ErrMFAEnrollmentNeeded  = NewError(403, "mfa_enrollment_required", "Two-factor authentication must be enabled before continuing")
	ErrInvalidMFACode       = NewError(400, "invalid_mfa_code", "The verification code is invalid or has expired")
	ErrMFAChallengeExpired  = NewError(401, "mfa_challenge_expired", "The sign-in verification expired. Sign in again.")
	ErrMFAAlreadyEnabled    = NewError(409, "mfa_already_enabled", "Two-factor authentication is already enabled")
	ErrMFANotEnabled        = NewError(400, "mfa_not_enabled", "Two-factor authentication is not enabled")
	ErrMFARequiredByPolicy  = NewError(400, "mfa_required_by_policy", "Two-factor authentication is required for your account")
	ErrInvalidCaptcha       = NewError(400, "invalid_captcha", "The captcha is incorrect or has expired")
	ErrCaptchaRequired      = NewError(400, "captcha_required", "Complete the graphical captcha to sign in")

	ErrRegistrationDisabled      = NewError(403, "registration_disabled", "Self-registration is not enabled")
	ErrInvalidEmailCode          = NewError(400, "invalid_email_code", "The email verification code is invalid or has expired")
	ErrEmailNotConfigured        = NewError(503, "email_not_configured", "Email delivery is not configured")
	ErrNotificationNotConfigured = NewError(400, "notification_not_configured", "This notification channel is not configured")
	ErrNotificationSendFailed    = NewError(502, "notification_send_failed", "The notification could not be delivered. Check the configuration and try again")
	ErrInvalidNotificationTarget = NewError(400, "invalid_notification_target", "Enter a valid email address for the test message")

	// ErrAdminPersonal blocks platform administrators from using the personal
	// workspace: wallets, personal API keys, organization membership and
	// organization applications are reserved for regular user accounts.
	ErrAdminPersonal = NewError(403, "admin_personal_forbidden", "Platform administrators manage the platform and do not use a personal workspace")
)
