package service

import (
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
)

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
	ErrInsufficientFunds  = NewError(400, "insufficient_balance", "The balance is too low for this operation")
	ErrInvalidAmount      = NewError(400, "invalid_amount", "Amount must be greater than zero")
	ErrInvalidBillingUser = NewError(400, "invalid_billing_user", "The selected member is not active in this organization")
	ErrInvalidFreeToken   = NewError(400, "invalid_free_token", "Only platform tokens can be marked free")
)

type ChannelView struct {
	ID             int64              `json:"id"`
	Scope          string             `json:"scope"`
	OwnerUserID    int64              `json:"owner_user_id"`
	OrganizationID int64              `json:"organization_id"`
	Name           string             `json:"name"`
	DisplayName    string             `json:"display_name"`
	Description    string             `json:"description"`
	Provider       string             `json:"provider"`
	BaseURL        string             `json:"base_url"`
	APIKeySuffix   string             `json:"api_key_suffix"`
	Status         string             `json:"status"`
	ProbeEnabled   bool               `json:"probe_enabled"`
	ModelCount     int64              `json:"model_count"`
	Models         []ChannelModelView `json:"models"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// ChannelModelView describes one catalog model served by a channel. Channel
// configuration owns this relation; the model form never selects channels.
// The override fields are empty or zero when the link inherits the catalog
// model's own value; the effective fields show the value the gateway uses.
type ChannelModelView struct {
	ModelID                int64  `json:"model_id"`
	Name                   string `json:"name"`
	DisplayName            string `json:"display_name"`
	Type                   int    `json:"type"`
	UpstreamModel          string `json:"upstream_model"`
	RPM                    int    `json:"rpm"`
	TPM                    int    `json:"tpm"`
	ContextLength          int    `json:"context_length"`
	EffectiveUpstreamModel string `json:"effective_upstream_model"`
	EffectiveRPM           int    `json:"effective_rpm"`
	EffectiveTPM           int    `json:"effective_tpm"`
	EffectiveContextLength int    `json:"effective_context_length"`
}

// ModelChannelView describes one channel that serves a catalog model. The
// priority and weight belong to the model-channel relation and drive the
// channel order for that model.
type ModelChannelView struct {
	ChannelID          int64   `json:"channel_id"`
	ChannelName        string  `json:"channel_name"`
	ChannelDisplayName string  `json:"channel_display_name"`
	Ratio              float64 `json:"ratio"`
	Status             string  `json:"status"`
	Priority           int     `json:"priority"`
	Weight             int     `json:"weight"`
}

type ModelView struct {
	ID             int64              `json:"id"`
	Scope          string             `json:"scope"`
	OwnerUserID    int64              `json:"owner_user_id"`
	OrganizationID int64              `json:"organization_id"`
	Type           int                `json:"type"`
	SeriesID       int64              `json:"series_id"`
	SeriesName     string             `json:"series_name"`
	Labels         string             `json:"labels"`
	Name           string             `json:"name"`
	DisplayName    string             `json:"display_name"`
	Description    string             `json:"description"`
	InputPrice     float64            `json:"input_price"`
	OutputPrice    float64            `json:"output_price"`
	BillingMode    string             `json:"billing_mode"`
	UnitPrice      float64            `json:"unit_price"`
	Currency       string             `json:"currency"`
	ContextLength  int                `json:"context_length"`
	MaxOutput      int                `json:"max_output"`
	RPM            int                `json:"rpm"`
	TPM            int                `json:"tpm"`
	Status         string             `json:"status"`
	Channels       []ModelChannelView `json:"channels"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// SmartRouteTargetView is one configured model in a smart route.
type SmartRouteTargetView struct {
	ModelID     int64  `json:"model_id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Type        int    `json:"type"`
	Status      string `json:"status"`
	Priority    int    `json:"priority"`
	Weight      int    `json:"weight"`
}

// SmartRouteView is the administrator view of a smart route.
type SmartRouteView struct {
	ID          int64                  `json:"id"`
	Name        string                 `json:"name"`
	DisplayName string                 `json:"display_name"`
	Description string                 `json:"description"`
	Strategy    string                 `json:"strategy"`
	Status      string                 `json:"status"`
	Targets     []SmartRouteTargetView `json:"targets"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

// CatalogRouteView exposes an active smart route to callers and to the API-key
// model selector. It lists target display names only, never internal pricing.
type CatalogRouteView struct {
	ID          int64                    `json:"id"`
	Name        string                   `json:"name"`
	DisplayName string                   `json:"display_name"`
	Description string                   `json:"description"`
	Strategy    string                   `json:"strategy"`
	Targets     []CatalogRouteTargetView `json:"targets"`
}

type CatalogRouteTargetView struct {
	ModelID     int64  `json:"model_id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// CatalogModelView is a model exposed on the public plaza or in the console.
// Series, RPM and TPM are display metadata that let the plaza group and sort
// models; they carry no routing or billing meaning on their own.
type CatalogModelView struct {
	ID               int64   `json:"id"`
	Scope            string  `json:"scope"`
	Name             string  `json:"name"`
	DisplayName      string  `json:"display_name"`
	Description      string  `json:"description"`
	Type             int     `json:"type"`
	SeriesID         int64   `json:"series_id"`
	SeriesName       string  `json:"series_name"`
	Labels           string  `json:"labels"`
	Provider         string  `json:"provider"`
	InputPrice       float64 `json:"input_price"`
	OutputPrice      float64 `json:"output_price"`
	BillingMode      string  `json:"billing_mode"`
	UnitPrice        float64 `json:"unit_price"`
	Currency         string  `json:"currency"`
	ContextLength    int     `json:"context_length"`
	MaxOutput        int     `json:"max_output"`
	RPM              int     `json:"rpm"`
	TPM              int     `json:"tpm"`
	ChannelCount     int     `json:"channel_count"`
	OrganizationID   int64   `json:"organization_id"`
	OrganizationName string  `json:"organization_name,omitempty"`
}

type TokenView struct {
	ID              int64      `json:"id"`
	Scope           string     `json:"scope"`
	OrganizationID  int64      `json:"organization_id"`
	UnitID          int64      `json:"unit_id"`
	UnitCode        string     `json:"unit_code,omitempty"`
	UnitName        string     `json:"unit_name,omitempty"`
	UserID          int64      `json:"user_id"`
	UserName        string     `json:"user_name,omitempty"`
	UserDisplayName string     `json:"user_display_name,omitempty"`
	BillingUserID   int64      `json:"billing_user_id"`
	Name            string     `json:"name"`
	KeyPrefix       string     `json:"key_prefix"`
	RPM             int        `json:"rpm"`
	TPM             int        `json:"tpm"`
	EffectiveRPM    int        `json:"effective_rpm"`
	EffectiveTPM    int        `json:"effective_tpm"`
	DailyLimit      int        `json:"daily_limit"`
	Free            bool       `json:"free"`
	AllowedModels   []string   `json:"allowed_models"`
	Status          string     `json:"status"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	DailyUsedCount  int        `json:"daily_used_count"`
	CreatedAt       time.Time  `json:"created_at"`
}

type TokenCreatedView struct {
	Token TokenView `json:"token"`
	Key   string    `json:"key"`
}

// ChannelInput describes one upstream channel. Models selects the catalog
// models it serves; ModelLinks is the same selection with per-link overrides.
type ChannelInput struct {
	Name         string
	DisplayName  string
	Description  string
	Provider     string
	BaseURL      string
	APIKey       string
	Status       string
	ProbeEnabled *bool
	// Models are model IDs with no overrides. A nil slice leaves the existing
	// links unchanged on update; an empty slice clears them. When ModelLinks is
	// non-nil it takes precedence.
	Models []int64
	// ModelLinks configures each linked model. A nil slice follows Models;
	// on update an empty slice clears every link.
	ModelLinks []ChannelModelInput
}

// ChannelModelInput is one channel-model link. Empty or zero override fields
// inherit the catalog model's own value.
type ChannelModelInput struct {
	ModelID       int64
	UpstreamModel string
	RPM           int
	TPM           int
	ContextLength int
}

// ModelInput describes the model itself. Channels are configured on the
// channel side, so a model never carries channel or routing fields.
type ModelInput struct {
	Type          int
	SeriesID      int64
	Labels        string
	Name          string
	DisplayName   string
	Description   string
	InputPrice    float64
	OutputPrice   float64
	BillingMode   string
	UnitPrice     float64
	Currency      string
	ContextLength int
	MaxOutput     int
	// RPM and TPM are default upstream limits for this model. Channel links
	// may override them.
	RPM    int
	TPM    int
	Status string
}

// SmartRouteInput describes an administrator-managed model fallback route.
type SmartRouteInput struct {
	Name        string
	DisplayName string
	Description string
	Strategy    string
	Status      string
	Targets     []SmartRouteTargetInput
}

// SmartRouteTargetInput is one ordered model in a smart route.
type SmartRouteTargetInput struct {
	ModelID  int64
	Priority int
	Weight   int
}

type TokenInput struct {
	Name string
	// RPM and TPM are optional per-key limits. Zero inherits the limit of the
	// tenant member or personal account that pays for the key.
	RPM           int
	TPM           int
	DailyLimit    int
	Free          bool
	AllowedModels []string
	ExpiresDays   int
	// BillingUserID is optional. Organization tokens bill to this active member
	// when set; zero means the creator pays. The console leaves it at zero.
	BillingUserID int64
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatUsage struct {
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	TotalTokens      int   `json:"total_tokens"`
	ImageCount       int   `json:"image_count"`
	DurationMillis   int64 `json:"duration_millis"`
}

type ChatResult struct {
	Content string    `json:"content"`
	Model   string    `json:"model"`
	Usage   ChatUsage `json:"usage"`
	// Response is the full OpenAI-format completion returned to gateway
	// clients. It keeps message content, tool calls, reasoning and finish
	// reason exactly as the provider produced them.
	Response *dto.OpenAITextResponse `json:"-"`
	// UpstreamStatus is the HTTP status the provider returned for a successful
	// call, so the call log can show the exact status code.
	UpstreamStatus int `json:"-"`
	// UpstreamRequestID is the provider's request id when it sends one.
	UpstreamRequestID string `json:"-"`
}

type LLMService struct {
	db       *gorm.DB
	audit    *AuditService
	orgs     *OrgService
	settings *SettingsService
	alerts   *AlertService
	box      *security.SecretBox
	client   *http.Client
	// streamClient has no whole-request timeout: streaming responses may run
	// for minutes and are bounded per call by maxStreamDuration instead.
	streamClient *http.Client
	usdToCNY     float64
	// probeQueue wakes the health monitor when a model is created or changed.
	// It is only consumed after StartMonitor; tests never start the monitor.
	probeQueue chan int64
	monitoring atomic.Bool
	// inflight counts the calls currently running on each channel so the auto
	// routing strategy can prefer channels with spare capacity.
	inflight sync.Map
	// roundRobin stores the per-model rotation counter used by the round robin
	// routing strategy.
	roundRobin sync.Map
	// routeRoundRobin stores the per-route rotation counter used by the round
	// robin smart route strategy. It is separate from roundRobin so model and
	// route IDs never share a counter.
	routeRoundRobin sync.Map
}

func NewLLMService(db *gorm.DB, audit *AuditService, orgs *OrgService, settings *SettingsService, secret []byte, timeout time.Duration, usdToCNY float64) *LLMService {
	box, err := security.NewSecretBox(secret)
	if err != nil {
		// AES-GCM construction with a 32-byte key cannot fail in practice.
		log.Printf("channel credential encryption unavailable: %v", err)
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if usdToCNY <= 0 {
		usdToCNY = 7.2
	}
	return &LLMService{
		db:           db,
		audit:        audit,
		orgs:         orgs,
		settings:     settings,
		alerts:       NewAlertService(db),
		box:          box,
		client:       &http.Client{Timeout: timeout},
		streamClient: &http.Client{},
		usdToCNY:     usdToCNY,
		probeQueue:   make(chan int64, 128),
	}
}

// adminScope returns the platform resource space for administrators only.
// Channels and models are platform-wide and are configured exclusively by
// administrators.
func adminScope(actor *model.User) (string, int64, error) {
	if actor == nil || !actor.IsStaff() {
		return "", 0, ErrForbidden
	}
	return model.ResourceScopePlatform, 0, nil
}

// managementScope resolves the resource owner for management operations.
// orgID 0 means the platform scope and requires a platform administrator.
func (s *LLMService) managementScope(actor *model.User, orgID int64) (string, int64, error) {
	if orgID == 0 {
		if actor == nil || !actor.IsStaff() {
			return "", 0, ErrForbidden
		}
		return model.ResourceScopePlatform, 0, nil
	}
	if actor == nil {
		return "", 0, ErrForbidden
	}
	_, member, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return "", 0, err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return "", 0, ErrForbidden
	}
	return model.ResourceScopeOrg, orgID, nil
}

func (s *LLMService) orgPtr(scope string, orgID int64) *int64 {
	if scope != model.ResourceScopeOrg {
		return nil
	}
	return &orgID
}

// personalScope resolves the caller's own private resource space.
func personalScope(actor *model.User) (string, int64, error) {
	if actor == nil {
		return "", 0, ErrForbidden
	}
	if actor.IsStaff() {
		return "", 0, ErrAdminPersonal
	}
	return model.ResourceScopeUser, actor.ID, nil
}

// applyScope limits a query to one resource space. Personal resources are
// keyed by owner_user_id; platform and organization resources by
// organization_id (platform uses zero).
func applyScope(query *gorm.DB, scope string, owner int64) *gorm.DB {
	if scope == model.ResourceScopeUser {
		return query.Where("scope = ? AND owner_user_id = ?", scope, owner)
	}
	return query.Where("scope = ? AND organization_id = ?", scope, owner)
}

// ownerColumns returns the storage columns for a resource owner.
func ownerColumns(scope string, owner int64) (organizationID, ownerUserID int64) {
	switch scope {
	case model.ResourceScopeOrg:
		return owner, 0
	case model.ResourceScopeUser:
		return 0, owner
	default:
		return 0, 0
	}
}

func normalizeName(value string, max int) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func normalizeStatus(value string) string {
	if value == model.ResourceStatusDisabled {
		return model.ResourceStatusDisabled
	}
	return model.ResourceStatusActive
}
