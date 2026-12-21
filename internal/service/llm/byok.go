package llm

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxBYOKRoutes   = 20
	maxBYOKModels   = 100
	maxBYOKPriority = 10000
	defaultBYOKPrio = 100
)

// BYOKModelView describes one custom model served by a personal relay and the
// optional platform model used when the user allows platform fallback.
type BYOKModelView struct {
	Name                     string `json:"name"`
	FallbackModelID          int64  `json:"fallback_model_id,omitempty"`
	FallbackModelName        string `json:"fallback_model_name,omitempty"`
	FallbackModelDisplayName string `json:"fallback_model_display_name,omitempty"`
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
	Priority     int             `json:"priority"`
	Models       []BYOKModelView `json:"models"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// BYOKView is the complete BYOK configuration for one personal user.
type BYOKView struct {
	FallbackMode string          `json:"fallback_mode"`
	Routes       []BYOKRouteView `json:"routes"`
}

// BYOKRouteInput is the create/update form for one personal relay. An empty
// APIKey on update preserves the stored credential. Enabled and Priority are
// pointers so an omitted field keeps the existing value on update.
type BYOKRouteInput struct {
	Name           string
	Provider       string
	BaseURL        string
	APIKey         string
	Enabled        *bool
	Priority       *int
	Models         []string
	FallbackModels map[string]int64
}

// BYOKMatch is the routing decision for a personal token request: the user's
// fallback policy plus every enabled relay serving the requested model in
// priority order.
type BYOKMatch struct {
	FallbackMode string
	Routes       []model.BYOKRoute
}

// GetBYOK returns the caller's personal relay configuration.
func (s *Service) GetBYOK(actor *model.User) (*BYOKView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	mode, err := s.byokFallbackMode(s.db, userID)
	if err != nil {
		return nil, err
	}
	return s.buildBYOKView(s.db, userID, mode)
}

// UpdateBYOKSettings switches the user's fallback policy. Selecting platform
// fallback requires every configured BYOK model to map to an active platform
// text model.
func (s *Service) UpdateBYOKSettings(actor *model.User, fallbackMode string, meta common.RequestMeta) (*BYOKView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	fallbackMode = strings.ToLower(strings.TrimSpace(fallbackMode))
	if !model.IsBYOKFallbackMode(fallbackMode) {
		return nil, common.NewFieldError(400, "invalid_byok_fallback_mode", "Choose a supported fallback mode", map[string]string{"fallback_mode": "Choose BYOK only or platform fallback"})
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if fallbackMode == model.BYOKFallbackPlatform {
			var rows []model.BYOKModel
			if err := tx.Where("user_id = ?", userID).Order("id ASC").Find(&rows).Error; err != nil {
				return err
			}
			names := make([]string, 0, len(rows))
			seen := make(map[string]struct{}, len(rows))
			for _, row := range rows {
				if _, ok := seen[row.ModelKey]; ok {
					continue
				}
				seen[row.ModelKey] = struct{}{}
				names = append(names, row.ModelName)
			}
			if err := s.validateBYOKMappings(tx, userID, names, nil, model.BYOKFallbackPlatform); err != nil {
				return err
			}
		}
		setting := model.BYOKSetting{UserID: userID, FallbackMode: fallbackMode}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"fallback_mode", "updated_at"}),
		}).Create(&setting).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.settings_update", "byok", common.Itoa(userID), map[string]any{
		"fallback_mode": fallbackMode,
	}, meta)
	return s.GetBYOK(actor)
}

// CreateBYOKRoute stores one personal relay and its model list.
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
			Priority:        *normalized.Priority,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		// GORM applies the schema defaults for zero-valued Enabled/Priority on
		// insert, so explicitly disabled relays and priority 0 need a write.
		if err := tx.Model(&model.BYOKRoute{}).Where("id = ?", created.ID).Updates(map[string]any{
			"enabled":  *normalized.Enabled,
			"priority": *normalized.Priority,
		}).Error; err != nil {
			return err
		}
		created.Enabled = *normalized.Enabled
		created.Priority = *normalized.Priority
		if err := replaceBYOKModels(tx, userID, created.ID, normalized.Models); err != nil {
			return err
		}
		mode, err := s.byokFallbackMode(tx, userID)
		if err != nil {
			return err
		}
		if err := s.validateBYOKMappings(tx, userID, normalized.Models, normalized.FallbackModels, mode); err != nil {
			return err
		}
		if err := applyBYOKMappings(tx, userID, normalized.Models, normalized.FallbackModels); err != nil {
			return err
		}
		return pruneBYOKMappings(tx, userID)
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.create", "byok", common.Itoa(created.ID), map[string]any{
		"name": created.Name, "provider": created.Provider, "enabled": created.Enabled, "priority": created.Priority, "models": normalized.Models,
	}, meta)
	return loadBYOKRouteView(s.db, userID, created.ID)
}

// UpdateBYOKRoute replaces one personal relay's settings and models.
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
		updates := map[string]any{
			"name":     normalized.Name,
			"name_key": strings.ToLower(normalized.Name),
			"provider": normalized.Provider,
			"protocol": byokProtocolForProvider(normalized.Provider),
			"base_url": normalized.BaseURL,
			"enabled":  *normalized.Enabled,
			"priority": *normalized.Priority,
		}
		if normalized.APIKey != "" {
			updates["api_key_encrypted"] = sealed
			updates["api_key_suffix"] = security.SecretSuffix(normalized.APIKey)
		}
		if err := tx.Model(&model.BYOKRoute{}).Where("id = ? AND user_id = ?", routeID, userID).Updates(updates).Error; err != nil {
			return err
		}
		if err := replaceBYOKModels(tx, userID, routeID, normalized.Models); err != nil {
			return err
		}
		mode, err := s.byokFallbackMode(tx, userID)
		if err != nil {
			return err
		}
		if err := s.validateBYOKMappings(tx, userID, normalized.Models, normalized.FallbackModels, mode); err != nil {
			return err
		}
		if err := applyBYOKMappings(tx, userID, normalized.Models, normalized.FallbackModels); err != nil {
			return err
		}
		return pruneBYOKMappings(tx, userID)
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.update", "byok", common.Itoa(routeID), map[string]any{
		"name": normalized.Name, "provider": normalized.Provider, "enabled": *normalized.Enabled, "priority": *normalized.Priority, "models": normalized.Models,
	}, meta)
	return loadBYOKRouteView(s.db, userID, routeID)
}

// SetBYOKRouteEnabled toggles one relay. Enabling a relay while platform
// fallback is selected verifies that its models still have active mappings.
func (s *Service) SetBYOKRouteEnabled(actor *model.User, routeID int64, enabled bool, meta common.RequestMeta) (*BYOKRouteView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var route model.BYOKRoute
		if err := tx.Where("id = ? AND user_id = ?", routeID, userID).First(&route).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if enabled {
			mode, err := s.byokFallbackMode(tx, userID)
			if err != nil {
				return err
			}
			if mode == model.BYOKFallbackPlatform {
				var rows []model.BYOKModel
				if err := tx.Where("user_id = ? AND byok_id = ?", userID, routeID).Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				names := make([]string, 0, len(rows))
				for _, row := range rows {
					names = append(names, row.ModelName)
				}
				if err := s.validateBYOKMappings(tx, userID, names, nil, mode); err != nil {
					return err
				}
			}
		}
		return tx.Model(&model.BYOKRoute{}).Where("id = ? AND user_id = ?", routeID, userID).
			Update("enabled", enabled).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "byok.status", "byok", common.Itoa(routeID), map[string]any{"enabled": enabled}, meta)
	return loadBYOKRouteView(s.db, userID, routeID)
}

// DeleteBYOKRoute removes one personal relay, its models and any fallback
// mappings no longer referenced by another relay.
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
		if err := tx.Where("id = ? AND user_id = ?", routeID, userID).Delete(&model.BYOKRoute{}).Error; err != nil {
			return err
		}
		return pruneBYOKMappings(tx, userID)
	})
	if err != nil {
		return err
	}
	s.audit.Record(actor, nil, "byok.delete", "byok", common.Itoa(routeID), nil, meta)
	return nil
}

// MatchBYOK resolves the enabled personal relays serving a requested model.
// Organization tokens are never eligible. A nil result means no BYOK relay
// serves the name and normal platform routing should run.
func (s *Service) MatchBYOK(token *model.APIToken, modelName string) (*BYOKMatch, error) {
	if token == nil || token.OrganizationID > 0 {
		return nil, nil
	}
	nameKey := strings.ToLower(strings.TrimSpace(modelName))
	if nameKey == "" {
		return nil, nil
	}
	var routes []model.BYOKRoute
	if err := s.db.Model(&model.BYOKRoute{}).
		Select("byok_routes.*").
		Joins("JOIN byok_models ON byok_models.byok_id = byok_routes.id AND byok_models.user_id = byok_routes.user_id").
		Where("byok_routes.user_id = ? AND byok_routes.enabled = ? AND byok_models.model_key = ?", token.UserID, true, nameKey).
		Order("byok_routes.priority ASC, byok_routes.id ASC").
		Find(&routes).Error; err != nil {
		return nil, err
	}
	if len(routes) == 0 {
		return nil, nil
	}
	if !tokenAllowsModel(token, nameKey) {
		return nil, common.ErrModelUnavailable
	}
	mode, err := s.byokFallbackMode(s.db, token.UserID)
	if err != nil {
		return nil, err
	}
	return &BYOKMatch{FallbackMode: mode, Routes: routes}, nil
}

// ResolveBYOKFallback returns the active platform model mapped to a BYOK model
// name. Missing, disabled or non-text targets are unavailable.
func (s *Service) ResolveBYOKFallback(token *model.APIToken, modelName string) (*model.Model, error) {
	if token == nil || token.OrganizationID > 0 {
		return nil, common.ErrModelUnavailable
	}
	var mapping model.BYOKMapping
	err := s.db.Where("user_id = ? AND model_key = ?", token.UserID, strings.ToLower(strings.TrimSpace(modelName))).First(&mapping).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrModelUnavailable
		}
		return nil, err
	}
	var item model.Model
	err = s.db.Where("id = ? AND scope = ? AND status = ? AND type = ?",
		mapping.FallbackModelID, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).First(&item).Error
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

// CheckBYOKCall verifies the personal account is active and reserves the
// traffic-control RPM/TPM budgets without requiring a platform balance.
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
	plan := &ChargePlan{Source: BillingSourceBYOK, UserID: token.UserID}
	if err := s.checkCallRateLimits(token, plan, promptTokens); err != nil {
		return nil, err
	}
	return plan, nil
}

// PrepareFallbackCharge builds a platform charge plan for a BYOK fallback
// after the request already passed CheckBYOKCall. The rate counters admitted
// at preflight are carried over so settlement records measured token usage
// without consuming the RPM/TPM window twice.
func (s *Service) PrepareFallbackCharge(token *model.APIToken, item *model.Model, estimateMicros int64, preflight *ChargePlan) (*ChargePlan, error) {
	plan, err := s.PrepareCharge(token, item, estimateMicros)
	if err != nil {
		return nil, err
	}
	if preflight != nil {
		plan.rateTPMKeys = append([]string(nil), preflight.rateTPMKeys...)
		plan.rateReservedTokens = preflight.rateReservedTokens
	}
	return plan, nil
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

// ChatBYOK tries each matching personal relay in priority order. Retryable
// upstream failures advance to the next relay; request-shape errors stop.
func (s *Service) ChatBYOK(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest) (*ChatResult, *model.BYOKRoute, int, error) {
	if req == nil || match == nil || len(match.Routes) == 0 {
		return nil, nil, 0, common.ErrModelUnavailable
	}
	item := s.BYOKLogItem(token, modelName)
	attempts := 0
	var lastErr error
	var lastRoute *model.BYOKRoute
	for i := range match.Routes {
		route := &match.Routes[i]
		attempts++
		routeCopy := *route
		lastRoute = &routeCopy
		result, err := s.ChatWithRequest(ctx, byokChannel(route), item, req)
		if err == nil && result != nil && result.Response != nil {
			return result, lastRoute, attempts, nil
		}
		if err == nil {
			err = common.ErrUpstream
		}
		lastErr = err
		if !common.IsRetryableUpstreamError(err) {
			return nil, lastRoute, attempts, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return nil, lastRoute, attempts, lastErr
}

// ChatBYOKStream is the streaming counterpart of ChatBYOK. Once a chunk has
// been emitted or the provider produced usage, the call is committed and no
// other relay is tried.
func (s *Service) ChatBYOKStream(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter) (*ChatResult, *model.BYOKRoute, int, error) {
	if req == nil || emit == nil || match == nil || len(match.Routes) == 0 {
		return nil, nil, 0, common.ErrModelUnavailable
	}
	item := s.BYOKLogItem(token, modelName)
	attempts := 0
	committed := false
	committedEmit := func(payload []byte) error {
		committed = true
		return emit(payload)
	}
	var lastErr error
	var lastResult *ChatResult
	var lastRoute *model.BYOKRoute
	for i := range match.Routes {
		route := &match.Routes[i]
		attempts++
		routeCopy := *route
		lastRoute = &routeCopy
		result, err := s.ChatStream(ctx, byokChannel(route), item, req, committedEmit)
		lastResult = result
		if err == nil {
			return result, lastRoute, attempts, nil
		}
		lastErr = err
		if result != nil && !result.Usage.Empty() {
			return result, lastRoute, attempts, err
		}
		if committed || !common.IsRetryableUpstreamError(err) {
			return lastResult, lastRoute, attempts, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return lastResult, lastRoute, attempts, lastErr
}

// SettleBYOK stores the reused call-log row for a successful BYOK call. The
// platform charges nothing; measured tokens still extend the traffic-control
// TPM reservation.
func (s *Service) SettleBYOK(token *model.APIToken, plan *ChargePlan, item *model.Model, usage ChatUsage, trace CallTrace) error {
	if token == nil || item == nil {
		return nil
	}
	if plan == nil {
		plan = &ChargePlan{Source: BillingSourceBYOK, UserID: token.UserID}
	}
	s.recordCallTokenUsage(plan, usage)
	if trace.HTTPStatus == 0 {
		trace.HTTPStatus = callSuccessHTTPStatus
	}
	entry := s.usageLogEntry(token, plan, item, usage, trace, CallStatusSuccess, "", BillingSourceBYOK)
	entry.CostMicros = 0
	entry.ChargedMicros = 0
	return s.db.Create(&entry).Error
}

func (s *Service) byokFallbackMode(db *gorm.DB, userID int64) (string, error) {
	var setting model.BYOKSetting
	err := db.Where("user_id = ?", userID).First(&setting).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.BYOKFallbackOnly, nil
		}
		return "", err
	}
	if !model.IsBYOKFallbackMode(setting.FallbackMode) {
		return model.BYOKFallbackOnly, nil
	}
	return setting.FallbackMode, nil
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
	if input.Priority == nil {
		priority := defaultBYOKPrio
		if !creating && existing != nil {
			priority = existing.Priority
		}
		input.Priority = &priority
	}
	if *input.Priority < 0 || *input.Priority > maxBYOKPriority {
		return input, common.NewFieldError(400, "invalid_byok_priority", "Priority must be between 0 and 10000", map[string]string{"priority": "Use 0-10000"})
	}
	if input.Enabled == nil {
		enabled := true
		if !creating && existing != nil {
			enabled = existing.Enabled
		}
		input.Enabled = &enabled
	}
	models, err := parseBYOKModels(input.Models)
	if err != nil {
		return input, err
	}
	input.Models = models
	keys := make(map[string]struct{}, len(models))
	for _, name := range models {
		keys[strings.ToLower(name)] = struct{}{}
	}
	overrides := make(map[string]int64, len(input.FallbackModels))
	for rawKey, fallbackID := range input.FallbackModels {
		key := strings.ToLower(strings.TrimSpace(rawKey))
		if key == "" {
			continue
		}
		if _, ok := keys[key]; !ok {
			continue
		}
		overrides[key] = fallbackID
	}
	input.FallbackModels = overrides
	return input, nil
}

func parseBYOKModels(raw []string) ([]string, error) {
	models := make([]string, 0)
	seen := make(map[string]struct{})
	for _, entry := range raw {
		for part := range strings.FieldsFuncSeq(entry, func(r rune) bool {
			return unicode.IsSpace(r) || r == ','
		}) {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if !modelNamePattern.MatchString(name) {
				return nil, common.NewFieldError(400, "invalid_byok_model_name", "Model names may use letters, numbers or . _ : / @ + -", map[string]string{"models": "One model name is invalid"})
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			models = append(models, name)
		}
	}
	if len(models) == 0 {
		return nil, common.NewFieldError(400, "byok_models_required", "Add at least one model", map[string]string{"models": "Enter one or more model names separated by spaces"})
	}
	if len(models) > maxBYOKModels {
		return nil, common.NewFieldError(400, "too_many_byok_models", "A relay can serve at most 100 models", map[string]string{"models": "Use at most 100 models"})
	}
	return models, nil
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

func replaceBYOKModels(tx *gorm.DB, userID, byokID int64, modelNames []string) error {
	if err := tx.Where("user_id = ? AND byok_id = ?", userID, byokID).Delete(&model.BYOKModel{}).Error; err != nil {
		return err
	}
	rows := make([]model.BYOKModel, 0, len(modelNames))
	for _, name := range modelNames {
		rows = append(rows, model.BYOKModel{
			UserID:    userID,
			BYOKID:    byokID,
			ModelName: name,
			ModelKey:  strings.ToLower(name),
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

func (s *Service) validateBYOKMappings(tx *gorm.DB, userID int64, modelNames []string, overrides map[string]int64, fallbackMode string) error {
	if len(modelNames) == 0 {
		return nil
	}
	var existing []model.BYOKMapping
	if err := tx.Where("user_id = ?", userID).Find(&existing).Error; err != nil {
		return err
	}
	existingIDs := make(map[string]int64, len(existing))
	for _, item := range existing {
		existingIDs[item.ModelKey] = item.FallbackModelID
	}
	strict := fallbackMode == model.BYOKFallbackPlatform
	idsToValidate := make(map[int64]struct{})
	for _, name := range modelNames {
		key := strings.ToLower(strings.TrimSpace(name))
		override, overridden := overrides[key]
		if overridden {
			if override <= 0 {
				if strict {
					return byokFallbackRequiredError()
				}
				continue
			}
			idsToValidate[override] = struct{}{}
			continue
		}
		if strict {
			existingID := existingIDs[key]
			if existingID <= 0 {
				return byokFallbackRequiredError()
			}
			idsToValidate[existingID] = struct{}{}
		}
	}
	if len(idsToValidate) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(idsToValidate))
	for id := range idsToValidate {
		ids = append(ids, id)
	}
	var valid []int64
	if err := tx.Model(&model.Model{}).
		Where("id IN ? AND scope = ? AND status = ? AND type = ?",
			ids, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).
		Pluck("id", &valid).Error; err != nil {
		return err
	}
	if len(valid) != len(idsToValidate) {
		return common.NewFieldError(400, "invalid_byok_fallback_model", "Choose an active platform text model for every mapping", map[string]string{"fallback_models": "Choose an active platform text model"})
	}
	return nil
}

func byokFallbackRequiredError() error {
	return common.NewFieldError(400, "byok_fallback_required", "Map every BYOK model to a platform model to allow platform fallback", map[string]string{"fallback_models": "Choose a platform model for every model"})
}

func applyBYOKMappings(tx *gorm.DB, userID int64, modelNames []string, overrides map[string]int64) error {
	if len(overrides) == 0 {
		return nil
	}
	nameByKey := make(map[string]string, len(modelNames))
	for _, name := range modelNames {
		nameByKey[strings.ToLower(name)] = name
	}
	for key, fallbackID := range overrides {
		name, ok := nameByKey[key]
		if !ok {
			continue
		}
		if fallbackID <= 0 {
			if err := tx.Where("user_id = ? AND model_key = ?", userID, key).Delete(&model.BYOKMapping{}).Error; err != nil {
				return err
			}
			continue
		}
		row := model.BYOKMapping{
			UserID:          userID,
			ModelName:       name,
			ModelKey:        key,
			FallbackModelID: fallbackID,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "model_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"model_name", "fallback_model_id", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func pruneBYOKMappings(tx *gorm.DB, userID int64) error {
	var keys []string
	if err := tx.Model(&model.BYOKModel{}).Where("user_id = ?", userID).
		Distinct().Pluck("model_key", &keys).Error; err != nil {
		return err
	}
	query := tx.Where("user_id = ?", userID)
	if len(keys) > 0 {
		query = query.Where("model_key NOT IN ?", keys)
	}
	return query.Delete(&model.BYOKMapping{}).Error
}

func (s *Service) buildBYOKView(db *gorm.DB, userID int64, fallbackMode string) (*BYOKView, error) {
	var routes []model.BYOKRoute
	if err := db.Where("user_id = ?", userID).Order("priority ASC, id ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	var byokModels []model.BYOKModel
	if err := db.Where("user_id = ?", userID).Order("id ASC").Find(&byokModels).Error; err != nil {
		return nil, err
	}
	modelsByRoute := make(map[int64][]BYOKModelView, len(routes))
	for _, item := range byokModels {
		modelsByRoute[item.BYOKID] = append(modelsByRoute[item.BYOKID], BYOKModelView{Name: item.ModelName})
	}
	var mappings []model.BYOKMapping
	if err := db.Where("user_id = ?", userID).Find(&mappings).Error; err != nil {
		return nil, err
	}
	mappingByKey := make(map[string]model.BYOKMapping, len(mappings))
	fallbackIDs := make([]int64, 0, len(mappings))
	seenID := make(map[int64]struct{}, len(mappings))
	for _, item := range mappings {
		mappingByKey[item.ModelKey] = item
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
	views := make([]BYOKRouteView, 0, len(routes))
	for _, route := range routes {
		routeModels := modelsByRoute[route.ID]
		if routeModels == nil {
			routeModels = []BYOKModelView{}
		}
		for i := range routeModels {
			mapping, ok := mappingByKey[strings.ToLower(routeModels[i].Name)]
			if !ok || mapping.FallbackModelID <= 0 {
				continue
			}
			routeModels[i].FallbackModelID = mapping.FallbackModelID
			if target, ok := fallbackModels[mapping.FallbackModelID]; ok {
				routeModels[i].FallbackModelName = target.Name
				routeModels[i].FallbackModelDisplayName = target.DisplayName
			}
		}
		views = append(views, BYOKRouteView{
			ID:           route.ID,
			Name:         route.Name,
			Provider:     route.Provider,
			Protocol:     model.ChannelProtocolOrDefault(route.Protocol),
			BaseURL:      route.BaseURL,
			APIKeySuffix: route.APIKeySuffix,
			Enabled:      route.Enabled,
			Priority:     route.Priority,
			Models:       routeModels,
			CreatedAt:    route.CreatedAt,
			UpdatedAt:    route.UpdatedAt,
		})
	}
	return &BYOKView{FallbackMode: fallbackMode, Routes: views}, nil
}

func loadBYOKRouteView(db *gorm.DB, userID, routeID int64) (*BYOKRouteView, error) {
	var route model.BYOKRoute
	if err := db.Where("id = ? AND user_id = ?", routeID, userID).First(&route).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	mode, err := byokFallbackModeDB(db, userID)
	if err != nil {
		return nil, err
	}
	view, err := buildBYOKViewDB(db, userID, mode)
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

// Small wrappers keep view building usable from both Service methods and
// transaction-less loaders without pulling Service into the helper signature.
func byokFallbackModeDB(db *gorm.DB, userID int64) (string, error) {
	s := &Service{db: db}
	return s.byokFallbackMode(db, userID)
}

func buildBYOKViewDB(db *gorm.DB, userID int64, fallbackMode string) (*BYOKView, error) {
	s := &Service{db: db}
	return s.buildBYOKView(db, userID, fallbackMode)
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
