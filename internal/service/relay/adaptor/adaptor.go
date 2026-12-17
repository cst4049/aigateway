package adaptor

import (
	"org-portal/internal/model"
	"org-portal/internal/service/common"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/types"
)

// TextAdaptor translates between the OpenAI chat shape and one upstream
// provider protocol. Protocol returns the canonical provider constant, which
// callers use for provider-specific behavior after aliases such as Ark have
// been resolved to their wire protocol.
type TextAdaptor interface {
	Protocol() string
	Format() types.RelayFormat
	Endpoint(baseURL, upstreamModel string, stream bool) string
	Headers(apiKey string, stream bool) map[string]string
	DecodeResponse(payload []byte) (any, error)
	DecodeStreamChunk(data string) (any, error)
}

// TextFor selects the upstream protocol for a configured channel. Every
// OpenAI-compatible protocol shares the OpenAI adaptor; Anthropic and Gemini
// have their own file so protocol-specific behavior has one home.
func TextFor(protocol string) TextAdaptor {
	switch model.ChannelProtocolOrDefault(protocol) {
	case model.ChannelProtocolAnthropic:
		return claudeTextAdaptor{}
	case model.ChannelProtocolGemini:
		return geminiTextAdaptor{}
	default:
		return openAITextAdaptor{}
	}
}

// ImageTarget is the resolved upstream connection for one image request. The
// catalog model name is separate from the upstream model so a channel can map
// a friendly name onto the vendor's own model id.
type ImageTarget struct {
	BaseURL       string
	APIKey        string
	UpstreamModel string
}

// ImageAdaptor translates the OpenAI images request into one provider protocol
// and normalizes the answer back to the OpenAI image shape. requested is the
// already-validated image quantity, so an adaptor never re-derives it from an
// unbounded field.
type ImageAdaptor interface {
	Endpoint(target ImageTarget) string
	Headers(target ImageTarget) map[string]string
	Encode(raw []byte, target ImageTarget, requested int) ([]byte, error)
	Decode(body []byte, requested int) (*relaycommon.ImageResult, error)
}

// ImageFor selects the protocol adaptor. Every OpenAI-compatible protocol
// shares one adaptor; Gemini Imagen is the only private protocol among the
// supported protocols today. Anthropic channels never generate images.
func ImageFor(protocol string) (ImageAdaptor, error) {
	switch model.ChannelProtocolOrDefault(protocol) {
	case model.ChannelProtocolAnthropic:
		return nil, common.NewError(400, "unsupported_request", "This protocol does not generate images")
	case model.ChannelProtocolGemini:
		return geminiImageAdaptor{}, nil
	default:
		return openAIImageAdaptor{}, nil
	}
}
