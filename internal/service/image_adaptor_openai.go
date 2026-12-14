package service

import (
	"encoding/json"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// openAIImageAdaptor relays the OpenAI image protocol unchanged. Every
// OpenAI-compatible provider (OpenAI, Volcengine Ark, SiliconFlow, Moonshot,
// xAI, Zhipu v4, self-hosted gateways, ...) shares this adaptor, so adding one
// of them needs no new code.
type openAIImageAdaptor struct{}

func (openAIImageAdaptor) Endpoint(target imageTarget) string {
	base := strings.TrimRight(strings.TrimSpace(target.baseURL), "/")
	if strings.HasSuffix(base, "/images/generations") {
		return base
	}
	return base + "/images/generations"
}

func (openAIImageAdaptor) Headers(target imageTarget) map[string]string {
	return map[string]string{"Authorization": "Bearer " + target.apiKey}
}

// Encode rewrites only the model field and forwards everything else verbatim,
// including provider-specific parameters this service does not model. That is
// what lets one adaptor cover all compatible providers without losing fields.
func (openAIImageAdaptor) Encode(raw []byte, target imageTarget, requested int) ([]byte, error) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, NewFieldError(400, "invalid_request", "The request body must be a JSON object", nil)
	}
	model, err := json.Marshal(target.upstreamModel)
	if err != nil {
		return nil, err
	}
	payload["model"] = model
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, NewFieldError(400, "invalid_request", "The request body could not be encoded", nil)
	}
	return body, nil
}

func (openAIImageAdaptor) Decode(body []byte, requested int) (*ImageResult, error) {
	var response dto.SimpleResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, NewError(502, "upstream_error", "The model provider returned an invalid response")
	}
	if msg := openAIResponseError(&response); msg != "" {
		return nil, NewError(502, "upstream_error", msg)
	}
	count := imageResponseCount(body)
	if count <= 0 {
		// The provider answered but the payload carries no image. Keep the
		// requested quantity for billing, matching the new-api rule that a
		// payload-less count never bills zero.
		count = requested
	}
	if count <= 0 {
		count = 1
	}
	if count > dto.MaxImageN {
		count = dto.MaxImageN
	}
	// The image API reports input_tokens/output_tokens even though the
	// canonical chat fields stay empty. Map them so a model configured for
	// token billing is still charged from the provider's own numbers.
	usage := ChatUsage{
		ImageCount:       count,
		PromptTokens:     response.Usage.PromptTokens,
		CompletionTokens: response.Usage.CompletionTokens,
		TotalTokens:      response.Usage.TotalTokens,
	}
	if response.Usage.InputTokens != 0 {
		usage.PromptTokens = response.Usage.InputTokens
	}
	if response.Usage.OutputTokens != 0 {
		usage.CompletionTokens = response.Usage.OutputTokens
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return &ImageResult{
		Body:   body,
		Images: normalizeImagePayloads(body),
		Usage:  usage,
	}, nil
}

// openAIResponseError reports an error object carried in a 2xx response.
// SimpleResponse.GetOpenAIError flattens the common shapes; an unusable error
// object still counts as an upstream failure rather than a success with no
// images.
func openAIResponseError(response *dto.SimpleResponse) string {
	if response.Error == nil {
		return ""
	}
	if openAIError := response.GetOpenAIError(); openAIError != nil {
		if message := strings.TrimSpace(openAIError.Message); message != "" {
			return message
		}
	}
	return "The model provider rejected the request"
}
