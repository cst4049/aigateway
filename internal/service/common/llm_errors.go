package common

var (
	ErrInvalidToken       = NewError(401, "invalid_token", "The API token is invalid or has been revoked")
	ErrTokenQuota         = NewError(429, "token_quota_exceeded", "This token has reached its daily request limit")
	ErrTrialQuota         = NewError(429, "trial_quota_exceeded", "Today's free trial quota has been reached. Try again tomorrow.")
	ErrTrialLoginRequired = NewError(401, "trial_login_required", "Sign in to use the free trial")
	ErrUpstream           = NewError(502, "upstream_error", "The model provider did not return a usable response")
	ErrChannelCredential  = NewError(502, "channel_credential_invalid", "The model provider credentials are unavailable. Contact the platform administrator.")
	ErrModelUnavailable   = NewError(404, "model_not_found", "This model is not available")
	ErrInsufficientQuota  = NewError(402, "insufficient_quota", "The account does not have enough balance for this request")
	// ErrInsufficientOrgQuota reports that an allowance cannot be assigned
	// because the organization wallet cannot cover the total member
	// allowances.
	ErrInsufficientOrgQuota = NewError(400, "insufficient_org_quota", "The total member allowances cannot exceed the organization wallet")
	// ErrOrgQuotaCapExceeded reports that an allowance would push the total
	// allocated allowance above the organization quota limit configured by the
	// tenant administrator.
	ErrOrgQuotaCapExceeded = NewFieldError(400, "org_quota_cap_exceeded",
		"The member allowances cannot exceed the organization quota limit",
		map[string]string{"quota": "The allowance exceeds the quota still unallocated"})
	// ErrOrgQuotaCapBelowAllocated reports that the new organization quota limit
	// is lower than the allowance already promised to members.
	ErrOrgQuotaCapBelowAllocated = NewFieldError(400, "org_quota_cap_below_allocated",
		"The organization quota limit cannot be lower than the amount already allocated to members",
		map[string]string{"quota_cap": "Choose at least the amount already allocated"})
	// ErrMemberQuotaNotAssigned reports an organization call from a member
	// without a spending allowance. The organization wallet has no shared
	// spending pool; every member needs an assigned cap.
	ErrMemberQuotaNotAssigned = NewError(402, "member_quota_not_assigned", "The organization has not assigned a spending allowance to this member")
	// ErrMemberQuotaExhausted reports that the allowance assigned to the
	// billing member is used up. A member never falls back to unassigned
	// organization money.
	ErrMemberQuotaExhausted = NewError(402, "member_quota_exhausted", "The quota assigned to this member is used up")
	// ErrMemberRateLimited and ErrMemberTPMExceeded report the member's
	// per-minute request and token limits, which apply across every API key
	// that bills to that member.
	ErrMemberRateLimited  = NewError(429, "member_rate_limited", "This member has reached the request-per-minute limit")
	ErrMemberTPMExceeded  = NewError(429, "member_tpm_exceeded", "This member has reached the token-per-minute limit")
	ErrUserDisabled       = NewError(403, "user_disabled", "This account has been disabled")
	ErrInsufficientFunds  = NewError(400, "insufficient_balance", "The balance is too low for this operation")
	ErrInvalidAmount      = NewError(400, "invalid_amount", "Amount must be greater than zero")
	ErrInvalidBillingUser = NewError(400, "invalid_billing_user", "The selected member is not active in this organization")
	ErrInvalidFreeToken   = NewError(400, "invalid_free_token", "Only platform tokens can be marked free")
)
