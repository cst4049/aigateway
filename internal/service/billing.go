package service

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// MicrosPerCNY is the fixed-point scale used by wallets and allowances.
	MicrosPerCNY int64 = 1_000_000
	// maxWalletAmountMicros caps a single credit, adjustment or allowance at
	// 1,000,000 CNY.
	maxWalletAmountMicros int64 = 1_000_000_000_000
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
	HTTPStatus        int
	UpstreamStatus    int
	IsStream          bool
	ClientIP          string
	UserAgent         string
	// RequestedModel is the smart route alias the caller asked for. It is empty
	// for a direct model call.
	RequestedModel string
	// RoutingAttempts is how many candidate models were tried; zero records as
	// one so direct calls and older callers stay consistent.
	RoutingAttempts int
}

type UsageView struct {
	ID                int64     `json:"id"`
	RequestID         string    `json:"request_id"`
	UpstreamRequestID string    `json:"upstream_request_id,omitempty"`
	UserID            int64     `json:"user_id"`
	Username          string    `json:"username,omitempty"`
	CallerUserID      int64     `json:"caller_user_id"`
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

// UsagePayloadView is the administrator-only detail of one stored call body.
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

// MemberQuotaView shows the fixed allowance assigned to one organization
// member. Rate limits are managed on the traffic-control page.
type MemberQuotaView struct {
	UserID          int64  `json:"user_id"`
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	Role            string `json:"role"`
	UnitID          *int64 `json:"unit_id,omitempty"`
	UnitCode        string `json:"unit_code,omitempty"`
	UnitName        string `json:"unit_name,omitempty"`
	QuotaMicros     int64  `json:"quota_micros"`
	UsedMicros      int64  `json:"used_micros"`
	RemainingMicros int64  `json:"remaining_micros"`
	Note            string `json:"note"`
}

type OrgQuotaView struct {
	OrganizationID int64  `json:"organization_id"`
	Currency       string `json:"currency"`
	CanManage      bool   `json:"can_manage"`
	BalanceVisible bool   `json:"balance_visible"`
	BalanceMicros  int64  `json:"balance_micros"`
	// QuotaCapMicros is the total allowance pool configured by the tenant
	// administrator. AllocatedMicros is the sum of the member allowances and
	// UnallocatedMicros is the part of the pool that can still be assigned.
	// These fields are only filled for managers. A zero cap means no
	// organization-level limit is configured.
	QuotaCapMicros    int64 `json:"quota_cap_micros"`
	AllocatedMicros   int64 `json:"allocated_micros"`
	UnallocatedMicros int64 `json:"unallocated_micros"`
	QuotaResetMonthly bool  `json:"quota_reset_monthly"`
	// TotalUsedMicros is the consumed part of all active member allowances. When
	// the monthly reset is enabled it covers the current reset cycle only.
	TotalUsedMicros int64 `json:"total_used_micros"`
	// UsagePeriodStart and UsagePeriodEnd describe the current monthly reset
	// cycle. They are nil when allowances never reset.
	UsagePeriodStart *time.Time        `json:"usage_period_start,omitempty"`
	UsagePeriodEnd   *time.Time        `json:"usage_period_end,omitempty"`
	Members          []MemberQuotaView `json:"members"`
	Usage            []UsageView       `json:"usage"`
}

// OrgQuotaSettingsInput configures the organization-level allowance pool. The
// cap is a separate field from the wallet balance: assigning member allowances
// never moves money.
type OrgQuotaSettingsInput struct {
	QuotaCapMicros    int64 `json:"quota_cap_micros"`
	QuotaResetMonthly bool  `json:"quota_reset_monthly"`
}

type OrgQuotaSettingsView struct {
	QuotaCapMicros    int64 `json:"quota_cap_micros"`
	AllocatedMicros   int64 `json:"allocated_micros"`
	UnallocatedMicros int64 `json:"unallocated_micros"`
	QuotaResetMonthly bool  `json:"quota_reset_monthly"`
}

// MemberQuotaInput sets a member's spending cap. QuotaMicros is the total
// allowance, not a delta; zero removes the allowance, so the member cannot use
// the organization wallet. Rate limits are configured on the traffic-control
// page instead.
type MemberQuotaInput struct {
	QuotaMicros int64  `json:"quota_micros"`
	Note        string `json:"note"`
}

// ChargePlan is resolved before an upstream call so a request without funds
// never reaches the model provider.
type ChargePlan struct {
	Source        string
	UserID        int64
	OrgID         int64
	OrgName       string
	BillingUserID int64
	Member        *model.OrganizationMember
	// Capped is set when the billing member has a positive allowance. The
	// allowance is the only way to spend the organization wallet: once it is
	// used up the call is refused. Zero allowance means the member cannot call.
	Capped bool
}

// CostMicros converts measured usage into millionths of a CNY according to the
// model's billing mode. Token billing prices one million tokens directly, image
// billing prices each generated image, and duration billing prices each second
// of audio or video. The result is bounded and never negative.
func (s *LLMService) CostMicros(item *model.Model, usage ChatUsage) int64 {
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
		count := minInt64(int64(maxInt(usage.ImageCount, 0)), maxBilledUnits)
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
		prompt := float64(maxInt(usage.PromptTokens, 0))
		completion := float64(maxInt(usage.CompletionTokens, 0))
		value = prompt*item.InputPrice + completion*item.OutputPrice
	}
	value *= rate
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	if value > float64(maxWalletAmountMicros) {
		return maxWalletAmountMicros
	}
	return int64(math.Round(value))
}

// EstimateCostMicros is a conservative pre-flight estimate. Token models are
// priced from the prompt length and maximum output; image and duration models
// reserve at least one billed unit before the upstream call.
// EstimateTokens approximates the tokens a call will consume: the prompt plus
// the requested completion. It drives the member token-per-minute budget.
func (s *LLMService) EstimateTokens(item *model.Model, messages []ChatMessage, requestedTokens int) int {
	promptTokens := 0
	for _, message := range messages {
		promptTokens += len([]rune(message.Content))/3 + 8
	}
	return promptTokens + chatMaxTokens(item, requestedTokens)
}

func (s *LLMService) EstimateCostMicros(item *model.Model, messages []ChatMessage, requestedTokens int) int64 {
	if item == nil {
		return 0
	}
	switch item.BillingMode {
	case model.BillingModeImage:
		return s.CostMicros(item, ChatUsage{ImageCount: 1})
	case model.BillingModeDuration:
		return s.CostMicros(item, ChatUsage{DurationMillis: 1000})
	}
	promptTokens := 0
	for _, message := range messages {
		promptTokens += len([]rune(message.Content))/3 + 8
	}
	return s.CostMicros(item, ChatUsage{
		PromptTokens:     promptTokens,
		CompletionTokens: chatMaxTokens(item, requestedTokens),
	})
}

// EstimateTokensForRequest is the pre-flight token budget for a full
// OpenAI-compatible request, including tools. It drives the member TPM limit.
func (s *LLMService) EstimateTokensForRequest(item *model.Model, request *dto.GeneralOpenAIRequest) int {
	prompt := estimatePromptTokens(request)
	completion := chatMaxTokens(item, requestedOutputTokens(request))
	return min(prompt+completion, maxTokenCount)
}

// EstimateCostMicrosForRequest is the conservative pre-flight cost for a full
// OpenAI-compatible request. The final charge always comes from the measured
// upstream usage in SettleCharge.
func (s *LLMService) EstimateCostMicrosForRequest(item *model.Model, request *dto.GeneralOpenAIRequest) int64 {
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
func (s *LLMService) PrepareCharge(token *model.APIToken, item *model.Model, estimateMicros int64) (*ChargePlan, error) {
	if token == nil || item == nil {
		return nil, ErrInvalidToken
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
	if token.Scope == model.ResourceScopePlatform {
		return &ChargePlan{Source: BillingSourceFree, UserID: token.UserID, OrgID: token.OrganizationID}, nil
	}
	switch token.Scope {
	case model.ResourceScopeUser:
		var user model.User
		if err := s.db.First(&user, token.UserID).Error; err != nil {
			return nil, ErrInvalidToken
		}
		if estimateMicros > 0 && user.BalanceMicros < estimateMicros {
			return nil, ErrInsufficientQuota
		}
		return &ChargePlan{Source: BillingSourceUserBalance, UserID: token.UserID}, nil
	case model.ResourceScopeOrg:
		var org model.Organization
		if err := s.db.First(&org, token.OrganizationID).Error; err != nil {
			return nil, ErrInvalidToken
		}
		if org.Status != model.OrgStatusActive {
			return nil, ErrOrgUnavailable
		}
		// A monthly-reset organization starts each month with every member's
		// allowance fully available, even if nobody opened the quota page yet.
		if quotaResetDue(&org) {
			if err := resetMemberUsageIfDue(s.db, org.ID); err != nil {
				return nil, err
			}
		}
		plan := &ChargePlan{Source: BillingSourceOrgBalance, OrgID: org.ID, OrgName: org.Name}
		billingUserID := token.BillingUserID
		if billingUserID == 0 {
			billingUserID = token.UserID
		}
		var member model.OrganizationMember
		err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", org.ID, billingUserID, model.MemberStatusActive).First(&member).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrInvalidBillingUser
			}
			return nil, err
		}
		plan.Member = &member
		plan.BillingUserID = member.UserID
		plan.Capped = member.QuotaMicros > 0
		if estimateMicros > 0 {
			if !plan.Capped {
				return nil, ErrMemberQuotaNotAssigned
			}
			if member.RemainingMicros() < estimateMicros {
				return nil, ErrMemberQuotaExhausted
			}
			// Assigning the allowance moved no money; settlement debits the
			// wallet, so the money still has to be there.
			if org.BalanceMicros < estimateMicros {
				return nil, ErrInsufficientQuota
			}
		}
		return plan, nil
	default:
		return &ChargePlan{Source: BillingSourceFree, UserID: token.UserID}, nil
	}
}

// SettleCharge debits the actual cost after a successful upstream response.
// Member usage is charged to the organization wallet as it happens; assigning
// the allowance itself moved no money. It never leaves a wallet or allowance
// negative. The trace records which channel served the call and how long it
// took.
func (s *LLMService) SettleCharge(token *model.APIToken, plan *ChargePlan, item *model.Model, usage ChatUsage, trace CallTrace) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = &ChargePlan{Source: BillingSourceFree}
	}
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
			charged = minInt64(cost, user.BalanceMicros)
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
			if plan.Member != nil && cost > 0 {
				var member model.OrganizationMember
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&member, plan.Member.ID).Error; err != nil {
					return err
				}
				taken := minInt64(minInt64(cost, member.RemainingMicros()), org.BalanceMicros)
				if taken > 0 {
					// Assigning the allowance moved no money, so settlement
					// debits the wallet and records the member's consumption.
					if err := tx.Model(&model.OrganizationMember{}).Where("id = ?", member.ID).
						Update("used_micros", gorm.Expr("used_micros + ?", taken)).Error; err != nil {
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
		case BillingSourceFree, BillingSourceOwnChannel, BillingSourceOrgChannel:
			charged = 0
		default:
			charged = 0
		}
		httpStatus := trace.HTTPStatus
		if httpStatus == 0 {
			httpStatus = callSuccessHTTPStatus
		}
		trace.HTTPStatus = httpStatus
		log := s.usageLogEntry(token, plan, item, usage, trace, CallStatusSuccess, "", source)
		log.CostMicros = cost
		log.ChargedMicros = charged
		return tx.Create(&log).Error
	})
	if err != nil {
		return err
	}
	s.evaluateChargeAlerts(plan)
	return nil
}

// evaluateChargeAlerts checks the thresholds that the settled charge may have
// crossed. Alert failures never fail the call or its billing.
func (s *LLMService) evaluateChargeAlerts(plan *ChargePlan) {
	if s.alerts == nil || plan == nil {
		return
	}
	switch plan.Source {
	case BillingSourceUserBalance:
		s.alerts.EvaluateUser(plan.UserID)
	case BillingSourceOrgBalance:
		s.alerts.EvaluateOrg(plan.OrgID)
		if plan.Member != nil {
			s.alerts.EvaluateUser(plan.BillingUserID)
		}
	}
}

// RecordFailedCall stores an unbilled call attempt so administrators can see
// who called which model, through which channel, and how long it took. Failed
// requests never debit a wallet or allowance.
func (s *LLMService) RecordFailedCall(token *model.APIToken, plan *ChargePlan, item *model.Model, trace CallTrace, code string) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = refusedPlan(token, item)
	}
	entry := s.usageLogEntry(token, plan, item, ChatUsage{}, trace, CallStatusError, code, plan.Source)
	return s.db.Create(&entry).Error
}

// RecordRejectedCall logs an authenticated request the gateway refused before
// building a charge plan or contacting an upstream, so the call log still
// shows who tried which model and why it failed.
func (s *LLMService) RecordRejectedCall(token *model.APIToken, modelName, code string, httpStatus int) error {
	return s.RecordRejectedTrace(token, modelName, code, CallTrace{HTTPStatus: httpStatus})
}

// RecordRejectedTrace is RecordRejectedCall with the full request trace, used
// by the API-key gateway to attach the request id and client metadata.
func (s *LLMService) RecordRejectedTrace(token *model.APIToken, modelName, code string, trace CallTrace) error {
	if trace.HTTPStatus == 0 {
		trace.HTTPStatus = 400
	}
	return s.RecordFailedCall(token, nil, &model.Model{Name: strings.TrimSpace(modelName)}, trace, code)
}

// usageLogEntry builds the redundant, self-contained call record. Names are
// snapshotted so the log remains readable after records are renamed or
// deleted; only the non-secret API key prefix is stored.
func (s *LLMService) usageLogEntry(token *model.APIToken, plan *ChargePlan, item *model.Model, usage ChatUsage, trace CallTrace, status, code, source string) model.UsageLog {
	if plan == nil {
		plan = refusedPlan(token, item)
	}
	orgName := plan.OrgName
	if orgName == "" && plan.OrgID > 0 {
		var org model.Organization
		if err := s.db.Select("id", "name").First(&org, plan.OrgID).Error; err == nil {
			orgName = org.Name
		}
	}
	// Department snapshots belong to organization calls only; personal and
	// platform calls leave them empty. The token carries the creator's
	// department, and a token that predates the assignment falls back to the
	// billing member's current department so the call still has a department.
	unitID := int64(0)
	unitCode := ""
	if plan.OrgID > 0 {
		unitID = token.UnitID
		if unitID == 0 && plan.Member != nil && plan.Member.UnitID != nil {
			unitID = *plan.Member.UnitID
		}
		// A rejected call has no charge plan and its token may predate the
		// department assignment; fall back to the billing member's unit so the
		// log still records the department.
		if unitID == 0 {
			billingUserID := token.BillingUserID
			if billingUserID == 0 {
				billingUserID = usageUserID(token, plan)
			}
			var member model.OrganizationMember
			if err := s.db.Select("unit_id").
				Where("organization_id = ? AND user_id = ? AND status = ?", plan.OrgID, billingUserID, model.MemberStatusActive).
				First(&member).Error; err == nil && member.UnitID != nil {
				unitID = *member.UnitID
			}
		}
		if unitID == token.UnitID {
			unitCode = token.UnitCode
		}
	}
	entry := model.UsageLog{
		RequestID:         truncateRunes(strings.TrimSpace(trace.RequestID), 64),
		UpstreamRequestID: truncateRunes(strings.TrimSpace(trace.UpstreamRequestID), 128),
		UserID:            usageUserID(token, plan),
		CallerUserID:      token.UserID,
		OrganizationID:    plan.OrgID,
		OrganizationName:  truncateRunes(orgName, 128),
		UnitID:            unitID,
		UnitCode:          unitCode,
		TokenID:           token.ID,
		TokenName:         truncateRunes(token.Name, 64),
		TokenPrefix:       truncateRunes(token.KeyPrefix, 16),
		ModelID:           item.ID,
		ModelName:         truncateRunes(item.Name, 128),
		ModelDisplayName:  truncateRunes(item.DisplayName, 64),
		RequestedModel:    truncateRunes(strings.TrimSpace(trace.RequestedModel), 128),
		RoutingAttempts:   max(trace.RoutingAttempts, 1),
		ChannelID:         trace.ChannelID,
		ChannelName:       truncateRunes(trace.ChannelName, 64),
		ChannelProvider:   truncateRunes(trace.ChannelProvider, 32),
		PromptTokens:      usage.PromptTokens,
		CompletionTokens:  usage.CompletionTokens,
		ImageCount:        usage.ImageCount,
		DurationMillis:    usage.DurationMillis,
		LatencyMillis:     trace.LatencyMillis,
		BillingSource:     source,
		Status:            status,
		ErrorCode:         truncateRunes(code, 64),
		HTTPStatus:        trace.HTTPStatus,
		UpstreamStatus:    trace.UpstreamStatus,
		IsStream:          trace.IsStream,
		ClientIP:          truncateRunes(trace.ClientIP, 64),
		UserAgent:         truncateRunes(trace.UserAgent, 255),
	}
	if token.UserID > 0 {
		var caller model.User
		if err := s.db.Select("username", "display_name").First(&caller, token.UserID).Error; err == nil {
			entry.CallerUsername = truncateRunes(caller.Username, 64)
			entry.CallerUserDisplay = truncateRunes(caller.DisplayName, 64)
		}
	}
	if unitID > 0 {
		var unit model.OrganizationUnit
		if err := s.db.Select("name", "code").First(&unit, unitID).Error; err == nil {
			entry.UnitName = truncateRunes(unit.Name, 64)
			entry.UnitCode = unit.Code
		}
	}
	if entry.ChannelName == "" && entry.ChannelID > 0 {
		var channel model.Channel
		if err := s.db.Select("name", "display_name", "provider").First(&channel, entry.ChannelID).Error; err == nil {
			if channel.DisplayName != "" {
				entry.ChannelName = truncateRunes(channel.DisplayName, 64)
			} else {
				entry.ChannelName = truncateRunes(channel.Name, 64)
			}
			entry.ChannelProvider = truncateRunes(channel.Provider, 32)
		}
	}
	return entry
}

// refusedPlan attributes a log row to the caller when no charge plan exists,
// mirroring the source PrepareCharge would have chosen for the same resources.
func refusedPlan(token *model.APIToken, item *model.Model) *ChargePlan {
	switch item.Scope {
	case model.ResourceScopeUser:
		return &ChargePlan{Source: BillingSourceOwnChannel, UserID: token.UserID}
	case model.ResourceScopeOrg:
		return &ChargePlan{Source: BillingSourceOrgChannel, OrgID: item.OrganizationID}
	}
	switch token.Scope {
	case model.ResourceScopeUser:
		return &ChargePlan{Source: BillingSourceUserBalance, UserID: token.UserID}
	case model.ResourceScopeOrg:
		return &ChargePlan{Source: BillingSourceOrgBalance, OrgID: token.OrganizationID}
	}
	return &ChargePlan{Source: BillingSourceFree, UserID: token.UserID, OrgID: token.OrganizationID}
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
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
func (s *LLMService) RequestPayloadStorageEnabled() bool {
	return s.settings != nil && s.settings.StoreRequestPayloads()
}

// SaveUsagePayload stores one call body under its request id. It is a no-op
// when request content storage is disabled, so disabling the setting also
// stops payload writes immediately. A duplicate request id keeps the first
// row: each gateway request id is unique in normal operation.
func (s *LLMService) SaveUsagePayload(requestID, input, output string, stream bool) error {
	requestID = truncateRunes(strings.TrimSpace(requestID), 64)
	if requestID == "" || !s.RequestPayloadStorageEnabled() {
		return nil
	}
	storedInput, inputTruncated := truncateStoredText(input, maxStoredPayloadBytes)
	storedOutput, outputTruncated := truncateStoredText(output, maxStoredPayloadBytes)
	payload := model.UsagePayload{
		RequestID:       requestID,
		Input:           storedInput,
		Output:          storedOutput,
		InputBytes:      len(input),
		OutputBytes:     len(output),
		InputTruncated:  inputTruncated,
		OutputTruncated: outputTruncated,
		Stream:          stream,
	}
	return s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&payload).Error
}

// UsagePayload returns the stored input/output for one usage row. Only platform
// staff (operators and administrators) may read prompt or completion content.
func (s *LLMService) UsagePayload(actor *model.User, usageID int64) (*UsagePayloadView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	var entry model.UsageLog
	if err := s.db.Select("id", "request_id").First(&entry, usageID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if entry.RequestID == "" {
		return nil, ErrPayloadUnavailable
	}
	var payload model.UsagePayload
	if err := s.db.Where("request_id = ?", entry.RequestID).First(&payload).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrPayloadUnavailable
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

func usageUserID(token *model.APIToken, plan *ChargePlan) int64 {
	if plan.BillingUserID > 0 {
		return plan.BillingUserID
	}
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

func (s *LLMService) Wallet(userID int64) (*WalletView, error) {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		return nil, ErrNotFound
	}
	if user.IsStaff() {
		return nil, ErrAdminPersonal
	}
	usage, err := s.usageViews(s.db.Model(&model.UsageLog{}).Where("user_id = ? AND organization_id = 0", userID), usagePageSize, false)
	if err != nil {
		return nil, err
	}
	return &WalletView{BalanceMicros: user.BalanceMicros, Currency: "CNY", Usage: usage}, nil
}

func (s *LLMService) usageViews(query *gorm.DB, limit int, withPayload bool) ([]UsageView, error) {
	var logs []model.UsageLog
	if err := query.Order("id DESC").Limit(limit).Find(&logs).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(logs)*2)
	seen := make(map[int64]struct{}, len(logs)*2)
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
		for _, userID := range []int64{log.UserID, log.CallerUserID} {
			if userID == 0 {
				continue
			}
			if _, ok := seen[userID]; ok {
				continue
			}
			seen[userID] = struct{}{}
			ids = append(ids, userID)
		}
		if withPayload && log.RequestID != "" {
			requestIDs = append(requestIDs, log.RequestID)
		}
	}
	names := map[int64]string{}
	usernames := map[int64]string{}
	if len(ids) > 0 {
		var users []model.User
		if err := s.db.Select("id", "username", "display_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, user := range users {
			names[user.ID] = user.DisplayName
			usernames[user.ID] = user.Username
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
		if callerUsername == "" {
			callerUsername = usernames[log.CallerUserID]
		}
		callerDisplay := log.CallerUserDisplay
		if callerDisplay == "" {
			callerDisplay = names[log.CallerUserID]
		}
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
		_, hasPayload := storedPayloads[log.RequestID]
		views = append(views, UsageView{
			ID:                log.ID,
			RequestID:         log.RequestID,
			UpstreamRequestID: log.UpstreamRequestID,
			UserID:            log.UserID,
			Username:          names[log.UserID],
			CallerUserID:      log.CallerUserID,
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

func (s *LLMService) OrgQuota(userID, orgID int64) (*OrgQuotaView, error) {
	org, member, err := s.orgs.AccessMember(userID, orgID)
	if err != nil {
		return nil, err
	}
	if quotaResetDue(org) {
		if err := resetMemberUsageIfDue(s.db, orgID); err != nil {
			return nil, err
		}
		// The reset cleared every member's consumed amount, so reload the view.
		org, member, err = s.orgs.AccessMember(userID, orgID)
		if err != nil {
			return nil, err
		}
	}
	canManage := model.OrgRoleRank(member.Role) >= model.OrgRoleRank(model.OrgRoleAdmin)
	unitIDs, _, unitScoped, err := unitAdminScope(s.db, org, member)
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
	view.QuotaResetMonthly = org.QuotaResetMonthly
	view.UsagePeriodStart, view.UsagePeriodEnd = quotaUsagePeriod(org)
	if canManage {
		view.BalanceMicros = org.BalanceMicros
		view.BalanceVisible = true
		allocated, err := activeAllocatedMicros(s.db, orgID)
		if err != nil {
			return nil, err
		}
		view.QuotaCapMicros = org.QuotaCapMicros
		view.AllocatedMicros = allocated
		view.UnallocatedMicros = maxInt64(org.QuotaCapMicros-allocated, 0)
		var totalUsed int64
		if err := s.db.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND status = ?", orgID, model.MemberStatusActive).
			Select("COALESCE(SUM(used_micros), 0)").Scan(&totalUsed).Error; err != nil {
			return nil, err
		}
		view.TotalUsedMicros = totalUsed
	} else {
		view.TotalUsedMicros = member.UsedMicros
		for _, item := range view.Members {
			if item.UserID == member.UserID {
				continue
			}
			view.TotalUsedMicros += item.UsedMicros
		}
	}
	usageQuery := s.db.Model(&model.UsageLog{}).Where("organization_id = ?", orgID)
	switch {
	case canManage:
	case unitScoped:
		usageQuery = usageQuery.Where("unit_id IN ?", unitIDs)
	default:
		usageQuery = usageQuery.Where("user_id = ?", userID)
	}
	usage, err := s.usageViews(usageQuery, usagePageSize, false)
	if err != nil {
		return nil, err
	}
	view.Usage = usage
	return view, nil
}

// quotaResetDue reports whether a monthly-reset organization has entered a new
// calendar month since its last reset.
func quotaResetDue(org *model.Organization) bool {
	if org == nil || !org.QuotaResetMonthly {
		return false
	}
	if org.QuotaResetAt == nil {
		return true
	}
	now := time.Now()
	return org.QuotaResetAt.Year() != now.Year() || org.QuotaResetAt.Month() != now.Month()
}

// quotaUsagePeriod returns the current reset cycle for a monthly-reset
// organization. The cycle starts at the reset timestamp when the reset was
// enabled in the middle of a month, so the displayed range matches the usage
// that is actually counted, and ends at the start of the next calendar month.
func quotaUsagePeriod(org *model.Organization) (*time.Time, *time.Time) {
	if org == nil || !org.QuotaResetMonthly {
		return nil, nil
	}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	if org.QuotaResetAt != nil && org.QuotaResetAt.After(start) {
		start = *org.QuotaResetAt
	}
	end := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
	return &start, &end
}

// resetMemberUsageIfDue clears the consumed part of every member allowance once
// the organization enters a new month. The organization row lock serializes
// concurrent callers and the check is repeated inside the transaction, so a
// reset is applied only once per month even when requests race.
func resetMemberUsageIfDue(db *gorm.DB, orgID int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			return err
		}
		return resetMemberUsageIfDueTx(tx, &org)
	})
}

func resetMemberUsageIfDueTx(tx *gorm.DB, org *model.Organization) error {
	if !quotaResetDue(org) {
		return nil
	}
	if err := tx.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", org.ID, model.MemberStatusActive).
		Update("used_micros", 0).Error; err != nil {
		return err
	}
	now := time.Now()
	org.QuotaResetAt = &now
	return tx.Model(&model.Organization{}).Where("id = ?", org.ID).
		Update("quota_reset_at", now).Error
}

// activeAllocatedMicros is the total allowance promised to the active members.
// It is distinct from what they have consumed: an allocation counts from the
// moment it is assigned, whether or not the member has spent it yet.
func activeAllocatedMicros(db *gorm.DB, orgID int64) (int64, error) {
	var allocated int64
	err := db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", orgID, model.MemberStatusActive).
		Select("COALESCE(SUM(quota_micros), 0)").Scan(&allocated).Error
	return allocated, err
}

// memberQuotaViews lists active members with their allowance. onlyUserID
// limits the result to one member for the member view, while unitIDs limits it
// to the departments a unit administrator may read.
func (s *LLMService) memberQuotaViews(orgID, onlyUserID int64, unitIDs []int64) ([]MemberQuotaView, error) {
	type row struct {
		UserID      int64
		Username    string
		DisplayName string
		Role        string
		UnitID      *int64
		UnitCode    *string
		UnitName    *string
		QuotaMicros int64
		UsedMicros  int64
		QuotaNote   string
	}
	var rows []row
	query := s.db.Table("organization_members AS m").
		Select(`m.user_id, u.username, u.display_name, m.role, m.unit_id, ou.code AS unit_code, ou.name AS unit_name,
			m.quota_micros, m.used_micros, m.quota_note`).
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
	views := make([]MemberQuotaView, 0, len(rows))
	for _, item := range rows {
		view := MemberQuotaView{
			UserID:      item.UserID,
			Username:    item.Username,
			DisplayName: item.DisplayName,
			Role:        item.Role,
			UnitID:      item.UnitID,
			QuotaMicros: item.QuotaMicros,
			UsedMicros:  item.UsedMicros,
			Note:        item.QuotaNote,
		}
		view.RemainingMicros = maxInt64(view.QuotaMicros-view.UsedMicros, 0)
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

// SetMemberQuota assigns a spending cap to one member. The allowance is not
// taken from the wallet: assigning it moves no money, and the wallet is charged
// only as the member consumes usage. The total unused allowances of all
// members can never exceed the organization wallet, otherwise the reserved
// spending could not be paid. Lowering or clearing the allowance releases the
// unused part; the consumed amount can never be reduced. Rate limits are not
// touched here; the traffic-control page owns them.
func (s *LLMService) SetMemberQuota(actor *model.User, orgID, targetUserID int64, input MemberQuotaInput, meta RequestMeta) (*MemberQuotaView, error) {
	_, actorMember, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(actorMember.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, ErrForbidden
	}
	if input.QuotaMicros < 0 || input.QuotaMicros > maxWalletAmountMicros {
		return nil, NewFieldError(400, "invalid_amount", "Allowance must be between 0 and 1000000 CNY", map[string]string{"quota": "Enter a valid allowance"})
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			return err
		}
		if err := resetMemberUsageIfDueTx(tx, &org); err != nil {
			return err
		}
		var member model.OrganizationMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("organization_id = ? AND user_id = ? AND status = ?", orgID, targetUserID, model.MemberStatusActive).
			First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidBillingUser
			}
			return err
		}
		if input.QuotaMicros > 0 && input.QuotaMicros < member.UsedMicros {
			return NewFieldError(400, "quota_below_used", "The allowance cannot be lower than the amount already used", map[string]string{"quota": "Choose at least the used amount"})
		}
		// The organization cap bounds the total allocated allowance, whether or
		// not the members have spent it yet.
		if org.QuotaCapMicros > 0 {
			allocated, err := activeAllocatedMicros(tx, orgID)
			if err != nil {
				return err
			}
			allocated = allocated - member.QuotaMicros + input.QuotaMicros
			if allocated > org.QuotaCapMicros {
				return ErrOrgQuotaCapExceeded
			}
		}
		// Only the unused part is spendable. The other members' unused
		// allowances are already promised, so the new reservation must fit in
		// what remains of the wallet.
		newRemaining := int64(0)
		if input.QuotaMicros > 0 {
			newRemaining = input.QuotaMicros - member.UsedMicros
		}
		var reservedOther int64
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND status = ? AND id <> ? AND quota_micros > used_micros",
				orgID, model.MemberStatusActive, member.ID).
			Select("COALESCE(SUM(quota_micros - used_micros), 0)").
			Scan(&reservedOther).Error; err != nil {
			return err
		}
		available := org.BalanceMicros - reservedOther
		if available < 0 {
			available = 0
		}
		if newRemaining > available {
			return ErrInsufficientOrgQuota
		}
		return tx.Model(&member).Updates(map[string]any{
			"quota_micros": input.QuotaMicros,
			"quota_note":   truncateNote(input.Note),
		}).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &orgID, "quota.member_set", "user", itoa(targetUserID), map[string]any{
		"quota_micros": input.QuotaMicros,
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
		return nil, ErrInvalidBillingUser
	}
	return &views[0], nil
}

// SetOrgQuotaSettings configures the organization allowance pool. The cap is an
// allocation limit, not money: it never touches the wallet. Lowering it below
// the allowance already allocated to members is refused, and enabling the
// monthly reset anchors the current month so existing usage is kept until the
// next month begins.
func (s *LLMService) SetOrgQuotaSettings(actor *model.User, orgID int64, input OrgQuotaSettingsInput, meta RequestMeta) (*OrgQuotaSettingsView, error) {
	_, actorMember, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(actorMember.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, ErrForbidden
	}
	if input.QuotaCapMicros < 0 || input.QuotaCapMicros > maxWalletAmountMicros {
		return nil, NewFieldError(400, "invalid_amount", "Quota limit must be between 0 and 1000000 CNY", map[string]string{"quota_cap": "Enter a valid quota limit"})
	}
	view := &OrgQuotaSettingsView{}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			return err
		}
		allocated, err := activeAllocatedMicros(tx, orgID)
		if err != nil {
			return err
		}
		if input.QuotaCapMicros > 0 && allocated > input.QuotaCapMicros {
			return ErrOrgQuotaCapBelowAllocated
		}
		updates := map[string]any{
			"quota_cap_micros":    input.QuotaCapMicros,
			"quota_reset_monthly": input.QuotaResetMonthly,
		}
		if input.QuotaResetMonthly && !org.QuotaResetMonthly {
			// Start counting from the current month when the reset is turned on,
			// so enabling it does not clear usage in the middle of a month.
			updates["quota_reset_at"] = time.Now()
		}
		if err := tx.Model(&model.Organization{}).Where("id = ?", orgID).Updates(updates).Error; err != nil {
			return err
		}
		view.QuotaCapMicros = input.QuotaCapMicros
		view.QuotaResetMonthly = input.QuotaResetMonthly
		view.AllocatedMicros = allocated
		view.UnallocatedMicros = maxInt64(input.QuotaCapMicros-allocated, 0)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &orgID, "org.quota_settings", "organization", itoa(orgID), map[string]any{
		"quota_cap_micros": input.QuotaCapMicros, "quota_reset_monthly": input.QuotaResetMonthly,
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateOrg(orgID)
	}
	return view, nil
}

// AdjustUserBalance credits or debits a personal wallet. Administrators use
// this after receiving payment outside the portal.
func (s *LLMService) AdjustUserBalance(actor *model.User, userID, amountMicros int64, note string, meta RequestMeta) (int64, error) {
	if actor == nil || !actor.IsStaff() {
		return 0, ErrForbidden
	}
	if err := validateAdjustment(amountMicros); err != nil {
		return 0, err
	}
	var balance int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		next := user.BalanceMicros + amountMicros
		if next < 0 {
			return ErrInsufficientFunds
		}
		if next > maxWalletAmountMicros {
			return NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
		}
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).Update("balance_micros", next).Error; err != nil {
			return err
		}
		kind := model.WalletKindTopup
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
	s.audit.Record(actor, nil, "admin.user_balance_adjust", "user", itoa(userID), map[string]any{
		"amount_micros": amountMicros, "balance_micros": balance,
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateUser(userID)
	}
	return balance, nil
}

// AdjustOrgBalance credits or debits an organization wallet. A debit cannot
// take money that members are still allowed to spend: the remaining wallet must
// stay at or above the total unused member allowances.
func (s *LLMService) AdjustOrgBalance(actor *model.User, orgID, amountMicros int64, note string, meta RequestMeta) (int64, error) {
	if actor == nil || !actor.IsStaff() {
		return 0, ErrForbidden
	}
	if err := validateAdjustment(amountMicros); err != nil {
		return 0, err
	}
	var balance int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		next := org.BalanceMicros + amountMicros
		if next < 0 {
			return ErrInsufficientFunds
		}
		if next > maxWalletAmountMicros {
			return NewFieldError(400, "invalid_amount", "Balance exceeds the maximum", map[string]string{"amount": "Amount is too large"})
		}
		var reserved int64
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND status = ? AND quota_micros > used_micros", orgID, model.MemberStatusActive).
			Select("COALESCE(SUM(quota_micros - used_micros), 0)").
			Scan(&reserved).Error; err != nil {
			return err
		}
		if next < reserved {
			return ErrInsufficientFunds
		}
		if err := tx.Model(&model.Organization{}).Where("id = ?", org.ID).
			Update("balance_micros", next).Error; err != nil {
			return err
		}
		kind := model.WalletKindTopup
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
	s.audit.Record(actor, &orgID, "admin.org_balance_adjust", "organization", itoa(orgID), map[string]any{
		"amount_micros": amountMicros, "balance_micros": balance,
	}, meta)
	if s.alerts != nil {
		s.alerts.EvaluateOrg(orgID)
	}
	return balance, nil
}

func validateAdjustment(amount int64) error {
	if amount == 0 || amount == math.MinInt64 || amount > maxWalletAmountMicros || amount < -maxWalletAmountMicros {
		return NewFieldError(400, "invalid_amount", "Amount must be between -1000000 and 1000000 CNY", map[string]string{"amount": "Enter a non-zero amount"})
	}
	return nil
}

func truncateNote(note string) string {
	note = strings.TrimSpace(note)
	runes := []rune(note)
	if len(runes) > 200 {
		return string(runes[:200])
	}
	return note
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
