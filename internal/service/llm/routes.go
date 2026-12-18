package llm

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
)

const (
	maxSmartRouteNameLen     = 64
	maxSmartRouteDescription = 255
	maxSmartRouteTargets     = 50
	maxSmartRoutePriority    = 10000
	maxSmartRouteWeight      = 10000
)

// ResolveTokenModels expands a requested model name into the ordered models a
// call may use. A concrete catalog model resolves to itself; an active smart
// route resolves to its active target models. The returned route name is empty
// for a direct model call and otherwise carries the alias recorded on the call
// log.
//
// A token's allowed-model list applies to the requested name: allowing the
// route alias permits every target the administrator configured for it.
func (s *Service) ResolveTokenModels(token *model.APIToken, name string) ([]model.Model, string, error) {
	nameKey := strings.ToLower(strings.TrimSpace(name))
	if nameKey == "" {
		return nil, "", common.ErrModelUnavailable
	}
	var item model.Model
	err := s.db.Where("name_key = ? AND scope = ? AND status = ?",
		nameKey, model.ResourceScopePlatform, model.ResourceStatusActive).First(&item).Error
	if err == nil {
		if !tokenAllowsModel(token, item.NameKey) {
			return nil, "", common.ErrModelUnavailable
		}
		return []model.Model{item}, "", nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", err
	}

	var route model.SmartRoute
	err = s.db.Where("name_key = ? AND status = ?", nameKey, model.ResourceStatusActive).First(&route).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", common.ErrModelUnavailable
		}
		return nil, "", err
	}
	if !tokenAllowsModel(token, route.NameKey) {
		return nil, "", common.ErrModelUnavailable
	}
	items, err := s.routeModels(&route)
	if err != nil {
		return nil, "", err
	}
	return items, route.Name, nil
}

// routeModels loads the active target models of a route in call order. The
// order follows the route strategy; a weighted route draws its first target by
// weight and keeps the configured priority order for the rest.
func (s *Service) routeModels(route *model.SmartRoute) ([]model.Model, error) {
	ordered, targets, err := s.orderedRouteModels(route)
	if err != nil {
		return nil, err
	}
	return s.orderRouteModels(route, ordered, targets)
}

// orderedRouteModels loads the active target models in the administrator's
// configured priority order. Display views use this order so a weighted route
// does not appear reshuffled on every page load.
func (s *Service) orderedRouteModels(route *model.SmartRoute) ([]model.Model, []model.SmartRouteTarget, error) {
	var targets []model.SmartRouteTarget
	if err := s.db.Where("route_id = ? AND status = ?", route.ID, model.ResourceStatusActive).
		Order("priority ASC, weight DESC, id ASC").Find(&targets).Error; err != nil {
		return nil, nil, err
	}
	if len(targets) == 0 {
		return nil, nil, common.ErrModelUnavailable
	}
	ids := make([]int64, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.ModelID)
	}
	var models []model.Model
	if err := s.db.Where("id IN ? AND scope = ? AND status = ? AND type = ?",
		ids, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).
		Find(&models).Error; err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]model.Model, len(models))
	for _, item := range models {
		byID[item.ID] = item
	}
	ordered := make([]model.Model, 0, len(models))
	for _, target := range targets {
		if item, ok := byID[target.ModelID]; ok {
			ordered = append(ordered, item)
		}
	}
	if len(ordered) == 0 {
		return nil, nil, common.ErrModelUnavailable
	}
	return ordered, targets, nil
}

// weightedRouteOrder moves one weighted target to the front. The remaining
// targets stay in priority order so a failed first choice still falls back
// deterministically.
func weightedRouteOrder(items []model.Model, targets []model.SmartRouteTarget) []model.Model {
	weights := make(map[int64]int, len(targets))
	for _, target := range targets {
		weights[target.ModelID] = max(target.Weight, 1)
	}
	total := 0
	for _, item := range items {
		total += weights[item.ID]
	}
	if total <= 0 {
		return items
	}
	pick := rand.IntN(total)
	index := 0
	for i, item := range items {
		weight := weights[item.ID]
		if pick < weight {
			index = i
			break
		}
		pick -= weight
	}
	if index == 0 {
		return items
	}
	ordered := make([]model.Model, 0, len(items))
	ordered = append(ordered, items[index])
	ordered = append(ordered, items[:index]...)
	ordered = append(ordered, items[index+1:]...)
	return ordered
}

// orderRouteModels returns the target models in call order for the route
// strategy. The input is already in the configured priority order, which stays
// the fallback order for every strategy.
func (s *Service) orderRouteModels(route *model.SmartRoute, items []model.Model, targets []model.SmartRouteTarget) ([]model.Model, error) {
	switch normalizeSmartRouteStrategy(route.Strategy) {
	case model.SmartRouteStrategyRoundRobin:
		// Targets take turns in the configured order; the counter rotates the
		// start so every target is tried first in rotation.
		start := int(s.nextRouteRoundRobin(route.ID) % uint64(len(items)))
		rotated := make([]model.Model, 0, len(items))
		rotated = append(rotated, items[start:]...)
		rotated = append(rotated, items[:start]...)
		return rotated, nil
	case model.SmartRouteStrategyWeight:
		return weightedRouteOrder(items, targets), nil
	case model.SmartRouteStrategyStability:
		rates, err := s.routeSuccessRates(items)
		if err != nil {
			return nil, err
		}
		slices.SortStableFunc(items, func(a, b model.Model) int {
			return compareFloat(1-rates[a.ID], 1-rates[b.ID])
		})
		return items, nil
	default:
		return items, nil
	}
}

// routeSuccessRates aggregates the last hour of health probes per target
// model. A model without probes scores 0.5, matching channel routing.
func (s *Service) routeSuccessRates(items []model.Model) (map[int64]float64, error) {
	rates := make(map[int64]float64, len(items))
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		rates[item.ID] = 0.5
		ids = append(ids, item.ID)
	}
	since := time.Now().Add(-time.Hour)
	type row struct {
		ModelID   int64
		Total     int64
		Successes int64
	}
	var probes []row
	if err := s.db.Model(&model.ModelProbe{}).
		Select("model_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE success) AS successes").
		Where("model_id IN ? AND measured_at >= ?", ids, since).
		Group("model_id").Scan(&probes).Error; err != nil {
		return nil, err
	}
	for _, probe := range probes {
		if probe.Total > 0 {
			rates[probe.ModelID] = float64(probe.Successes) / float64(probe.Total)
		}
	}
	return rates, nil
}

// nextRouteRoundRobin advances the per-route rotation counter.
func (s *Service) nextRouteRoundRobin(routeID int64) uint64 {
	value, _ := s.routeRoundRobin.LoadOrStore(routeID, new(atomic.Uint64))
	return value.(*atomic.Uint64).Add(1) - 1
}

// normalizeSmartRouteStrategy maps the legacy weighted key to weight.
func normalizeSmartRouteStrategy(strategy string) string {
	if strategy == model.SmartRouteStrategyWeighted {
		return model.SmartRouteStrategyWeight
	}
	return strategy
}

// tokenAllowsModel reports whether a token may call a model or route name. An
// empty allowed-model list permits everything.
func tokenAllowsModel(token *model.APIToken, nameKey string) bool {
	if token == nil {
		return false
	}
	allowed := decodeAllowedModels(token.AllowedModels)
	if len(allowed) == 0 {
		return true
	}
	return slices.ContainsFunc(allowed, func(name string) bool {
		return strings.EqualFold(name, nameKey)
	})
}

// ChatRoute tries the candidate models in order and returns the first
// successful non-streaming response. Within a model it tries every active
// channel in the order the model's routing strategy resolves, so a retryable
// upstream failure falls back to the next channel before the next model. A
// failure is only retried when another upstream may plausibly answer; the
// returned attempt count feeds the call log.
func (s *Service) ChatRoute(ctx context.Context, token *model.APIToken, items []model.Model, req *dto.GeneralOpenAIRequest) (*ChatResult, *model.Model, *model.Channel, int, error) {
	if req == nil || len(items) == 0 {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	attempts := 0
	var lastErr error
	var lastItem *model.Model
	var lastChannel *model.Channel
	for i := range items {
		candidate := &items[i]
		lastItem = candidate
		channels, err := s.OrderChannelsForModel(candidate.ID)
		if err != nil {
			lastErr = err
			continue
		}
		tokens := s.EstimateTokensForRequest(candidate, req)
		for j := range channels {
			channel := &channels[j]
			lastChannel = channel
			if err := s.AllowChannelModel(channel.ID, candidate, tokens); err != nil {
				lastErr = err
				continue
			}
			attempts++
			result, err := s.ChatWithRequest(ctx, channel, candidate, req)
			if err == nil && result != nil && result.Response != nil {
				return result, candidate, channel, attempts, nil
			}
			if err == nil {
				err = common.ErrUpstream
			}
			lastErr = err
			if !common.IsRetryableUpstreamError(err) {
				return nil, lastItem, lastChannel, attempts, lastErr
			}
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return nil, lastItem, lastChannel, attempts, lastErr
}

// ChatCandidates relays a plain conversation over ordered candidate models,
// which is how the trial pages run a smart route. token may be nil for the
// public trial; the routed call then selects channels by the model's effective
// routing strategy and has no billing side effects of its own.
func (s *Service) ChatCandidates(ctx context.Context, token *model.APIToken, items []model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions) (*ChatResult, *model.Model, *model.Channel, int, error) {
	if len(items) == 0 {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	request, err := chatRequest(&items[0], messages, requestedTokens, options)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	return s.ChatRoute(ctx, token, items, request)
}

// ChatCandidatesStream relays a plain conversation over ordered candidate
// models as a stream, which is how the single-model and route trials stream
// answers. token may be nil for the public trial.
func (s *Service) ChatCandidatesStream(ctx context.Context, token *model.APIToken, items []model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions, emit ChatStreamEmitter) (*ChatResult, *model.Model, *model.Channel, int, error) {
	if len(items) == 0 || emit == nil {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	request, err := chatRequestWithStream(&items[0], messages, requestedTokens, options, true)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	return s.ChatRouteStream(ctx, token, items, request, emit)
}

// ChatRouteStream tries the candidate models in order and forwards the first
// usable stream. Within a model it tries every active channel in the resolved
// routing order. Once any chunk has been handed to emit the response is
// committed, so a later failure is returned instead of falling back. An
// attempt that already produced usage is also returned because it must be
// settled, never retried.
func (s *Service) ChatRouteStream(ctx context.Context, token *model.APIToken, items []model.Model, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter) (*ChatResult, *model.Model, *model.Channel, int, error) {
	if req == nil || emit == nil || len(items) == 0 {
		return nil, nil, nil, 0, common.ErrModelUnavailable
	}
	attempts := 0
	var lastErr error
	var lastResult *ChatResult
	var lastItem *model.Model
	var lastChannel *model.Channel
	committed := false
	committedEmit := func(payload []byte) error {
		committed = true
		return emit(payload)
	}
	for i := range items {
		candidate := &items[i]
		lastItem = candidate
		channels, err := s.OrderChannelsForModel(candidate.ID)
		if err != nil {
			lastErr = err
			continue
		}
		tokens := s.EstimateTokensForRequest(candidate, req)
		for j := range channels {
			channel := &channels[j]
			lastChannel = channel
			if err := s.AllowChannelModel(channel.ID, candidate, tokens); err != nil {
				lastErr = err
				continue
			}
			attempts++
			result, err := s.ChatStream(ctx, channel, candidate, req, committedEmit)
			lastResult = result
			if err == nil {
				return result, candidate, channel, attempts, nil
			}
			lastErr = err
			if result != nil && !result.Usage.Empty() {
				return result, candidate, channel, attempts, err
			}
			if committed || !common.IsRetryableUpstreamError(err) {
				return lastResult, lastItem, lastChannel, attempts, lastErr
			}
		}
	}
	if lastErr == nil {
		lastErr = common.ErrModelUnavailable
	}
	return lastResult, lastItem, lastChannel, attempts, lastErr
}

// ListSmartRoutes returns every smart route with its ordered targets.
func (s *Service) ListSmartRoutes(actor *model.User) ([]SmartRouteView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	var routes []model.SmartRoute
	if err := s.db.Order("name ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	return s.smartRouteViews(routes)
}

// CatalogRoutes returns active routes callers can use, for API-key model
// selectors and documentation. Routes with no usable target are omitted.
func (s *Service) CatalogRoutes() ([]CatalogRouteView, error) {
	var routes []model.SmartRoute
	if err := s.db.Where("status = ?", model.ResourceStatusActive).
		Order("name ASC").Find(&routes).Error; err != nil {
		return nil, err
	}
	views := make([]CatalogRouteView, 0, len(routes))
	for i := range routes {
		items, _, err := s.orderedRouteModels(&routes[i])
		if err != nil {
			if errors.Is(err, common.ErrModelUnavailable) {
				// A route with no usable target cannot serve a call, so it is not
				// advertised to callers.
				continue
			}
			return nil, err
		}
		views = append(views, *catalogRouteView(&routes[i], items))
	}
	return views, nil
}

// CatalogRoute resolves one active route for the public route trial page.
func (s *Service) CatalogRoute(routeID int64) (*CatalogRouteView, error) {
	_, _, _, view, err := s.loadRoute(routeID)
	return view, err
}

// TrialRoute resolves an active smart route for a trial call. A token that
// lists allowed models must be allowed the route alias explicitly; a nil token
// is the unauthenticated public trial and skips that check. The returned
// models are in call order for the route strategy, so a round robin or weighted
// route may start with a different target on every call.
func (s *Service) TrialRoute(token *model.APIToken, routeID int64) ([]model.Model, *CatalogRouteView, error) {
	route, items, targets, view, err := s.loadRoute(routeID)
	if err != nil {
		return nil, nil, err
	}
	if token != nil && !tokenAllowsModel(token, route.NameKey) {
		return nil, nil, common.ErrModelUnavailable
	}
	items, err = s.orderRouteModels(route, items, targets)
	if err != nil {
		return nil, nil, err
	}
	return items, view, nil
}

// loadRoute returns one active route with its targets in configured order.
func (s *Service) loadRoute(routeID int64) (*model.SmartRoute, []model.Model, []model.SmartRouteTarget, *CatalogRouteView, error) {
	if routeID <= 0 {
		return nil, nil, nil, nil, common.ErrModelUnavailable
	}
	var route model.SmartRoute
	if err := s.db.First(&route, routeID).Error; err != nil {
		return nil, nil, nil, nil, common.ErrModelUnavailable
	}
	if route.Status != model.ResourceStatusActive {
		return nil, nil, nil, nil, common.ErrModelUnavailable
	}
	items, targets, err := s.orderedRouteModels(&route)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return &route, items, targets, catalogRouteView(&route, items), nil
}

func catalogRouteView(route *model.SmartRoute, items []model.Model) *CatalogRouteView {
	targets := make([]CatalogRouteTargetView, 0, len(items))
	for _, item := range items {
		targets = append(targets, CatalogRouteTargetView{
			ModelID: item.ID, Name: item.Name, DisplayName: item.DisplayName,
		})
	}
	return &CatalogRouteView{
		ID:          route.ID,
		Name:        route.Name,
		DisplayName: route.DisplayName,
		Description: route.Description,
		Strategy:    normalizeSmartRouteStrategy(route.Strategy),
		Targets:     targets,
	}
}

// CreateSmartRoute stores an administrator-managed fallback route.
func (s *Service) CreateSmartRoute(actor *model.User, input SmartRouteInput, meta common.RequestMeta) (*SmartRouteView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	input, err := s.normalizeSmartRouteInput(input)
	if err != nil {
		return nil, err
	}
	if err := s.ensureRouteNameFree(input.Name, 0); err != nil {
		return nil, err
	}
	route := model.SmartRoute{
		Name:        input.Name,
		NameKey:     strings.ToLower(input.Name),
		DisplayName: input.DisplayName,
		Description: input.Description,
		Strategy:    input.Strategy,
		Status:      input.Status,
		CreatedBy:   actor.ID,
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&route).Error; err != nil {
			return err
		}
		return tx.Create(routeTargets(route.ID, input.Targets)).Error
	}); err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "smart_route.create", "smart_route", common.Itoa(route.ID), map[string]any{
		"name": route.Name, "strategy": route.Strategy, "targets": len(input.Targets),
	}, meta)
	views, err := s.smartRouteViews([]model.SmartRoute{route})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateSmartRoute replaces a route's settings and target list.
func (s *Service) UpdateSmartRoute(actor *model.User, routeID int64, input SmartRouteInput, meta common.RequestMeta) (*SmartRouteView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	input, err := s.normalizeSmartRouteInput(input)
	if err != nil {
		return nil, err
	}
	var route model.SmartRoute
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&route, routeID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if err := s.ensureRouteNameFree(input.Name, route.ID); err != nil {
			return err
		}
		if err := tx.Model(&route).Updates(map[string]any{
			"name":         input.Name,
			"name_key":     strings.ToLower(input.Name),
			"display_name": input.DisplayName,
			"description":  input.Description,
			"strategy":     input.Strategy,
			"status":       input.Status,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("route_id = ?", route.ID).Delete(&model.SmartRouteTarget{}).Error; err != nil {
			return err
		}
		if err := tx.Create(routeTargets(route.ID, input.Targets)).Error; err != nil {
			return err
		}
		route.Name = input.Name
		route.NameKey = strings.ToLower(input.Name)
		route.DisplayName = input.DisplayName
		route.Description = input.Description
		route.Strategy = input.Strategy
		route.Status = input.Status
		s.audit.Record(actor, nil, "smart_route.update", "smart_route", common.Itoa(route.ID), map[string]any{
			"name": route.Name, "strategy": route.Strategy, "targets": len(input.Targets),
		}, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	views, err := s.smartRouteViews([]model.SmartRoute{route})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// DeleteSmartRoute removes a route and its targets. Requests using the alias
// stop resolving immediately.
func (s *Service) DeleteSmartRoute(actor *model.User, routeID int64, meta common.RequestMeta) error {
	if _, _, err := adminScope(actor); err != nil {
		return err
	}
	var route model.SmartRoute
	if err := s.db.First(&route, routeID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("route_id = ?", route.ID).Delete(&model.SmartRouteTarget{}).Error; err != nil {
			return err
		}
		return tx.Delete(&route).Error
	}); err != nil {
		return err
	}
	s.audit.Record(actor, nil, "smart_route.delete", "smart_route", common.Itoa(route.ID), map[string]any{"name": route.Name}, meta)
	return nil
}

func (s *Service) smartRouteViews(routes []model.SmartRoute) ([]SmartRouteView, error) {
	if len(routes) == 0 {
		return []SmartRouteView{}, nil
	}
	routeIDs := make([]int64, 0, len(routes))
	for _, route := range routes {
		routeIDs = append(routeIDs, route.ID)
	}
	var targets []model.SmartRouteTarget
	if err := s.db.Where("route_id IN ?", routeIDs).
		Order("priority ASC, weight DESC, id ASC").Find(&targets).Error; err != nil {
		return nil, err
	}
	modelIDs := make([]int64, 0, len(targets))
	for _, target := range targets {
		modelIDs = append(modelIDs, target.ModelID)
	}
	var models []model.Model
	if len(modelIDs) > 0 {
		if err := s.db.Where("id IN ?", modelIDs).Find(&models).Error; err != nil {
			return nil, err
		}
	}
	byID := make(map[int64]model.Model, len(models))
	for _, item := range models {
		byID[item.ID] = item
	}
	grouped := make(map[int64][]SmartRouteTargetView, len(routes))
	for _, target := range targets {
		item, ok := byID[target.ModelID]
		if !ok {
			continue
		}
		grouped[target.RouteID] = append(grouped[target.RouteID], SmartRouteTargetView{
			ModelID:     item.ID,
			Name:        item.Name,
			DisplayName: item.DisplayName,
			Type:        item.Type,
			Status:      item.Status,
			Priority:    target.Priority,
			Weight:      target.Weight,
		})
	}
	views := make([]SmartRouteView, 0, len(routes))
	for _, route := range routes {
		items := grouped[route.ID]
		if items == nil {
			items = []SmartRouteTargetView{}
		}
		views = append(views, SmartRouteView{
			ID:          route.ID,
			Name:        route.Name,
			DisplayName: route.DisplayName,
			Description: route.Description,
			Strategy:    normalizeSmartRouteStrategy(route.Strategy),
			Status:      route.Status,
			Targets:     items,
			CreatedAt:   route.CreatedAt,
			UpdatedAt:   route.UpdatedAt,
		})
	}
	return views, nil
}

func (s *Service) normalizeSmartRouteInput(input SmartRouteInput) (SmartRouteInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if !modelNamePattern.MatchString(input.Name) || len([]rune(input.Name)) > maxSmartRouteNameLen {
		return input, common.NewFieldError(400, "invalid_smart_route_name", "Route name must use letters, numbers or . _ : / @ + -",
			map[string]string{"name": "Use letters, numbers or . _ : / @ + -"})
	}
	input.DisplayName = normalizeName(input.DisplayName, maxSmartRouteNameLen)
	if length := len([]rune(input.DisplayName)); length < 1 || length > maxSmartRouteNameLen {
		input.DisplayName = input.Name
	}
	input.Description = strings.TrimSpace(input.Description)
	if len([]rune(input.Description)) > maxSmartRouteDescription {
		return input, common.NewFieldError(400, "description_too_long", "Description is too long",
			map[string]string{"description": "Use at most 255 characters"})
	}
	input.Strategy = strings.ToLower(strings.TrimSpace(input.Strategy))
	if input.Strategy == "" {
		input.Strategy = model.SmartRouteStrategyPriority
	}
	input.Strategy = normalizeSmartRouteStrategy(input.Strategy)
	if !model.IsSmartRouteStrategy(input.Strategy) {
		return input, common.NewFieldError(400, "invalid_smart_route_strategy", "Choose a supported smart route strategy",
			map[string]string{"strategy": "Choose a supported strategy"})
	}
	input.Status = normalizeStatus(input.Status)
	if len(input.Targets) == 0 {
		return input, common.NewFieldError(400, "invalid_smart_route_target", "Add at least one target model",
			map[string]string{"targets": "Add at least one target model"})
	}
	if len(input.Targets) > maxSmartRouteTargets {
		return input, common.NewFieldError(400, "too_many_smart_route_targets", "A smart route can contain at most 50 models",
			map[string]string{"targets": "Use at most 50 models"})
	}
	seen := make(map[int64]struct{}, len(input.Targets))
	ids := make([]int64, 0, len(input.Targets))
	for i := range input.Targets {
		target := &input.Targets[i]
		if target.ModelID <= 0 {
			return input, common.NewFieldError(400, "invalid_smart_route_target", "Choose a target model",
				map[string]string{"targets": "Choose a target model"})
		}
		if _, ok := seen[target.ModelID]; ok {
			return input, common.NewFieldError(400, "duplicate_smart_route_target", "A model can only appear once in a route",
				map[string]string{"targets": "A model can only appear once"})
		}
		seen[target.ModelID] = struct{}{}
		ids = append(ids, target.ModelID)
		if target.Priority < 0 || target.Priority > maxSmartRoutePriority {
			return input, common.NewFieldError(400, "invalid_smart_route_priority", "Priority must be between 0 and 10000",
				map[string]string{"targets": "Use a priority between 0 and 10000"})
		}
		if target.Weight <= 0 || target.Weight > maxSmartRouteWeight {
			return input, common.NewFieldError(400, "invalid_smart_route_weight", "Weight must be between 1 and 10000",
				map[string]string{"targets": "Use a weight between 1 and 10000"})
		}
	}
	var models []model.Model
	if err := s.db.Where("id IN ? AND scope = ? AND status = ? AND type = ?",
		ids, model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText).
		Find(&models).Error; err != nil {
		return input, err
	}
	if len(models) != len(ids) {
		return input, common.NewFieldError(400, "smart_route_target_model_invalid", "Every target must be an active text model",
			map[string]string{"targets": "Choose active text models"})
	}
	slices.SortStableFunc(input.Targets, func(a, b SmartRouteTargetInput) int {
		if diff := cmp.Compare(a.Priority, b.Priority); diff != 0 {
			return diff
		}
		if diff := cmp.Compare(b.Weight, a.Weight); diff != 0 {
			return diff
		}
		return cmp.Compare(a.ModelID, b.ModelID)
	})
	return input, nil
}

// ensureRouteNameFree keeps route aliases distinct from each other and from
// catalog model names, so a request name always resolves to one meaning.
func (s *Service) ensureRouteNameFree(name string, excludeRouteID int64) error {
	nameKey := strings.ToLower(strings.TrimSpace(name))
	query := s.db.Model(&model.SmartRoute{}).Where("name_key = ?", nameKey)
	if excludeRouteID > 0 {
		query = query.Where("id <> ?", excludeRouteID)
	}
	var routeCount int64
	if err := query.Count(&routeCount).Error; err != nil {
		return err
	}
	var modelCount int64
	if err := s.db.Model(&model.Model{}).
		Where("name_key = ? AND scope = ?", nameKey, model.ResourceScopePlatform).
		Count(&modelCount).Error; err != nil {
		return err
	}
	if routeCount > 0 || modelCount > 0 {
		return common.NewFieldError(409, "smart_route_exists", "A model or smart route with this name already exists",
			map[string]string{"name": "A model or smart route with this name already exists"})
	}
	return nil
}

func routeTargets(routeID int64, targets []SmartRouteTargetInput) []model.SmartRouteTarget {
	items := make([]model.SmartRouteTarget, 0, len(targets))
	for _, target := range targets {
		items = append(items, model.SmartRouteTarget{
			RouteID:  routeID,
			ModelID:  target.ModelID,
			Priority: target.Priority,
			Weight:   target.Weight,
			Status:   model.ResourceStatusActive,
		})
	}
	return items
}
