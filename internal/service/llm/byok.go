package llm

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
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
	ID                       int64   `json:"id"`
	Name                     string  `json:"name"`
	FallbackModelID          int64   `json:"fallback_model_id"`
	FallbackModelName        string  `json:"fallback_model_name,omitempty"`
	FallbackModelDisplayName string  `json:"fallback_model_display_name,omitempty"`
	RPM                      int     `json:"rpm"`
	TPM                      int     `json:"tpm"`
	BillingMode              string  `json:"billing_mode"`
	InputPrice               float64 `json:"input_price"`
	OutputPrice              float64 `json:"output_price"`
	UnitPrice                float64 `json:"unit_price"`
	Currency                 string  `json:"currency"`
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

// BYOKSettingTargetView is one relay selected by the scheduling record along
// with its priority and weight.
type BYOKSettingTargetView struct {
	BYOKID   int64  `json:"byok_id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	Priority int    `json:"priority"`
	Weight   int    `json:"weight"`
}

// BYOKView is the complete BYOK configuration for one personal user: the
// single scheduling record, its selected relays, and every configured relay.
type BYOKView struct {
	Strategy           string                  `json:"strategy"`
	Enabled            bool                    `json:"enabled"`
	FallbackToPlatform bool                    `json:"fallback_to_platform"`
	Targets            []BYOKSettingTargetView `json:"targets"`
	Routes             []BYOKRouteView         `json:"routes"`
}

// BYOKModelInput is one custom model row on a BYOK relay form. FallbackModelID
// is mandatory so every unavailable BYOK call can fall back to the platform.
// RPM and TPM bound only BYOK-served calls; zero means unlimited. Pricing uses
// the same billing modes and units as platform models but only feeds the
// reference cost recorded in call logs.
type BYOKModelInput struct {
	Name            string  `json:"name"`
	FallbackModelID int64   `json:"fallback_model_id"`
	RPM             int     `json:"rpm"`
	TPM             int     `json:"tpm"`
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

// BYOKSettingTargetInput selects one relay in the user's scheduling record.
// Higher Priority is tried first; Weight applies to the weighted strategy and
// breaks priority ties.
type BYOKSettingTargetInput struct {
	BYOKID   int64
	Priority int
	Weight   int
}

// BYOKSettingsInput updates the user's single BYOK scheduling record. A nil
// pointer keeps the existing value so callers can change one field at a time.
// A nil Targets slice preserves the selected relays; a non-nil slice replaces
// them.
type BYOKSettingsInput struct {
	Strategy           string
	Enabled            *bool
	FallbackToPlatform *bool
	Targets            []BYOKSettingTargetInput
}

// BYOKCandidate is one enabled relay/model pair eligible to serve a request.
// Priority and Weight carry the scheduling record's target values.
type BYOKCandidate struct {
	Route    model.BYOKRoute
	Model    model.BYOKModel
	Priority int
	Weight   int
}

// BYOKMatch is the routing decision for a personal token request. The mapping
// is returned even when no relay is currently available, so the caller can
// fall back to FallbackModelID when FallbackToPlatform allows it.
type BYOKMatch struct {
	FallbackToPlatform bool
	FallbackModelID    int64
	Candidates         []BYOKCandidate
}

// GetBYOK returns the caller's scheduling record and configured relays.
func (s *Service) GetBYOK(actor *model.User) (*BYOKView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.buildBYOKView(s.db, userID)
}

// UpdateBYOKSettings updates the caller's single BYOK scheduling record: the
// relay switch strategy, whether BYOK routing is enabled, and whether
// unavailable BYOK calls fall back to the mapped platform model.
func (s *Service) UpdateBYOKSettings(actor *model.User, input BYOKSettingsInput, meta common.RequestMeta) (*BYOKView, error) {
	_, userID, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	current, err := loadBYOKSetting(s.db, userID)
	if err != nil {
		return nil, err
	}
	strategy := strings.ToLower(strings.TrimSpace(input.Strategy))
	if strategy == "" {
		strategy = current.Strategy
	}
	if strategy == model.BYOKStrategyWeighted {
		strategy = model.BYOKStrategyWeight
	}
	if !model.IsBYOKStrategy(strategy) || strategy == model.BYOKStrategyWeighted {
		return nil, common.NewFieldError(400, "invalid_byok_strategy", "Choose a supported BYOK strategy", map[string]string{"strategy": "Choose priority, round robin, weight or stability"})
	}
	enabled := current.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	fallback := current.FallbackToPlatform
	if input.FallbackToPlatform != nil {
		fallback = *input.FallbackToPlatform
	}
	targetCount := -1
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if input.Targets != nil {
			targets, err := normalizeBYOKSettingTargets(tx, userID, input.Targets)
			if err != nil {
				return err
			}
			if err := replaceBYOKSettingTargets(tx, userID, targets); err != nil {
				return err
			}
			targetCount = len(targets)
		}
		var existing model.BYOKSetting
		findErr := tx.Where("user_id = ?", userID).First(&existing).Error
		if findErr != nil {
			if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return findErr
			}
			if err := tx.Create(&model.BYOKSetting{UserID: userID}).Error; err != nil {
				return err
			}
		}
		// Explicit column updates avoid GORM replacing false values with the
		// schema defaults on insert.
		return tx.Model(&model.BYOKSetting{}).Where("user_id = ?", userID).Updates(map[string]any{
			"strategy":             strategy,
			"enabled":              enabled,
			"fallback_to_platform": fallback,
			"updated_at":           time.Now(),
		}).Error
	})
	if err != nil {
		return nil, err
	}
	audit := map[string]any{
		"strategy":             strategy,
		"enabled":              enabled,
		"fallback_to_platform": fallback,
	}
	if targetCount >= 0 {
		audit["targets"] = targetCount
	}
	s.audit.Record(actor, nil, "byok.settings_update", "byok", common.Itoa(userID), audit, meta)
	return s.GetBYOK(actor)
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
	s.audit.Record(actor, nil, "byok.create", "byok", common.Itoa(created.ID), map[string]any{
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
	s.audit.Record(actor, nil, "byok.update", "byok", common.Itoa(routeID), map[string]any{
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
	s.audit.Record(actor, nil, "byok.status", "byok", common.Itoa(routeID), map[string]any{"enabled": enabled}, meta)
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
		if err := tx.Where("user_id = ? AND byok_id = ?", userID, routeID).Delete(&model.BYOKSettingTarget{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ? AND user_id = ?", routeID, userID).Delete(&model.BYOKRoute{}).Error
	})
	if err != nil {
		return err
	}
	s.audit.Record(actor, nil, "byok.delete", "byok", common.Itoa(routeID), nil, meta)
	return nil
}

// MatchBYOK resolves the personal routing decision for a requested model.
// Organization tokens are never eligible. A nil result means no BYOK model row
// serves the name and normal platform routing should run. A non-nil result
// carries the mapped platform fallback model even when no relay is enabled.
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
	setting, err := loadBYOKSetting(s.db, token.UserID)
	if err != nil {
		return nil, err
	}
	match := &BYOKMatch{FallbackToPlatform: setting.FallbackToPlatform, FallbackModelID: fallbackID}
	if !setting.Enabled {
		return match, nil
	}
	var targets []model.BYOKSettingTarget
	if err := s.db.Where("user_id = ?", token.UserID).
		Order("priority DESC, weight DESC, id ASC").Find(&targets).Error; err != nil {
		return nil, err
	}
	routeIDs := make([]int64, 0, len(targets))
	for _, target := range targets {
		if _, ok := modelByRoute[target.BYOKID]; ok {
			routeIDs = append(routeIDs, target.BYOKID)
		}
	}
	if len(routeIDs) == 0 {
		return match, nil
	}
	var routes []model.BYOKRoute
	if err := s.db.Where("user_id = ? AND enabled = ? AND id IN ?", token.UserID, true, routeIDs).
		Find(&routes).Error; err != nil {
		return nil, err
	}
	routeByID := make(map[int64]model.BYOKRoute, len(routes))
	for _, route := range routes {
		routeByID[route.ID] = route
	}
	candidates := make([]BYOKCandidate, 0, len(targets))
	for _, target := range targets {
		route, ok := routeByID[target.BYOKID]
		if !ok {
			continue
		}
		modelRow, ok := modelByRoute[target.BYOKID]
		if !ok {
			continue
		}
		candidates = append(candidates, BYOKCandidate{
			Route: route, Model: modelRow, Priority: target.Priority, Weight: target.Weight,
		})
	}
	ordered, err := s.orderBYOKCandidates(token.UserID, nameKey, setting.Strategy, candidates)
	if err != nil {
		return nil, err
	}
	match.Candidates = ordered
	return match, nil
}

// orderBYOKCandidates arranges eligible relays according to the scheduling
// strategy. Priority order is the stable default (higher target priority first);
// weight uses weighted sampling without replacement; round robin rotates
// relays in name order; stability prefers the best recent BYOK success rate.
func (s *Service) orderBYOKCandidates(userID int64, modelKey, strategy string, candidates []BYOKCandidate) ([]BYOKCandidate, error) {
	if len(candidates) < 2 {
		return candidates, nil
	}
	switch strategy {
	case model.BYOKStrategyRoundRobin:
		slices.SortStableFunc(candidates, func(a, b BYOKCandidate) int {
			if a.Route.Name != b.Route.Name {
				return strings.Compare(a.Route.Name, b.Route.Name)
			}
			return compareInt64(a.Route.ID, b.Route.ID)
		})
		start := int(s.nextBYOKRoundRobin(userID, modelKey) % uint64(len(candidates)))
		if start > 0 {
			candidates = append(candidates[start:], candidates[:start]...)
		}
	case model.BYOKStrategyWeight:
		type weighted struct {
			candidate BYOKCandidate
			key       float64
		}
		items := make([]weighted, 0, len(candidates))
		for _, candidate := range candidates {
			weight := candidate.Weight
			if weight <= 0 {
				weight = 1
			}
			// Efraimidis-Spirakis: a relay with weight w gets key U^(1/w).
			// Sorting keys descending samples relays without replacement in
			// proportion to their weights.
			items = append(items, weighted{candidate: candidate, key: math.Pow(rand.Float64(), 1/float64(weight))})
		}
		slices.SortStableFunc(items, func(a, b weighted) int {
			if a.key != b.key {
				return compareFloat(b.key, a.key)
			}
			if a.candidate.Priority != b.candidate.Priority {
				return compareInt64(int64(b.candidate.Priority), int64(a.candidate.Priority))
			}
			return compareInt64(a.candidate.Route.ID, b.candidate.Route.ID)
		})
		for i := range items {
			candidates[i] = items[i].candidate
		}
	case model.BYOKStrategyStability:
		rates, err := s.byokRouteSuccessRates(userID, candidates)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(candidates, func(a, b BYOKCandidate) int {
			return compareFloat(rates[b.Route.ID], rates[a.Route.ID])
		})
	}
	return candidates, nil
}

// byokRouteSuccessRates aggregates the last hour of BYOK call logs per relay.
// A relay without recent calls scores 0.5, matching platform channel routing.
func (s *Service) byokRouteSuccessRates(userID int64, candidates []BYOKCandidate) (map[int64]float64, error) {
	rates := make(map[int64]float64, len(candidates))
	nameToID := make(map[string]int64, len(candidates))
	names := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		rates[candidate.Route.ID] = 0.5
		if _, ok := nameToID[candidate.Route.Name]; ok {
			continue
		}
		nameToID[candidate.Route.Name] = candidate.Route.ID
		names = append(names, candidate.Route.Name)
	}
	since := time.Now().Add(-time.Hour)
	type row struct {
		ChannelName string
		Total       int64
		Successes   int64
	}
	var rows []row
	if err := s.db.Model(&model.UsageLog{}).
		Select("channel_name, COUNT(*) AS total, SUM(CASE WHEN status = ? THEN 1 ELSE 0 END) AS successes", CallStatusSuccess).
		Where("user_id = ? AND billing_source = ? AND channel_name IN ? AND created_at >= ?",
			userID, BillingSourceBYOK, names, since).
		Group("channel_name").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if id, ok := nameToID[row.ChannelName]; ok && row.Total > 0 {
			rates[id] = float64(row.Successes) / float64(row.Total)
		}
	}
	return rates, nil
}

func (s *Service) nextBYOKRoundRobin(userID int64, modelKey string) uint64 {
	key := strconv.FormatInt(userID, 10) + ":" + modelKey
	value, _ := s.byokRoundRobin.LoadOrStore(key, new(atomic.Uint64))
	return value.(*atomic.Uint64).Add(1) - 1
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

// ChatBYOK tries each matching personal relay in strategy order. Retryable
// upstream failures and rate-limited candidates advance to the next relay;
// request-shape errors stop.
func (s *Service) ChatBYOK(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, plan *ChargePlan, promptTokens int) (*ChatResult, *model.BYOKRoute, *model.BYOKModel, int, error) {
	if req == nil || match == nil {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	if len(match.Candidates) == 0 {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	item := s.BYOKLogItem(token, modelName)
	attempts := 0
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
			continue
		}
		attempts++
		result, err := s.ChatWithRequest(ctx, byokChannel(&candidate.Route), item, req)
		if err == nil && result != nil && result.Response != nil {
			return result, lastRoute, lastModel, attempts, nil
		}
		if err == nil {
			err = common.ErrUpstream
		}
		lastErr = err
		if !common.IsRetryableUpstreamError(err) {
			return nil, lastRoute, lastModel, attempts, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return nil, lastRoute, lastModel, attempts, lastErr
}

// ChatBYOKStream is the streaming counterpart of ChatBYOK. Once a chunk has
// been emitted or the provider produced usage, the call is committed and no
// other relay is tried.
func (s *Service) ChatBYOKStream(ctx context.Context, token *model.APIToken, match *BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter, plan *ChargePlan, promptTokens int) (*ChatResult, *model.BYOKRoute, *model.BYOKModel, int, error) {
	if req == nil || emit == nil || match == nil {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	if len(match.Candidates) == 0 {
		return nil, nil, nil, 0, common.ErrModelUnavailable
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
	var lastModel *model.BYOKModel
	for i := range match.Candidates {
		candidate := &match.Candidates[i]
		routeCopy := candidate.Route
		lastRoute = &routeCopy
		modelCopy := candidate.Model
		lastModel = &modelCopy
		if !s.allowBYOKModel(candidate.Route.ID, candidate.Model, promptTokens, plan) {
			lastErr = common.ErrRateLimited
			continue
		}
		attempts++
		result, err := s.ChatStream(ctx, byokChannel(&candidate.Route), item, req, committedEmit)
		lastResult = result
		if err == nil {
			return result, lastRoute, lastModel, attempts, nil
		}
		lastErr = err
		if result != nil && !result.Usage.Empty() {
			return result, lastRoute, lastModel, attempts, err
		}
		if committed || !common.IsRetryableUpstreamError(err) {
			return lastResult, lastRoute, lastModel, attempts, err
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return lastResult, lastRoute, lastModel, attempts, lastErr
}

// allowBYOKModel reserves one attempt against the relay/model's BYOK-only
// RPM/TPM budget. A zero limit disables that dimension. On success the TPM
// key is recorded on the plan so settlement can add the measured completion
// tokens. Platform traffic counters are never touched.
func (s *Service) allowBYOKModel(routeID int64, modelRow model.BYOKModel, promptTokens int, plan *ChargePlan) bool {
	if s.limiter == nil || (modelRow.RPM <= 0 && modelRow.TPM <= 0) {
		return true
	}
	base := strconv.FormatInt(routeID, 10) + ":" + modelRow.ModelKey
	rpmKey := "byok:rpm:" + base
	tpmKey := "byok:tpm:" + base
	checks := []common.RateCheck{
		{Key: rpmKey, Limit: modelRow.RPM, Weight: 1},
		{Key: tpmKey, Limit: modelRow.TPM, Weight: promptTokens},
	}
	if s.limiter.AllowBatch(checks, time.Minute) >= 0 {
		return false
	}
	if plan != nil && modelRow.TPM > 0 {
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
	return s.db.Create(&entry).Error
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

func loadBYOKSetting(db *gorm.DB, userID int64) (*model.BYOKSetting, error) {
	var row model.BYOKSetting
	err := db.Where("user_id = ?", userID).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &model.BYOKSetting{
				UserID:             userID,
				Strategy:           model.BYOKStrategyPriority,
				Enabled:            true,
				FallbackToPlatform: true,
			}, nil
		}
		return nil, err
	}
	row.Strategy = strings.ToLower(strings.TrimSpace(row.Strategy))
	if row.Strategy == model.BYOKStrategyWeighted {
		row.Strategy = model.BYOKStrategyWeight
	}
	if !model.IsBYOKStrategy(row.Strategy) {
		row.Strategy = model.BYOKStrategyPriority
	}
	return &row, nil
}

func normalizeBYOKSettingTargets(tx *gorm.DB, userID int64, raw []BYOKSettingTargetInput) ([]BYOKSettingTargetInput, error) {
	if len(raw) > maxBYOKRoutes {
		return nil, common.NewFieldError(400, "too_many_byok_targets", "You can select at most 20 BYOK relays", map[string]string{"targets": "Select at most 20 relays"})
	}
	targets := make([]BYOKSettingTargetInput, 0, len(raw))
	seen := make(map[int64]struct{}, len(raw))
	ids := make([]int64, 0, len(raw))
	for _, entry := range raw {
		if entry.BYOKID <= 0 {
			return nil, byokInvalidTargetError()
		}
		if _, ok := seen[entry.BYOKID]; ok {
			return nil, common.NewFieldError(400, "duplicate_byok_target", "A relay can only appear once in the scheduling strategy", map[string]string{"targets": "Remove the duplicate relay"})
		}
		seen[entry.BYOKID] = struct{}{}
		if entry.Priority < 0 || entry.Priority > maxBYOKPriority {
			return nil, common.NewFieldError(400, "invalid_byok_priority", "Priority must be between 0 and 10000", map[string]string{"targets": "Use 0-10000"})
		}
		if entry.Weight < 1 || entry.Weight > maxBYOKWeight {
			return nil, common.NewFieldError(400, "invalid_byok_weight", "Weight must be between 1 and 10000", map[string]string{"targets": "Use 1-10000"})
		}
		ids = append(ids, entry.BYOKID)
		targets = append(targets, BYOKSettingTargetInput{
			BYOKID: entry.BYOKID, Priority: entry.Priority, Weight: entry.Weight,
		})
	}
	if len(ids) == 0 {
		return targets, nil
	}
	var count int64
	if err := tx.Model(&model.BYOKRoute{}).Where("user_id = ? AND id IN ?", userID, ids).Count(&count).Error; err != nil {
		return nil, err
	}
	if int(count) != len(ids) {
		return nil, byokInvalidTargetError()
	}
	return targets, nil
}

func byokInvalidTargetError() error {
	return common.NewFieldError(400, "invalid_byok_target", "Choose one of your BYOK relays", map[string]string{"targets": "Choose one of your BYOK relays"})
}

func replaceBYOKSettingTargets(tx *gorm.DB, userID int64, targets []BYOKSettingTargetInput) error {
	if err := tx.Where("user_id = ?", userID).Delete(&model.BYOKSettingTarget{}).Error; err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}
	rows := make([]model.BYOKSettingTarget, 0, len(targets))
	for _, entry := range targets {
		rows = append(rows, model.BYOKSettingTarget{
			UserID: userID, BYOKID: entry.BYOKID, Priority: entry.Priority, Weight: entry.Weight,
		})
	}
	return tx.Create(&rows).Error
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
		if entry.RPM < 0 || entry.RPM > settingspkg.MaxTrafficRPM {
			return nil, common.NewFieldError(400, "invalid_byok_rpm", "RPM must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000"})
		}
		if entry.TPM < 0 || entry.TPM > settingspkg.MaxTrafficTPM {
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
// model row: tokens, images or seconds, prices bounded to the shared maximum
// and currency limited to CNY or USD. An omitted mode defaults to tokens and an
// omitted currency defaults to CNY.
func normalizeBYOKPricing(entry BYOKModelInput) (BYOKModelInput, error) {
	entry.BillingMode = strings.ToLower(strings.TrimSpace(entry.BillingMode))
	if entry.BillingMode == "" {
		entry.BillingMode = model.BillingModeToken
	}
	switch entry.BillingMode {
	case model.BillingModeToken, model.BillingModeImage, model.BillingModeDuration:
	default:
		return entry, common.NewFieldError(400, "invalid_billing_mode", "Choose a supported billing mode", map[string]string{"billing_mode": "Choose tokens, images or seconds"})
	}
	if entry.InputPrice < 0 || entry.InputPrice > maxModelPrice || entry.OutputPrice < 0 || entry.OutputPrice > maxModelPrice {
		return entry, common.NewFieldError(400, "invalid_price", "Price must be between 0 and 10000000", map[string]string{"input_price": "Use a price between 0 and 10000000"})
	}
	if entry.UnitPrice < 0 || entry.UnitPrice > maxModelPrice {
		return entry, common.NewFieldError(400, "invalid_unit_price", "Unit price must be between 0 and 10000000", map[string]string{"unit_price": "Use a price between 0 and 10000000"})
	}
	entry.Currency = strings.ToUpper(strings.TrimSpace(entry.Currency))
	if entry.Currency == "" {
		entry.Currency = "CNY"
	}
	if entry.Currency != "CNY" && entry.Currency != "USD" {
		return entry, common.NewFieldError(400, "invalid_currency", "Currency must be CNY or USD", map[string]string{"currency": "Choose CNY or USD"})
	}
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

func (s *Service) buildBYOKView(db *gorm.DB, userID int64) (*BYOKView, error) {
	setting, err := loadBYOKSetting(db, userID)
	if err != nil {
		return nil, err
	}
	var routes []model.BYOKRoute
	if err := db.Where("user_id = ?", userID).Order("id ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	var targetRows []model.BYOKSettingTarget
	if err := db.Where("user_id = ?", userID).
		Order("priority DESC, weight DESC, id ASC").Find(&targetRows).Error; err != nil {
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
	routeByID := make(map[int64]model.BYOKRoute, len(routes))
	views := make([]BYOKRouteView, 0, len(routes))
	for _, route := range routes {
		routeByID[route.ID] = route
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
	targets := make([]BYOKSettingTargetView, 0, len(targetRows))
	for _, target := range targetRows {
		route, ok := routeByID[target.BYOKID]
		if !ok {
			continue
		}
		targets = append(targets, BYOKSettingTargetView{
			BYOKID:   target.BYOKID,
			Name:     route.Name,
			Provider: route.Provider,
			Enabled:  route.Enabled,
			Priority: target.Priority,
			Weight:   target.Weight,
		})
	}
	return &BYOKView{
		Strategy:           setting.Strategy,
		Enabled:            setting.Enabled,
		FallbackToPlatform: setting.FallbackToPlatform,
		Targets:            targets,
		Routes:             views,
	}, nil
}

func loadBYOKRouteView(db *gorm.DB, userID, routeID int64) (*BYOKRouteView, error) {
	s := &Service{db: db}
	view, err := s.buildBYOKView(db, userID)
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
