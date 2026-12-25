package llm

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
)

const (
	maxBYOKRoutes   = 20
	maxBYOKModels   = 100
	maxBYOKPriority = 10000
	maxBYOKWeight   = 10000
)

// BYOKModelView describes one custom model served by a personal relay, its
// mandatory platform fallback model, its BYOK-only RPM/TPM limits and its
// reference pricing for call logs.
type BYOKModelView struct {
	ID                       int64  `json:"id"`
	Name                     string `json:"name"`
	FallbackModelID          int64  `json:"fallback_model_id"`
	FallbackModelName        string `json:"fallback_model_name,omitempty"`
	FallbackModelDisplayName string `json:"fallback_model_display_name,omitempty"`
	// RPM and TPM are the BYOK-only limits. A nil value means no limit; an
	// explicit zero blocks BYOK calls to this model.
	RPM         *int    `json:"rpm"`
	TPM         *int    `json:"tpm"`
	BillingMode string  `json:"billing_mode"`
	InputPrice  float64 `json:"input_price"`
	OutputPrice float64 `json:"output_price"`
	UnitPrice   float64 `json:"unit_price"`
	Currency    string  `json:"currency"`
}

// BYOKRouteView is the personal console's view of one BYOK relay. The stored
// credential is never returned; only its suffix is exposed for recognition.
type BYOKRouteView struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	Provider     string          `json:"provider"`
	Protocol     string          `json:"protocol"`
	BaseURL      string          `json:"base_url"`
	APIKeySuffix string          `json:"api_key_suffix"`
	Enabled      bool            `json:"enabled"`
	Models       []BYOKModelView `json:"models"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// BYOKView is the personal console's view of the BYOK feature: whether the
// platform currently offers it and every configured relay.
type BYOKView struct {
	PlatformEnabled bool            `json:"platform_enabled"`
	Routes          []BYOKRouteView `json:"routes"`
}

// BYOKModelInput is one custom model row on a BYOK relay form. FallbackModelID
// is mandatory so every unavailable BYOK call can fall back to the platform.
// RPM and TPM bound only BYOK-served calls; a null value means no limit, an
// explicit zero blocks the model. Pricing uses
// the same billing modes and units as platform models but only feeds the
// reference cost recorded in call logs.
type BYOKModelInput struct {
	Name            string  `json:"name"`
	FallbackModelID int64   `json:"fallback_model_id"`
	RPM             *int    `json:"rpm"`
	TPM             *int    `json:"tpm"`
	BillingMode     string  `json:"billing_mode"`
	InputPrice      float64 `json:"input_price"`
	OutputPrice     float64 `json:"output_price"`
	UnitPrice       float64 `json:"unit_price"`
	Currency        string  `json:"currency"`
}

// BYOKRouteInput is the create/update form for one personal relay. An empty
// APIKey on update preserves the stored credential. Enabled is a pointer so an
// omitted field keeps the existing value on update.
type BYOKRouteInput struct {
	Name     string
	Provider string
	BaseURL  string
	APIKey   string
	Enabled  *bool
	Models   []BYOKModelInput
}

// BYOKCandidate is one enabled relay/model pair eligible to serve a request.
type BYOKCandidate struct {
	Route model.BYOKRoute
	Model model.BYOKModel
}

// BYOKMatch is the routing decision for a personal token request. The mapping
// is returned even when no relay is currently available, so the caller can
// fall back to FallbackModelID when FallbackToPlatform allows it.
type BYOKMatch struct {
	FallbackToPlatform bool
	FallbackModelID    int64
	Candidates         []BYOKCandidate
}

// GetBYOK returns the platform BYOK availability and the caller's configured
// relays.
func (s *Service) GetBYOK(actor *model.User) (*BYOKView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	view, err := buildBYOKView(s.db, userID)
	if err != nil {
		return nil, err
	}
	view.PlatformEnabled = s.byokEnabled()
	return view, nil
}

// byokEnabled reports whether personal BYOK relays are enabled platform-wide.
// A missing settings service (only possible in tests) keeps the feature on.
func (s *Service) byokEnabled() bool {
	return s.settings == nil || s.settings.BYOKEnabled()
}

// CreateBYOKRoute stores one personal relay and its model rows.
func (s *Service) CreateBYOKRoute(actor *model.User, input BYOKRouteInput, meta common.RequestMeta) (*BYOKRouteView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	normalized, err := normalizeBYOKRouteInput(input, true, nil)
	if err != nil {
		return nil, err
	}
	sealed, err := s.box.Seal(normalized.APIKey)
	if err != nil {
		return nil, err
	}
	var created model.BYOKRoute
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.BYOKRoute{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxBYOKRoutes {
			return common.NewFieldError(400, "too_many_byok_routes", "You can configure at most 20 BYOK relays", map[string]string{"name": "Remove a relay before adding another"})
		}
		if err := ensureBYOKNameFree(tx, userID, normalized.Name, 0); err != nil {
			return err
		}
		if err := s.validateBYOKModelMappings(tx, userID, 0, normalized.Models); err != nil {
			return err
		}
		created = model.BYOKRoute{
			UserID:          userID,
			Name:            normalized.Name,
			NameKey:         strings.ToLower(normalized.Name),
			Provider:        normalized.Provider,
			Protocol:        byokProtocolForProvider(normalized.Provider),
			BaseURL:         normalized.BaseURL,
			APIKeyEncrypted: sealed,
			APIKeySuffix:    security.SecretSuffix(normalized.APIKey),
			Enabled:         *normalized.Enabled,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		// GORM applies schema defaults for zero-valued Enabled on insert, so an
		// explicitly disabled relay needs a write.
		if err := tx.Model(&model.BYOKRoute{}).Where("id = ?", created.ID).Update("enabled", *normalized.Enabled).Error; err != nil {
			return err
		}
		created.Enabled = *normalized.Enabled
		return replaceBYOKModels(tx, userID, created.ID, normalized.Models)
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.create", map[string]any{
		"name": created.Name, "provider": created.Provider, "enabled": created.Enabled,
		"models": byokModelAudit(normalized.Models),
	}, meta)
	return loadBYOKRouteView(s.db, userID, created.ID)
}

// UpdateBYOKRoute replaces one personal relay's settings and model rows.
func (s *Service) UpdateBYOKRoute(actor *model.User, routeID int64, input BYOKRouteInput, meta common.RequestMeta) (*BYOKRouteView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	var existing model.BYOKRoute
	if err := s.db.Where("id = ? AND user_id = ?", routeID, userID).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	normalized, err := normalizeBYOKRouteInput(input, false, &existing)
	if err != nil {
		return nil, err
	}
	var sealed string
	if normalized.APIKey != "" {
		sealed, err = s.box.Seal(normalized.APIKey)
		if err != nil {
			return nil, err
		}
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var current model.BYOKRoute
		if err := tx.Where("id = ? AND user_id = ?", routeID, userID).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if err := ensureBYOKNameFree(tx, userID, normalized.Name, routeID); err != nil {
			return err
		}
		if err := s.validateBYOKModelMappings(tx, userID, routeID, normalized.Models); err != nil {
			return err
		}
		updates := map[string]any{
			"name":     normalized.Name,
			"name_key": strings.ToLower(normalized.Name),
			"provider": normalized.Provider,
			"protocol": byokProtocolForProvider(normalized.Provider),
			"base_url": normalized.BaseURL,
			"enabled":  *normalized.Enabled,
		}
		if normalized.APIKey != "" {
			updates["api_key_encrypted"] = sealed
			updates["api_key_suffix"] = security.SecretSuffix(normalized.APIKey)
		}
		if err := tx.Model(&model.BYOKRoute{}).Where("id = ? AND user_id = ?", routeID, userID).Updates(updates).Error; err != nil {
			return err
		}
		return replaceBYOKModels(tx, userID, routeID, normalized.Models)
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.update", map[string]any{
		"name": normalized.Name, "provider": normalized.Provider, "enabled": *normalized.Enabled,
		"models": byokModelAudit(normalized.Models),
	}, meta)
	return loadBYOKRouteView(s.db, userID, routeID)
}

// SetBYOKRouteEnabled toggles one relay on or off.
func (s *Service) SetBYOKRouteEnabled(actor *model.User, routeID int64, enabled bool, meta common.RequestMeta) (*BYOKRouteView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	result := s.db.Model(&model.BYOKRoute{}).Where("id = ? AND user_id = ?", routeID, userID).Update("enabled", enabled)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, common.ErrNotFound
	}
	s.audit.Record(actor, nil, "byok.status", map[string]any{"enabled": enabled}, meta)
	return loadBYOKRouteView(s.db, userID, routeID)
}

// DeleteBYOKRoute removes one personal relay and its model rows.
func (s *Service) DeleteBYOKRoute(actor *model.User, routeID int64, meta common.RequestMeta) error {
	_, userID, err := personalScope(actor)
	if err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var route model.BYOKRoute
		if err := tx.Where("id = ? AND user_id = ?", routeID, userID).First(&route).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if err := tx.Where("user_id = ? AND byok_id = ?", userID, routeID).Delete(&model.BYOKModel{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ? AND user_id = ?", routeID, userID).Delete(&model.BYOKRoute{}).Error
	})
	if err != nil {
		return err
	}
	s.audit.Record(actor, nil, "byok.delete", nil, meta)
	return nil
}

// MatchBYOK resolves the personal routing decision for a requested model.
// Organization tokens are never eligible and the platform can turn the whole
// feature off. A nil result means no BYOK model row serves the name and
// normal platform routing should run. A non-nil result always allows the
// mapped platform fallback: eligible relays are ordered by creation (oldest
// first) and when all of them fail the platform model takes over and may
// charge the account.
func (s *Service) MatchBYOK(token *model.APIToken, modelName string) (*BYOKMatch, error) {
	if token == nil || token.OrganizationID > 0 {
		return nil, nil
	}
	nameKey := strings.ToLower(strings.TrimSpace(modelName))
	if nameKey == "" {
		return nil, nil
	}
	var rows []model.BYOKModel
	if err := s.db.Where("user_id = ? AND model_key = ?", token.UserID, nameKey).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if !tokenAllowsModel(token, nameKey) {
		return nil, common.ErrModelUnavailable
	}
	fallbackID := int64(0)
	modelByRoute := make(map[int64]model.BYOKModel, len(rows))
	for _, row := range rows {
		if fallbackID == 0 && row.FallbackModelID > 0 {
			fallbackID = row.FallbackModelID
		}
		modelByRoute[row.BYOKID] = row
	}
	match := &BYOKMatch{FallbackToPlatform: true, FallbackModelID: fallbackID}
	if !s.byokEnabled() {
		return match, nil
	}
	var routes []model.BYOKRoute
	if err := s.db.Where("user_id = ? AND enabled = ?", token.UserID, true).
		Order("id ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	candidates := make([]BYOKCandidate, 0, len(routes))
	for _, route := range routes {
		modelRow, ok := modelByRoute[route.ID]
		if !ok {
			continue
		}
		candidates = append(candidates, BYOKCandidate{Route: route, Model: modelRow})
	}
	match.Candidates = candidates
	return match, nil
}

// ResolveBYOKFallback returns the active platform model mapped to a BYOK model
// name. Missing, disabled or non-text targets are unavailable.
func (s *Service) ResolveBYOKFallback(token *model.APIToken, fallbackModelID int64) (*model.Model, error) {
	if token == nil || token.OrganizationID > 0 || fallbackModelID <= 0 {
		return nil, common.ErrModelUnavailable
	}
	var item model.Model
	err := s.db.Where("id = ? AND scope = ? AND status = ? AND type = ?",
		fallbackModelID, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).First(&item).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrModelUnavailable
		}
		return nil, err
	}
	if !tokenAllowsModel(token, item.NameKey) {
		return nil, common.ErrModelUnavailable
	}
	return &item, nil
}

// CheckBYOKCall verifies the personal account is active. BYOK calls do not
// require platform balance and are not throttled by platform traffic control;
// the per-relay model RPM/TPM limits are enforced per attempt in ChatBYOK.
func (s *Service) CheckBYOKCall(token *model.APIToken, promptTokens int) (*ChargePlan, error) {
	if token == nil || token.UserID <= 0 {
		return nil, common.ErrInvalidToken
	}
	var owner model.User
	if err := s.db.Select("id", "status").First(&owner, token.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrInvalidToken
		}
		return nil, err
	}
	if owner.Status != model.UserStatusActive {
		return nil, common.ErrUserDisabled
	}
	return &ChargePlan{Source: BillingSourceBYOK, UserID: token.UserID}, nil
}

// BYOKLogItem is the synthetic model entry recorded on a BYOK call log row.
func (s *Service) BYOKLogItem(token *model.APIToken, modelName string) *model.Model {
	name := strings.TrimSpace(modelName)
	owner := int64(0)
	if token != nil {
		owner = token.UserID
	}
	return &model.Model{
		Name:        name,
		DisplayName: name,
		Type:        model.ModelTypeText,
		Scope:       model.ResourceScopeUser,
		OwnerUserID: owner,
	}
}

// ChatBYOK tries each matching personal relay in creation order (oldest
// first). Retryable upstream failures and rate-limited candidates advance to
// the next relay; request-shape errors stop. The returned attempt records
// describe every leg for the call log's routing chain.
func (s *Service) ChatBYOK(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, plan *ChargePlan, promptTokens int) (*ChatResult, *model.BYOKRoute, *model.BYOKModel, int, []CallAttempt, error) {
	if req == nil || match == nil {
		return nil, nil, nil, 0, nil, common.ErrModelUnavailable
	}
	if len(match.Candidates) == 0 {
		return nil, nil, nil, 0, nil, common.ErrModelUnavailable
	}
	item := s.BYOKLogItem(token, modelName)
	attempts := 0
	var chain []CallAttempt
	var lastErr error
	var lastRoute *model.BYOKRoute
	var lastModel *model.BYOKModel
	for i := range match.Candidates {
		candidate := &match.Candidates[i]
		routeCopy := candidate.Route
		lastRoute = &routeCopy
		modelCopy := candidate.Model
		lastModel = &modelCopy
		if !s.allowBYOKModel(candidate.Route.ID, candidate.Model, promptTokens, plan) {
			lastErr = common.ErrRateLimited
			chain = append(chain, CallAttempt{
				Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
				Status: AttemptStatusRateLimited,
			})
			continue
		}
		attempts++
		started := time.Now()
		result, err := s.ChatWithRequest(ctx, byokChannel(&candidate.Route), item, req)
		latency := time.Since(started).Milliseconds()
		if err == nil && result != nil && result.Response != nil {
			chain = append(chain, CallAttempt{
				Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
				Status: AttemptStatusSuccess, LatencyMillis: latency,
			})
			return result, lastRoute, lastModel, attempts, chain, nil
		}
		if err == nil {
			err = common.ErrUpstream
		}
		lastErr = err
		chain = append(chain, CallAttempt{
			Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
			Status: AttemptStatusError, ErrorCode: common.TruncateRunes(err.Error(), 128), LatencyMillis: latency,
		})
		if !common.IsRetryableUpstreamError(err) {
			return nil, lastRoute, lastModel, attempts, chain, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return nil, lastRoute, lastModel, attempts, chain, lastErr
}

// ChatBYOKStream is the streaming counterpart of ChatBYOK. Once a chunk has
// been emitted or the provider produced usage, the call is committed and no
// other relay is tried.
func (s *Service) ChatBYOKStream(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter, plan *ChargePlan, promptTokens int) (*ChatResult, *model.BYOKRoute, *model.BYOKModel, int, []CallAttempt, error) {
	if req == nil || emit == nil || match == nil {
		return nil, nil, nil, 0, nil, common.ErrModelUnavailable
	}
	if len(match.Candidates) == 0 {
		return nil, nil, nil, 0, nil, common.ErrModelUnavailable
	}
	item := s.BYOKLogItem(token, modelName)
	attempts := 0
	committed := false
	committedEmit := func(payload []byte) error {
		committed = true
		return emit(payload)
	}
	var chain []CallAttempt
	var lastErr error
	var lastResult *ChatResult
	var lastRoute *model.BYOKRoute
	var lastModel *model.BYOKModel
	for i := range match.Candidates {
		candidate := &match.Candidates[i]
		routeCopy := candidate.Route
		lastRoute = &routeCopy
		modelCopy := candidate.Model
		lastModel = &modelCopy
		if !s.allowBYOKModel(candidate.Route.ID, candidate.Model, promptTokens, plan) {
			lastErr = common.ErrRateLimited
			chain = append(chain, CallAttempt{
				Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
				Status: AttemptStatusRateLimited,
			})
			continue
		}
		attempts++
		started := time.Now()
		result, err := s.ChatStream(ctx, byokChannel(&candidate.Route), item, req, committedEmit)
		latency := time.Since(started).Milliseconds()
		lastResult = result
		if err == nil {
			chain = append(chain, CallAttempt{
				Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
				Status: AttemptStatusSuccess, LatencyMillis: latency,
			})
			return result, lastRoute, lastModel, attempts, chain, nil
		}
		lastErr = err
		chain = append(chain, CallAttempt{
			Stage: AttemptStageBYOK, Name: candidate.Route.Name, Provider: candidate.Route.Provider,
			Status: AttemptStatusError, ErrorCode: common.TruncateRunes(err.Error(), 128), LatencyMillis: latency,
		})
		if result != nil && !result.Usage.Empty() {
			return result, lastRoute, lastModel, attempts, chain, err
		}
		if committed || !common.IsRetryableUpstreamError(err) {
			return lastResult, lastRoute, lastModel, attempts, chain, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return lastResult, lastRoute, lastModel, attempts, chain, lastErr
}

// allowBYOKModel reserves one attempt against the relay/model's BYOK-only
// RPM/TPM budget. A nil limit disables that dimension; an explicit zero blocks
// the model. On success the TPM
// key is recorded on the plan so settlement can add the measured completion
// tokens. Platform traffic counters are never touched.
func (s *Service) allowBYOKModel(routeID int64, modelRow model.BYOKModel, promptTokens int, plan *ChargePlan) bool {
	if s.limiter == nil {
		return true
	}
	// An explicit zero blocks BYOK calls to this model outright.
	if (modelRow.RPM != nil && *modelRow.RPM == 0) || (modelRow.TPM != nil && *modelRow.TPM == 0) {
		return false
	}
	if modelRow.RPM == nil && modelRow.TPM == nil {
		return true
	}
	base := strconv.FormatInt(routeID, 10) + ":" + modelRow.ModelKey
	rpmKey := "byok:rpm:" + base
	tpmKey := "byok:tpm:" + base
	checks := make([]common.RateCheck, 0, 2)
	if modelRow.RPM != nil {
		checks = append(checks, common.RateCheck{Key: rpmKey, Limit: *modelRow.RPM, Weight: 1})
	}
	if modelRow.TPM != nil {
		checks = append(checks, common.RateCheck{Key: tpmKey, Limit: *modelRow.TPM, Weight: promptTokens})
	}
	if s.limiter.AllowBatch(checks, time.Minute) >= 0 {
		return false
	}
	if plan != nil && modelRow.TPM != nil {
		plan.rateTPMKeys = []string{tpmKey}
		plan.rateReservedTokens = promptTokens
	}
	return true
}

// SettleBYOK stores the reused call-log row for a successful BYOK call. The
// configured BYOK pricing is recorded as the reference cost, while the actual
// platform charge is always zero; measured tokens still extend the BYOK TPM
// reservation recorded by allowBYOKModel. Duration billing uses the measured
// duration when provided, or the call latency for chat responses that do not
// report one.
func (s *Service) SettleBYOK(token *model.APIToken, plan *ChargePlan, item *model.Model, byokModel *model.BYOKModel, usage ChatUsage, trace CallTrace) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = &ChargePlan{Source: BillingSourceBYOK, UserID: token.UserID}
	}
	applyBYOKModelPricing(item, byokModel)
	effectiveUsage := usage
	if item.BillingMode == model.BillingModeDuration && effectiveUsage.DurationMillis <= 0 && trace.LatencyMillis > 0 {
		effectiveUsage.DurationMillis = trace.LatencyMillis
	}
	s.recordCallTokenUsage(plan, usage)
	if trace.HTTPStatus == 0 {
		trace.HTTPStatus = callSuccessHTTPStatus
	}
	entry := s.usageLogEntry(token, plan, item, effectiveUsage, trace, CallStatusSuccess, "", BillingSourceBYOK)
	entry.CostMicros = s.CostMicros(item, effectiveUsage)
	entry.ChargedMicros = 0
	// BYOK calls are free, so there is no ledger transaction to keep in sync;
	// a log-write failure only loses observability and never fails the call.
	_ = s.writeUsageLog(&entry)
	return nil
}

// applyBYOKModelPricing copies the selected relay model's pricing onto the
// synthetic log item so settlement can compute the reference call cost.
func applyBYOKModelPricing(item *model.Model, row *model.BYOKModel) {
	if item == nil || row == nil {
		return
	}
	mode := strings.ToLower(strings.TrimSpace(row.BillingMode))
	if mode == "" {
		mode = model.BillingModeToken
	}
	currency := strings.ToUpper(strings.TrimSpace(row.Currency))
	if currency == "" {
		currency = "CNY"
	}
	item.BillingMode = mode
	item.InputPrice = row.InputPrice
	item.OutputPrice = row.OutputPrice
	item.UnitPrice = row.UnitPrice
	item.Currency = currency
}

func normalizeBYOKRouteInput(input BYOKRouteInput, creating bool, existing *model.BYOKRoute) (BYOKRouteInput, error) {
	input.Name = normalizeName(input.Name, maxChannelNameLen)
	if length := len([]rune(input.Name)); length < 1 || length > maxChannelNameLen {
		return input, common.NewFieldError(400, "invalid_byok_name", "Relay name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	input.Provider = strings.ToLower(strings.TrimSpace(input.Provider))
	if input.Provider == "" {
		input.Provider = model.ChannelProviderOpenAI
	}
	if !model.IsSupportedChannelProvider(input.Provider) {
		return input, common.NewFieldError(400, "invalid_provider", "Choose a supported channel provider", map[string]string{"provider": "Choose a supported channel provider"})
	}
	baseURL, err := normalizeBaseURL(input.BaseURL)
	if err != nil {
		return input, err
	}
	input.BaseURL = baseURL
	input.APIKey = strings.TrimSpace(input.APIKey)
	if input.APIKey == "" && creating {
		return input, common.NewFieldError(400, "invalid_api_key", "API key is required", map[string]string{"api_key": "Enter the provider API key"})
	}
	if len(input.APIKey) > maxAPIKeyLen {
		return input, common.NewFieldError(400, "invalid_api_key", "API key is too long", map[string]string{"api_key": "API key is too long"})
	}
	if input.Enabled == nil {
		enabled := true
		if !creating && existing != nil {
			enabled = existing.Enabled
		}
		input.Enabled = &enabled
	}
	models, err := normalizeBYOKModels(input.Models)
	if err != nil {
		return input, err
	}
	input.Models = models
	return input, nil
}

func normalizeBYOKModels(raw []BYOKModelInput) ([]BYOKModelInput, error) {
	if len(raw) == 0 {
		return nil, common.NewFieldError(400, "byok_models_required", "Add at least one model", map[string]string{"models": "Add at least one model"})
	}
	if len(raw) > maxBYOKModels {
		return nil, common.NewFieldError(400, "too_many_byok_models", "A relay can serve at most 100 models", map[string]string{"models": "Use at most 100 models"})
	}
	models := make([]BYOKModelInput, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		name := strings.TrimSpace(entry.Name)
		if !modelNamePattern.MatchString(name) {
			return nil, common.NewFieldError(400, "invalid_byok_model_name", "Model names may use letters, numbers or . _ : / @ + -", map[string]string{"models": "One model name is invalid"})
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			return nil, common.NewFieldError(400, "duplicate_byok_model", "Each model can appear only once on a relay", map[string]string{"models": "Remove the duplicate model"})
		}
		seen[key] = struct{}{}
		if entry.FallbackModelID <= 0 {
			return nil, byokFallbackRequiredError()
		}
		if entry.RPM != nil && (*entry.RPM < 0 || *entry.RPM > settingspkg.MaxTrafficRPM) {
			return nil, common.NewFieldError(400, "invalid_byok_rpm", "RPM must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000"})
		}
		if entry.TPM != nil && (*entry.TPM < 0 || *entry.TPM > settingspkg.MaxTrafficTPM) {
			return nil, common.NewFieldError(400, "invalid_byok_tpm", "TPM must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000"})
		}
		pricing, err := normalizeBYOKPricing(entry)
		if err != nil {
			return nil, err
		}
		models = append(models, BYOKModelInput{
			Name:            name,
			FallbackModelID: entry.FallbackModelID,
			RPM:             entry.RPM,
			TPM:             entry.TPM,
			BillingMode:     pricing.BillingMode,
			InputPrice:      pricing.InputPrice,
			OutputPrice:     pricing.OutputPrice,
			UnitPrice:       pricing.UnitPrice,
			Currency:        pricing.Currency,
		})
	}
	return models, nil
}

// normalizeBYOKPricing applies the platform model billing rules to one BYOK
// model row. An omitted mode defaults to tokens and an omitted currency
// defaults to CNY.
func normalizeBYOKPricing(entry BYOKModelInput) (BYOKModelInput, error) {
	pricing, err := normalizeModelPricing(modelPricing{
		BillingMode: entry.BillingMode,
		InputPrice:  entry.InputPrice,
		OutputPrice: entry.OutputPrice,
		UnitPrice:   entry.UnitPrice,
		Currency:    entry.Currency,
	}, model.BillingModeToken)
	if err != nil {
		return entry, err
	}
	entry.BillingMode = pricing.BillingMode
	entry.InputPrice = pricing.InputPrice
	entry.OutputPrice = pricing.OutputPrice
	entry.UnitPrice = pricing.UnitPrice
	entry.Currency = pricing.Currency
	return entry, nil
}

func byokProtocolForProvider(provider string) string {
	switch provider {
	case model.ChannelProviderAnthropic:
		return model.ChannelProtocolAnthropic
	case model.ChannelProviderGemini:
		return model.ChannelProtocolGemini
	default:
		return model.ChannelProtocolOpenAI
	}
}

func ensureBYOKNameFree(tx *gorm.DB, userID int64, name string, excludeID int64) error {
	query := tx.Model(&model.BYOKRoute{}).Where("user_id = ? AND name_key = ?", userID, strings.ToLower(name))
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return common.NewFieldError(400, "byok_name_taken", "A relay with this name already exists", map[string]string{"name": "Choose another name"})
	}
	return nil
}

func replaceBYOKModels(tx *gorm.DB, userID, byokID int64, models []BYOKModelInput) error {
	if err := tx.Where("user_id = ? AND byok_id = ?", userID, byokID).Delete(&model.BYOKModel{}).Error; err != nil {
		return err
	}
	rows := make([]model.BYOKModel, 0, len(models))
	for _, entry := range models {
		rows = append(rows, model.BYOKModel{
			UserID:          userID,
			BYOKID:          byokID,
			ModelName:       entry.Name,
			ModelKey:        strings.ToLower(entry.Name),
			FallbackModelID: entry.FallbackModelID,
			RPM:             entry.RPM,
			TPM:             entry.TPM,
			BillingMode:     entry.BillingMode,
			InputPrice:      entry.InputPrice,
			OutputPrice:     entry.OutputPrice,
			UnitPrice:       entry.UnitPrice,
			Currency:        entry.Currency,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// validateBYOKModelMappings verifies that every row maps to an active platform
// text model and that a custom model name always maps to the same platform
// model across all of this user's relays.
func (s *Service) validateBYOKModelMappings(tx *gorm.DB, userID, excludeRouteID int64, models []BYOKModelInput) error {
	if len(models) == 0 {
		return nil
	}
	idsToValidate := make(map[int64]struct{}, len(models))
	for _, entry := range models {
		idsToValidate[entry.FallbackModelID] = struct{}{}
	}
	ids := make([]int64, 0, len(idsToValidate))
	for id := range idsToValidate {
		ids = append(ids, id)
	}
	var valid int64
	if err := tx.Model(&model.Model{}).
		Where("id IN ? AND scope = ? AND status = ? AND type = ?",
			ids, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).
		Count(&valid).Error; err != nil {
		return err
	}
	if int(valid) != len(ids) {
		return common.NewFieldError(400, "invalid_byok_fallback_model", "Choose an active platform text model for every mapping", map[string]string{"fallback_models": "Choose an active platform text model"})
	}
	type existingMapping struct {
		ModelKey        string
		FallbackModelID int64
	}
	var existing []existingMapping
	query := tx.Table("byok_models AS bm").
		Select("bm.model_key, bm.fallback_model_id").
		Joins("JOIN byok_routes AS r ON r.id = bm.byok_id AND r.user_id = bm.user_id").
		Where("bm.user_id = ?", userID)
	if excludeRouteID > 0 {
		query = query.Where("bm.byok_id <> ?", excludeRouteID)
	}
	if err := query.Find(&existing).Error; err != nil {
		return err
	}
	existingByKey := make(map[string]int64, len(existing))
	for _, row := range existing {
		existingByKey[row.ModelKey] = row.FallbackModelID
	}
	for _, entry := range models {
		key := strings.ToLower(entry.Name)
		if mapped, ok := existingByKey[key]; ok && mapped > 0 && mapped != entry.FallbackModelID {
			return common.NewFieldError(400, "byok_model_mapping_conflict", "The same custom model must map to the same platform model on every relay", map[string]string{"fallback_models": "Use the same platform model mapping for this custom model"})
		}
	}
	return nil
}

func byokFallbackRequiredError() error {
	return common.NewFieldError(400, "byok_fallback_required", "Map every BYOK model to a platform model", map[string]string{"fallback_models": "Choose a platform model for every model"})
}

func byokModelAudit(models []BYOKModelInput) []map[string]any {
	out := make([]map[string]any, 0, len(models))
	for _, entry := range models {
		out = append(out, map[string]any{
			"name":              entry.Name,
			"fallback_model_id": entry.FallbackModelID,
			"rpm":               entry.RPM,
			"tpm":               entry.TPM,
			"billing_mode":      entry.BillingMode,
			"input_price":       entry.InputPrice,
			"output_price":      entry.OutputPrice,
			"unit_price":        entry.UnitPrice,
			"currency":          entry.Currency,
		})
	}
	return out
}

func buildBYOKView(db *gorm.DB, userID int64) (*BYOKView, error) {
	var routes []model.BYOKRoute
	if err := db.Where("user_id = ?", userID).Order("id ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	var byokModels []model.BYOKModel
	if err := db.Where("user_id = ?", userID).Order("id ASC").Find(&byokModels).Error; err != nil {
		return nil, err
	}
	fallbackIDs := make([]int64, 0)
	seenID := make(map[int64]struct{})
	for _, item := range byokModels {
		if item.FallbackModelID <= 0 {
			continue
		}
		if _, ok := seenID[item.FallbackModelID]; !ok {
			seenID[item.FallbackModelID] = struct{}{}
			fallbackIDs = append(fallbackIDs, item.FallbackModelID)
		}
	}
	fallbackModels := make(map[int64]model.Model, len(fallbackIDs))
	if len(fallbackIDs) > 0 {
		var platformModels []model.Model
		if err := db.Where("id IN ? AND scope = ?", fallbackIDs, model.ResourceScopePlatform).
			Select("id", "name", "display_name").Find(&platformModels).Error; err != nil {
			return nil, err
		}
		for _, item := range platformModels {
			fallbackModels[item.ID] = item
		}
	}
	modelsByRoute := make(map[int64][]BYOKModelView, len(routes))
	for _, item := range byokModels {
		view := BYOKModelView{
			ID:              item.ID,
			Name:            item.ModelName,
			FallbackModelID: item.FallbackModelID,
			RPM:             item.RPM,
			TPM:             item.TPM,
			BillingMode:     item.BillingMode,
			InputPrice:      item.InputPrice,
			OutputPrice:     item.OutputPrice,
			UnitPrice:       item.UnitPrice,
			Currency:        item.Currency,
		}
		if target, ok := fallbackModels[item.FallbackModelID]; ok {
			view.FallbackModelName = target.Name
			view.FallbackModelDisplayName = target.DisplayName
		}
		modelsByRoute[item.BYOKID] = append(modelsByRoute[item.BYOKID], view)
	}
	views := make([]BYOKRouteView, 0, len(routes))
	for _, route := range routes {
		routeModels := modelsByRoute[route.ID]
		if routeModels == nil {
			routeModels = []BYOKModelView{}
		}
		views = append(views, BYOKRouteView{
			ID:           route.ID,
			Name:         route.Name,
			Provider:     route.Provider,
			Protocol:     model.ChannelProtocolOrDefault(route.Protocol),
			BaseURL:      route.BaseURL,
			APIKeySuffix: route.APIKeySuffix,
			Enabled:      route.Enabled,
			Models:       routeModels,
			CreatedAt:    route.CreatedAt,
			UpdatedAt:    route.UpdatedAt,
		})
	}
	return &BYOKView{Routes: views}, nil
}

func loadBYOKRouteView(db *gorm.DB, userID, routeID int64) (*BYOKRouteView, error) {
	view, err := buildBYOKView(db, userID)
	if err != nil {
		return nil, err
	}
	for i := range view.Routes {
		if view.Routes[i].ID == routeID {
			return &view.Routes[i], nil
		}
	}
	return nil, common.ErrNotFound
}

func byokChannel(route *model.BYOKRoute) *model.Channel {
	return &model.Channel{
		Name:            route.Name,
		DisplayName:     route.Name,
		Provider:        route.Provider,
		Protocol:        route.Protocol,
		BaseURL:         route.BaseURL,
		APIKeyEncrypted: route.APIKeyEncrypted,
		Status:          model.ResourceStatusActive,
		Scope:           model.ResourceScopeUser,
		OwnerUserID:     route.UserID,
	}
}
