package llm

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

const (
	maxChatMessages = 20
	maxChatContent  = 8000
	maxChatTotal    = 16000
)

// ListCatalog returns every active platform model on the public plaza. A
// model appears once even when several channels serve it. Channels and models
// are configured exclusively by platform administrators, so organization and
// personal models are never exposed.
func (s *Service) ListCatalog() ([]CatalogModelView, error) {
	var models []model.Model
	if err := s.db.Model(&model.Model{}).
		Where("scope = ? AND status = ?", model.ResourceScopePlatform, model.ResourceStatusActive).
		Where(`EXISTS (
			SELECT 1 FROM channel_models cm
			JOIN channels c ON c.id = cm.channel_id
			WHERE cm.model_id = models.id AND cm.status = ? AND c.status = ?
		)`, model.ResourceStatusActive, model.ResourceStatusActive).
		Order("display_name ASC, name ASC").Find(&models).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(models))
	for _, item := range models {
		ids = append(ids, item.ID)
	}
	providers, protocols, counts, err := s.modelChannelSummary(ids)
	if err != nil {
		return nil, err
	}
	seriesNames, err := s.seriesNames()
	if err != nil {
		return nil, err
	}
	views := make([]CatalogModelView, 0, len(models))
	for _, item := range models {
		views = append(views, makeCatalogModelView(&item, providers[item.ID], protocols[item.ID], counts[item.ID], seriesNames[item.SeriesID]))
	}
	return views, nil
}

// modelChannelSummary returns the first active provider, protocol and active
// channel count for each model.
func (s *Service) modelChannelSummary(modelIDs []int64) (map[int64]string, map[int64]string, map[int64]int, error) {
	providers := make(map[int64]string, len(modelIDs))
	protocols := make(map[int64]string, len(modelIDs))
	counts := make(map[int64]int, len(modelIDs))
	if len(modelIDs) == 0 {
		return providers, protocols, counts, nil
	}
	type row struct {
		ModelID  int64
		Provider string
		Protocol string
	}
	var rows []row
	if err := s.db.Table("channel_models AS cm").
		Select("cm.model_id, c.provider, c.protocol").
		Joins("JOIN channels AS c ON c.id = cm.channel_id").
		Where("cm.model_id IN ? AND cm.status = ? AND c.status = ?", modelIDs, model.ResourceStatusActive, model.ResourceStatusActive).
		Order("cm.priority DESC, cm.weight DESC, cm.ratio ASC, cm.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, nil, nil, err
	}
	for _, item := range rows {
		if _, ok := providers[item.ModelID]; !ok {
			providers[item.ModelID] = item.Provider
			protocols[item.ModelID] = item.Protocol
		}
		counts[item.ModelID]++
	}
	return providers, protocols, counts, nil
}

func makeCatalogModelView(item *model.Model, provider, protocol string, channelCount int, seriesName string) CatalogModelView {
	return CatalogModelView{
		ID:               item.ID,
		Scope:            item.Scope,
		Name:             item.Name,
		DisplayName:      item.DisplayName,
		Description:      item.Description,
		Type:             item.Type,
		SeriesID:         item.SeriesID,
		SeriesName:       seriesName,
		Labels:           item.Labels,
		Provider:         provider,
		ProviderCategory: model.ChannelProviderCategory(provider),
		Protocol:         model.ChannelProtocolOrDefault(protocol),
		InputPrice:       item.InputPrice,
		OutputPrice:      item.OutputPrice,
		BillingMode:      item.BillingMode,
		UnitPrice:        item.UnitPrice,
		Currency:         item.Currency,
		ContextLength:    item.ContextLength,
		MaxOutput:        item.MaxOutput,
		RPM:              item.RPM,
		TPM:              item.TPM,
		ChannelCount:     channelCount,
		OrganizationID:   item.OrganizationID,
		OrganizationName: "",
	}
}

// channelRoutingMetric aggregates recent health observations for one channel
// serving a model.
type channelRoutingMetric struct {
	probes    int64
	successes int64
}

func (m channelRoutingMetric) successRate() float64 {
	if m.probes == 0 {
		return 0.5
	}
	return float64(m.successes) / float64(m.probes)
}

// SelectChannelForModel returns the first channel in the failover order for a
// model. Callers that can retry use OrderChannelsForModel instead.
func (s *Service) SelectChannelForModel(modelID int64) (*model.Channel, error) {
	channels, err := s.OrderChannelsForModel(modelID)
	if err != nil {
		return nil, err
	}
	return &channels[0], nil
}

// OrderChannelsForModel returns the active channels serving a model in the
// order the effective routing strategy says to try them. The model's own
// policy wins; without one the operations default strategy applies. The full
// list is the failover order, so callers retry the next channel after a
// retryable upstream failure.
func (s *Service) OrderChannelsForModel(modelID int64) ([]model.Channel, error) {
	policy := s.enabledRoutingPolicy(modelID)
	query := s.db.Model(&model.Channel{}).
		Joins("JOIN channel_models AS cm ON cm.channel_id = channels.id").
		Where("cm.model_id = ? AND cm.status = ? AND channels.status = ?",
			modelID, model.ResourceStatusActive, model.ResourceStatusActive)
	if policy != nil {
		// An enabled policy only considers the channels selected for scheduling.
		query = query.Where("cm.scheduled = ?", true)
	}
	var candidates []model.Channel
	if err := query.Find(&candidates).Error; err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, common.ErrModelUnavailable
	}
	links, err := s.modelChannelLinks(modelID)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		channel  model.Channel
		priority int
		weight   int
		ratio    float64
		key      float64
	}
	items := make([]candidate, 0, len(candidates))
	for _, channel := range candidates {
		link := links[channel.ID]
		ratio := link.Ratio
		if ratio <= 0 {
			ratio = 1
		}
		items = append(items, candidate{
			channel:  channel,
			priority: link.Priority,
			weight:   link.Weight,
			ratio:    ratio,
		})
	}
	byPriority := func(a, b candidate) int {
		if a.priority != b.priority {
			return b.priority - a.priority
		}
		if a.weight != b.weight {
			return b.weight - a.weight
		}
		if a.ratio != b.ratio {
			return compareFloat(a.ratio, b.ratio)
		}
		return compareInt64(a.channel.ID, b.channel.ID)
	}
	strategy := model.ModelRoutingAuto
	if policy != nil {
		strategy = policy.Strategy
	}
	switch strategy {
	case model.ModelRoutingRoundRobin:
		// Round robin ignores priority and weight: the selected channels take
		// turns in a stable name order, and the counter rotates the start.
		slices.SortStableFunc(items, func(a, b candidate) int {
			if a.channel.Name != b.channel.Name {
				return strings.Compare(a.channel.Name, b.channel.Name)
			}
			return compareInt64(a.channel.ID, b.channel.ID)
		})
		start := int(s.nextRoundRobin(modelID) % uint64(len(items)))
		items = append(items[start:], items[:start]...)
	case model.ModelRoutingWeight:
		for index := range items {
			weight := items[index].weight
			if weight <= 0 {
				weight = 1
			}
			// Efraimidis-Spirakis: a channel with weight w gets key U^(1/w).
			// Sorting keys descending samples channels without replacement in
			// proportion to their weights.
			items[index].key = math.Pow(rand.Float64(), 1/float64(weight))
		}
		slices.SortStableFunc(items, func(a, b candidate) int {
			if a.key != b.key {
				return compareFloat(b.key, a.key)
			}
			return byPriority(a, b)
		})
	case model.ModelRoutingPriority:
		slices.SortStableFunc(items, byPriority)
	case model.ModelRoutingStability, model.ModelRoutingAuto:
		metrics, err := s.channelRoutingMetrics(modelID)
		if err != nil {
			return nil, err
		}
		score := func(item candidate) float64 {
			metric := metrics[item.channel.ID]
			if strategy == model.ModelRoutingStability {
				return 1 - metric.successRate()
			}
			return float64(s.channelInflight(item.channel.ID))*100 + (1-metric.successRate())*1000
		}
		slices.SortStableFunc(items, func(a, b candidate) int {
			if left, right := score(a), score(b); left != right {
				return compareFloat(left, right)
			}
			return byPriority(a, b)
		})
	default:
		slices.SortStableFunc(items, byPriority)
	}
	channels := make([]model.Channel, 0, len(items))
	for _, item := range items {
		channels = append(channels, item.channel)
	}
	return channels, nil
}

// enabledRoutingPolicy returns the model policy only when it is enabled and
// carries a real strategy. A missing or disabled policy means automatic
// routing across all active channels.
func (s *Service) enabledRoutingPolicy(modelID int64) *model.ModelRoutingPolicy {
	var policy model.ModelRoutingPolicy
	if err := s.db.Where("model_id = ?", modelID).First(&policy).Error; err != nil {
		return nil
	}
	if !policy.Enabled || !model.IsModelRoutingStrategy(policy.Strategy) || policy.Strategy == model.ModelRoutingAuto {
		return nil
	}
	return &policy
}

// nextRoundRobin advances the per-model rotation counter.
func (s *Service) nextRoundRobin(modelID int64) uint64 {
	value, _ := s.roundRobin.LoadOrStore(modelID, new(atomic.Uint64))
	return value.(*atomic.Uint64).Add(1) - 1
}

// modelChannelLinks maps a channel to its settings for one model.
func (s *Service) modelChannelLinks(modelID int64) (map[int64]model.ChannelModel, error) {
	var links []model.ChannelModel
	if err := s.db.Where("model_id = ? AND status = ?", modelID, model.ResourceStatusActive).
		Find(&links).Error; err != nil {
		return nil, err
	}
	result := make(map[int64]model.ChannelModel, len(links))
	for _, link := range links {
		result[link.ChannelID] = link
	}
	return result, nil
}

// channelModelLink returns the active settings of one channel-model pair, or
// nil when the pair is not linked. Callers fall back to the catalog model.
func (s *Service) channelModelLink(channelID, modelID int64) (*model.ChannelModel, error) {
	var link model.ChannelModel
	result := s.db.Where("channel_id = ? AND model_id = ? AND status = ?",
		channelID, modelID, model.ResourceStatusActive).Limit(1).Find(&link)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &link, nil
}

// channelRoutingMetrics gathers the last hour of health probes for a model.
func (s *Service) channelRoutingMetrics(modelID int64) (map[int64]channelRoutingMetric, error) {
	since := time.Now().Add(-time.Hour)
	type probeRow struct {
		ChannelID int64
		Total     int64
		Successes int64
	}
	var probes []probeRow
	if err := s.probeDB().Model(&model.ModelProbe{}).
		Select("channel_id, COUNT(*) AS total, "+s.probeSuccessExpr()+" AS successes").
		Where("model_id = ? AND measured_at >= ?", modelID, since).
		Group("channel_id").Scan(&probes).Error; err != nil {
		return nil, err
	}
	metrics := make(map[int64]channelRoutingMetric, len(probes))
	for _, item := range probes {
		metrics[item.ChannelID] = channelRoutingMetric{probes: item.Total, successes: item.Successes}
	}
	return metrics, nil
}

// channelInflight returns how many calls are running on a channel.
func (s *Service) channelInflight(channelID int64) int64 {
	value, ok := s.inflight.Load(channelID)
	if !ok {
		return 0
	}
	return value.(*atomic.Int64).Load()
}

// trackChannel increments the in-flight count for a channel and returns the
// matching release function.
func (s *Service) trackChannel(channelID int64) func() {
	value, _ := s.inflight.LoadOrStore(channelID, new(atomic.Int64))
	counter := value.(*atomic.Int64)
	counter.Add(1)
	return func() { counter.Add(-1) }
}

func compareFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// CatalogModel resolves one platform model for the plaza.
func (s *Service) CatalogModel(modelID int64) (*CatalogModelView, *model.Model, *model.Channel, error) {
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		return nil, nil, nil, common.ErrModelUnavailable
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive {
		return nil, nil, nil, common.ErrModelUnavailable
	}
	channel, err := s.SelectChannelForModel(item.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	_, _, counts, err := s.modelChannelSummary([]int64{item.ID})
	if err != nil {
		return nil, nil, nil, err
	}
	seriesNames, err := s.seriesNames()
	if err != nil {
		return nil, nil, nil, err
	}
	view := makeCatalogModelView(&item, channel.Provider, channel.Protocol, counts[item.ID], seriesNames[item.SeriesID])
	return &view, &item, channel, nil
}

// ListTrialModels returns the platform models a signed-in user can call with
// one of their personal API keys.
func (s *Service) ListTrialModels() ([]CatalogModelView, error) {
	return s.ListCatalog()
}

// TrialModelForToken resolves one platform model the selected API token is
// allowed to call. The console trial uses the exact model chosen by the user.
func (s *Service) TrialModelForToken(token *model.APIToken, modelID int64) (*CatalogModelView, *model.Model, *model.Channel, error) {
	if token == nil || modelID <= 0 {
		return nil, nil, nil, common.ErrModelUnavailable
	}
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		return nil, nil, nil, common.ErrModelUnavailable
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive {
		return nil, nil, nil, common.ErrModelUnavailable
	}
	allowed := decodeAllowedModels(token.AllowedModels)
	if len(allowed) > 0 {
		permitted := false
		for _, name := range allowed {
			if strings.EqualFold(name, item.NameKey) {
				permitted = true
				break
			}
		}
		if !permitted {
			return nil, nil, nil, common.ErrModelUnavailable
		}
	}
	channel, err := s.SelectChannelForModel(item.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	_, _, counts, err := s.modelChannelSummary([]int64{item.ID})
	if err != nil {
		return nil, nil, nil, err
	}
	seriesNames, err := s.seriesNames()
	if err != nil {
		return nil, nil, nil, err
	}
	view := makeCatalogModelView(&item, channel.Provider, channel.Protocol, counts[item.ID], seriesNames[item.SeriesID])
	return &view, &item, channel, nil
}

// ChatOptions holds optional generation parameters for trial and comparison
// calls. A nil field is left out of the upstream request so the provider
// applies its own default.
type ChatOptions struct {
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"top_p,omitempty"`
	FrequencyPenalty *float64 `json:"frequency_penalty,omitempty"`
	PresencePenalty  *float64 `json:"presence_penalty,omitempty"`
	Seed             *int64   `json:"seed,omitempty"`
}

const (
	maxChatTemperature = 2
	maxChatPenalty     = 2
	maxChatSeed        = 2147483647
)

func normalizeChatOptions(options ChatOptions) (ChatOptions, error) {
	var normalized ChatOptions
	if options.Temperature != nil {
		value := *options.Temperature
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > maxChatTemperature {
			return ChatOptions{}, common.NewFieldError(400, "invalid_temperature", "Temperature must be between 0 and 2", map[string]string{"temperature": "Use a value from 0 to 2"})
		}
		normalized.Temperature = &value
	}
	if options.TopP != nil {
		value := *options.TopP
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
			return ChatOptions{}, common.NewFieldError(400, "invalid_top_p", "Top P must be between 0 and 1", map[string]string{"top_p": "Use a value from 0 to 1"})
		}
		normalized.TopP = &value
	}
	if options.FrequencyPenalty != nil {
		value := *options.FrequencyPenalty
		if math.IsNaN(value) || math.IsInf(value, 0) || value < -maxChatPenalty || value > maxChatPenalty {
			return ChatOptions{}, common.NewFieldError(400, "invalid_frequency_penalty", "Frequency penalty must be between -2 and 2", map[string]string{"frequency_penalty": "Use a value from -2 to 2"})
		}
		normalized.FrequencyPenalty = &value
	}
	if options.PresencePenalty != nil {
		value := *options.PresencePenalty
		if math.IsNaN(value) || math.IsInf(value, 0) || value < -maxChatPenalty || value > maxChatPenalty {
			return ChatOptions{}, common.NewFieldError(400, "invalid_presence_penalty", "Presence penalty must be between -2 and 2", map[string]string{"presence_penalty": "Use a value from -2 to 2"})
		}
		normalized.PresencePenalty = &value
	}
	if options.Seed != nil {
		value := *options.Seed
		if value < 0 || value > maxChatSeed {
			return ChatOptions{}, common.NewFieldError(400, "invalid_seed", "Seed must be a whole number between 0 and 2147483647", map[string]string{"seed": "Use a whole number from 0 to 2147483647"})
		}
		normalized.Seed = &value
	}
	return normalized, nil
}

// Chat relays a plain text conversation and is used by the trial console, the
// health monitor and the probes. Gateway traffic uses ChatWithRequest or
// ChatStream directly so the full OpenAI request shape is preserved.
func (s *Service) Chat(ctx context.Context, channel *model.Channel, item *model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions) (*ChatResult, error) {
	if channel == nil || item == nil {
		return nil, common.ErrModelUnavailable
	}
	request, err := chatRequest(item, messages, requestedTokens, options)
	if err != nil {
		return nil, err
	}
	return s.ChatWithRequest(ctx, channel, item, request)
}

// TrialChatRequest builds the OpenAI request shape for a console trial call.
// BYOK calls use it too, with a synthetic model entry, before any platform
// model is resolved.
func (s *Service) TrialChatRequest(item *model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions, stream bool) (*dto.GeneralOpenAIRequest, error) {
	return chatRequestWithStream(item, messages, requestedTokens, options, stream)
}

// chatRequest normalizes a plain conversation into the OpenAI request shape
// used by trial calls. ChatRoute rewrites the model name for each candidate, so
// the first model only supplies the output ceiling here.
func chatRequest(item *model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions) (*dto.GeneralOpenAIRequest, error) {
	return chatRequestWithStream(item, messages, requestedTokens, options, false)
}

// chatRequestWithStream builds the trial request shape. Streaming asks the
// provider for a usage chunk too, so the trial can still report token usage
// after the response has been streamed to the browser.
func chatRequestWithStream(item *model.Model, messages []ChatMessage, requestedTokens int, options ChatOptions, stream bool) (*dto.GeneralOpenAIRequest, error) {
	normalized, err := normalizeChatMessages(messages)
	if err != nil {
		return nil, err
	}
	if requestedTokens < 0 || requestedTokens > maxRequestedOutputTokens {
		return nil, common.NewFieldError(400, "invalid_max_tokens", "Max tokens must be between 1 and 200000", map[string]string{"max_tokens": "Use at most 200000 tokens"})
	}
	normalizedOptions, err := normalizeChatOptions(options)
	if err != nil {
		return nil, err
	}
	request := &dto.GeneralOpenAIRequest{
		Model:            item.Name,
		Messages:         make([]dto.Message, 0, len(normalized)),
		Temperature:      normalizedOptions.Temperature,
		TopP:             normalizedOptions.TopP,
		FrequencyPenalty: normalizedOptions.FrequencyPenalty,
		PresencePenalty:  normalizedOptions.PresencePenalty,
	}
	for _, message := range normalized {
		request.Messages = append(request.Messages, dto.Message{Role: message.Role, Content: message.Content})
	}
	if normalizedOptions.Seed != nil {
		seed := float64(*normalizedOptions.Seed)
		request.Seed = &seed
	}
	if requestedTokens > 0 {
		limit := uint(clampOutputTokens(item, requestedTokens))
		request.MaxTokens = &limit
	}
	if stream {
		request.Stream = new(true)
		request.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}
	return request, nil
}

func normalizeChatMessages(messages []ChatMessage) ([]ChatMessage, error) {
	if len(messages) == 0 {
		return nil, common.NewFieldError(400, "invalid_messages", "Enter a message first", map[string]string{"messages": "Enter a message"})
	}
	if len(messages) > maxChatMessages {
		return nil, common.NewFieldError(400, "too_many_messages", "A conversation is limited to 20 messages", map[string]string{"messages": "Start a new conversation"})
	}
	normalized := make([]ChatMessage, 0, len(messages))
	total := 0
	for _, message := range messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role != "system" && role != "user" && role != "assistant" {
			return nil, common.NewFieldError(400, "invalid_messages", "Message role is invalid", map[string]string{"messages": "Message role is invalid"})
		}
		content := strings.TrimSpace(message.Content)
		length := len([]rune(content))
		if length == 0 {
			return nil, common.NewFieldError(400, "invalid_messages", "Message content is empty", map[string]string{"messages": "Enter a message"})
		}
		if length > maxChatContent {
			return nil, common.NewFieldError(400, "message_too_long", "A message is limited to 8000 characters", map[string]string{"messages": "Shorten your message"})
		}
		total += length
		if total > maxChatTotal {
			return nil, common.NewFieldError(400, "conversation_too_long", "The conversation is too long", map[string]string{"messages": "Start a new conversation"})
		}
		normalized = append(normalized, ChatMessage{Role: role, Content: content})
	}
	return normalized, nil
}

// chatMaxTokens returns the completion budget used by pre-flight estimates.
// Gateway calls no longer apply a small product cap; the value follows the
// model ceiling and the client request.
func chatMaxTokens(item *model.Model, requested int) int {
	if requested > 0 {
		return clampOutputTokens(item, requested)
	}
	if item != nil && item.MaxOutput > 0 {
		return min(item.MaxOutput, maxRequestedOutputTokens)
	}
	return defaultEstimateTokens
}

func openAIEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

func anthropicEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch {
	case strings.HasSuffix(base, "/messages"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/messages"
	default:
		return base + "/v1/messages"
	}
}
