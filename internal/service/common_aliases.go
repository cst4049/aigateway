package service

import (
	"org-portal/internal/service/common"
)

// Shared errors, request metadata and input validation. The feature packages
// own the implementations; these aliases keep the HTTP layer on one import.
type (
	AuditService   = common.AuditService
	Error          = common.Error
	RequestMeta    = common.RequestMeta
	MembershipView = common.MembershipView
	Mailer         = common.Mailer
)

var (
	NewAuditService = common.NewAuditService

	NewError      = common.NewError
	NewFieldError = common.NewFieldError

	ErrUnauthorized              = common.ErrUnauthorized
	ErrForbidden                 = common.ErrForbidden
	ErrNotFound                  = common.ErrNotFound
	ErrInvalidCredentials        = common.ErrInvalidCredentials
	ErrPasswordChangeNeeded      = common.ErrPasswordChangeNeeded
	ErrInvalidCurrentPass        = common.ErrInvalidCurrentPass
	ErrOrgUnavailable            = common.ErrOrgUnavailable
	ErrMaxOrgsReached            = common.ErrMaxOrgsReached
	ErrLastOwner                 = common.ErrLastOwner
	ErrRateLimited               = common.ErrRateLimited
	ErrPayloadUnavailable        = common.ErrPayloadUnavailable
	ErrMFAEnrollmentNeeded       = common.ErrMFAEnrollmentNeeded
	ErrInvalidMFACode            = common.ErrInvalidMFACode
	ErrMFAChallengeExpired       = common.ErrMFAChallengeExpired
	ErrMFAAlreadyEnabled         = common.ErrMFAAlreadyEnabled
	ErrMFANotEnabled             = common.ErrMFANotEnabled
	ErrMFARequiredByPolicy       = common.ErrMFARequiredByPolicy
	ErrInvalidCaptcha            = common.ErrInvalidCaptcha
	ErrCaptchaRequired           = common.ErrCaptchaRequired
	ErrRegistrationDisabled      = common.ErrRegistrationDisabled
	ErrInvalidEmailCode          = common.ErrInvalidEmailCode
	ErrEmailNotConfigured        = common.ErrEmailNotConfigured
	ErrNotificationNotConfigured = common.ErrNotificationNotConfigured
	ErrNotificationSendFailed    = common.ErrNotificationSendFailed
	ErrInvalidNotificationTarget = common.ErrInvalidNotificationTarget
	ErrAdminPersonal             = common.ErrAdminPersonal
	ErrInvalidToken              = common.ErrInvalidToken
	ErrTokenQuota                = common.ErrTokenQuota
	ErrTrialQuota                = common.ErrTrialQuota
	ErrTrialLoginRequired        = common.ErrTrialLoginRequired
	ErrUpstream                  = common.ErrUpstream
	ErrChannelCredential         = common.ErrChannelCredential
	ErrModelUnavailable          = common.ErrModelUnavailable
	ErrInsufficientQuota         = common.ErrInsufficientQuota
	ErrInsufficientOrgQuota      = common.ErrInsufficientOrgQuota
	ErrOrgQuotaCapExceeded       = common.ErrOrgQuotaCapExceeded
	ErrOrgQuotaCapBelowAllocated = common.ErrOrgQuotaCapBelowAllocated
	ErrMemberQuotaNotAssigned    = common.ErrMemberQuotaNotAssigned
	ErrMemberQuotaExhausted      = common.ErrMemberQuotaExhausted
	ErrMemberRateLimited         = common.ErrMemberRateLimited
	ErrMemberTPMExceeded         = common.ErrMemberTPMExceeded
	ErrInsufficientFunds         = common.ErrInsufficientFunds
	ErrInvalidAmount             = common.ErrInvalidAmount
	ErrInvalidBillingUser        = common.ErrInvalidBillingUser
	ErrInvalidFreeToken          = common.ErrInvalidFreeToken
)

var IsRetryableUpstreamError = common.IsRetryableUpstreamError

var (
	NormalizeUsername    = common.NormalizeUsername
	ValidateUsername     = common.ValidateUsername
	NormalizeDisplayName = common.NormalizeDisplayName
	ValidateDisplayName  = common.ValidateDisplayName
	NormalizeEmail       = common.NormalizeEmail
	ValidateEmail        = common.ValidateEmail
	NormalizeOrgName     = common.NormalizeOrgName
	OrgNameKey           = common.OrgNameKey
	ValidateOrgName      = common.ValidateOrgName
	ValidateDescription  = common.ValidateDescription
)
