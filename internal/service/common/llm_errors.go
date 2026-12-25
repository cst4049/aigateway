package common

var (
	ErrInvalidToken       = NewError(401, "invalid_token", "The API token is invalid or has been revoked")
	ErrTrialQuota         = NewError(429, "trial_quota_exceeded", "Today's free trial quota has been reached. Try again tomorrow.")
	ErrTrialLoginRequired = NewError(401, "trial_login_required", "Sign in to use the free trial")
	ErrUpstream           = NewError(502, "upstream_error", "The model provider did not return a usable response")
	ErrChannelCredential  = NewError(502, "channel_credential_invalid", "The model provider credentials are unavailable. Contact the platform administrator.")
	ErrModelUnavailable   = NewError(404, "model_not_found", "This model is not available")
	ErrInsufficientQuota  = NewError(402, "insufficient_quota", "The account does not have enough balance for this request")
	// ErrMemberQuotaNotAssigned reports an organization call from a member
	// without a spending allowance. The organization wallet has no shared
	// spending pool; every member needs an assigned daily or monthly cap.
	ErrMemberQuotaNotAssigned = NewError(402, "member_quota_not_assigned", "The organization has not assigned a spending allowance to this member")
	// ErrMemberQuotaExhausted reports that the daily or monthly quota assigned
	// to the billing member is used up. A member never falls back to
	// unassigned organization money.
	ErrMemberQuotaExhausted = NewError(402, "member_quota_exhausted", "The daily or monthly quota assigned to this member is used up")
	// Traffic-control rate limits report the layer that ran out of budget so a
	// client can tell whether the API key, its user or the organization reached
	// its per-minute limit.
	ErrAPIKeyRateLimited  = NewError(429, "api_key_rate_limited", "This API key has reached the request-per-minute limit")
	ErrAPIKeyTPMExceeded  = NewError(429, "api_key_tpm_exceeded", "This API key has reached the token-per-minute limit")
	ErrUserRateLimited    = NewError(429, "user_rate_limited", "This user has reached the request-per-minute limit")
	ErrUserTPMExceeded    = NewError(429, "user_tpm_exceeded", "This user has reached the token-per-minute limit")
	ErrOrgRateLimited     = NewError(429, "organization_rate_limited", "This organization has reached the request-per-minute limit")
	ErrOrgTPMExceeded     = NewError(429, "organization_tpm_exceeded", "This organization has reached the token-per-minute limit")
	ErrUserDisabled       = NewError(403, "user_disabled", "This account has been disabled")
	ErrInsufficientFunds  = NewError(400, "insufficient_balance", "The balance is too low for this operation")
	ErrInvalidAmount      = NewError(400, "invalid_amount", "Amount must be greater than zero")
	ErrInvalidBillingUser = NewError(400, "invalid_billing_user", "The selected member is not active in this organization")
)
