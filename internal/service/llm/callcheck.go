package llm

import (
	"errors"
	"strconv"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

// CheckCall is the single pre-flight gate shared by every model modality
// (text, image and video). It verifies that the paying account and
// organization are enabled, that the balance, member allowance and
// organization wallet cover estimateMicros, that every rate-limit layer in the
// traffic-control chain has room for the request and promptTokens. On success
// it returns the charge plan to settle after the upstream call.
//
// The caller resolves the candidate models and estimates both the cost and the
// prompt tokens before calling this, so a route with several fallback models
// reserves the highest cost estimate. Completion tokens are measured and
// recorded when the call settles.
func (s *Service) CheckCall(token *model.APIToken, item *model.Model, estimateMicros int64, promptTokens int) (*ChargePlan, error) {
	plan, err := s.PrepareCharge(token, item, estimateMicros)
	if err != nil {
		return nil, err
	}
	if err := s.checkCallRateLimits(token, plan, promptTokens); err != nil {
		return nil, err
	}
	return plan, nil
}

type callRateScope uint8

const (
	callRateScopeOrganization callRateScope = iota
	callRateScopeUser
	callRateScopeAPIKey
)

// callRateCheck is one traffic-control budget with the scope and dimension
// reported when it is exceeded.
type callRateCheck struct {
	check common.RateCheck
	scope callRateScope
	tpm   bool
}

// callRateLayer builds the request and token budgets for one hierarchy level.
// The key layout is hierarchical so token counters sit below their member or
// personal account:
//
//	rpm:org:{orgID}
//	rpm:org:{orgID}:user:{userID}
//	rpm:org:{orgID}:user:{userID}:token:{tokenID}
//	rpm:user:{userID}
//	rpm:user:{userID}:token:{tokenID}
//
// The tpm family mirrors rpm.
func callRateLayer(base string, rpm, tpm, tokens int, scope callRateScope) []callRateCheck {
	return []callRateCheck{
		{check: common.RateCheck{Key: "rpm:" + base, Limit: rpm, Weight: 1}, scope: scope},
		{check: common.RateCheck{Key: "tpm:" + base, Limit: tpm, Weight: tokens}, scope: scope, tpm: true},
	}
}

// scopeRateError maps one chain layer onto the error reported when that layer
// refuses a call.
func scopeRateError(scope callRateScope, tpm bool) error {
	switch scope {
	case callRateScopeOrganization:
		if tpm {
			return common.ErrOrgTPMExceeded
		}
		return common.ErrOrgRateLimited
	case callRateScopeUser:
		if tpm {
			return common.ErrUserTPMExceeded
		}
		return common.ErrUserRateLimited
	case callRateScopeAPIKey:
		if tpm {
			return common.ErrAPIKeyTPMExceeded
		}
		return common.ErrAPIKeyRateLimited
	default:
		return common.ErrRateLimited
	}
}

// blockedRateError reports the error for a layer whose effective limit is an
// explicit zero: the layer blocks every call. The limiter itself treats a
// non-positive limit as unlimited, so the zero is caught before it.
func blockedRateError(rpm, tpm int, scope callRateScope) error {
	if rpm == 0 {
		return scopeRateError(scope, false)
	}
	if tpm == 0 {
		return scopeRateError(scope, true)
	}
	return nil
}

// allowCallRates commits every layer of one call together. If any layer is
// full, no counter moves, so a parent total always equals the sum of the
// requests admitted for its children. On success it records the TPM counters
// that admitted the call so settlement can add the measured usage.
func (s *Service) allowCallRates(plan *ChargePlan, checks []callRateCheck, reservedTokens int) error {
	requests := make([]common.RateCheck, len(checks))
	for i, item := range checks {
		requests[i] = item.check
	}
	failed := s.limiter.AllowBatch(requests, time.Minute)
	if failed >= 0 && failed < len(checks) {
		item := checks[failed]
		return scopeRateError(item.scope, item.tpm)
	}
	if plan != nil {
		keys := make([]string, 0, len(checks))
		for _, item := range checks {
			if item.tpm && item.check.Limit > 0 {
				keys = append(keys, item.check.Key)
			}
		}
		plan.rateTPMKeys = keys
		plan.rateReservedTokens = reservedTokens
	}
	return nil
}

// checkCallRateLimits applies the full traffic-control chain in one atomic
// decision:
//
//	tenant limit -> member limit -> API key limit
//	personal default -> personal user limit -> personal API key limit
//
// Each layer shares the same limiter, so every API key belonging to a member
// or personal account shares that account's window.
func (s *Service) checkCallRateLimits(token *model.APIToken, plan *ChargePlan, tokens int) error {
	if token == nil {
		return common.ErrInvalidToken
	}
	if s.limiter == nil {
		return nil
	}
	traffic := s.TokenTrafficLimits(token.ID)
	tokenID := strconv.FormatInt(token.ID, 10)
	scope, err := s.tokenScope(token)
	if err != nil {
		return err
	}
	switch scope {
	case model.ResourceScopeUser:
		userRPM, userTPM, err := s.personalEffectiveLimitsForUser(token.UserID)
		if err != nil {
			return err
		}
		userID := strconv.FormatInt(token.UserID, 10)
		base := "user:" + userID
		tokenBase := base + ":token:" + tokenID
		rpm, tpm := effectiveTokenLimits(traffic, userRPM, userTPM)
		// An explicit zero anywhere in the chain blocks the call before any
		// counter is touched.
		if err := blockedRateError(userRPM, userTPM, callRateScopeUser); err != nil {
			return err
		}
		if err := blockedRateError(rpm, tpm, callRateScopeAPIKey); err != nil {
			return err
		}
		checks := callRateLayer(base, userRPM, userTPM, tokens, callRateScopeUser)
		checks = append(checks, callRateLayer(tokenBase, rpm, tpm, tokens, callRateScopeAPIKey)...)
		return s.allowCallRates(plan, checks, tokens)
	case model.ResourceScopeOrg:
		tenantRPM, tenantTPM, err := s.tenantEffectiveLimitsForID(token.OrganizationID)
		if err != nil {
			return err
		}
		member := plan.Member
		if member == nil {
			var loaded model.OrganizationMember
			err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", token.OrganizationID, token.UserID, model.MemberStatusActive).First(&loaded).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return common.ErrInvalidBillingUser
				}
				return err
			}
			member = &loaded
		}
		orgID := strconv.FormatInt(token.OrganizationID, 10)
		memberUserID := strconv.FormatInt(member.UserID, 10)
		tenantBase := "org:" + orgID
		memberBase := tenantBase + ":user:" + memberUserID
		tokenBase := memberBase + ":token:" + tokenID
		memberOverrideRPM, memberOverrideTPM, err := userTrafficLimits(s.db, token.OrganizationID, member.UserID)
		if err != nil {
			return err
		}
		memberRPM, memberTPM := memberEffectiveLimits(memberOverrideRPM, memberOverrideTPM, tenantRPM, tenantTPM)
		rpm, tpm := effectiveTokenLimits(traffic, memberRPM, memberTPM)
		if err := blockedRateError(tenantRPM, tenantTPM, callRateScopeOrganization); err != nil {
			return err
		}
		if err := blockedRateError(memberRPM, memberTPM, callRateScopeUser); err != nil {
			return err
		}
		if err := blockedRateError(rpm, tpm, callRateScopeAPIKey); err != nil {
			return err
		}
		checks := callRateLayer(tenantBase, tenantRPM, tenantTPM, tokens, callRateScopeOrganization)
		checks = append(checks, callRateLayer(memberBase, memberRPM, memberTPM, tokens, callRateScopeUser)...)
		checks = append(checks, callRateLayer(tokenBase, rpm, tpm, tokens, callRateScopeAPIKey)...)
		return s.allowCallRates(plan, checks, tokens)
	default:
		return common.ErrInvalidToken
	}
}

// AllowChannelModel enforces the effective RPM/TPM of one channel-model link
// before an upstream attempt. The link override wins over the catalog model
// default per dimension: a nil link value inherits the catalog model, and a
// nil model value means no upstream limit. An explicit zero blocks the
// channel-model pair. The counters are keyed by channel and model, so
// every caller sharing the upstream provider shares the same budget; a limited
// channel is skipped and routing falls back to the next channel.
func (s *Service) AllowChannelModel(channelID int64, item *model.Model, tokens int) error {
	if item == nil || s.limiter == nil {
		return nil
	}
	link, err := s.channelModelLink(channelID, item.ID)
	if err != nil {
		return err
	}
	rpm, tpm := item.RPM, item.TPM
	if link != nil {
		if link.RPM != nil {
			rpm = link.RPM
		}
		if link.TPM != nil {
			tpm = link.TPM
		}
	}
	if rpm == nil && tpm == nil {
		return nil
	}
	// An explicit zero blocks the pair outright; the limiter itself treats a
	// non-positive limit as unlimited.
	if (rpm != nil && *rpm == 0) || (tpm != nil && *tpm == 0) {
		return common.ErrRateLimited
	}
	base := strconv.FormatInt(channelID, 10) + ":" + strconv.FormatInt(item.ID, 10)
	checks := make([]common.RateCheck, 0, 2)
	if rpm != nil {
		checks = append(checks, common.RateCheck{Key: "channel_model:rpm:" + base, Limit: *rpm, Weight: 1})
	}
	if tpm != nil {
		checks = append(checks, common.RateCheck{Key: "channel_model:tpm:" + base, Limit: *tpm, Weight: tokens})
	}
	if s.limiter.AllowBatch(checks, time.Minute) >= 0 {
		return common.ErrRateLimited
	}
	return nil
}
