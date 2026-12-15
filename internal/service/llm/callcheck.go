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
// traffic-control chain has room for the request and estimatedTokens, and that
// the API key's daily request limit still has room. On success it returns the
// charge plan to settle after the upstream call and records the call count.
//
// The caller resolves the candidate models and estimates both the cost and the
// token count before calling this, so a route with several fallback models
// reserves the highest estimate of its candidates.
func (s *Service) CheckCall(token *model.APIToken, item *model.Model, estimateMicros int64, estimatedTokens int) (*ChargePlan, error) {
	plan, err := s.PrepareCharge(token, item, estimateMicros)
	if err != nil {
		return nil, err
	}
	if err := s.checkCallRateLimits(token, plan, estimatedTokens); err != nil {
		return nil, err
	}
	if err := s.ConsumeToken(token.ID); err != nil {
		return nil, err
	}
	return plan, nil
}

// checkCallRateLimits applies the full traffic-control chain:
//
//	tenant limit -> member limit -> API key limit
//	personal default -> personal API key limit
//
// A platform key has no parent and only uses its own limits. Each layer is
// checked against the same shared limiter, so every API key belonging to a
// member or personal account shares that account's window.
func (s *Service) checkCallRateLimits(token *model.APIToken, plan *ChargePlan, tokens int) error {
	if token == nil {
		return common.ErrInvalidToken
	}
	if s.limiter == nil {
		return nil
	}
	traffic := s.TokenTrafficLimits(token.ID)
	tokenID := strconv.FormatInt(token.ID, 10)
	switch token.Scope {
	case model.ResourceScopeUser:
		userRPM, userTPM := s.settings.UserDefaultRPM(), s.settings.UserDefaultTPM()
		userID := strconv.FormatInt(token.UserID, 10)
		if err := s.allowCallRate("user:rpm:"+userID, "user:tpm:"+userID, userRPM, userTPM, tokens, false); err != nil {
			return err
		}
		rpm, tpm := effectiveTokenLimits(traffic, userRPM, userTPM)
		return s.allowCallRate("token:rpm:"+tokenID, "token:tpm:"+tokenID, rpm, tpm, tokens, false)
	case model.ResourceScopeOrg:
		var org model.Organization
		if err := s.db.Select("id", "rpm", "tpm").First(&org, token.OrganizationID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrInvalidToken
			}
			return err
		}
		tenantRPM, tenantTPM := s.tenantEffectiveLimits(&org)
		orgID := strconv.FormatInt(org.ID, 10)
		if err := s.allowCallRate("tenant:rpm:"+orgID, "tenant:tpm:"+orgID, tenantRPM, tenantTPM, tokens, false); err != nil {
			return err
		}
		member := plan.Member
		if member == nil {
			billingUserID := token.BillingUserID
			if billingUserID == 0 {
				billingUserID = token.UserID
			}
			var loaded model.OrganizationMember
			err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", org.ID, billingUserID, model.MemberStatusActive).First(&loaded).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return common.ErrInvalidBillingUser
				}
				return err
			}
			member = &loaded
		}
		memberRPM, memberTPM := memberEffectiveLimits(member, tenantRPM, tenantTPM)
		memberUserID := strconv.FormatInt(member.UserID, 10)
		if err := s.allowCallRate("member:rpm:"+orgID+":"+memberUserID, "member:tpm:"+orgID+":"+memberUserID, memberRPM, memberTPM, tokens, true); err != nil {
			return err
		}
		rpm, tpm := effectiveTokenLimits(traffic, memberRPM, memberTPM)
		return s.allowCallRate("token:rpm:"+tokenID, "token:tpm:"+tokenID, rpm, tpm, tokens, false)
	default:
		rpm, tpm := effectiveTokenLimits(traffic, 0, 0)
		return s.allowCallRate("token:rpm:"+tokenID, "token:tpm:"+tokenID, rpm, tpm, tokens, false)
	}
}

// allowCallRate checks one rate-limit layer. A zero limit is unlimited. The
// request budget is checked before the token budget.
func (s *Service) allowCallRate(rpmKey, tpmKey string, rpm, tpm, tokens int, member bool) error {
	if rpm > 0 && !s.limiter.Allow(rpmKey, rpm, time.Minute) {
		if member {
			return common.ErrMemberRateLimited
		}
		return common.ErrRateLimited
	}
	if tpm > 0 && !s.limiter.AllowTokens(tpmKey, tpm, tokens, time.Minute) {
		if member {
			return common.ErrMemberTPMExceeded
		}
		return common.ErrRateLimited
	}
	return nil
}

// AllowChannelModel enforces the effective RPM/TPM of one channel-model link
// before an upstream attempt. The link override wins over the catalog model
// default, matching the effective values shown in channel configuration. Zero
// disables that dimension. The counters are keyed by channel and model, so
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
		if link.RPM > 0 {
			rpm = link.RPM
		}
		if link.TPM > 0 {
			tpm = link.TPM
		}
	}
	if rpm <= 0 && tpm <= 0 {
		return nil
	}
	base := strconv.FormatInt(channelID, 10) + ":" + strconv.FormatInt(item.ID, 10)
	if rpm > 0 && !s.limiter.Allow("channel_model:rpm:"+base, rpm, time.Minute) {
		return common.ErrRateLimited
	}
	if tpm > 0 && !s.limiter.AllowTokens("channel_model:tpm:"+base, tpm, tokens, time.Minute) {
		return common.ErrRateLimited
	}
	return nil
}
