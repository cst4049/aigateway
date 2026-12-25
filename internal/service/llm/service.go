package llm

import (
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"org-portal/internal/cache"
	"org-portal/internal/logstore"
	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"
	orgpkg "org-portal/internal/service/org"
	relaycommon "org-portal/internal/service/relay/common"
	"org-portal/internal/service/relay/image"
	"org-portal/internal/service/relay/text"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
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
	Protocol       string             `json:"protocol"`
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
// The override fields are null when the link inherits the catalog model's own
// value; the effective fields show the value the gateway uses, where null
// means no upstream limit and zero blocks the link.
type ChannelModelView struct {
	ModelID                int64  `json:"model_id"`
	Name                   string `json:"name"`
	DisplayName            string `json:"display_name"`
	Type                   int    `json:"type"`
	UpstreamModel          string `json:"upstream_model"`
	RPM                    *int   `json:"rpm"`
	TPM                    *int   `json:"tpm"`
	ContextLength          int    `json:"context_length"`
	EffectiveUpstreamModel string `json:"effective_upstream_model"`
	EffectiveRPM           *int   `json:"effective_rpm"`
	EffectiveTPM           *int   `json:"effective_tpm"`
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
	ID             int64   `json:"id"`
	Scope          string  `json:"scope"`
	OwnerUserID    int64   `json:"owner_user_id"`
	OrganizationID int64   `json:"organization_id"`
	Type           int     `json:"type"`
	SeriesID       int64   `json:"series_id"`
	SeriesName     string  `json:"series_name"`
	Labels         string  `json:"labels"`
	Name           string  `json:"name"`
	DisplayName    string  `json:"display_name"`
	Description    string  `json:"description"`
	InputPrice     float64 `json:"input_price"`
	OutputPrice    float64 `json:"output_price"`
	BillingMode    string  `json:"billing_mode"`
	UnitPrice      float64 `json:"unit_price"`
	Currency       string  `json:"currency"`
	ContextLength  int     `json:"context_length"`
	MaxOutput      int     `json:"max_output"`
	// RPM and TPM are the model's default upstream limits. A nil value means
	// no model-specific limit; an explicit zero blocks calls.
	RPM       *int               `json:"rpm"`
	TPM       *int               `json:"tpm"`
	Status    string             `json:"status"`
	Channels  []ModelChannelView `json:"channels"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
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
	ProviderCategory string  `json:"provider_category"`
	Protocol         string  `json:"protocol"`
	InputPrice       float64 `json:"input_price"`
	OutputPrice      float64 `json:"output_price"`
	BillingMode      string  `json:"billing_mode"`
	UnitPrice        float64 `json:"unit_price"`
	Currency         string  `json:"currency"`
	ContextLength    int     `json:"context_length"`
	MaxOutput        int     `json:"max_output"`
	// RPM and TPM are the model's upstream limits. A nil value means the model
	// has no model-specific limit; zero blocks calls to it.
	RPM              *int   `json:"rpm"`
	TPM              *int   `json:"tpm"`
	ChannelCount     int    `json:"channel_count"`
	OrganizationID   int64  `json:"organization_id"`
	OrganizationName string `json:"organization_name,omitempty"`
}

type TokenView struct {
	ID              int64  `json:"id"`
	OrganizationID  int64  `json:"organization_id"`
	UnitID          int64  `json:"unit_id"`
	UnitCode        string `json:"unit_code,omitempty"`
	UnitName        string `json:"unit_name,omitempty"`
	UserID          int64  `json:"user_id"`
	UserName        string `json:"user_name,omitempty"`
	UserDisplayName string `json:"user_display_name,omitempty"`
	Name            string `json:"name"`
	KeyPrefix       string `json:"key_prefix"`
	Key             string `json:"key,omitempty"`
	// RPM and TPM are the key's own traffic-control limits. A nil value means
	// no rule was configured and the key inherits the limit above; zero blocks
	// the key.
	RPM           *int       `json:"rpm"`
	TPM           *int       `json:"tpm"`
	EffectiveRPM  int        `json:"effective_rpm"`
	EffectiveTPM  int        `json:"effective_tpm"`
	AllowedModels []string   `json:"allowed_models"`
	Status        string     `json:"status"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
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
	Protocol     string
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

// ChannelModelInput is one channel-model link. A nil override inherits the
// catalog model's own value for that dimension; zero blocks the link.
type ChannelModelInput struct {
	ModelID       int64
	UpstreamModel string
	RPM           *int
	TPM           *int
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
	// RPM and TPM are default upstream limits for this model. A nil value
	// means no model-specific limit; zero blocks calls. Channel links may
	// override them.
	RPM    *int
	TPM    *int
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
	// RPM and TPM are optional per-key limits. A nil value inherits the limit
	// of the tenant member or personal account that pays for the key; zero
	// blocks the key.
	RPM           *int
	TPM           *int
	AllowedModels []string
	ExpiresDays   int
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatUsage = relaycommon.ChatUsage

type ChatResult = relaycommon.ChatResult

type Service struct {
	db *gorm.DB
	// logs owns the call-log table, which may live in PostgreSQL or ClickHouse.
	// Billing tables and payloads stay on db.
	logs     *logstore.Store
	audit    *common.AuditService
	orgs     *orgpkg.Service
	settings *settingspkg.Service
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
	// byokRoundRobin stores the per-user/model rotation counter used by the
	// BYOK round robin scheduling strategy.
	byokRoundRobin sync.Map
	// relayText and relayImage own the upstream wire protocols. They receive
	// the channel, credential and routing helpers as dependencies so the relay
	// code stays independent of this service's state.
	relayText  *relaytext.Service
	relayImage *relayimage.Service
	// tz is the display timezone for the overview charts: call-log buckets are
	// cut and labeled in this zone. It defaults to UTC and the HTTP layer
	// injects the configured zone at startup.
	tz *time.Location
	// limiter holds every rate-limit window (personal, tenant, member, API key
	// and channel-model). It is an interface so Redis can replace the in-memory
	// store later without touching the call path.
	limiter common.RateLimiter
	// unitCache caches derived member departments. It is shared with the
	// organization services that invalidate entries on membership changes.
	unitCache *cache.MemberUnitCache
	// limitCache caches explicit tenant, account and API-key RPM/TPM overrides
	// so the per-call traffic check avoids repeated limit queries.
	limitCache *cache.TrafficLimitCache
}

func New(db *gorm.DB, audit *common.AuditService, orgs *orgpkg.Service, settings *settingspkg.Service, secret []byte, timeout time.Duration, usdToCNY float64) *Service {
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
	s := &Service{
		db:           db,
		logs:         logstore.NewPostgres(db),
		audit:        audit,
		orgs:         orgs,
		settings:     settings,
		alerts:       NewAlertService(db),
		box:          box,
		client:       &http.Client{Timeout: timeout},
		streamClient: &http.Client{},
		usdToCNY:     usdToCNY,
		probeQueue:   make(chan int64, 128),
		limiter:      common.NewMemoryLimiter(),
		tz:           time.UTC,
	}
	s.relayText = relaytext.New(relaytext.Deps{
		Client:        s.client,
		StreamClient:  s.streamClient,
		DecryptKey:    s.decryptChannelKey,
		UpstreamModel: s.upstreamModel,
		TrackChannel:  s.trackChannel,
	})
	s.relayImage = relayimage.New(relayimage.Deps{
		Client:            s.client,
		DecryptKey:        s.decryptChannelKey,
		UpstreamModel:     s.upstreamModel,
		TrackChannel:      s.trackChannel,
		OrderChannels:     s.OrderChannelsForModel,
		CheckChannelModel: func(channelID int64, item *model.Model) error { return s.AllowChannelModel(channelID, item, 0) },
	})
	return s
}

// SetLogStore injects the configured call-log store. Without it the service
// keeps logging to the main PostgreSQL database.
func (s *Service) SetLogStore(store *logstore.Store) {
	if store != nil {
		s.logs = store
	}
}

// SetLimiter replaces the shared rate-limit counter store. The HTTP layer
// injects its limiter so every counter lives in one place; a Redis-backed
// implementation can be injected the same way.
func (s *Service) SetLimiter(limiter common.RateLimiter) {
	if limiter != nil {
		s.limiter = limiter
	}
}

// SetUnitCache injects the shared member-department cache.
func (s *Service) SetUnitCache(unitCache *cache.MemberUnitCache) {
	s.unitCache = unitCache
}

// SetTrafficLimitCache injects the shared RPM/TPM override cache.
func (s *Service) SetTrafficLimitCache(limitCache *cache.TrafficLimitCache) {
	s.limitCache = limitCache
}

// SetTimezone injects the display timezone used to cut the overview chart
// buckets. A nil location keeps the current one.
func (s *Service) SetTimezone(loc *time.Location) {
	if loc != nil {
		s.tz = loc
	}
}

// decryptChannelKey opens the stored channel credential. A missing box means
// the deployment secret was unavailable when the service started.
func (s *Service) decryptChannelKey(encrypted string) (string, error) {
	if s.box == nil {
		return "", common.ErrChannelCredential
	}
	return s.box.Open(encrypted)
}

// upstreamModel resolves the channel-specific model mapping. An empty result
// means the channel serves the catalog model name unchanged.
func (s *Service) upstreamModel(channelID, modelID int64) (string, error) {
	link, err := s.channelModelLink(channelID, modelID)
	if err != nil {
		return "", err
	}
	if link == nil {
		return "", nil
	}
	return strings.TrimSpace(link.UpstreamModel), nil
}

// adminScope returns the platform resource space for administrators only.
// Channels and models are platform-wide and are configured exclusively by
// administrators.
func adminScope(actor *model.User) (string, int64, error) {
	if actor == nil || !actor.IsStaff() {
		return "", 0, common.ErrForbidden
	}
	return model.ResourceScopePlatform, 0, nil
}

func (s *Service) orgPtr(scope string, orgID int64) *int64 {
	if scope != model.ResourceScopeOrg {
		return nil
	}
	return &orgID
}

// personalScope resolves the caller's own private resource space.
func personalScope(actor *model.User) (string, int64, error) {
	if actor == nil {
		return "", 0, common.ErrForbidden
	}
	if actor.IsStaff() {
		return "", 0, common.ErrAdminPersonal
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
