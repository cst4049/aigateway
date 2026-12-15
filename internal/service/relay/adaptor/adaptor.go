package adaptor

import (
	"strings"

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

// TextFor selects the upstream protocol for a configured channel provider.
// Every OpenAI-compatible vendor shares the OpenAI adaptor; only Anthropic,
// Gemini and Ark have their own file so vendor-specific behavior has one home.
func TextFor(provider string) TextAdaptor {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case model.ChannelProviderAnthropic:
		return claudeTextAdaptor{}
	case model.ChannelProviderGemini:
		return geminiTextAdaptor{}
	case model.ChannelProviderVolcEngine:
		return arkTextAdaptor{}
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

// ImageFor selects the provider protocol. Every OpenAI-compatible provider
// shares one adaptor; Gemini Imagen is the only private protocol among the
// supported providers today. Anthropic models never generate images.
func ImageFor(provider string) (ImageAdaptor, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case model.ChannelProviderAnthropic:
		return nil, common.NewError(400, "unsupported_request", "This provider does not generate images")
	case model.ChannelProviderGemini:
		return geminiImageAdaptor{}, nil
	case model.ChannelProviderVolcEngine:
		return arkImageAdaptor{}, nil
	default:
		return openAIImageAdaptor{}, nil
	}
}
