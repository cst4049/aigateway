package llm

import (
	"context"

	"org-portal/internal/model"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// ChatStreamEmitter receives one complete OpenAI chat.completion.chunk payload.
type ChatStreamEmitter = relaycommon.ChatStreamEmitter

// ImageResult is the outcome of one upstream image generation call.
type ImageResult = relaycommon.ImageResult

// The relay packages own the wire protocols; these wrappers keep the gateway's
// entry points on Service while the implementation lives in
// internal/service/relay.
func (s *Service) ChatWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest) (*ChatResult, error) {
	return s.relayText.ChatWithRequest(ctx, channel, item, req)
}

func (s *Service) ChatStream(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.GeneralOpenAIRequest, emit ChatStreamEmitter) (*ChatResult, error) {
	return s.relayText.ChatStream(ctx, channel, item, req, emit)
}

func (s *Service) ImageWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*ImageResult, error) {
	return s.relayImage.ImageWithRequest(ctx, channel, item, req, raw, requested)
}

func (s *Service) ImageRoute(ctx context.Context, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*ImageResult, *model.Channel, int, error) {
	return s.relayImage.ImageRoute(ctx, item, req, raw, requested)
}

// Token math shared by the relay and the pre-flight cost estimates.
var (
	estimatePromptTokens  = relaycommon.EstimatePromptTokens
	requestedOutputTokens = relaycommon.RequestedOutputTokens
	clampOutputTokens     = relaycommon.ClampOutputTokens
)

const (
	maxRequestedOutputTokens = relaycommon.MaxRequestedOutputTokens
	defaultEstimateTokens    = relaycommon.DefaultEstimateTokens
	maxTokenCount            = relaycommon.MaxTokenCount
)
