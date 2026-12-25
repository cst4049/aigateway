package llm

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"org-portal/internal/logstore"
	"org-portal/internal/model"
	"org-portal/internal/service/common"
	orgpkg "org-portal/internal/service/org"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// MicrosPerCNY is the fixed-point scale used by wallets and allowances.
	MicrosPerCNY int64 = 1_000_000
	// maxBilledUnits bounds the number of images or seconds accepted from an
	// upstream response so a malformed payload cannot overflow billing.
	maxBilledUnits int64 = 10_000_000
	usagePageSize        = 50
	// maxStoredPayloadBytes bounds each stored call body. Truncation is
	// recorded so administrators know the detail view is incomplete.
	maxStoredPayloadBytes = 4 << 20

	BillingSourceFree        = "free"
	BillingSourceOwnChannel  = "own_channel"
	BillingSourceOrgChannel  = "org_channel"
	BillingSourceUserBalance = "user_balance"
	BillingSourceMemberQuota = "member_quota"
	BillingSourceUnitQuota   = "unit_quota"
	BillingSourceOrgBalance  = "org_balance"
	BillingSourceMixed       = "mixed"
	BillingSourceBYOK        = "byok"

	CallStatusSuccess = "success"
	CallStatusError   = "error"

	// callSuccessHTTPStatus is the status the gateway returns for a completed
	// proxied request.
	callSuccessHTTPStatus = 200
)

// CallTrace describes how a proxied call was routed and how long it took. It
// is recorded on the usage log separately from the billable usage quantities.
// HTTPStatus is the status returned to the caller; UpstreamStatus is the raw
// provider status when the provider answered with a non-2xx code. RequestID
// is the gateway identifier returned in X-Request-Id and used as the payload
// key.
type CallTrace struct {
	RequestID         string
	UpstreamRequestID string
	ChannelID         int64
	ChannelName       string
	ChannelProvider   string
	LatencyMillis     int64
	// TTFTMillis is the time to first output token for streaming calls and
	// E2EMillis is the full request wall-clock time. Both stay zero when the
	// caller does not measure them.
	TTFTMillis     int64
	E2EMillis      int64
	HTTPStatus     int
	UpstreamStatus int
	IsStream       bool
	ClientIP       string
	UserAgent      string
	// RequestedModel is the smart route alias the caller asked for. It is empty
	// for a direct model call.
	RequestedModel string
	// RoutingAttempts is how many candidate models were tried; zero records as
	// one so direct calls and older callers stay consistent.
	RoutingAttempts int
	// Attempts is the per-attempt call chain behind RoutingAttempts: every
	// relay that was tried, in order, plus the platform fallback leg when one
	// ran. It is stored as JSON on the usage log so the detail view can show
	// retries and fallbacks separately from the summary counts.
	Attempts []CallAttempt
	// Input and Output carry the recorded request and response bodies. They
	// land on the usage log row only while request content storage is
	// enabled, and are served through the detail endpoints.
	Input  string
	Output string
}

// CallAttempt is one leg of a routed call as stored in a usage log's
// routing_chain JSON array. Stage distinguishes a personal BYOK relay attempt
// from the platform fallback; Status is success, error or rate_limited for a
// relay skipped by its BYOK RPM/TPM budget.
type CallAttempt struct {
	Stage         string `json:"stage"`
	Name          string `json:"name"`
	Provider      string `json:"provider,omitempty"`
	Status        string `json:"status"`
	ErrorCode     string `json:"error_code,omitempty"`
	LatencyMillis int64  `json:"latency_millis,omitempty"`
}

const (
	// AttemptStageBYOK marks a personal relay attempt.
	AttemptStageBYOK = "byok"
	// AttemptStagePlatform marks the platform fallback leg.
	AttemptStagePlatform = "platform"

	// AttemptStatusSuccess marks an attempt that served the call.
	AttemptStatusSuccess = "success"
	// AttemptStatusError marks a failed attempt.
	AttemptStatusError = "error"
	// AttemptStatusRateLimited marks a relay skipped by its BYOK rate budget.
	AttemptStatusRateLimited = "rate_limited"
)

// maxRoutingChainChars bounds the JSON stored on one usage log row; the chain
// is diagnostic data and must not grow without bound.
const maxRoutingChainChars = 8192

type UsageView struct {
	ID                int64     `json:"id"`
	RequestID         string    `json:"request_id"`
	UpstreamRequestID string    `json:"upstream_request_id,omitempty"`
	UserID            int64     `json:"user_id"`
	Username          string    `json:"username,omitempty"`
	CallerUsername    string    `json:"caller_username,omitempty"`
	CallerDisplayName string    `json:"caller_display_name,omitempty"`
	OrganizationID    int64     `json:"organization_id"`
	OrganizationName  string    `json:"organization_name,omitempty"`
	UnitID            int64     `json:"unit_id"`
	UnitCode          string    `json:"unit_code,omitempty"`
	UnitName          string    `json:"unit_name,omitempty"`
	TokenID           int64     `json:"token_id"`
	TokenName         string    `json:"token_name,omitempty"`
	TokenPrefix       string    `json:"token_prefix,omitempty"`
	ModelName         string    `json:"model_name"`
	ModelDisplayName  string    `json:"model_display_name,omitempty"`
	RequestedModel    string    `json:"requested_model,omitempty"`
	RoutingAttempts   int       `json:"routing_attempts"`
	ChannelID         int64     `json:"channel_id"`
	ChannelName       string    `json:"channel_name,omitempty"`
	ChannelProvider   string    `json:"channel_provider,omitempty"`
	PromptTokens      int       `json:"prompt_tokens"`
	CompletionTokens  int       `json:"completion_tokens"`
	ImageCount        int       `json:"image_count"`
	DurationMillis    int64     `json:"duration_millis"`
	LatencyMillis     int64     `json:"latency_millis"`
	TTFTMillis        int64     `json:"ttft_millis"`
	TPOTMillis        float64   `json:"tpot_millis"`
	E2EMillis         int64     `json:"e2e_millis"`
	CacheHitTokens    int       `json:"cache_hit_tokens"`
	CacheWriteTokens  int       `json:"cache_write_tokens"`
	CostMicros        int64     `json:"cost_micros"`
	ChargedMicros     int64     `json:"charged_micros"`
	BillingSource     string    `json:"billing_source"`
	Status            string    `json:"status"`
	ErrorCode         string    `json:"error_code,omitempty"`
	HTTPStatus        int       `json:"http_status"`
	UpstreamStatus    int       `json:"upstream_status"`
	IsStream          bool      `json:"is_stream"`
	ClientIP          string    `json:"client_ip,omitempty"`
	UserAgent         string    `json:"user_agent,omitempty"`
	HasPayload        bool      `json:"has_payload"`
	CreatedAt         time.Time `json:"created_at"`
}

// UsagePayloadView is the detail of one stored call body.
type UsagePayloadView struct {
	RequestID       string    `json:"request_id"`
	Input           string    `json:"input"`
	Output          string    `json:"output"`
	InputBytes      int       `json:"input_bytes"`
	OutputBytes     int       `json:"output_bytes"`
	InputTruncated  bool      `json:"input_truncated"`
	OutputTruncated bool      `json:"output_truncated"`
	Stream          bool      `json:"stream"`
	CreatedAt       time.Time `json:"created_at"`
}

type WalletView struct {
	BalanceMicros int64       `json:"balance_micros"`
	Currency      string      `json:"currency"`
	Usage         []UsageView `json:"usage"`
}

// MemberQuotaView shows the daily and monthly spending caps assigned to one
// organization member, together with what they have already consumed in the
// current day and month. Rate limits are managed on the traffic-control page.
type MemberQuotaView struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	UnitID      *int64 `json:"unit_id,omitempty"`
	UnitCode    string `json:"unit_code,omitempty"`
	UnitName    string `json:"unit_name,omitempty"`
	// DailyQuotaMicros and MonthlyQuotaMicros are null when the dimension is
	// unlimited, zero when the member has no allowance on it, and positive for
	// a configured CNY cap.
	DailyQuotaMicros   *int64 `json:"daily_quota_micros"`
	DailyUsedMicros    int64  `json:"daily_used_micros"`
	MonthlyQuotaMicros *int64 `json:"monthly_quota_micros"`
	MonthlyUsedMicros  int64  `json:"monthly_used_micros"`
	Note               string `json:"note"`
}

type OrgQuotaView struct {
	OrganizationID int64  `json:"organization_id"`
	Currency       string `json:"currency"`
	CanManage      bool   `json:"can_manage"`
	BalanceVisible bool   `json:"balance_visible"`
	BalanceMicros  int64  `json:"balance_micros"`
	// TotalDailyUsedMicros and TotalMonthlyUsedMicros sum the consumption that
	// still counts in the current day and month. Managers see every active
	// member; a member sees only their own counters.
	TotalDailyUsedMicros   int64             `json:"total_daily_used_micros"`
	TotalMonthlyUsedMicros int64             `json:"total_monthly_used_micros"`
	Members                []MemberQuotaView `json:"members"`
	Usage                  []UsageView       `json:"usage"`
}

// MemberQuotaInput sets a member's daily and monthly spending caps. Each value
// is a total, not a delta: nil lifts the limit (unlimited), zero leaves the
// member with no allowance on that dimension, and a positive value is the CNY
// cap. New members start at zero, so they cannot spend until an administrator
// assigns a quota. The consumed amounts are computed from usage and cannot be
// edited here. Rate limits are configured on the traffic-control page instead.
type MemberQuotaInput struct {
	DailyQuotaMicros   *int64 `json:"daily_quota_micros"`
	MonthlyQuotaMicros *int64 `json:"monthly_quota_micros"`
	Note               string `json:"note"`
}

// ChargePlan is resolved before an upstream call so a request without funds
// never reaches the model provider.
type ChargePlan struct {
	Source  string
	UserID  int64
	OrgID   int64
	OrgName string
	Member  *model.OrganizationMember
	// Capped is set when the token creator's member has at least one of the
	// daily and monthly quotas configured. The quotas are the only way to
	// spend the organization wallet: once they are used up the call is
	// refused. A member with no quota at all cannot call.
	Capped bool
	// rateTPMKeys are the token-rate counters that admitted this call. They are
	// recorded again at settlement with the difference between the prompt
	// reservation and the measured usage.
	rateTPMKeys        []string
	rateReservedTokens int
}

// CostMicros converts measured usage into millionths of a CNY according to the
// model's billing mode. Token billing prices one million tokens directly, image
// billing prices each generated image, and duration billing prices each second
// of audio or video. The result is bounded and never negative.
func (s *Service) CostMicros(item *model.Model, usage ChatUsage) int64 {
	if item == nil {
		return 0
	}
	rate := 1.0
	if strings.EqualFold(item.Currency, "USD") {
		rate = s.usdToCNY
	}
	var value float64
	switch item.BillingMode {
	case model.BillingModeImage:
		count := min(int64(max(usage.ImageCount, 0)), maxBilledUnits)
		value = float64(count) * item.UnitPrice * float64(MicrosPerCNY)
	case model.BillingModeDuration:
		millis := usage.DurationMillis
		if millis < 0 {
			millis = 0
		}
		if millis > maxBilledUnits*1000 {
			millis = maxBilledUnits * 1000
		}
		value = float64(millis) / 1000 * item.UnitPrice * float64(MicrosPerCNY)
	default:
		prompt := float64(max(usage.PromptTokens, 0))
		completion := float64(max(usage.CompletionTokens, 0))
		value = prompt*item.InputPrice + completion*item.OutputPrice
	}
	value *= rate
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	if value > float64(common.MaxWalletAmountMicros) {
		return common.MaxWalletAmountMicros
	}
	return int64(math.Round(value))
}

func estimateMessagePromptTokens(messages []ChatMessage) int {
	promptTokens := 0
	for _, message := range messages {
		promptTokens += len([]rune(message.Content))/3 + 8
	}
	return promptTokens
}

// EstimateTokens approximates the tokens a call will consume: the prompt plus
// the requested completion. It bounds pre-flight estimates for channel-model
// limits and trial budgets; traffic-control TPM reserves the prompt and records
// measured usage at settlement.
func (s *Service) EstimateTokens(item *model.Model, messages []ChatMessage, requestedTokens int) int {
	return estimateMessagePromptTokens(messages) + chatMaxTokens(item, requestedTokens)
}

// EstimatePromptTokensForMessages returns the prompt-only token reservation for
// a chat request. Traffic-control TPM uses it before the call and adds measured
// usage after settlement, so an unset max_tokens does not reserve the model's
// entire output ceiling.
func (s *Service) EstimatePromptTokensForMessages(messages []ChatMessage) int {
	return estimateMessagePromptTokens(messages)
}

// EstimateCostMicros is a conservative pre-flight estimate. Token models are
// priced from the prompt length and maximum output; image and duration models
// reserve at least one billed unit before the upstream call.
func (s *Service) EstimateCostMicros(item *model.Model, messages []ChatMessage, requestedTokens int) int64 {
	if item == nil {
		return 0
	}
	switch item.BillingMode {
	case model.BillingModeImage:
		return s.CostMicros(item, ChatUsage{ImageCount: 1})
	case model.BillingModeDuration:
		return s.CostMicros(item, ChatUsage{DurationMillis: 1000})
	}
	return s.CostMicros(item, ChatUsage{
		PromptTokens:     estimateMessagePromptTokens(messages),
		CompletionTokens: chatMaxTokens(item, requestedTokens),
	})
}

// EstimateTokensForRequest is the conservative pre-flight token budget for a
// full OpenAI-compatible request, including tools. It bounds channel-model TPM
// reservations; traffic-control TPM reserves only the prompt and records
// measured usage at settlement.
func (s *Service) EstimateTokensForRequest(item *model.Model, request *dto.GeneralOpenAIRequest) int {
	prompt := estimatePromptTokens(request)
	completion := chatMaxTokens(item, requestedOutputTokens(request))
	return min(prompt+completion, maxTokenCount)
}

// EstimatePromptTokensForRequest returns the prompt-only token reservation for
// a full OpenAI-compatible request. Traffic-control TPM uses it before the call
// and adds measured usage after settlement.
func (s *Service) EstimatePromptTokensForRequest(request *dto.GeneralOpenAIRequest) int {
	return estimatePromptTokens(request)
}

// EstimateCostMicrosForRequest is the conservative pre-flight cost for a full
// OpenAI-compatible request. The final charge always comes from the measured
// upstream usage in SettleCharge.
func (s *Service) EstimateCostMicrosForRequest(item *model.Model, request *dto.GeneralOpenAIRequest) int64 {
	if item == nil {
		return 0
	}
	switch item.BillingMode {
	case model.BillingModeImage:
		return s.CostMicros(item, ChatUsage{ImageCount: 1})
	case model.BillingModeDuration:
		return s.CostMicros(item, ChatUsage{DurationMillis: 1000})
	}
	return s.CostMicros(item, ChatUsage{
		PromptTokens:     estimatePromptTokens(request),
		CompletionTokens: chatMaxTokens(item, requestedOutputTokens(request)),
	})
}

// PrepareCharge decides who pays for a call and verifies the estimated cost
// before the upstream request. Personal and organization channels are free for
// the caller because the owner already pays the provider directly.
func (s *Service) PrepareCharge(token *model.APIToken, item *model.Model, estimateMicros int64) (*ChargePlan, error) {
	if token == nil || item == nil {
		return nil, common.ErrInvalidToken
	}
	// The token creator must be enabled before money or allowances move.
	var owner model.User
	if token.UserID > 0 {
		if err := s.db.Select("id", "status", "balance_micros").First(&owner, token.UserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, common.ErrInvalidToken
			}
			return nil, err
		}
		if owner.Status != model.UserStatusActive {
			return nil, common.ErrUserDisabled
		}
	}
	switch item.Scope {
	case model.ResourceScopeUser:
		return &ChargePlan{Source: BillingSourceOwnChannel, UserID: token.UserID}, nil
	case model.ResourceScopeOrg:
		var org model.Organization
		// A missing organization still lets the free call proceed; the log
		// keeps the organization id without a name.
		_ = s.db.Select("id", "name").First(&org, item.OrganizationID).Error
		return &ChargePlan{Source: BillingSourceOrgChannel, OrgID: item.OrganizationID, OrgName: org.Name}, nil
	}
	scope, err := s.tokenScope(token)
	if err != nil {
		return nil, err
	}
	switch scope {
	case model.ResourceScopeUser:
		if token.UserID == 0 {
			return nil, common.ErrInvalidToken
		}
		if estimateMicros > 0 && owner.BalanceMicros < estimateMicros {
			return nil, common.ErrInsufficientQuota
		}
		return &ChargePlan{Source: BillingSourceUserBalance, UserID: token.UserID}, nil
	case model.ResourceScopeOrg:
		var org model.Organization
		if err := s.db.First(&org, token.OrganizationID).Error; err != nil {
			return nil, common.ErrInvalidToken
		}
		if org.Status != model.OrgStatusActive {
			return nil, common.ErrOrgUnavailable
		}
		plan := &ChargePlan{Source: BillingSourceOrgBalance, OrgID: org.ID, OrgName: org.Name}
		var member model.OrganizationMember
		err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", org.ID, token.UserID, model.MemberStatusActive).First(&member).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, common.ErrInvalidBillingUser
			}
			return nil, err
		}
		// The first request after a day or month boundary clears the stale
		// counters, so the member starts the new period with full quotas even
		// if nobody opened the quota page yet.
		now := time.Now()
		if err := common.ResetMemberQuotaPeriods(s.db, &member, now); err != nil {
			return nil, err
		}
		plan.Member = &member
		plan.Capped = member.HasAllowance()
		if estimateMicros > 0 {
			if !plan.Capped {
				return nil, common.ErrMemberQuotaNotAssigned
			}
			// Each configured limit must still cover the estimate: the daily
			// cap bounds the damage of a single day, the monthly cap the whole
			// month. An unlimited (nil) quota reads as MaxInt64 and passes.
			if member.DailyRemainingMicros(now) < estimateMicros {
				return nil, common.ErrMemberQuotaExhausted
			}
			if member.MonthlyRemainingMicros(now) < estimateMicros {
				return nil, common.ErrMemberQuotaExhausted
			}
			// Assigning the quotas moved no money; settlement debits the
			// wallet, so the money still has to be there.
			if org.BalanceMicros < estimateMicros {
				return nil, common.ErrInsufficientQuota
			}
		}
		return plan, nil
	default:
		return nil, common.ErrInvalidToken
	}
}

// SettleCharge debits the actual cost after a successful upstream response.
// Member usage is charged to the organization wallet as it happens; assigning
// the allowance itself moved no money. It never leaves a wallet or allowance
// negative. The trace records which channel served the call and how long it
// took.
func (s *Service) SettleCharge(token *model.APIToken, plan *ChargePlan, item *model.Model, usage ChatUsage, trace CallTrace) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = &ChargePlan{Source: BillingSourceFree}
	}
	s.recordCallTokenUsage(plan, usage)
	cost := s.CostMicros(item, usage)
	charged := int64(0)
	source := plan.Source
	err := s.db.Transaction(func(tx *gorm.DB) error {
		switch plan.Source {
		case BillingSourceUserBalance:
			var user model.User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, plan.UserID).Error; err != nil {
				return err
			}
			charged = min(cost, user.BalanceMicros)
			if charged > 0 {
				if err := tx.Model(&model.User{}).Where("id = ?", user.ID).
					Update("balance_micros", gorm.Expr("balance_micros - ?", charged)).Error; err != nil {
					return err
				}
			}
		case BillingSourceOrgBalance:
			var org model.Organization
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, plan.OrgID).Error; err != nil {
				return err
			}
			sources := map[string]bool{}
			if plan.Member != nil && cost > 0 && plan.Member.HasAllowance() {
				var member model.OrganizationMember
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&member, plan.Member.ID).Error; err != nil {
					return err
				}
				// Clear stale counters under the row lock so a day or month
				// boundary between PrepareCharge and settlement cannot overcharge
				// the old period.
				now := time.Now()
				if err := common.ResetMemberQuotaPeriodsTx(tx, &member, now); err != nil {
					return err
				}
				taken := min(cost, org.BalanceMicros)
				// A nil quota is unlimited and reads as MaxInt64, so the min
				// keeps `taken` unchanged for it.
				taken = min(taken, member.DailyRemainingMicros(now))
				taken = min(taken, member.MonthlyRemainingMicros(now))
				if taken > 0 {
					// Assigning the quotas moved no money, so settlement
					// debits the wallet and records the member's consumption
					// in both period counters.
					if err := tx.Model(&model.OrganizationMember{}).Where("id = ?", member.ID).Updates(map[string]any{
						"daily_used_micros":   gorm.Expr("daily_used_micros + ?", taken),
						"monthly_used_micros": gorm.Expr("monthly_used_micros + ?", taken),
					}).Error; err != nil {
						return err
					}
					if err := tx.Model(&model.Organization{}).Where("id = ?", org.ID).
						Update("balance_micros", gorm.Expr("balance_micros - ?", taken)).Error; err != nil {
						return err
					}
					sources[BillingSourceMemberQuota] = true
					charged += taken
				}
			}
			source = combineSources(sources, plan.Source)
		case BillingSourceFree, BillingSourceOwnChannel, BillingSourceOrgChannel, BillingSourceBYOK:
			charged = 0
		default:
			charged = 0
		}
		return nil
	})
	if err != nil {
		return err
	}
	// The transaction above is the billing source of truth: wallet balances,
	// member allowances and wallet transactions are committed before the call
	// log is built. A failed or dropped log write never rolls back or fails
	// the charge; the log is an observability record, not a ledger.
	if trace.HTTPStatus == 0 {
		trace.HTTPStatus = callSuccessHTTPStatus
	}
	entry := s.usageLogEntry(token, plan, item, usage, trace, CallStatusSuccess, "", source)
	entry.CostMicros = cost
	entry.ChargedMicros = charged
	_ = s.writeUsageLog(&entry)
	s.evaluateChargeAlerts(plan)
	return nil
}

// recordCallTokenUsage adds the measured tokens beyond the prompt reservation
// to every TPM counter that admitted the call. The request was already counted
// at pre-flight, so only the positive difference is recorded here.
func (s *Service) recordCallTokenUsage(plan *ChargePlan, usage ChatUsage) {
	if s.limiter == nil || plan == nil || len(plan.rateTPMKeys) == 0 {
		return
	}
	total := max(usage.TotalTokens, usage.PromptTokens+usage.CompletionTokens)
	delta := total - plan.rateReservedTokens
	if delta < 1 {
		return
	}
	s.limiter.AddTokens(plan.rateTPMKeys, delta, time.Minute)
}

// evaluateChargeAlerts checks the thresholds that the settled charge may have
// crossed. Alert failures never fail the call or its billing.
func (s *Service) evaluateChargeAlerts(plan *ChargePlan) {
	if s.alerts == nil || plan == nil {
		return
	}
	switch plan.Source {
	case BillingSourceUserBalance:
		s.alerts.EvaluateUser(plan.UserID)
	case BillingSourceOrgBalance:
		s.alerts.EvaluateOrg(plan.OrgID)
		if plan.Member != nil {
			s.alerts.EvaluateUser(plan.Member.UserID)
		}
	}
}

// RecordFailedCall stores an unbilled call attempt so administrators can see
// who called which model, through which channel, and how long it took. Failed
// requests never debit a wallet or allowance.
func (s *Service) RecordFailedCall(token *model.APIToken, plan *ChargePlan, item *model.Model, trace CallTrace, code string) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = s.refusedPlan(token, item)
	}
	entry := s.usageLogEntry(token, plan, item, ChatUsage{}, trace, CallStatusError, code, plan.Source)
	return s.writeUsageLog(&entry)
}

// RecordRejectedCall logs an authenticated request the gateway refused before
// building a charge plan or contacting an upstream, so the call log still
// shows who tried which model and why it failed.
func (s *Service) RecordRejectedCall(token *model.APIToken, modelName, code string, httpStatus int) error {
	return s.RecordRejectedTrace(token, modelName, code, CallTrace{HTTPStatus: httpStatus})
}

// RecordRejectedTrace is RecordRejectedCall with the full request trace, used
// by the API-key gateway to attach the request id and client metadata.
func (s *Service) RecordRejectedTrace(token *model.APIToken, modelName, code string, trace CallTrace) error {
	if trace.HTTPStatus == 0 {
		trace.HTTPStatus = 400
	}
	return s.RecordFailedCall(token, nil, &model.Model{Name: strings.TrimSpace(modelName)}, trace, code)
}

// usageLogEntry builds the redundant, self-contained call record. Names are
// snapshotted so the log remains readable after records are renamed or
// deleted; only the non-secret API key prefix is stored.
func (s *Service) usageLogEntry(token *model.APIToken, plan *ChargePlan, item *model.Model, usage ChatUsage, trace CallTrace, status, code, source string) model.UsageLog {
	if plan == nil {
		plan = s.refusedPlan(token, item)
	}
	orgName := plan.OrgName
	if orgName == "" && plan.OrgID > 0 {
		var org model.Organization
		if err := s.db.Select("id", "name").First(&org, plan.OrgID).Error; err == nil {
			orgName = org.Name
		}
	}
	// Department snapshots belong to organization calls only; personal calls
	// leave them empty. The department is derived from the acting member's
	// current membership, so moving a member never leaves stale token metadata.
	unitID := int64(0)
	unitCode := ""
	unitName := ""
	if plan.OrgID > 0 {
		memberUserID := usageUserID(token, plan)
		if memberUserID > 0 {
			if unit, ok := s.currentMemberUnits([][2]int64{{plan.OrgID, memberUserID}})[[2]int64{plan.OrgID, memberUserID}]; ok {
				unitID = unit.ID
				unitCode = unit.Code
				unitName = unit.Name
			}
		}
	}
	e2eMillis := max(trace.E2EMillis, trace.LatencyMillis, int64(0))
	ttftMillis := max(trace.TTFTMillis, int64(0))
	if ttftMillis > e2eMillis {
		ttftMillis = e2eMillis
	}
	tpotMillis := 0.0
	if usage.CompletionTokens > 0 && e2eMillis > 0 {
		generationMillis := e2eMillis
		if ttftMillis > 0 {
			generationMillis = max(e2eMillis-ttftMillis, int64(0))
		}
		tpotMillis = float64(generationMillis) / float64(usage.CompletionTokens)
	}
	logID, requestID := logstore.LogIdentity(common.TruncateRunes(strings.TrimSpace(trace.RequestID), 64))
	entry := model.UsageLog{
		ID:                logID,
		RequestID:         requestID,
		UpstreamRequestID: common.TruncateRunes(strings.TrimSpace(trace.UpstreamRequestID), 128),
		UserID:            usageUserID(token, plan),
		OrganizationID:    plan.OrgID,
		OrganizationName:  common.TruncateRunes(orgName, 128),
		UnitID:            unitID,
		UnitCode:          unitCode,
		TokenID:           token.ID,
		TokenName:         common.TruncateRunes(token.Name, 64),
		TokenPrefix:       common.TruncateRunes(token.KeyPrefix, 16),
		ModelID:           item.ID,
		ModelName:         common.TruncateRunes(item.Name, 128),
		ModelDisplayName:  common.TruncateRunes(item.DisplayName, 64),
		RequestedModel:    common.TruncateRunes(strings.TrimSpace(trace.RequestedModel), 128),
		RoutingAttempts:   max(trace.RoutingAttempts, 1),
		RoutingChain:      routingChainJSON(trace.Attempts),
		ChannelID:         trace.ChannelID,
		ChannelName:       common.TruncateRunes(trace.ChannelName, 64),
		ChannelProvider:   common.TruncateRunes(trace.ChannelProvider, 32),
		PromptTokens:      usage.PromptTokens,
		CompletionTokens:  usage.CompletionTokens,
		ImageCount:        usage.ImageCount,
		DurationMillis:    usage.DurationMillis,
		LatencyMillis:     trace.LatencyMillis,
		TTFTMillis:        ttftMillis,
		TPOTMillis:        tpotMillis,
		E2EMillis:         e2eMillis,
		CacheHitTokens:    usage.CacheHitTokens,
		CacheWriteTokens:  usage.CacheWriteTokens,
		BillingSource:     source,
		Status:            status,
		ErrorCode:         common.TruncateRunes(code, 64),
		HTTPStatus:        trace.HTTPStatus,
		UpstreamStatus:    trace.UpstreamStatus,
		IsStream:          trace.IsStream,
		ClientIP:          common.TruncateRunes(trace.ClientIP, 64),
		UserAgent:         common.TruncateRunes(trace.UserAgent, 255),
	}
	if token.UserID > 0 {
		var caller model.User
		if err := s.db.Select("username", "display_name").First(&caller, token.UserID).Error; err == nil {
			entry.CallerUsername = common.TruncateRunes(caller.Username, 64)
			entry.CallerUserDisplay = common.TruncateRunes(caller.DisplayName, 64)
		}
	}
	if unitID > 0 {
		entry.UnitName = common.TruncateRunes(unitName, 64)
	}
	if entry.ChannelName == "" && entry.ChannelID > 0 {
		var channel model.Channel
		if err := s.db.Select("name", "display_name", "provider").First(&channel, entry.ChannelID).Error; err == nil {
			if channel.DisplayName != "" {
				entry.ChannelName = common.TruncateRunes(channel.DisplayName, 64)
			} else {
				entry.ChannelName = common.TruncateRunes(channel.Name, 64)
			}
			entry.ChannelProvider = common.TruncateRunes(channel.Provider, 32)
		}
	}
	// Request bodies ride on the log row itself and persist only while the
	// administrator keeps content storage enabled; the API layer always
	// attaches them and this gate decides whether they are kept.
	if s.RequestPayloadStorageEnabled() && (trace.Input != "" || trace.Output != "") {
		entry.Input, _ = truncateStoredText(trace.Input, maxStoredPayloadBytes)
		entry.InputBytes = int64(len(trace.Input))
		entry.Output, _ = truncateStoredText(trace.Output, maxStoredPayloadBytes)
		entry.OutputBytes = int64(len(trace.Output))
	}
	return entry
}

// refusedPlan attributes a log row to the caller when no charge plan exists,
// mirroring the source PrepareCharge would have chosen for the same resources.
func (s *Service) refusedPlan(token *model.APIToken, item *model.Model) *ChargePlan {
	switch item.Scope {
	case model.ResourceScopeUser:
		return &ChargePlan{Source: BillingSourceOwnChannel, UserID: token.UserID}
	case model.ResourceScopeOrg:
		return &ChargePlan{Source: BillingSourceOrgChannel, OrgID: item.OrganizationID}
	}
	scope, _ := s.tokenScope(token)
	switch scope {
	case model.ResourceScopeOrg:
		return &ChargePlan{Source: BillingSourceOrgBalance, OrgID: token.OrganizationID}
	default:
		return &ChargePlan{Source: BillingSourceUserBalance, UserID: token.UserID}
	}
}

// truncateStoredText bounds one stored call body at a UTF-8 boundary. It also
// strips invalid bytes and NULs so a malformed body cannot break the INSERT.
func truncateStoredText(value string, limit int) (string, bool) {
	value = strings.ReplaceAll(strings.ToValidUTF8(value, "�"), "\x00", "")
	if len(value) <= limit {
		return value, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut], true
}

// RequestPayloadStorageEnabled reports whether administrators currently allow
// call input/output to be stored.
func (s *Service) RequestPayloadStorageEnabled() bool {
	return s.settings != nil && s.settings.StoreRequestPayloads()
}

// UsagePayload returns the input/output recorded on one usage row. Staff
// accounts may read any call; personal accounts only their own personal-space
// calls. Bodies stay hidden while content storage is disabled, so turning the
// setting off also blanks the detail view immediately.
func (s *Service) UsagePayload(actor *model.User, usageID int64) (*UsagePayloadView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	if !s.RequestPayloadStorageEnabled() {
		return nil, common.ErrPayloadUnavailable
	}
	var entry model.UsageLog
	if err := s.logs.DB().Select("id", "request_id", "user_id", "organization_id", "is_stream", "created_at", "input", "output", "input_bytes", "output_bytes").
		First(&entry, usageID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if !actor.IsStaff() && (entry.UserID != actor.ID || entry.OrganizationID != 0) {
		return nil, common.ErrForbidden
	}
	if entry.Input == "" && entry.Output == "" {
		// Rows recorded before the bodies moved onto the log keep them in the
		// separate payload table.
		return s.legacyUsagePayload(entry.RequestID)
	}
	return &UsagePayloadView{
		RequestID:       entry.RequestID,
		Input:           entry.Input,
		Output:          entry.Output,
		InputBytes:      int(entry.InputBytes),
		OutputBytes:     int(entry.OutputBytes),
		InputTruncated:  entry.InputBytes > int64(len(entry.Input)),
		OutputTruncated: entry.OutputBytes > int64(len(entry.Output)),
		Stream:          entry.IsStream,
		CreatedAt:       entry.CreatedAt,
	}, nil
}

// legacyUsagePayload reads a call body from the old usage_payloads table.
func (s *Service) legacyUsagePayload(requestID string) (*UsagePayloadView, error) {
	if requestID == "" {
		return nil, common.ErrPayloadUnavailable
	}
	var payload model.UsagePayload
	if err := s.db.Where("request_id = ?", requestID).First(&payload).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrPayloadUnavailable
		}
		return nil, err
	}
	return &UsagePayloadView{
		RequestID:       payload.RequestID,
		Input:           payload.Input,
		Output:          payload.Output,
		InputBytes:      payload.InputBytes,
		OutputBytes:     payload.OutputBytes,
		InputTruncated:  payload.InputTruncated,
		OutputTruncated: payload.OutputTruncated,
		Stream:          payload.Stream,
		CreatedAt:       payload.CreatedAt,
	}, nil
}

// RoutingChainView is the per-attempt chain of one call, served separately
// from the usage list so the full chain JSON is only shipped when the caller
// actually opens the detail view.
type RoutingChainView struct {
	RequestID    string        `json:"request_id"`
	RoutingChain []CallAttempt `json:"routing_chain"`
}

// UsageRoutingChain returns the routing chain recorded on one usage row.
// Staff accounts may read any chain; personal accounts only their own
// personal-space calls.
func (s *Service) UsageRoutingChain(actor *model.User, usageID int64) (*RoutingChainView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	var entry model.UsageLog
	if err := s.logs.DB().Select("id", "request_id", "user_id", "organization_id", "routing_chain").First(&entry, usageID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if !actor.IsStaff() && (entry.UserID != actor.ID || entry.OrganizationID != 0) {
		return nil, common.ErrForbidden
	}
	return &RoutingChainView{RequestID: entry.RequestID, RoutingChain: parseRoutingChain(entry.RoutingChain)}, nil
}

func usageUserID(token *model.APIToken, plan *ChargePlan) int64 {
	if plan.UserID > 0 {
		return plan.UserID
	}
	return token.UserID
}

func combineSources(sources map[string]bool, fallback string) string {
	if len(sources) == 0 {
		return fallback
	}
	if len(sources) == 1 {
		for source := range sources {
			return source
		}
	}
	return BillingSourceMixed
}

func (s *Service) Wallet(userID int64) (*WalletView, error) {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return nil, common.ErrNotFound
	}
	if user.IsStaff() {
		return nil, common.ErrAdminPersonal
	}
	usage, err := s.usageViews(s.logQuery().Where("user_id = ? AND organization_id = 0", userID), usagePageSize)
	if err != nil {
		return nil, err
	}
	return &WalletView{BalanceMicros: user.BalanceMicros, Currency: "CNY", Usage: usage}, nil
}

func (s *Service) usageViews(query *gorm.DB, limit int) ([]UsageView, error) {
	var logs []model.UsageLog
	if err := query.Order("id DESC").Limit(limit).Find(&logs).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(logs))
	seen := make(map[int64]struct{}, len(logs))
	channelIDs := make([]int64, 0, len(logs))
	seenChannel := make(map[int64]struct{}, len(logs))
	organizationIDs := make([]int64, 0, len(logs))
	seenOrganization := make(map[int64]struct{}, len(logs))
	unitIDs := make([]int64, 0, len(logs))
	seenUnit := make(map[int64]struct{}, len(logs))
	requestIDs := make([]string, 0, len(logs))
	for _, log := range logs {
		if log.ChannelID > 0 {
			if _, ok := seenChannel[log.ChannelID]; !ok {
				seenChannel[log.ChannelID] = struct{}{}
				channelIDs = append(channelIDs, log.ChannelID)
			}
		}
		if log.OrganizationID > 0 {
			if _, ok := seenOrganization[log.OrganizationID]; !ok {
				seenOrganization[log.OrganizationID] = struct{}{}
				organizationIDs = append(organizationIDs, log.OrganizationID)
			}
		}
		if log.UnitID > 0 && log.UnitName == "" {
			if _, ok := seenUnit[log.UnitID]; !ok {
				seenUnit[log.UnitID] = struct{}{}
				unitIDs = append(unitIDs, log.UnitID)
			}
		}
		if log.UserID > 0 {
			if _, ok := seen[log.UserID]; !ok {
				seen[log.UserID] = struct{}{}
				ids = append(ids, log.UserID)
			}
		}
		// Rows that already carry their bodies need no payload-table lookup;
		// the request ids collected here serve the legacy rows only.
		if log.RequestID != "" && log.Input == "" && log.Output == "" {
			requestIDs = append(requestIDs, log.RequestID)
		}
	}
	names := map[int64]string{}
	if len(ids) > 0 {
		var users []model.User
		if err := s.db.Select("id", "username", "display_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, user := range users {
			names[user.ID] = user.DisplayName
		}
	}
	channels := map[int64]string{}
	providers := map[int64]string{}
	if len(channelIDs) > 0 {
		var rows []model.Channel
		if err := s.db.Select("id", "name", "display_name", "provider").Where("id IN ?", channelIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, channel := range rows {
			if channel.DisplayName != "" {
				channels[channel.ID] = channel.DisplayName
			} else {
				channels[channel.ID] = channel.Name
			}
			providers[channel.ID] = channel.Provider
		}
	}
	organizations := map[int64]string{}
	if len(organizationIDs) > 0 {
		var rows []model.Organization
		if err := s.db.Select("id", "name").Where("id IN ?", organizationIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, organization := range rows {
			organizations[organization.ID] = organization.Name
		}
	}
	units := map[int64]string{}
	unitCodes := map[int64]string{}
	if len(unitIDs) > 0 {
		var rows []model.OrganizationUnit
		if err := s.db.Select("id", "name", "code").Where("id IN ?", unitIDs).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, unit := range rows {
			units[unit.ID] = unit.Name
			unitCodes[unit.ID] = unit.Code
		}
	}
	storedPayloads := map[string]struct{}{}
	if len(requestIDs) > 0 {
		var rows []string
		if err := s.db.Model(&model.UsagePayload{}).Where("request_id IN ?", requestIDs).Pluck("request_id", &rows).Error; err != nil {
			return nil, err
		}
		for _, requestID := range rows {
			storedPayloads[requestID] = struct{}{}
		}
	}
	views := make([]UsageView, 0, len(logs))
	for _, log := range logs {
		orgName := log.OrganizationName
		if orgName == "" {
			// Logs written before the name was snapshotted fall back to the
			// current organization name.
			orgName = organizations[log.OrganizationID]
		}
		callerUsername := log.CallerUsername
		callerDisplay := log.CallerUserDisplay
		unitName := log.UnitName
		if unitName == "" {
			unitName = units[log.UnitID]
		}
		unitCode := log.UnitCode
		if unitCode == "" {
			unitCode = unitCodes[log.UnitID]
		}
		channelName := log.ChannelName
		if channelName == "" {
			channelName = channels[log.ChannelID]
		}
		provider := log.ChannelProvider
		if provider == "" {
			provider = providers[log.ChannelID]
		}
		_, legacyPayload := storedPayloads[log.RequestID]
		// While content storage is disabled no detail view may offer the
		// bodies, so the affordance disappears from every list too.
		hasPayload := s.RequestPayloadStorageEnabled() &&
			(log.Input != "" || log.Output != "" || legacyPayload)
		views = append(views, UsageView{
			ID:                log.ID,
			RequestID:         log.RequestID,
			UpstreamRequestID: log.UpstreamRequestID,
			UserID:            log.UserID,
			Username:          names[log.UserID],
			CallerUsername:    callerUsername,
			CallerDisplayName: callerDisplay,
			OrganizationID:    log.OrganizationID,
			OrganizationName:  orgName,
			UnitID:            log.UnitID,
			UnitCode:          unitCode,
			UnitName:          unitName,
			TokenID:           log.TokenID,
			TokenName:         log.TokenName,
			TokenPrefix:       log.TokenPrefix,
			ModelName:         log.ModelName,
			ModelDisplayName:  log.ModelDisplayName,
			RequestedModel:    log.RequestedModel,
			RoutingAttempts:   log.RoutingAttempts,
			ChannelID:         log.ChannelID,
			ChannelName:       channelName,
			ChannelProvider:   provider,
			PromptTokens:      log.PromptTokens,
			CompletionTokens:  log.CompletionTokens,
			ImageCount:        log.ImageCount,
			DurationMillis:    log.DurationMillis,
			LatencyMillis:     log.LatencyMillis,
			TTFTMillis:        log.TTFTMillis,
			TPOTMillis:        log.TPOTMillis,
			E2EMillis:         log.E2EMillis,
			CacheHitTokens:    log.CacheHitTokens,
			CacheWriteTokens:  log.CacheWriteTokens,
			CostMicros:        log.CostMicros,
			ChargedMicros:     log.ChargedMicros,
			BillingSource:     log.BillingSource,
			Status:            log.Status,
			ErrorCode:         log.ErrorCode,
			HTTPStatus:        log.HTTPStatus,
			UpstreamStatus:    log.UpstreamStatus,
			IsStream:          log.IsStream,
			ClientIP:          log.ClientIP,
			UserAgent:         log.UserAgent,
			HasPayload:        hasPayload,
			CreatedAt:         log.CreatedAt,
		})
	}
	return views, nil
}

func (s *Service) OrgQuota(userID, orgID int64) (*OrgQuotaView, error) {
	org, member, err := s.orgs.AccessMember(userID, orgID)
	if err != nil {
		return nil, err
	}
	canManage := model.OrgRoleRank(member.Role) >= model.OrgRoleRank(model.OrgRoleAdmin)
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	view := &OrgQuotaView{
		OrganizationID: orgID,
		Currency:       "CNY",
		CanManage:      canManage,
	}
	onlyUserID := int64(0)
	var unitFilter []int64
	switch {
	case canManage:
	case unitScoped:
		unitFilter = unitIDs
	default:
		onlyUserID = userID
	}
	members, err := s.memberQuotaViews(orgID, onlyUserID, unitFilter)
	if err != nil {
		return nil, err
	}
	view.Members = members
	if canManage {
		view.BalanceMicros = org.BalanceMicros
		view.BalanceVisible = true
		// The totals cover every member the manager can read; stale counters
		// were already zeroed per member when the views were built.
		for _, item := range members {
			view.TotalDailyUsedMicros += item.DailyUsedMicros
			view.TotalMonthlyUsedMicros += item.MonthlyUsedMicros
		}
	} else {
		view.TotalDailyUsedMicros = member.EffectiveDailyUsed(time.Now())
		view.TotalMonthlyUsedMicros = member.EffectiveMonthlyUsed(time.Now())
	}
	usageQuery := s.logQuery().Where("organization_id = ?", orgID)
	switch {
	case canManage:
	case unitScoped:
		usageQuery = usageQuery.Where("unit_id IN ?", unitIDs)
	default:
		usageQuery = usageQuery.Where("user_id = ?", userID)
	}
	usage, err := s.usageViews(usageQuery, usagePageSize)
	if err != nil {
		return nil, err
	}
	view.Usage = usage
	return view, nil
}

// memberQuotaViews lists active members with their daily and monthly quotas.
// onlyUserID limits the result to one member for the member view, while
// unitIDs limits it to the departments a unit administrator may read. Stale
// counters (a past day or month) are reported as zero without rewriting the
// rows; the next charge clears them.
func (s *Service) memberQuotaViews(orgID, onlyUserID int64, unitIDs []int64) ([]MemberQuotaView, error) {
	type row struct {
		UserID             int64
		Username           string
		DisplayName        string
		Role               string
		UnitID             *int64
		UnitCode           *string
		UnitName           *string
		DailyQuotaMicros   *int64
		DailyUsedMicros    int64
		DailyUsedDate      string
		MonthlyQuotaMicros *int64
		MonthlyUsedMicros  int64
		MonthlyUsedMonth   string
		QuotaNote          string
	}
	var rows []row
	query := s.db.Table("organization_members AS m").
		Select(`m.user_id, u.username, u.display_name, m.role, m.unit_id, ou.code AS unit_code, ou.name AS unit_name,
			m.daily_quota_micros, m.daily_used_micros, m.daily_used_date,
			m.monthly_quota_micros, m.monthly_used_micros, m.monthly_used_month, m.quota_note`).
		Joins("JOIN users AS u ON u.id = m.user_id").
		Joins("LEFT JOIN organization_units AS ou ON ou.id = m.unit_id").
		Where("m.organization_id = ? AND m.status = ?", orgID, model.MemberStatusActive)
	if onlyUserID > 0 {
		query = query.Where("m.user_id = ?", onlyUserID)
	}
	if unitIDs != nil {
		query = query.Where("m.unit_id IN ?", unitIDs)
	}
	if err := query.Order("CASE m.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'unit_admin' THEN 2 ELSE 3 END, m.joined_at ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	views := make([]MemberQuotaView, 0, len(rows))
	for _, item := range rows {
		view := MemberQuotaView{
			UserID:             item.UserID,
			Username:           item.Username,
			DisplayName:        item.DisplayName,
			Role:               item.Role,
			UnitID:             item.UnitID,
			DailyQuotaMicros:   item.DailyQuotaMicros,
			DailyUsedMicros:    item.DailyUsedMicros,
			MonthlyQuotaMicros: item.MonthlyQuotaMicros,
			MonthlyUsedMicros:  item.MonthlyUsedMicros,
			Note:               item.QuotaNote,
		}
		if item.DailyUsedDate != now.Format(model.QuotaDayLayout) {
			view.DailyUsedMicros = 0
		}
		if item.MonthlyUsedMonth != now.Format(model.QuotaMonthLayout) {
			view.MonthlyUsedMicros = 0
		}
		if item.UnitCode != nil {
			view.UnitCode = *item.UnitCode
		}
		if item.UnitName != nil {
			view.UnitName = *item.UnitName
		}
		views = append(views, view)
	}
	return views, nil
}

// SetMemberQuota assigns the daily and monthly spending caps to one member.
// The quotas are not taken from the wallet: assigning them moves no money, and
// the wallet is charged only as the member consumes usage. The consumed
// amounts are computed from settlement and cannot be edited here; lowering a
// cap below them simply blocks further calls until the period rolls over.
// Rate limits are not touched here; the traffic-control page owns them.
func (s *Service) SetMemberQuota(actor *model.User, orgID, targetUserID int64, input MemberQuotaInput, meta common.RequestMeta) (*MemberQuotaView, error) {
	_, actorMember, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(actorMember.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	for _, limit := range []struct {
		name  string
		value *int64
	}{{"daily_quota", input.DailyQuotaMicros}, {"monthly_quota", input.MonthlyQuotaMicros}} {
		// Nil lifts the limit entirely; zero leaves the member without
		// allowance on that dimension.
		if limit.value != nil && (*limit.value < 0 || *limit.value > common.MaxWalletAmountMicros) {
			return nil, common.NewFieldError(400, "invalid_amount", "Quota must be between 0 and 1000000 CNY", map[string]string{limit.name: "Enter a valid quota"})
		}
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var member model.OrganizationMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND user_id = ? AND status = ?", orgID, targetUserID, model.MemberStatusActive).
			First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrInvalidBillingUser
			}
			return err
		}
		// A nil pointer writes NULL, the stored form of "unlimited".
		return tx.Model(&member).Updates(map[string]any{
			"daily_quota_micros":   input.DailyQuotaMicros,
			"monthly_quota_micros": input.MonthlyQuotaMicros,
			"quota_note":           truncateNote(input.Note),
		}).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &orgID, "quota.member_set", map[string]any{
		"daily_quota_micros":   quotaAuditValue(input.DailyQuotaMicros),
		"monthly_quota_micros": quotaAuditValue(input.MonthlyQuotaMicros),
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateOrg(orgID)
		s.alerts.EvaluateUser(targetUserID)
	}
	views, err := s.memberQuotaViews(orgID, targetUserID, nil)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, common.ErrInvalidBillingUser
	}
	return &views[0], nil
}

// quotaAuditValue turns a nullable quota into an audit-friendly value: nil
// reads as the string "unlimited" instead of a JSON null.
func quotaAuditValue(quota *int64) any {
	if quota == nil {
		return "unlimited"
	}
	return *quota
}

// AdjustUserBalance credits or debits a personal wallet. Administrators use
// this after receiving payment outside the portal.
func (s *Service) AdjustUserBalance(actor *model.User, userID, amountMicros int64, note string, meta common.RequestMeta) (int64, error) {
	if actor == nil || !actor.IsStaff() {
		return 0, common.ErrForbidden
	}
	if err := validateAdjustment(amountMicros); err != nil {
		return 0, err
	}
	var balance int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		next := user.BalanceMicros + amountMicros
		if next < 0 {
			return common.ErrInsufficientFunds
		}
		if next > common.MaxWalletAmountMicros {
			return common.NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
		}
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Update("balance_micros", next).Error; err != nil {
			return err
		}
		kind := model.WalletKindAdminTopup
		if amountMicros < 0 {
			kind = model.WalletKindAdjustment
		}
		if err := tx.Create(&model.WalletTransaction{
			OwnerType: model.WalletOwnerUser, OwnerID: user.ID,
			AmountMicros: amountMicros, BalanceAfterMicros: next, Kind: kind,
			Note: truncateNote(note), CreatedBy: actor.ID,
		}).Error; err != nil {
			return err
		}
		balance = next
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.audit.Record(actor, nil, "admin.user_balance_adjust", map[string]any{
		"amount_micros": amountMicros, "balance_micros": balance,
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateUser(userID)
	}
	return balance, nil
}

// AdjustOrgBalance credits or debits an organization wallet. A debit cannot
// take more than the wallet holds; member quotas limit spending on top of the
// balance and are independent of this adjustment.
func (s *Service) AdjustOrgBalance(actor *model.User, orgID, amountMicros int64, note string, meta common.RequestMeta) (int64, error) {
	if actor == nil || !actor.IsStaff() {
		return 0, common.ErrForbidden
	}
	if err := validateAdjustment(amountMicros); err != nil {
		return 0, err
	}
	var balance int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		next := org.BalanceMicros + amountMicros
		if next < 0 {
			return common.ErrInsufficientFunds
		}
		if next > common.MaxWalletAmountMicros {
			return common.NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
		}
		if err := tx.Model(&model.Organization{}).Where("id = ?", org.ID).
			Update("balance_micros", next).Error; err != nil {
			return err
		}
		kind := model.WalletKindAdminTopup
		if amountMicros < 0 {
			kind = model.WalletKindAdjustment
		}
		if err := tx.Create(&model.WalletTransaction{
			OwnerType: model.WalletOwnerOrg, OwnerID: org.ID,
			AmountMicros: amountMicros, BalanceAfterMicros: next, Kind: kind,
			Note: truncateNote(note), CreatedBy: actor.ID,
		}).Error; err != nil {
			return err
		}
		balance = next
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.audit.Record(actor, &orgID, "admin.org_balance_adjust", map[string]any{
		"amount_micros": amountMicros, "balance_micros": balance,
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateOrg(orgID)
	}
	return balance, nil
}

func validateAdjustment(amount int64) error {
	if amount == 0 || amount == math.MinInt64 || amount > common.MaxWalletAmountMicros || amount < -common.MaxWalletAmountMicros {
		return common.NewFieldError(400, "invalid_amount", "Amount must be between -1000000 and 1000000 CNY", map[string]string{"amount": "Enter a non-zero amount"})
	}
	return nil
}

func truncateNote(note string) string {
	return common.TruncateRunes(strings.TrimSpace(note), 200)
}

// routingChainJSON serializes the per-attempt chain for the usage log row.
// An empty or over-long chain is dropped: the column is diagnostic only.
func routingChainJSON(attempts []CallAttempt) string {
	if len(attempts) == 0 {
		return ""
	}
	raw, err := json.Marshal(attempts)
	if err != nil {
		return ""
	}
	if len(raw) > maxRoutingChainChars {
		raw = raw[:maxRoutingChainChars]
	}
	return string(raw)
}

// parseRoutingChain decodes the stored chain back into the view shape; older
// rows and storage engines without the column return nil.
func parseRoutingChain(raw string) []CallAttempt {
	// An empty slice marshals to [] instead of null, so clients can iterate
	// the field without a null check.
	if strings.TrimSpace(raw) == "" {
		return []CallAttempt{}
	}
	var attempts []CallAttempt
	if err := json.Unmarshal([]byte(raw), &attempts); err != nil {
		return []CallAttempt{}
	}
	return attempts
}
