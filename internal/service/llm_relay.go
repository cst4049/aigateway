package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/convmeta"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/google/uuid"
)

const (
	// maxRequestedOutputTokens is a safety bound for client supplied output
	// budgets. It protects the fixed-point billing math and the upstream from
	// absurd values without imposing a product-level truncation limit.
	maxRequestedOutputTokens = 200_000
	// defaultClaudeMaxTokens is used when a Claude model has no configured
	// MaxOutput. The Messages API requires max_tokens on every request.
	defaultClaudeMaxTokens = 8192
	// defaultEstimateTokens is the completion budget used by pre-flight cost
	// estimates when neither the client nor the model specifies one.
	defaultEstimateTokens = 4096
	// maxStreamDuration bounds one streaming call while still allowing long
	// generations that would exceed the non-streaming request timeout.
	maxStreamDuration = 30 * time.Minute
	// maxStreamLineBytes bounds one SSE line from an upstream provider.
	maxStreamLineBytes = 4 << 20
)

// maxTokenCount mirrors the int32 range used by upstream usage accounting.
const maxTokenCount = math.MaxInt32

// ChatStreamEmitter receives one complete OpenAI chat.completion.chunk payload
// (JSON, without the SSE "data:" prefix). Returning an error stops the stream,
// which happens when the downstream client disconnects.
type ChatStreamEmitter func(payload []byte) error

// chatProviderFormat maps an org-portal channel provider to the relaykit
// protocol the upstream speaks.
func chatProviderFormat(provider string) types.RelayFormat {
	switch provider {
	case model.ChannelProviderAnthropic:
		return types.RelayFormatClaude
	case model.ChannelProviderGemini:
		return types.RelayFormatGemini
	default:
		return types.RelayFormatOpenAI
	}
}

// ChatWithRequest relays one OpenAI-compatible chat completion request and
// returns the complete OpenAI-format response. It is the non-streaming entry
// used by the API gateway, trial chat and probes.
func (s *LLMService) ChatWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest) (*ChatResult, error) {
	return s.relay(ctx, channel, item, req, nil)
}

// ChatStream relays one streaming chat completion request. Every converted
// OpenAI chunk is handed to emit; the returned result carries the aggregated
// usage so the caller can settle billing after the stream ends.
func (s *LLMService) ChatStream(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter) (*ChatResult, error) {
	if emit == nil {
		return nil, NewError(400, "invalid_request", "A stream emitter is required")
	}
	return s.relay(ctx, channel, item, req, emit)
}

func (s *LLMService) relay(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter) (*ChatResult, error) {
	if channel == nil || item == nil || req == nil {
		return nil, ErrModelUnavailable
	}
	release := s.trackChannel(channel.ID)
	defer release()
	if s.box == nil {
		return nil, ErrChannelCredential
	}
	apiKey, err := s.box.Open(channel.APIKeyEncrypted)
	if err != nil {
		// Usually means the deployment secret changed after the channel was
		// saved, so the stored ciphertext can no longer be decrypted.
		log.Printf("channel %d credential decrypt failed: %v", channel.ID, err)
		return nil, ErrChannelCredential
	}

	provider := normalizeChatProvider(channel.Provider)
	stream := emit != nil
	clientIncludeUsage := req.StreamOptions != nil && req.StreamOptions.IncludeUsage
	link, err := s.channelModelLink(channel.ID, item.ID)
	if err != nil {
		log.Printf("channel %d model %d link lookup failed: %v", channel.ID, item.ID, err)
		return nil, err
	}
	upstreamModel := item.Name
	if link != nil && strings.TrimSpace(link.UpstreamModel) != "" {
		upstreamModel = strings.TrimSpace(link.UpstreamModel)
	}
	prepared := prepareRelayRequest(req, item, provider, stream, upstreamModel)
	info := relayMeta(channel, item, stream, upstreamModel)
	target := chatProviderFormat(provider)
	converted, err := relayconvert.ConvertRequest(ctx, info, target, prepared)
	if err != nil {
		log.Printf("channel %d request conversion to %s failed: %v", channel.ID, target, err)
		return nil, NewError(400, "unsupported_request", "The request cannot be translated to the model provider protocol")
	}
	body, err := json.Marshal(converted.Value)
	if err != nil {
		log.Printf("channel %d request encoding failed: %v", channel.ID, err)
		return nil, ErrUpstream
	}
	endpoint := providerEndpoint(channel, upstreamModel, provider, stream)
	headers := providerHeaders(provider, apiKey, stream)

	if stream {
		return s.relayStream(ctx, channel, item, provider, target, endpoint, body, headers, info, prepared, emit, clientIncludeUsage)
	}
	return s.relayOnce(ctx, channel, item, provider, target, endpoint, body, headers, info, prepared)
}

// relayOnce performs a non-streaming upstream call and converts the answer
// back to the OpenAI chat completion format.
func (s *LLMService) relayOnce(ctx context.Context, channel *model.Channel, item *model.Model, provider string, target types.RelayFormat, endpoint string, body []byte, headers map[string]string, info *convmeta.Values, prepared *dto.GeneralOpenAIRequest) (*ChatResult, error) {
	payload, upstreamStatus, upstreamRequestID, err := s.postUpstream(ctx, channel, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	response, err := decodeRelayResponse(provider, payload)
	if err != nil {
		log.Printf("channel %d returned an invalid %s payload (%d bytes): %v", channel.ID, provider, len(payload), err)
		return nil, ErrUpstream
	}
	converted, err := relayconvert.ConvertResponse(ctx, info, types.RelayFormatOpenAI, response)
	if err != nil {
		log.Printf("channel %d response conversion from %s failed: %v", channel.ID, target, err)
		return nil, ErrUpstream
	}
	result, ok := converted.Value.(*dto.OpenAITextResponse)
	if !ok || result == nil {
		log.Printf("channel %d response conversion produced %T", channel.ID, converted.Value)
		return nil, ErrUpstream
	}
	normalizeOpenAIResponse(result, item.Name)
	usage := chatUsageFromDTO(converted.Usage)
	if usage.Empty() {
		usage = chatUsageFromDTO(&result.Usage)
	}
	if usage.Empty() {
		usage = estimateRequestUsage(prepared, result)
	}
	if len(result.Choices) == 0 {
		return nil, NewError(502, "upstream_empty", "The model provider returned an empty response")
	}
	return &ChatResult{
		Content:           firstChoiceContent(result),
		Model:             result.Model,
		Usage:             usage,
		UpstreamStatus:    upstreamStatus,
		UpstreamRequestID: upstreamRequestID,
		Response:          result,
	}, nil
}

// relayStream forwards an upstream SSE stream and converts each frame into an
// OpenAI chat.completion.chunk. Usage is aggregated for billing even when the
// client disconnects mid-stream.
func (s *LLMService) relayStream(ctx context.Context, channel *model.Channel, item *model.Model, provider string, target types.RelayFormat, endpoint string, body []byte, headers map[string]string, info *convmeta.Values, prepared *dto.GeneralOpenAIRequest, emit ChatStreamEmitter, includeUsage bool) (*ChatResult, error) {
	streamCtx, cancel := context.WithTimeout(ctx, maxStreamDuration)
	defer cancel()

	request, err := http.NewRequestWithContext(streamCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := s.streamClient.Do(request)
	if err != nil {
		if streamCtx.Err() != nil {
			log.Printf("channel %d stream request timed out: %v", channel.ID, err)
			return nil, NewError(504, "upstream_timeout", "The model provider did not respond in time")
		}
		log.Printf("channel %d stream request failed: %v", channel.ID, err)
		return nil, ErrUpstream
	}
	defer response.Body.Close()
	upstreamRequestID := upstreamResponseRequestID(response.Header)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		preview := readUpstreamError(response.Body)
		log.Printf("channel %d upstream returned HTTP %d: %s", channel.ID, response.StatusCode, preview)
		return nil, &Error{
			Status:            502,
			Code:              "upstream_error",
			Message:           fmt.Sprintf("The model provider returned HTTP %d", response.StatusCode),
			UpstreamStatus:    response.StatusCode,
			UpstreamRequestID: upstreamRequestID,
		}
	}

	streamID := relayCompletionID()
	created := time.Now().Unix()
	state, err := relayconvert.NewResponseStreamState(target, types.RelayFormatOpenAI, relayconvert.ResponseStreamOptions{
		ID:           streamID,
		Model:        item.Name,
		Created:      created,
		IncludeUsage: includeUsage,
	})
	if err != nil {
		log.Printf("channel %d stream state for %s failed: %v", channel.ID, target, err)
		return nil, ErrUpstream
	}

	var content strings.Builder
	var billable strings.Builder
	emitted := false
	sawUsageChunk := false
	var streamErr error
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64<<10), maxStreamLineBytes)
	for scanner.Scan() {
		data, ok := sseData(scanner.Text())
		if !ok || data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		chunk, err := decodeRelayStreamChunk(provider, data)
		if err != nil {
			log.Printf("channel %d returned an invalid %s stream frame: %v", channel.ID, provider, err)
			streamErr = ErrUpstream
			break
		}
		results, err := relayconvert.ConvertStreamResponseChunk(streamCtx, info, state, chunk)
		if err != nil {
			log.Printf("channel %d stream chunk conversion from %s failed: %v", channel.ID, target, err)
			streamErr = ErrUpstream
			break
		}
		for _, result := range results {
			out, ok := result.Value.(*dto.ChatCompletionsStreamResponse)
			if !ok || out == nil {
				continue
			}
			normalizeStreamChunk(out, item.Name, streamID, created)
			collectStreamText(out, &content, &billable)
			// An OpenAI-compatible upstream that honours include_usage sends
			// its own final usage chunk; do not repeat it below.
			if provider == model.ChannelProviderOpenAI && len(out.Choices) == 0 && out.Usage != nil {
				sawUsageChunk = true
			}
			payload, err := json.Marshal(out)
			if err != nil {
				continue
			}
			emitted = true
			if err := emit(payload); err != nil {
				streamErr = err
				break
			}
		}
		if streamErr != nil {
			break
		}
	}
	if streamErr == nil && scanner.Err() != nil {
		if streamCtx.Err() != nil {
			streamErr = NewError(504, "upstream_timeout", "The model provider did not respond in time")
		} else {
			log.Printf("channel %d stream read failed: %v", channel.ID, scanner.Err())
			streamErr = ErrUpstream
		}
	}

	// Finalize even after a downstream disconnect: the provider already
	// produced tokens that must be billed, and the state still holds usage.
	if finals, err := relayconvert.FinalizeStreamResponse(streamCtx, info, state); err == nil {
		for _, result := range finals {
			out, ok := result.Value.(*dto.ChatCompletionsStreamResponse)
			if !ok || out == nil {
				continue
			}
			normalizeStreamChunk(out, item.Name, streamID, created)
			collectStreamText(out, &content, &billable)
			payload, err := json.Marshal(out)
			if err != nil {
				continue
			}
			emitted = true
			if streamErr == nil {
				if err := emit(payload); err != nil {
					streamErr = err
				}
			}
		}
	} else if err != nil && streamErr == nil {
		log.Printf("channel %d stream finalization failed: %v", channel.ID, err)
		streamErr = ErrUpstream
	}

	usage := chatUsageFromDTO(state.Usage())
	if usage.Empty() {
		usage = ChatUsage{PromptTokens: estimatePromptTokens(prepared)}
		if estimate := estimateTextTokens(billable.String()); estimate > 0 {
			usage.CompletionTokens = min(estimate, maxTokenCount)
		}
		usage.TotalTokens = min(usage.PromptTokens+usage.CompletionTokens, maxTokenCount)
	}
	if !emitted && streamErr == nil {
		streamErr = NewError(502, "upstream_empty", "The model provider returned an empty response")
	}

	if includeUsage && !sawUsageChunk && streamErr == nil {
		if payload, err := streamUsagePayload(streamID, created, item.Name, usage); err == nil {
			if err := emit(payload); err != nil {
				streamErr = err
			}
		}
	}

	return &ChatResult{
		Content:           content.String(),
		Model:             item.Name,
		Usage:             usage,
		UpstreamStatus:    response.StatusCode,
		UpstreamRequestID: upstreamRequestID,
	}, streamErr
}

// prepareRelayRequest clones the client request and applies the channel model
// name, stream flags and output budget. The caller's request is never mutated.
func prepareRelayRequest(req *dto.GeneralOpenAIRequest, item *model.Model, provider string, stream bool, upstreamModel string) *dto.GeneralOpenAIRequest {
	prepared := *req
	prepared.Model = upstreamModel
	prepared.Stream = new(stream)
	prepared.StreamOptions = nil
	if stream {
		// OpenAI-compatible upstreams only report token usage in the final
		// chunk when include_usage is set; billing needs that usage.
		prepared.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}

	requested := requestedOutputTokens(req)
	if requested > 0 {
		limit := uint(clampOutputTokens(item, requested))
		if req.MaxCompletionTokens != nil {
			prepared.MaxCompletionTokens = &limit
			prepared.MaxTokens = nil
		} else {
			prepared.MaxTokens = &limit
			prepared.MaxCompletionTokens = nil
		}
	}
	// The Claude Messages API requires max_tokens. Supply the channel's
	// configured output ceiling (or a sane default) instead of the old 512
	// token cap, which truncated long answers.
	if provider == model.ChannelProviderAnthropic && prepared.MaxTokens == nil && prepared.MaxCompletionTokens == nil {
		limit := uint(clampOutputTokens(item, 0))
		prepared.MaxTokens = &limit
	}
	return &prepared
}

// requestedOutputTokens reads the client's completion budget without allowing
// a uint to overflow the int conversion.
func requestedOutputTokens(req *dto.GeneralOpenAIRequest) int {
	if req == nil {
		return 0
	}
	if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		return boundedUint(*req.MaxCompletionTokens)
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		return boundedUint(*req.MaxTokens)
	}
	return 0
}

func boundedUint(value uint) int {
	if value > uint(maxRequestedOutputTokens) {
		return maxRequestedOutputTokens
	}
	return int(value)
}

// clampOutputTokens resolves the output budget. Zero requested means the model
// default (MaxOutput, then defaultClaudeMaxTokens). A positive request is
// honoured up to the model ceiling and the global safety bound.
func clampOutputTokens(item *model.Model, requested int) int {
	if requested > 0 {
		limit := min(requested, maxRequestedOutputTokens)
		if item != nil && item.MaxOutput > 0 {
			limit = min(limit, item.MaxOutput)
		}
		return limit
	}
	if item != nil && item.MaxOutput > 0 {
		return min(item.MaxOutput, maxRequestedOutputTokens)
	}
	return defaultClaudeMaxTokens
}

func normalizeChatProvider(provider string) string {
	return model.ChannelProviderProtocol(provider)
}

// relayMeta builds the conversion context shared by request and response
// converters for one relay call. OriginModelName keeps the catalog name for
// client-facing responses while UpstreamModelName is what the provider sees.
func relayMeta(channel *model.Channel, item *model.Model, stream bool, upstreamModel string) *convmeta.Values {
	return &convmeta.Values{
		OriginModelName:     item.Name,
		UpstreamModelName:   upstreamModel,
		ChannelMetaAttached: true,
		ChannelID:           int(channel.ID),
		IsStream:            stream,
		Options: &convmeta.Options{
			Claude: convmeta.ClaudeOptions{
				DefaultMaxTokens: func(string) int {
					return clampOutputTokens(item, 0)
				},
			},
		},
	}
}

func providerEndpoint(channel *model.Channel, upstreamModel string, provider string, stream bool) string {
	switch provider {
	case model.ChannelProviderAnthropic:
		return anthropicEndpoint(channel.BaseURL)
	case model.ChannelProviderGemini:
		return geminiEndpoint(channel.BaseURL, upstreamModel, stream)
	default:
		return openAIEndpoint(channel.BaseURL)
	}
}

func providerHeaders(provider, apiKey string, stream bool) map[string]string {
	switch provider {
	case model.ChannelProviderAnthropic:
		return map[string]string{
			"x-api-key":         apiKey,
			"anthropic-version": "2023-06-01",
		}
	case model.ChannelProviderGemini:
		return map[string]string{
			"x-goog-api-key": apiKey,
		}
	default:
		return map[string]string{
			"Authorization": "Bearer " + apiKey,
		}
	}
}

// geminiEndpoint builds {base}/{version}/models/{model}:generateContent or
// :streamGenerateContent?alt=sse, tolerating a base URL that already carries
// the API version.
func geminiEndpoint(baseURL, modelName string, stream bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.Contains(base, ":generateContent") || strings.Contains(base, ":streamGenerateContent") {
		return base
	}
	version := "/v1beta"
	if strings.HasSuffix(base, "/v1beta") || strings.HasSuffix(base, "/v1") {
		version = ""
	}
	action := ":generateContent"
	if stream {
		action = ":streamGenerateContent?alt=sse"
	}
	return base + version + "/models/" + url.PathEscape(modelName) + action
}

func decodeRelayResponse(provider string, payload []byte) (any, error) {
	switch provider {
	case model.ChannelProviderAnthropic:
		var response dto.ClaudeResponse
		if err := json.Unmarshal(payload, &response); err != nil {
			return nil, err
		}
		return &response, nil
	case model.ChannelProviderGemini:
		var response dto.GeminiChatResponse
		if err := json.Unmarshal(payload, &response); err != nil {
			return nil, err
		}
		return &response, nil
	default:
		var response dto.OpenAITextResponse
		if err := json.Unmarshal(payload, &response); err != nil {
			return nil, err
		}
		return &response, nil
	}
}

func decodeRelayStreamChunk(provider, data string) (any, error) {
	switch provider {
	case model.ChannelProviderAnthropic:
		var response dto.ClaudeResponse
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			return nil, err
		}
		if response.Type == "error" {
			return nil, fmt.Errorf("upstream stream error: %s", data)
		}
		return &response, nil
	case model.ChannelProviderGemini:
		var response dto.GeminiChatResponse
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			return nil, err
		}
		return &response, nil
	default:
		var response dto.ChatCompletionsStreamResponse
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			return nil, err
		}
		return &response, nil
	}
}

// sseData extracts the payload of one SSE data line.
func sseData(line string) (string, bool) {
	line = strings.TrimRight(line, "\r")
	if !strings.HasPrefix(line, "data:") {
		return "", false
	}
	return strings.TrimSpace(line[len("data:"):]), true
}

func normalizeOpenAIResponse(response *dto.OpenAITextResponse, fallbackModel string) {
	if response.Id == "" {
		response.Id = relayCompletionID()
	}
	if response.Object == "" {
		response.Object = "chat.completion"
	}
	if !hasCreated(response.Created) {
		response.Created = time.Now().Unix()
	}
	// The client only knows the catalog model name, even when the upstream
	// model was mapped to a provider-specific identifier.
	response.Model = fallbackModel
}

func hasCreated(created any) bool {
	switch value := created.(type) {
	case nil:
		return false
	case float64:
		return value > 0
	case int64:
		return value > 0
	case int:
		return value > 0
	case json.Number:
		parsed, err := value.Int64()
		return err == nil && parsed > 0
	default:
		return true
	}
}

func normalizeStreamChunk(chunk *dto.ChatCompletionsStreamResponse, fallbackModel, fallbackID string, fallbackCreated int64) {
	if chunk.Object == "" {
		chunk.Object = "chat.completion.chunk"
	}
	if chunk.Id == "" {
		chunk.Id = fallbackID
	}
	if chunk.Created <= 0 {
		chunk.Created = fallbackCreated
	}
	// Keep the client-facing model name stable when a channel maps it to a
	// different upstream identifier.
	chunk.Model = fallbackModel
}

func firstChoiceContent(response *dto.OpenAITextResponse) string {
	if response == nil {
		return ""
	}
	for index := range response.Choices {
		if text := response.Choices[index].Message.StringContent(); text != "" {
			return text
		}
	}
	return ""
}

// collectStreamText records visible content for ChatResult and all generated
// text, including tool-call arguments, for the billing fallback.
func collectStreamText(chunk *dto.ChatCompletionsStreamResponse, content, billable *strings.Builder) {
	for index := range chunk.Choices {
		delta := &chunk.Choices[index].Delta
		if text := delta.GetContentString(); text != "" {
			content.WriteString(text)
			billable.WriteString(text)
		}
		if reasoning := delta.GetReasoningContent(); reasoning != "" {
			billable.WriteString(reasoning)
		}
		for callIndex := range delta.ToolCalls {
			billable.WriteString(delta.ToolCalls[callIndex].Function.Arguments)
		}
	}
}

// chatUsageFromDTO converts relaykit usage into the fixed-point billing shape,
// clamping every count to the int32 range and never producing negatives.
func chatUsageFromDTO(usage *dto.Usage) ChatUsage {
	if usage == nil {
		return ChatUsage{}
	}
	prompt := usage.PromptTokens
	if prompt == 0 {
		prompt = usage.InputTokens
	}
	completion := usage.CompletionTokens
	if completion == 0 {
		completion = usage.OutputTokens
	}
	prompt = boundTokens(prompt)
	completion = boundTokens(completion)
	total := boundTokens(usage.TotalTokens)
	if sum := prompt + completion; total < sum {
		total = min(sum, maxTokenCount)
	}
	return ChatUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      total,
	}
}

func boundTokens(value int) int {
	switch {
	case value < 0:
		return 0
	case value > maxTokenCount:
		return maxTokenCount
	default:
		return value
	}
}

// Empty reports whether a usage record carries no measurable work.
func (u ChatUsage) Empty() bool {
	return u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 &&
		u.ImageCount == 0 && u.DurationMillis == 0
}

// estimateRequestUsage is the conservative fallback used when a provider omits
// usage. It estimates the prompt from the request and the completion from the
// returned text and tool calls.
func estimateRequestUsage(req *dto.GeneralOpenAIRequest, response *dto.OpenAITextResponse) ChatUsage {
	prompt := estimatePromptTokens(req)
	completion := estimateResponseTokens(response)
	prompt = boundTokens(prompt)
	completion = boundTokens(completion)
	return ChatUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      min(prompt+completion, maxTokenCount),
	}
}

func estimateResponseTokens(response *dto.OpenAITextResponse) int {
	if response == nil {
		return 0
	}
	total := 0
	for index := range response.Choices {
		message := &response.Choices[index].Message
		total += estimateTextTokens(message.StringContent())
		total += estimateTextTokens(message.GetReasoningContent())
		if len(message.ToolCalls) > 0 {
			total += estimateTextTokens(string(message.ToolCalls))
		}
	}
	return total
}

func estimatePromptTokens(req *dto.GeneralOpenAIRequest) int {
	if req == nil {
		return 0
	}
	total := 0
	for index := range req.Messages {
		total += estimateTextTokens(req.Messages[index].StringContent()) + 8
	}
	if len(req.Tools) > 0 {
		if raw, err := json.Marshal(req.Tools); err == nil {
			total += estimateTextTokens(string(raw))
		}
	}
	return boundTokens(total)
}

func estimateTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return len([]rune(text))/3 + 1
}

func streamUsagePayload(id string, created int64, modelName string, usage ChatUsage) ([]byte, error) {
	chunk := dto.ChatCompletionsStreamResponse{
		Id:      id,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   modelName,
		Choices: []dto.ChatCompletionsStreamResponseChoice{},
		Usage: &dto.Usage{
			PromptTokens:     usage.PromptTokens,
			CompletionTokens: usage.CompletionTokens,
			TotalTokens:      usage.TotalTokens,
		},
	}
	return json.Marshal(chunk)
}

// relayCompletionID keeps streamed ids in the chatcmpl- shape clients expect.
func relayCompletionID() string {
	return "chatcmpl-" + strings.ReplaceAll(uuid.NewString(), "-", "")
}

// readUpstreamError consumes a bounded amount of an error body so the
// connection can be reused and returns a single-line preview for logs.
// Providers explain rejections in this body (an unactivated model, a bad
// parameter, a quota problem), so without it an upstream 5xx is opaque.
func readUpstreamError(body io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 8<<10))
	return truncateRunes(strings.Join(strings.Fields(string(raw)), " "), 512)
}
