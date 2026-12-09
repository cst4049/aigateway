package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

const (
	maxChatMessages = 20
	maxChatContent  = 8000
	maxChatTotal    = 16000
	maxUpstreamBody = 4 << 20
)

// ListCatalog returns every active platform model on the public plaza. A
// model appears once even when several channels serve it. Channels and models
// are configured exclusively by platform administrators, so organization and
// personal models are never exposed.
func (s *LLMService) ListCatalog() ([]CatalogModelView, error) {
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
	providers, counts, err := s.modelChannelSummary(ids)
	if err != nil {
		return nil, err
	}
	views := make([]CatalogModelView, 0, len(models))
	for _, item := range models {
		views = append(views, makeCatalogModelView(&item, providers[item.ID], counts[item.ID]))
	}
	return views, nil
}

// modelChannelSummary returns the first active provider and active channel
// count for each model.
func (s *LLMService) modelChannelSummary(modelIDs []int64) (map[int64]string, map[int64]int, error) {
	providers := make(map[int64]string, len(modelIDs))
	counts := make(map[int64]int, len(modelIDs))
	if len(modelIDs) == 0 {
		return providers, counts, nil
	}
	type row struct {
		ModelID  int64
		Provider string
	}
	var rows []row
	if err := s.db.Table("channel_models AS cm").
		Select("cm.model_id, c.provider").
		Joins("JOIN channels AS c ON c.id = cm.channel_id").
		Where("cm.model_id IN ? AND cm.status = ? AND c.status = ?", modelIDs, model.ResourceStatusActive, model.ResourceStatusActive).
		Order("c.priority DESC, c.weight DESC, cm.ratio ASC, cm.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, item := range rows {
		if _, ok := providers[item.ModelID]; !ok {
			providers[item.ModelID] = item.Provider
		}
		counts[item.ModelID]++
	}
	return providers, counts, nil
}

func makeCatalogModelView(item *model.Model, provider string, channelCount int) CatalogModelView {
	return CatalogModelView{
		ID:               item.ID,
		Scope:            item.Scope,
		Name:             item.Name,
		DisplayName:      item.DisplayName,
		Description:      item.Description,
		Type:             item.Type,
		Labels:           item.Labels,
		Provider:         provider,
		InputPrice:       item.InputPrice,
		OutputPrice:      item.OutputPrice,
		BillingMode:      item.BillingMode,
		UnitPrice:        item.UnitPrice,
		Currency:         item.Currency,
		ContextLength:    item.ContextLength,
		MaxOutput:        item.MaxOutput,
		ChannelCount:     channelCount,
		OrganizationID:   item.OrganizationID,
		OrganizationName: "",
	}
}

// channelRoutingMetric aggregates recent observations for one channel serving
// a model. Probe data records health measurements; usage data records real
// traffic and includes the token throughput of successful calls.
type channelRoutingMetric struct {
	probes        int64
	successes     int64
	avgLatencyMS  float64
	tokens        int64
	latencyMillis int64
	inflight      int64
}

func (m channelRoutingMetric) successRate() float64 {
	if m.probes == 0 {
		return 0.5
	}
	return float64(m.successes) / float64(m.probes)
}

func (m channelRoutingMetric) tokensPerSecond() float64 {
	if m.latencyMillis <= 0 {
		return 0
	}
	return float64(m.tokens) / (float64(m.latencyMillis) / 1000)
}

// SelectChannelForModel picks an active channel serving a model according to
// the token's routing strategy. Price compares the effective upstream price
// (purchase discount times the model ratio). Latency, stability, throughput and
// auto use the last hour of probes and real traffic; auto additionally prefers
// channels without calls in flight. Round robin picks a random active channel
// and priority keeps the legacy priority/weight order.
func (s *LLMService) SelectChannelForModel(modelID int64, strategy string) (*model.Channel, error) {
	var candidates []model.Channel
	if err := s.db.Model(&model.Channel{}).
		Joins("JOIN channel_models AS cm ON cm.channel_id = channels.id").
		Where("cm.model_id = ? AND cm.status = ? AND channels.status = ?",
			modelID, model.ResourceStatusActive, model.ResourceStatusActive).
		Find(&candidates).Error; err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, ErrModelUnavailable
	}
	if strategy == model.TokenRoutingRoundRobin {
		return &candidates[rand.IntN(len(candidates))], nil
	}
	ratios := s.modelChannelRatios(modelID)
	price := func(channel model.Channel) float64 {
		ratio := ratios[channel.ID]
		if ratio <= 0 {
			ratio = 1
		}
		discount := channel.PurchaseDiscount
		if discount <= 0 {
			discount = 1
		}
		return discount * ratio
	}
	byPriority := func(a, b model.Channel) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		if a.Weight != b.Weight {
			return b.Weight - a.Weight
		}
		if price(a) != price(b) {
			return compareFloat(price(a), price(b))
		}
		return compareInt64(a.ID, b.ID)
	}
	switch strategy {
	case model.TokenRoutingPrice:
		slices.SortStableFunc(candidates, func(a, b model.Channel) int {
			if price(a) != price(b) {
				return compareFloat(price(a), price(b))
			}
			return byPriority(a, b)
		})
	case model.TokenRoutingLatency, model.TokenRoutingStability,
		model.TokenRoutingThroughput, model.TokenRoutingAuto:
		metrics, err := s.channelRoutingMetrics(modelID)
		if err != nil {
			return nil, err
		}
		score := func(channel model.Channel) float64 {
			metric := metrics[channel.ID]
			switch strategy {
			case model.TokenRoutingLatency:
				if metric.probes == 0 {
					return 1e9
				}
				return metric.avgLatencyMS
			case model.TokenRoutingStability:
				return 1 - metric.successRate()
			case model.TokenRoutingThroughput:
				return -metric.tokensPerSecond()
			default: // auto
				latency := metric.avgLatencyMS
				if metric.probes == 0 {
					latency = 1200
				}
				return latency + float64(metric.inflight)*150 + (1-metric.successRate())*3000
			}
		}
		slices.SortStableFunc(candidates, func(a, b model.Channel) int {
			if left, right := score(a), score(b); left != right {
				return compareFloat(left, right)
			}
			return byPriority(a, b)
		})
	default:
		slices.SortStableFunc(candidates, byPriority)
	}
	return &candidates[0], nil
}

// modelChannelRatios maps a channel to the price ratio it charges for a model.
func (s *LLMService) modelChannelRatios(modelID int64) map[int64]float64 {
	type row struct {
		ChannelID int64
		Ratio     float64
	}
	var rows []row
	_ = s.db.Model(&model.ChannelModel{}).
		Select("channel_id, ratio").
		Where("model_id = ? AND status = ?", modelID, model.ResourceStatusActive).
		Scan(&rows).Error
	ratios := make(map[int64]float64, len(rows))
	for _, item := range rows {
		ratios[item.ChannelID] = item.Ratio
	}
	return ratios
}

// channelRoutingMetrics gathers the last hour of health probes and real usage
// for a model, plus the calls currently in flight on each channel.
func (s *LLMService) channelRoutingMetrics(modelID int64) (map[int64]channelRoutingMetric, error) {
	since := time.Now().Add(-time.Hour)
	metrics := make(map[int64]channelRoutingMetric)
	type probeRow struct {
		ChannelID  int64
		Total      int64
		Successes  int64
		AvgLatency float64
	}
	var probes []probeRow
	if err := s.db.Model(&model.ModelProbe{}).
		Select("channel_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE success) AS successes, COALESCE(AVG(latency_ms), 0) AS avg_latency").
		Where("model_id = ? AND measured_at >= ?", modelID, since).
		Group("channel_id").Scan(&probes).Error; err != nil {
		return nil, err
	}
	for _, item := range probes {
		metrics[item.ChannelID] = channelRoutingMetric{
			probes: item.Total, successes: item.Successes, avgLatencyMS: item.AvgLatency,
		}
	}
	type usageRow struct {
		ChannelID  int64
		Tokens     int64
		LatencySum int64
	}
	var usage []usageRow
	if err := s.db.Model(&model.UsageLog{}).
		Select("channel_id, COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens, COALESCE(SUM(latency_millis), 0) AS latency_sum").
		Where("model_id = ? AND status = ? AND created_at >= ?", modelID, "success", since).
		Group("channel_id").Scan(&usage).Error; err != nil {
		return nil, err
	}
	for _, item := range usage {
		metric := metrics[item.ChannelID]
		metric.tokens = item.Tokens
		metric.latencyMillis = item.LatencySum
		metrics[item.ChannelID] = metric
	}
	for channelID := range metrics {
		metric := metrics[channelID]
		metric.inflight = s.channelInflight(channelID)
		metrics[channelID] = metric
	}
	return metrics, nil
}

// channelInflight returns how many calls are running on a channel.
func (s *LLMService) channelInflight(channelID int64) int64 {
	value, ok := s.inflight.Load(channelID)
	if !ok {
		return 0
	}
	return value.(*atomic.Int64).Load()
}

// trackChannel increments the in-flight count for a channel and returns the
// matching release function.
func (s *LLMService) trackChannel(channelID int64) func() {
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
func (s *LLMService) CatalogModel(modelID int64) (*CatalogModelView, *model.Model, *model.Channel, error) {
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		return nil, nil, nil, ErrModelUnavailable
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive {
		return nil, nil, nil, ErrModelUnavailable
	}
	channel, err := s.SelectChannelForModel(item.ID, model.TokenRoutingPriority)
	if err != nil {
		return nil, nil, nil, err
	}
	_, counts, err := s.modelChannelSummary([]int64{item.ID})
	if err != nil {
		return nil, nil, nil, err
	}
	view := makeCatalogModelView(&item, channel.Provider, counts[item.ID])
	return &view, &item, channel, nil
}

// ListTrialModels returns the platform models a signed-in user can call with
// one of their personal API keys.
func (s *LLMService) ListTrialModels() ([]CatalogModelView, error) {
	return s.ListCatalog()
}

// TrialModelForToken resolves one platform model the selected API token is
// allowed to call. The console trial uses the exact model chosen by the user.
func (s *LLMService) TrialModelForToken(token *model.APIToken, modelID int64) (*CatalogModelView, *model.Model, *model.Channel, error) {
	if token == nil || modelID <= 0 {
		return nil, nil, nil, ErrModelUnavailable
	}
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		return nil, nil, nil, ErrModelUnavailable
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive {
		return nil, nil, nil, ErrModelUnavailable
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
			return nil, nil, nil, ErrModelUnavailable
		}
	}
	channel, err := s.SelectChannelForModel(item.ID, token.RoutingStrategy)
	if err != nil {
		return nil, nil, nil, err
	}
	_, counts, err := s.modelChannelSummary([]int64{item.ID})
	if err != nil {
		return nil, nil, nil, err
	}
	view := makeCatalogModelView(&item, channel.Provider, counts[item.ID])
	return &view, &item, channel, nil
}

// Chat relays a plain text conversation and is used by the trial console, the
// health monitor and the probes. Gateway traffic uses ChatWithRequest or
// ChatStream directly so the full OpenAI request shape is preserved.
func (s *LLMService) Chat(ctx context.Context, channel *model.Channel, item *model.Model, messages []ChatMessage, requestedTokens int) (*ChatResult, error) {
	if channel == nil || item == nil {
		return nil, ErrModelUnavailable
	}
	request, err := chatRequest(item, messages, requestedTokens)
	if err != nil {
		return nil, err
	}
	return s.ChatWithRequest(ctx, channel, item, request)
}

// chatRequest normalizes a plain conversation into the OpenAI request shape
// used by trial calls. ChatRoute rewrites the model name for each candidate, so
// the first model only supplies the output ceiling here.
func chatRequest(item *model.Model, messages []ChatMessage, requestedTokens int) (*dto.GeneralOpenAIRequest, error) {
	normalized, err := normalizeChatMessages(messages)
	if err != nil {
		return nil, err
	}
	request := &dto.GeneralOpenAIRequest{
		Model:    item.Name,
		Messages: make([]dto.Message, 0, len(normalized)),
	}
	for _, message := range normalized {
		request.Messages = append(request.Messages, dto.Message{Role: message.Role, Content: message.Content})
	}
	if requestedTokens > 0 {
		limit := uint(clampOutputTokens(item, requestedTokens))
		request.MaxTokens = &limit
	}
	return request, nil
}

// postUpstream sends one JSON request to a channel and returns the 2xx body and
// its status. Credentials are passed as headers and never logged.
func (s *LLMService) postUpstream(ctx context.Context, channel *model.Channel, endpoint string, body []byte, headers map[string]string) ([]byte, int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	response, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			log.Printf("channel %d request timed out: %v", channel.ID, err)
			return nil, 0, "", NewError(504, "upstream_timeout", "The model provider did not respond in time")
		}
		log.Printf("channel %d request failed: %v", channel.ID, err)
		return nil, 0, "", ErrUpstream
	}
	defer response.Body.Close()
	upstreamRequestID := upstreamResponseRequestID(response.Header)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		log.Printf("channel %d upstream returned HTTP %d", channel.ID, response.StatusCode)
		return nil, response.StatusCode, upstreamRequestID, &Error{
			Status:            502,
			Code:              "upstream_error",
			Message:           fmt.Sprintf("The model provider returned HTTP %d", response.StatusCode),
			UpstreamStatus:    response.StatusCode,
			UpstreamRequestID: upstreamRequestID,
		}
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, maxUpstreamBody))
	if err != nil {
		log.Printf("channel %d response read failed: %v", channel.ID, err)
		return nil, response.StatusCode, upstreamRequestID, ErrUpstream
	}
	return payload, response.StatusCode, upstreamRequestID, nil
}

// upstreamResponseRequestID extracts the provider's own request id from the
// common response headers. It is stored on the call log for cross-system
// tracing and is empty when the provider sends none.
func upstreamResponseRequestID(header http.Header) string {
	for _, key := range []string{"x-request-id", "request-id", "x-oneapi-request-id", "openai-request-id"} {
		if value := strings.TrimSpace(header.Get(key)); value != "" {
			return truncateRunes(value, 128)
		}
	}
	return ""
}

func normalizeChatMessages(messages []ChatMessage) ([]ChatMessage, error) {
	if len(messages) == 0 {
		return nil, NewFieldError(400, "invalid_messages", "Enter a message first", map[string]string{"messages": "Enter a message"})
	}
	if len(messages) > maxChatMessages {
		return nil, NewFieldError(400, "too_many_messages", "A conversation is limited to 20 messages", map[string]string{"messages": "Start a new conversation"})
	}
	normalized := make([]ChatMessage, 0, len(messages))
	total := 0
	for _, message := range messages {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role != "system" && role != "user" && role != "assistant" {
			return nil, NewFieldError(400, "invalid_messages", "Message role is invalid", map[string]string{"messages": "Message role is invalid"})
		}
		content := strings.TrimSpace(message.Content)
		length := len([]rune(content))
		if length == 0 {
			return nil, NewFieldError(400, "invalid_messages", "Message content is empty", map[string]string{"messages": "Enter a message"})
		}
		if length > maxChatContent {
			return nil, NewFieldError(400, "message_too_long", "A message is limited to 8000 characters", map[string]string{"messages": "Shorten your message"})
		}
		total += length
		if total > maxChatTotal {
			return nil, NewFieldError(400, "conversation_too_long", "The conversation is too long", map[string]string{"messages": "Start a new conversation"})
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
