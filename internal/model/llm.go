package model

import "time"

const (
	ResourceScopePlatform = "platform"
	ResourceScopeOrg      = "org"
	ResourceScopeUser     = "user"

	ResourceStatusActive   = "active"
	ResourceStatusDisabled = "disabled"

	TokenScopePlatform = "platform"
	TokenScopeOrg      = "org"
	TokenScopeUser     = "user"

	TokenStatusActive   = "active"
	TokenStatusDisabled = "disabled"
	TokenStatusRevoked  = "revoked"

	// Routing strategies decide which channel serves a model when several
	// active channels provide it.
	TokenRoutingPriority   = "priority"
	TokenRoutingPrice      = "price"
	TokenRoutingLatency    = "latency"
	TokenRoutingStability  = "stability"
	TokenRoutingThroughput = "throughput"
	TokenRoutingAuto       = "auto"
	TokenRoutingRoundRobin = "round_robin"
)

// IsTokenRoutingStrategy reports whether a strategy is supported. The empty
// string is not accepted here; callers normalize it to the default first.
func IsTokenRoutingStrategy(strategy string) bool {
	switch strategy {
	case TokenRoutingPriority, TokenRoutingPrice, TokenRoutingLatency,
		TokenRoutingStability, TokenRoutingThroughput, TokenRoutingAuto,
		TokenRoutingRoundRobin:
		return true
	default:
		return false
	}
}

// Smart route strategies decide how a route orders its target models. Priority
// tries targets in configured order and falls back after a retryable failure.
// Weighted picks the first target by weight, then falls back in priority order.
const (
	SmartRouteStrategyPriority = "priority"
	SmartRouteStrategyWeighted = "weighted"
)

// IsSmartRouteStrategy reports whether a route strategy is supported.
func IsSmartRouteStrategy(strategy string) bool {
	switch strategy {
	case SmartRouteStrategyPriority, SmartRouteStrategyWeighted:
		return true
	default:
		return false
	}
}

const (
	ModelTypeText  = 1
	ModelTypeAudio = 2
	ModelTypeImage = 3
	ModelTypeVideo = 4
	ModelTypeOther = 5
)

// Channel providers select the upstream protocol. OpenAI-compatible channels
// accept POST /chat/completions with a bearer key; Anthropic-compatible
// channels accept POST /v1/messages with an x-api-key header;
// Gemini-compatible channels accept generateContent with an x-goog-api-key
// header.
const (
	ChannelProviderOpenAI    = "openai"
	ChannelProviderAnthropic = "anthropic"
	ChannelProviderGemini    = "gemini"
)

// BillingMode selects what a model charges for. Token billing uses
// InputPrice/OutputPrice per million tokens; image billing charges UnitPrice
// per generated image; duration billing charges UnitPrice per second of audio
// or video.
const (
	BillingModeToken    = "token"
	BillingModeImage    = "image"
	BillingModeDuration = "duration"
)

// Channel is an upstream endpoint speaking either the OpenAI or the Anthropic
// protocol (see Channel.Provider). Platform channels have OrganizationID 0;
// organization channels are only usable inside that organization; personal
// channels are only usable by their owner.
type Channel struct {
	ID              int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	Scope           string `json:"scope" gorm:"size:16;not null;uniqueIndex:idx_channel_scope_owner_name,priority:1"`
	OwnerUserID     int64  `json:"owner_user_id" gorm:"not null;default:0;index;uniqueIndex:idx_channel_scope_owner_name,priority:2"`
	OrganizationID  int64  `json:"organization_id" gorm:"not null;default:0;uniqueIndex:idx_channel_scope_owner_name,priority:3"`
	Name            string `json:"name" gorm:"size:64;not null"`
	NameKey         string `json:"-" gorm:"size:64;not null;uniqueIndex:idx_channel_scope_owner_name,priority:4"`
	DisplayName     string `json:"display_name" gorm:"size:64;not null;default:''"`
	Description     string `json:"description" gorm:"size:256;not null;default:''"`
	Provider        string `json:"provider" gorm:"size:32;not null"`
	BaseURL         string `json:"base_url" gorm:"size:500;not null"`
	APIKeyEncrypted string `json:"-" gorm:"type:text;not null"`
	APIKeySuffix    string `json:"api_key_suffix" gorm:"size:8;not null"`
	Status          string `json:"status" gorm:"size:16;not null"`
	// Priority and Weight order channels that serve the same model. Higher
	// priority wins; among equal priorities the higher weight is preferred.
	Priority int `json:"priority" gorm:"not null;default:0"`
	Weight   int `json:"weight" gorm:"not null;default:0"`
	// ProbeEnabled excludes a channel from health measurement.
	ProbeEnabled bool `json:"probe_enabled" gorm:"not null;default:true"`
	// PurchaseDiscount is the multiplier paid to the upstream provider, for
	// example 0.9 when buying at a discount. SaleMultiplier scales the list
	// price toward customers, for example 1.2 for a markup. Both are pricing
	// metadata for administrators; billing still uses Model.InputPrice and
	// Model.OutputPrice.
	PurchaseDiscount float64 `json:"purchase_discount" gorm:"not null;default:1"`
	SaleMultiplier   float64 `json:"sale_multiplier" gorm:"not null;default:1"`
	// TrialEnabled and TrialRPM are legacy columns scheduled for removal.
	// Application code must never read or write them; they stay here only until
	// the database migration drops the NOT NULL columns.
	TrialEnabled bool      `json:"-" gorm:"not null"`
	TrialRPM     int       `json:"-" gorm:"not null"`
	CreatedBy    int64     `json:"created_by" gorm:"not null"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (Channel) TableName() string {
	return "channels"
}

func (c *Channel) Platform() bool {
	return c.Scope == ResourceScopePlatform
}

// Model is a catalog entry. A model is global to its scope and is served by
// one or more channels through ChannelModel links, so the same upstream model
// cannot be duplicated in the catalog.
type Model struct {
	ID             int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	Scope          string `json:"scope" gorm:"size:16;not null;index;uniqueIndex:idx_model_scope_name,priority:1"`
	OwnerUserID    int64  `json:"owner_user_id" gorm:"not null;default:0;index;uniqueIndex:idx_model_scope_name,priority:2"`
	OrganizationID int64  `json:"organization_id" gorm:"not null;default:0;index;uniqueIndex:idx_model_scope_name,priority:3"`
	Name           string `json:"name" gorm:"size:128;not null"`
	NameKey        string `json:"-" gorm:"size:128;not null;uniqueIndex:idx_model_scope_name,priority:4"`
	// Type follows the model family: 1 text, 2 audio, 3 image, 4 video,
	// 5 other. Only text models take part in chat health probes.
	Type int `json:"type" gorm:"not null;default:1"`
	// SeriesID links a model to a display series such as "DeepSeek". Zero means
	// ungrouped; deleting a series detaches its models instead of removing them.
	SeriesID    int64   `json:"series_id" gorm:"not null;default:0;index"`
	Labels      string  `json:"labels" gorm:"size:256;not null;default:''"`
	DisplayName string  `json:"display_name" gorm:"size:64;not null"`
	Description string  `json:"description" gorm:"size:500"`
	InputPrice  float64 `json:"input_price" gorm:"not null;default:0"`
	OutputPrice float64 `json:"output_price" gorm:"not null;default:0"`
	// BillingMode decides which usage quantity is charged: tokens for text,
	// images for image generation, seconds for audio and video. UnitPrice is
	// the price of one image or one second and is ignored for token billing.
	BillingMode   string  `json:"billing_mode" gorm:"size:16;not null;default:'token'"`
	UnitPrice     float64 `json:"unit_price" gorm:"not null;default:0"`
	Currency      string  `json:"currency" gorm:"size:8;not null"`
	ContextLength int     `json:"context_length" gorm:"not null;default:0"`
	MaxOutput     int     `json:"max_output" gorm:"not null;default:0"`
	// Visibility is retained only so existing databases keep the column.
	// Catalog access is now decided by scope alone.
	Visibility string `json:"-" gorm:"size:16;not null"`
	Status     string `json:"status" gorm:"size:16;not null"`
	// TrialEnabled is a legacy column scheduled for removal. Application code
	// must never read or write it; it stays here only until the database
	// migration drops the NOT NULL column.
	TrialEnabled bool      `json:"-" gorm:"not null"`
	CreatedBy    int64     `json:"created_by" gorm:"not null"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (Model) TableName() string {
	return "models"
}

// ChannelModel links a catalog model to an upstream channel. Ratio is the
// channel-specific cost multiplier for this model: a lower ratio is preferred
// when several active channels can serve the same model.
type ChannelModel struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	ChannelID int64     `json:"channel_id" gorm:"not null;index;uniqueIndex:idx_channel_model,priority:1"`
	ModelID   int64     `json:"model_id" gorm:"not null;index;uniqueIndex:idx_channel_model,priority:2"`
	Ratio     float64   `json:"ratio" gorm:"not null;default:1"`
	Status    string    `json:"status" gorm:"size:16;not null"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (ChannelModel) TableName() string {
	return "channel_models"
}

// SmartRoute is an administrator-defined model alias. Gateway clients request
// it by name like a model, and the gateway expands it into an ordered list of
// concrete target models. A route is platform-wide and carries its own target
// order, so callers never choose the fallback policy.
type SmartRoute struct {
	ID          int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	Name        string    `json:"name" gorm:"size:64;not null"`
	NameKey     string    `json:"-" gorm:"size:64;not null;uniqueIndex"`
	DisplayName string    `json:"display_name" gorm:"size:64;not null;default:''"`
	Description string    `json:"description" gorm:"size:255;not null;default:''"`
	Strategy    string    `json:"strategy" gorm:"size:16;not null;default:'priority'"`
	Status      string    `json:"status" gorm:"size:16;not null"`
	CreatedBy   int64     `json:"created_by" gorm:"not null;default:0"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (SmartRoute) TableName() string {
	return "smart_routes"
}

// SmartRouteTarget is one model in a smart route. Lower Priority is tried
// first; Weight only affects the first pick for a weighted route. A target
// must reference an active text catalog model.
type SmartRouteTarget struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	RouteID   int64     `json:"route_id" gorm:"not null;index;uniqueIndex:idx_smart_route_target,priority:1"`
	ModelID   int64     `json:"model_id" gorm:"not null;index;uniqueIndex:idx_smart_route_target,priority:2"`
	Priority  int       `json:"priority" gorm:"not null;default:0"`
	Weight    int       `json:"weight" gorm:"not null;default:100"`
	Status    string    `json:"status" gorm:"size:16;not null"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (SmartRouteTarget) TableName() string {
	return "smart_route_targets"
}

// APIToken is a hashed credential for the OpenAI-compatible endpoint. Only
// the hash and a short prefix are stored.
type APIToken struct {
	ID             int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	Scope          string `json:"scope" gorm:"size:16;not null"`
	OrganizationID int64  `json:"organization_id" gorm:"not null;default:0;index"`
	// UnitID records the creator's department in the organization. It is zero
	// for personal and platform tokens and is kept even if the membership later
	// moves, so usage can always be traced back to the department that created
	// the token.
	UnitID     int64  `json:"unit_id" gorm:"not null;default:0;index"`
	UserID     int64  `json:"user_id" gorm:"not null;index"`
	Name       string `json:"name" gorm:"size:64;not null"`
	KeyHash    string `json:"-" gorm:"size:64;not null;uniqueIndex"`
	KeyPrefix  string `json:"key_prefix" gorm:"size:16;not null"`
	RPM        int    `json:"rpm" gorm:"not null;default:0"`
	DailyLimit int    `json:"daily_limit" gorm:"not null;default:0"`
	Free       bool   `json:"free" gorm:"not null"`
	// BillingUserID selects the organization member whose quota pays for
	// calls made with an organization token. Zero falls back to the creator.
	BillingUserID int64 `json:"billing_user_id" gorm:"not null;default:0"`
	// Trial is retained only so existing databases keep their column. Trial
	// limits now come from the operations settings, so no token carries it.
	Trial         bool   `json:"-" gorm:"not null;default:false"`
	AllowedModels string `json:"allowed_models" gorm:"size:2000"`
	// RoutingStrategy picks the channel when several serve the model. Price
	// compares channel purchase prices, latency favors the fastest recent
	// response, stability favors the highest success rate, throughput favors the
	// most tokens per second, auto balances load and response time, and
	// round_robin picks a random active channel. Priority is the legacy default.
	RoutingStrategy string     `json:"routing_strategy" gorm:"size:16;not null;default:'priority'"`
	Status          string     `json:"status" gorm:"size:16;not null"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	DailyUsedDate   string     `json:"daily_used_date" gorm:"size:10"`
	DailyUsedCount  int        `json:"daily_used_count" gorm:"not null;default:0"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (APIToken) TableName() string {
	return "api_tokens"
}
