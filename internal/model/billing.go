package model

import "time"

const (
	WalletOwnerUser = "user"
	WalletOwnerOrg  = "org"

	WalletKindTopup      = "topup"
	WalletKindAdjustment = "adjustment"
	WalletKindAllocation = "allocation"
	WalletKindReclaim    = "reclaim"

	AllocationStatusActive    = "active"
	AllocationStatusReclaimed = "reclaimed"
)

// QuotaAllocation reserves part of an organization's paid balance for a
// department or a single member. UsedMicros is consumed before the
// organization balance.
type QuotaAllocation struct {
	ID             int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	OrganizationID int64     `json:"organization_id" gorm:"not null;index"`
	UnitID         *int64    `json:"unit_id,omitempty" gorm:"index"`
	UserID         *int64    `json:"user_id,omitempty" gorm:"index"`
	AmountMicros   int64     `json:"amount_micros" gorm:"not null;default:0"`
	UsedMicros     int64     `json:"used_micros" gorm:"not null;default:0"`
	Status         string    `json:"status" gorm:"size:16;not null;default:'active';index"`
	Note           string    `json:"note" gorm:"size:200"`
	CreatedBy      int64     `json:"created_by" gorm:"not null"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (QuotaAllocation) TableName() string {
	return "quota_allocations"
}

func (a *QuotaAllocation) RemainingMicros() int64 {
	remaining := a.AmountMicros - a.UsedMicros
	if remaining < 0 {
		return 0
	}
	return remaining
}

// UsageLog records one proxied call. CostMicros is the price of the call;
// ChargedMicros is what could actually be debited without going negative.
// ChannelID, LatencyMillis, Status and ErrorCode describe how the call was
// routed and how long it took, including failed attempts that were never
// billed (zero usage and zero cost).
//
// The log intentionally duplicates display names (user, tenant, department,
// token, model, channel) so an entry stays readable after those records are
// renamed, moved or deleted. API keys themselves are never stored; TokenPrefix
// keeps only the non-secret prefix shown in the console.
type UsageLog struct {
	ID int64 `json:"id" gorm:"primaryKey;autoIncrement"`
	// RequestID is the gateway-generated identifier returned in the
	// X-Request-Id response header. It ties one usage row to its optional
	// stored input/output payload.
	RequestID string `json:"request_id" gorm:"size:64;not null;default:'';index"`
	// UpstreamRequestID is the provider's own request id when it returned one.
	UpstreamRequestID string `json:"upstream_request_id" gorm:"size:128;not null;default:''"`
	// UserID is the account that paid for the call. CallerUserID is the owner
	// of the API key; they differ when an organization token bills another
	// member.
	UserID         int64 `json:"user_id" gorm:"not null;default:0;index"`
	CallerUserID   int64 `json:"caller_user_id" gorm:"not null;default:0;index"`
	OrganizationID int64 `json:"organization_id" gorm:"not null;default:0;index"`
	// Names are snapshots taken at call time.
	OrganizationName  string `json:"organization_name" gorm:"size:128;not null;default:''"`
	CallerUsername    string `json:"caller_username" gorm:"size:64;not null;default:''"`
	CallerUserDisplay string `json:"caller_user_display" gorm:"size:64;not null;default:''"`
	UnitID            int64  `json:"unit_id" gorm:"not null;default:0;index"`
	UnitCode          string `json:"unit_code" gorm:"size:16;not null;default:''"`
	UnitName          string `json:"unit_name" gorm:"size:64;not null;default:''"`
	TokenID           int64  `json:"token_id" gorm:"not null;default:0;index"`
	TokenName         string `json:"token_name" gorm:"size:64;not null;default:''"`
	TokenPrefix       string `json:"token_prefix" gorm:"size:16;not null;default:''"`
	ModelID           int64  `json:"model_id" gorm:"not null;default:0;index"`
	ModelName         string `json:"model_name" gorm:"size:128;not null"`
	ModelDisplayName  string `json:"model_display_name" gorm:"size:64;not null;default:''"`
	// RequestedModel keeps the smart route alias the caller asked for when the
	// actual serving model was chosen by the gateway. It is empty for a direct
	// model call.
	RequestedModel string `json:"requested_model" gorm:"size:128;not null;default:''"`
	// RoutingAttempts counts the candidate models the gateway tried. It is at
	// least one and greater than one when a smart route fell back.
	RoutingAttempts  int    `json:"routing_attempts" gorm:"not null;default:1"`
	ChannelID        int64  `json:"channel_id" gorm:"not null;default:0;index"`
	ChannelName      string `json:"channel_name" gorm:"size:64;not null;default:''"`
	ChannelProvider  string `json:"channel_provider" gorm:"size:32;not null;default:''"`
	PromptTokens     int    `json:"prompt_tokens" gorm:"not null;default:0"`
	CompletionTokens int    `json:"completion_tokens" gorm:"not null;default:0"`
	// ImageCount and DurationMillis record non-token usage so per-image and
	// per-second models can be audited and billed correctly.
	ImageCount     int   `json:"image_count" gorm:"not null;default:0"`
	DurationMillis int64 `json:"duration_millis" gorm:"not null;default:0"`
	// LatencyMillis is the wall-clock time of the upstream call.
	LatencyMillis int64  `json:"latency_millis" gorm:"not null;default:0"`
	CostMicros    int64  `json:"cost_micros" gorm:"not null;default:0"`
	ChargedMicros int64  `json:"charged_micros" gorm:"not null;default:0"`
	BillingSource string `json:"billing_source" gorm:"size:48;not null"`
	// HTTPStatus is the status returned to the caller and UpstreamStatus is the
	// raw status from the model provider when it answered with a non-2xx code.
	// Both stay zero for logs written before statuses were recorded.
	Status         string `json:"status" gorm:"size:16;not null;default:'success';index"`
	ErrorCode      string `json:"error_code" gorm:"size:64;not null;default:''"`
	HTTPStatus     int    `json:"http_status" gorm:"not null;default:0"`
	UpstreamStatus int    `json:"upstream_status" gorm:"not null;default:0"`
	// IsStream and the client metadata complete the audit trail.
	IsStream  bool      `json:"is_stream" gorm:"not null;default:false"`
	ClientIP  string    `json:"client_ip" gorm:"size:64;not null;default:''"`
	UserAgent string    `json:"user_agent" gorm:"size:255;not null;default:''"`
	CreatedAt time.Time `json:"created_at" gorm:"index"`
}

func (UsageLog) TableName() string {
	return "usage_logs"
}

// UsagePayload stores the request and response bodies of one API-key call.
// Rows are written only while the administrator enables request content
// storage, and are keyed by the gateway request id rather than by the usage log
// so they can be retained independently. Bodies are bounded and flagged when
// truncated; API credentials are never part of the stored input.
type UsagePayload struct {
	RequestID string `json:"request_id" gorm:"primaryKey;size:64"`
	Input     string `json:"input" gorm:"type:text;not null;default:''"`
	Output    string `json:"output" gorm:"type:text;not null;default:''"`
	// InputBytes and OutputBytes are the original sizes before truncation.
	InputBytes      int       `json:"input_bytes" gorm:"not null;default:0"`
	OutputBytes     int       `json:"output_bytes" gorm:"not null;default:0"`
	InputTruncated  bool      `json:"input_truncated" gorm:"not null;default:false"`
	OutputTruncated bool      `json:"output_truncated" gorm:"not null;default:false"`
	Stream          bool      `json:"stream" gorm:"not null;default:false"`
	CreatedAt       time.Time `json:"created_at" gorm:"index"`
}

func (UsagePayload) TableName() string {
	return "usage_payloads"
}

// WalletTransaction is the audit trail for paid credits and quota moves.
type WalletTransaction struct {
	ID                 int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	OwnerType          string `json:"owner_type" gorm:"size:16;not null;index:idx_wallet_transaction_owner,priority:1"`
	OwnerID            int64  `json:"owner_id" gorm:"not null;index:idx_wallet_transaction_owner,priority:2"`
	AmountMicros       int64  `json:"amount_micros" gorm:"not null"`
	BalanceAfterMicros int64  `json:"balance_after_micros" gorm:"not null"`
	Kind               string `json:"kind" gorm:"size:24;not null"`
	Note               string `json:"note" gorm:"size:200"`
	// VoucherMIME and VoucherData keep the optional payment proof uploaded with
	// a recharge. The bytes are never serialized in list responses; staff fetch
	// them through an authenticated endpoint.
	VoucherMIME string    `json:"-" gorm:"size:64"`
	VoucherName string    `json:"voucher_name,omitempty" gorm:"size:120"`
	VoucherData []byte    `json:"-" gorm:"type:bytea"`
	HasVoucher  bool      `json:"has_voucher" gorm:"-"`
	CreatedBy   int64     `json:"created_by" gorm:"not null"`
	CreatedAt   time.Time `json:"created_at" gorm:"index"`
}

func (WalletTransaction) TableName() string {
	return "wallet_transactions"
}
