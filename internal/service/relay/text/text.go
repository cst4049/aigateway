package relaytext

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	"org-portal/internal/service/relay/adaptor"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/convmeta"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/google/uuid"
)

const (
	// maxStreamDuration bounds one streaming call while still allowing long
	// generations that would exceed the non-streaming request timeout.
	maxStreamDuration = 30 * time.Minute
	// maxStreamLineBytes bounds one SSE line from an upstream provider.
	maxStreamLineBytes = 4 << 20
)

// Deps is the set of host services the relay needs. The LLM service supplies
// them so this package stays independent of its state and can be tested on its
// own.
type Deps struct {
	Client        *http.Client
	StreamClient  *http.Client
	DecryptKey    func(encrypted string) (string, error)
	UpstreamModel func(channelID, modelID int64) (string, error)
	TrackChannel  func(channelID int64) func()
}

// Service relays OpenAI-compatible chat requests to one upstream channel.
type Service struct {
	deps Deps
}

// New returns a text relay service.
func New(deps Deps) *Service {
	return &Service{deps: deps}
}

// ChatWithRequest relays one OpenAI-compatible chat completion request and
// returns the complete OpenAI-format response. It is the non-streaming entry
// used by the API gateway, trial chat and probes.
func (s *Service) ChatWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest) (*relaycommon.ChatResult, error) {
	return s.relay(ctx, channel, item, req, nil)
}

// ChatStream relays one streaming chat completion request. Every converted
// OpenAI chunk is handed to emit; the returned result carries the aggregated
// usage so the caller can settle billing after the stream ends.
func (s *Service) ChatStream(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest, emit relaycommon.ChatStreamEmitter) (*relaycommon.ChatResult, error) {
	if emit == nil {
		return nil, common.NewError(400, "invalid_request", "A stream emitter is required")
	}
	return s.relay(ctx, channel, item, req, emit)
}

func (s *Service) relay(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest, emit relaycommon.ChatStreamEmitter) (*relaycommon.ChatResult, error) {
	if channel == nil || item == nil || req == nil {
		return nil, common.ErrModelUnavailable
	}
	release := s.deps.TrackChannel(channel.ID)
	defer release()
	apiKey, err := s.deps.DecryptKey(channel.APIKeyEncrypted)
	if err != nil {
		// Usually means the deployment secret changed after the channel was
		// saved, so the stored ciphertext can no longer be decrypted.
		log.Printf("channel %d credential decrypt failed: %v", channel.ID, err)
		return nil, common.ErrChannelCredential
	}

	protocol := model.ChannelProtocolOrDefault(channel.Protocol)
	ad := adaptor.TextFor(protocol)
	stream := emit != nil
	clientIncludeUsage := req.StreamOptions != nil && req.StreamOptions.IncludeUsage
	linkModel, err := s.deps.UpstreamModel(channel.ID, item.ID)
	if err != nil {
		log.Printf("channel %d model %d link lookup failed: %v", channel.ID, item.ID, err)
		return nil, err
	}
	upstreamModel := item.Name
	if strings.TrimSpace(linkModel) != "" {
		upstreamModel = strings.TrimSpace(linkModel)
	}
	prepared := prepareRelayRequest(req, item, protocol, stream, upstreamModel)
	info := relayMeta(channel, item, stream, upstreamModel)
	target := ad.Format()
	converted, err := relayconvert.ConvertRequest(ctx, info, target, prepared)
	if err != nil {
		log.Printf("channel %d request conversion to %s failed: %v", channel.ID, target, err)
		return nil, common.NewError(400, "unsupported_request", "The request cannot be translated to the model provider protocol")
	}
	body, err := json.Marshal(converted.Value)
	if err != nil {
		log.Printf("channel %d request encoding failed: %v", channel.ID, err)
		return nil, common.ErrUpstream
	}
	endpoint := ad.Endpoint(channel.BaseURL, upstreamModel, stream)
	headers := ad.Headers(apiKey, stream)

	if stream {
		return s.relayStream(ctx, channel, item, protocol, target, ad, endpoint, body, headers, info, prepared, emit, clientIncludeUsage)
	}
	return s.relayOnce(ctx, channel, item, protocol, target, ad, endpoint, body, headers, info, prepared)
}

// relayOnce performs a non-streaming upstream call and converts the answer
// back to the OpenAI chat completion format.
func (s *Service) relayOnce(ctx context.Context, channel *model.Channel, item *model.Model, protocol string, target types.RelayFormat, ad adaptor.TextAdaptor, endpoint string, body []byte, headers map[string]string, info *convmeta.Values, prepared *dto.GeneralOpenAIRequest) (*relaycommon.ChatResult, error) {
	payload, upstreamStatus, upstreamRequestID, err := relaycommon.PostUpstream(ctx, s.deps.Client, channel.ID, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	response, err := ad.DecodeResponse(payload)
	if err != nil {
		log.Printf("channel %d returned an invalid %s payload (%d bytes): %v", channel.ID, protocol, len(payload), err)
		return nil, common.ErrUpstream
	}
	converted, err := relayconvert.ConvertResponse(ctx, info, types.RelayFormatOpenAI, response)
	if err != nil {
		log.Printf("channel %d response conversion from %s failed: %v", channel.ID, target, err)
		return nil, common.ErrUpstream
	}
	result, ok := converted.Value.(*dto.OpenAITextResponse)
	if !ok || result == nil {
		log.Printf("channel %d response conversion produced %T", channel.ID, converted.Value)
		return nil, common.ErrUpstream
	}
	normalizeOpenAIResponse(result, item.Name)
	usage := relaycommon.ChatUsageFromDTO(converted.Usage)
	if usage.Empty() {
		usage = relaycommon.ChatUsageFromDTO(&result.Usage)
	}
	if usage.Empty() {
		usage = estimateRequestUsage(prepared, result)
	}
	if len(result.Choices) == 0 {
		return nil, common.NewError(502, "upstream_empty", "The model provider returned an empty response")
	}
	return &relaycommon.ChatResult{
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
func (s *Service) relayStream(ctx context.Context, channel *model.Channel, item *model.Model, protocol string, target types.RelayFormat, ad adaptor.TextAdaptor, endpoint string, body []byte, headers map[string]string, info *convmeta.Values, prepared *dto.GeneralOpenAIRequest, emit relaycommon.ChatStreamEmitter, includeUsage bool) (*relaycommon.ChatResult, error) {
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
	response, err := s.deps.StreamClient.Do(request)
	if err != nil {
		if streamCtx.Err() != nil {
			log.Printf("channel %d stream request timed out: %v", channel.ID, err)
			return nil, common.NewError(504, "upstream_timeout", "The model provider did not respond in time")
		}
		log.Printf("channel %d stream request failed: %v", channel.ID, err)
		return nil, common.ErrUpstream
	}
	defer response.Body.Close()
	upstreamRequestID := common.UpstreamResponseRequestID(response.Header)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		preview := common.ReadUpstreamError(response.Body)
		log.Printf("channel %d upstream returned HTTP %d: %s", channel.ID, response.StatusCode, preview)
		return nil, &common.Error{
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
		return nil, common.ErrUpstream
	}

	var content strings.Builder
	var billable strings.Builder
	emitted := false
	sawUsageChunk := false
	var firstTokenAt time.Time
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
		chunk, err := ad.DecodeStreamChunk(data)
		if err != nil {
			log.Printf("channel %d returned an invalid %s stream frame: %v", channel.ID, protocol, err)
			streamErr = common.ErrUpstream
			break
		}
		results, err := relayconvert.ConvertStreamResponseChunk(streamCtx, info, state, chunk)
		if err != nil {
			log.Printf("channel %d stream chunk conversion from %s failed: %v", channel.ID, target, err)
			streamErr = common.ErrUpstream
			break
		}
		for _, result := range results {
			out, ok := result.Value.(*dto.ChatCompletionsStreamResponse)
			if !ok || out == nil {
				continue
			}
			normalizeStreamChunk(out, item.Name, streamID, created)
			if firstTokenAt.IsZero() && streamChunkHasOutput(out) {
				firstTokenAt = time.Now()
			}
			collectStreamText(out, &content, &billable)
			// An OpenAI-compatible upstream that honours include_usage sends
			// its own final usage chunk; do not repeat it below.
			if protocol == model.ChannelProtocolOpenAI && len(out.Choices) == 0 && out.Usage != nil {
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
			streamErr = common.NewError(504, "upstream_timeout", "The model provider did not respond in time")
		} else {
			log.Printf("channel %d stream read failed: %v", channel.ID, scanner.Err())
			streamErr = common.ErrUpstream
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
			if firstTokenAt.IsZero() && streamChunkHasOutput(out) {
				firstTokenAt = time.Now()
			}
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
		streamErr = common.ErrUpstream
	}

	usage := relaycommon.ChatUsageFromDTO(state.Usage())
	if usage.Empty() {
		usage = relaycommon.ChatUsage{PromptTokens: relaycommon.EstimatePromptTokens(prepared)}
		if estimate := relaycommon.EstimateTextTokens(billable.String()); estimate > 0 {
			usage.CompletionTokens = min(estimate, relaycommon.MaxTokenCount)
		}
		usage.TotalTokens = min(usage.PromptTokens+usage.CompletionTokens, relaycommon.MaxTokenCount)
	}
	if !emitted && streamErr == nil {
		streamErr = common.NewError(502, "upstream_empty", "The model provider returned an empty response")
	}

	if includeUsage && !sawUsageChunk && streamErr == nil {
		if payload, err := streamUsagePayload(streamID, created, item.Name, usage); err == nil {
			if err := emit(payload); err != nil {
				streamErr = err
			}
		}
	}

	return &relaycommon.ChatResult{
		Content:           content.String(),
		Model:             item.Name,
		Usage:             usage,
		UpstreamStatus:    response.StatusCode,
		UpstreamRequestID: upstreamRequestID,
		FirstTokenAt:      firstTokenAt,
	}, streamErr
}

// prepareRelayRequest clones the client request and applies the channel model
// name, stream flags and output budget. The caller's request is never mutated.
func prepareRelayRequest(req *dto.GeneralOpenAIRequest, item *model.Model, protocol string, stream bool, upstreamModel string) *dto.GeneralOpenAIRequest {
	prepared := *req
	prepared.Model = upstreamModel
	prepared.Stream = new(stream)
	prepared.StreamOptions = nil
	if stream {
		// OpenAI-compatible upstreams only report token usage in the final
		// chunk when include_usage is set; billing needs that usage.
		prepared.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}

	requested := relaycommon.RequestedOutputTokens(req)
	if requested > 0 {
		limit := uint(relaycommon.ClampOutputTokens(item, requested))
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
	if protocol == model.ChannelProtocolAnthropic && prepared.MaxTokens == nil && prepared.MaxCompletionTokens == nil {
		limit := uint(relaycommon.ClampOutputTokens(item, 0))
		prepared.MaxTokens = &limit
	}
	return &prepared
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
					return relaycommon.ClampOutputTokens(item, 0)
				},
			},
		},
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

// streamChunkHasOutput reports whether a chunk carries generated output, as
// opposed to an empty role/finish/usage frame. It defines the stopwatch point
// for TTFT.
func streamChunkHasOutput(chunk *dto.ChatCompletionsStreamResponse) bool {
	if chunk == nil {
		return false
	}
	for index := range chunk.Choices {
		delta := &chunk.Choices[index].Delta
		if delta.GetContentString() != "" || delta.GetReasoningContent() != "" || len(delta.ToolCalls) > 0 {
			return true
		}
	}
	return false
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

// estimateRequestUsage is the conservative fallback used when a provider omits
// usage. It estimates the prompt from the request and the completion from the
// returned text and tool calls.
func estimateRequestUsage(req *dto.GeneralOpenAIRequest, response *dto.OpenAITextResponse) relaycommon.ChatUsage {
	prompt := relaycommon.EstimatePromptTokens(req)
	completion := relaycommon.EstimateResponseTokens(response)
	prompt = relaycommon.BoundTokens(prompt)
	completion = relaycommon.BoundTokens(completion)
	return relaycommon.ChatUsage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		TotalTokens:      min(prompt+completion, relaycommon.MaxTokenCount),
	}
}

func streamUsagePayload(id string, created int64, modelName string, usage relaycommon.ChatUsage) ([]byte, error) {
	usagePayload := &dto.Usage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
	}
	usagePayload.PromptTokensDetails.CachedTokens = usage.CacheHitTokens
	usagePayload.PromptTokensDetails.CacheWriteTokens = usage.CacheWriteTokens
	chunk := dto.ChatCompletionsStreamResponse{
		Id:      id,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   modelName,
		Choices: []dto.ChatCompletionsStreamResponseChoice{},
		Usage:   usagePayload,
	}
	return json.Marshal(chunk)
}

// relayCompletionID keeps streamed ids in the chatcmpl- shape clients expect.
func relayCompletionID() string {
	return "chatcmpl-" + strings.ReplaceAll(uuid.NewString(), "-", "")
}
