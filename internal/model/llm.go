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

	// Model routing strategies decide which channel serves a model when
	// several active channels provide it. A model with an enabled policy uses
	// that strategy and its selected channels; every other model uses auto
	// across all of its active channels.
	ModelRoutingAuto       = "auto"
	ModelRoutingPriority   = "priority"
	ModelRoutingRoundRobin = "round_robin"
	ModelRoutingWeight     = "weight"
	ModelRoutingCost       = "cost"
	ModelRoutingStability  = "stability"
)

// IsModelRoutingStrategy reports whether a strategy is supported. The empty
// string is not accepted here; callers normalize it to the default first.
func IsModelRoutingStrategy(strategy string) bool {
	switch strategy {
	case ModelRoutingAuto, ModelRoutingPriority, ModelRoutingRoundRobin,
		ModelRoutingWeight, ModelRoutingCost, ModelRoutingStability:
		return true
	default:
		return false
	}
}

// Smart route strategies decide how a route orders its target models. Priority
// tries targets in configured order, round robin rotates through that order,
// weight draws the first target by weight, cost prefers the cheapest model and
// stability prefers the model with the best recent health results. Every
// strategy falls back to the next target after a retryable failure.
const (
	SmartRouteStrategyPriority   = "priority"
	SmartRouteStrategyRoundRobin = "round_robin"
	SmartRouteStrategyWeight     = "weight"
	SmartRouteStrategyCost       = "cost"
	SmartRouteStrategyStability  = "stability"
	// SmartRouteStrategyWeighted is the legacy name of the weight strategy.
	SmartRouteStrategyWeighted = "weighted"
)

// IsSmartRouteStrategy reports whether a route strategy is supported. The
// legacy weighted key is accepted so existing rows keep working.
func IsSmartRouteStrategy(strategy string) bool {
	switch strategy {
	case SmartRouteStrategyPriority, SmartRouteStrategyRoundRobin,
		SmartRouteStrategyWeight, SmartRouteStrategyCost,
		SmartRouteStrategyStability, SmartRouteStrategyWeighted:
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

// Channel providers identify the upstream vendor. The provider selects the
// request protocol used by the relay: Anthropic channels accept POST
// /v1/messages with an x-api-key header, Gemini channels accept
// generateContent with an x-goog-api-key header, and every other provider
// exposes the OpenAI-compatible POST /chat/completions API with a bearer key.
// Vendors with a proprietary request shape or credential exchange (Azure,
// AWS Bedrock, Vertex AI, Baidu, Xunfei, Cohere and similar) are deliberately
// absent because a channel stores only one API key and one base URL.
const (
	ChannelProviderOpenAI      = "openai"
	ChannelProviderAnthropic   = "anthropic"
	ChannelProviderGemini      = "gemini"
	ChannelProviderDeepSeek    = "deepseek"
	ChannelProviderMoonshot    = "moonshot"
	ChannelProviderZhipu       = "zhipu"
	ChannelProviderAli         = "ali"
	ChannelProviderTencent     = "tencent"
	ChannelProviderVolcEngine  = "volcengine"
	ChannelProviderSiliconFlow = "siliconflow"
	ChannelProviderAI360       = "ai360"
	ChannelProviderLingYiWanWu = "lingyiwanwu"
	ChannelProviderMistral     = "mistral"
	ChannelProviderPerplexity  = "perplexity"
	ChannelProviderXAI         = "xai"
	ChannelProviderOpenRouter  = "openrouter"
	ChannelProviderOllama      = "ollama"
	ChannelProviderVLLM        = "vllm"
	ChannelProviderSGLang      = "sglang"
	ChannelProviderXinference  = "xinference"
	ChannelProviderSubmodel    = "submodel"
	ChannelProviderNewAPI      = "newapi"
	ChannelProviderSub2API     = "sub2api"
)

// ChannelProviderProtocol returns the relay protocol for a provider. Unknown
// values fall back to the OpenAI protocol so rows written before a provider
// was renamed keep working.
func ChannelProviderProtocol(provider string) string {
	switch provider {
	case ChannelProviderAnthropic:
		return ChannelProviderAnthropic
	case ChannelProviderGemini:
		return ChannelProviderGemini
	default:
		return ChannelProviderOpenAI
	}
}

// IsSupportedChannelProvider reports whether a provider can be configured on a
// channel.
func IsSupportedChannelProvider(provider string) bool {
	switch provider {
	case ChannelProviderOpenAI, ChannelProviderAnthropic, ChannelProviderGemini,
		ChannelProviderDeepSeek, ChannelProviderMoonshot, ChannelProviderZhipu,
		ChannelProviderAli, ChannelProviderTencent, ChannelProviderVolcEngine,
		ChannelProviderSiliconFlow, ChannelProviderAI360,
		ChannelProviderLingYiWanWu, ChannelProviderMistral,
		ChannelProviderPerplexity, ChannelProviderXAI, ChannelProviderOpenRouter,
		ChannelProviderOllama, ChannelProviderVLLM, ChannelProviderSGLang,
		ChannelProviderXinference, ChannelProviderSubmodel,
		ChannelProviderNewAPI, ChannelProviderSub2API:
		return true
	default:
		return false
	}
}

// BillingMode selects what a model charges for. Token billing uses
// InputPrice/OutputPrice per million tokens; image billing charges UnitPrice
// per generated image; duration billing charges UnitPrice per second of audio
// or video.
const (
	BillingModeToken    = "token"
	BillingModeImage    = "image"
	BillingModeDuration = "duration"
)

// Channel is an upstream endpoint speaking the OpenAI, Anthropic or Gemini
// chat protocol (see Channel.Provider). Platform channels have OrganizationID
// 0; organization channels are only usable inside that organization; personal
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
	// ProbeEnabled excludes a channel from health measurement.
	ProbeEnabled bool `json:"probe_enabled" gorm:"not null;default:true"`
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
	// RPM and TPM are the model's default upstream request and token limits.
	// A channel-model link may override them; zero means no model-specific
	// provider limit.
	RPM int `json:"rpm" gorm:"not null;default:0"`
	TPM int `json:"tpm" gorm:"not null;default:0"`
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
// when several active channels can serve the same model. Priority and Weight
// belong to the model-channel relation, so the same channel can be primary for
// one model and backup for another.
//
// UpstreamModel, RPM, TPM and ContextLength are optional overrides for this
// link. Empty strings and zero values inherit the catalog model's own setting,
// which is what an upstream account usually shares across several channels.
type ChannelModel struct {
	ID            int64   `json:"id" gorm:"primaryKey;autoIncrement"`
	ChannelID     int64   `json:"channel_id" gorm:"not null;index;uniqueIndex:idx_channel_model,priority:1"`
	ModelID       int64   `json:"model_id" gorm:"not null;index;uniqueIndex:idx_channel_model,priority:2"`
	Ratio         float64 `json:"ratio" gorm:"not null;default:1"`
	Priority      int     `json:"priority" gorm:"not null;default:0"`
	Weight        int     `json:"weight" gorm:"not null;default:100"`
	UpstreamModel string  `json:"upstream_model" gorm:"size:128;not null;default:''"`
	RPM           int     `json:"rpm" gorm:"not null;default:0"`
	TPM           int     `json:"tpm" gorm:"not null;default:0"`
	ContextLength int     `json:"context_length" gorm:"not null;default:0"`
	// Scheduled marks whether the link may serve this model when the gateway
	// picks a channel. Links keep their priority and weight when scheduled is
	// cleared so re-enabling restores the previous configuration.
	Scheduled bool      `json:"scheduled" gorm:"not null;default:true"`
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

// ModelRoutingPolicy overrides the automatic channel selection for one model.
// Only models with an explicit policy get a row; a missing, disabled or
// automatic row means auto applies across all active channels.
type ModelRoutingPolicy struct {
	ID       int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	ModelID  int64  `json:"model_id" gorm:"not null;uniqueIndex"`
	Strategy string `json:"strategy" gorm:"size:16;not null;default:'auto'"`
	// Enabled keeps the saved strategy and channel selection without applying
	// them. A disabled policy behaves like a missing one.
	Enabled   bool      `json:"enabled" gorm:"not null;default:true"`
	CreatedBy int64     `json:"created_by" gorm:"not null;default:0"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (ModelRoutingPolicy) TableName() string {
	return "model_routing_policies"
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
	UnitID int64 `json:"unit_id" gorm:"not null;default:0;index"`
	// UnitCode snapshots the creator's hierarchical department code so usage
	// can be grouped by any department prefix without joining the unit table.
	UnitCode  string `json:"unit_code" gorm:"size:16;not null;default:'';index"`
	UserID    int64  `json:"user_id" gorm:"not null;index"`
	Name      string `json:"name" gorm:"size:64;not null"`
	KeyHash   string `json:"-" gorm:"size:64;not null;uniqueIndex"`
	KeyPrefix string `json:"key_prefix" gorm:"size:16;not null"`
	Free      bool   `json:"free" gorm:"not null"`
	// BillingUserID selects the organization member whose quota pays for
	// calls made with an organization token. Zero falls back to the creator.
	BillingUserID int64 `json:"billing_user_id" gorm:"not null;default:0"`
	// Trial is retained only so existing databases keep their column. Trial
	// limits now come from the operations settings, so no token carries it.
	Trial          bool       `json:"-" gorm:"not null;default:false"`
	AllowedModels  string     `json:"allowed_models" gorm:"size:2000"`
	Status         string     `json:"status" gorm:"size:16;not null"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	DailyUsedDate  string     `json:"daily_used_date" gorm:"size:10"`
	DailyUsedCount int        `json:"daily_used_count" gorm:"not null;default:0"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (APIToken) TableName() string {
	return "api_tokens"
}

// TokenTraffic holds the rate limits that traffic control applies to one API
// key. Limits live outside api_tokens so key management never stores or edits
// them; every workspace configures them from its traffic-control page. A
// missing row means the key inherits the limit of its member or personal
// account.
type TokenTraffic struct {
	TokenID    int64     `json:"token_id" gorm:"primaryKey;autoIncrement:false"`
	RPM        int       `json:"rpm" gorm:"not null;default:0"`
	TPM        int       `json:"tpm" gorm:"not null;default:0"`
	DailyLimit int       `json:"daily_limit" gorm:"not null;default:0"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (TokenTraffic) TableName() string {
	return "token_traffic"
}
