package adaptor

import (
	"bytes"
	"encoding/json"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

// openAITextAdaptor speaks the OpenAI chat completions protocol. Every
// OpenAI-compatible provider (DeepSeek, Moonshot, Zhipu, SiliconFlow, Ollama,
// self-hosted gateways, ...) shares it, so adding one needs no new code.
type openAITextAdaptor struct{}

func (openAITextAdaptor) Protocol() string          { return model.ChannelProviderOpenAI }
func (openAITextAdaptor) Format() types.RelayFormat { return types.RelayFormatOpenAI }
func (openAITextAdaptor) Headers(apiKey string, _ bool) map[string]string {
	return map[string]string{"Authorization": "Bearer " + apiKey}
}

func (openAITextAdaptor) Endpoint(baseURL, _ string, _ bool) string {
	return openAIEndpoint(baseURL)
}

func (openAITextAdaptor) DecodeResponse(payload []byte) (any, error) {
	var response dto.OpenAITextResponse
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (openAITextAdaptor) DecodeStreamChunk(data string) (any, error) {
	var response dto.ChatCompletionsStreamResponse
	if err := json.Unmarshal([]byte(data), &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// openAIEndpoint builds the chat completions URL, tolerating a base URL that
// already points at the endpoint.
func openAIEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

// openAIImageAdaptor relays the OpenAI image protocol unchanged. Every
// OpenAI-compatible provider (OpenAI, Volcengine Ark, SiliconFlow, Moonshot,
// xAI, Zhipu v4, self-hosted gateways, ...) shares this adaptor, so adding one
// of them needs no new code.
type openAIImageAdaptor struct{}

func (openAIImageAdaptor) Endpoint(target ImageTarget) string {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if strings.HasSuffix(base, "/images/generations") {
		return base
	}
	return base + "/images/generations"
}

func (openAIImageAdaptor) Headers(target ImageTarget) map[string]string {
	return map[string]string{"Authorization": "Bearer " + target.APIKey}
}

// Encode rewrites only the model field and forwards everything else verbatim,
// including provider-specific parameters this service does not model. That is
// what lets one adaptor cover all compatible providers without losing fields.
func (openAIImageAdaptor) Encode(raw []byte, target ImageTarget, requested int) ([]byte, error) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, common.NewFieldError(400, "invalid_request", "The request body must be a JSON object", nil)
	}
	model, err := json.Marshal(target.UpstreamModel)
	if err != nil {
		return nil, err
	}
	payload["model"] = model
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, common.NewFieldError(400, "invalid_request", "The request body could not be encoded", nil)
	}
	return body, nil
}

func (openAIImageAdaptor) Decode(body []byte, requested int) (*relaycommon.ImageResult, error) {
	var response dto.SimpleResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, common.NewError(502, "upstream_error", "The model provider returned an invalid response")
	}
	if msg := openAIResponseError(&response); msg != "" {
		return nil, common.NewError(502, "upstream_error", msg)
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
	usage := relaycommon.ChatUsage{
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
	return &relaycommon.ImageResult{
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

// imageResponseCount counts billable images in an OpenAI-format image
// response. It follows the new-api rule: object-shaped data is one image when
// it carries a url or b64_json; for arrays the count is the larger of the
// url-bearing and b64_json-bearing entry counts. Entries without an image
// payload bill nothing, and a malformed payload returns zero so the caller
// keeps the requested quantity.
func imageResponseCount(body []byte) int {
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return 0
	}
	trimmed := bytes.TrimSpace(envelope.Data)
	if len(trimmed) == 0 {
		return 0
	}
	switch trimmed[0] {
	case '{':
		var single imagePayload
		if json.Unmarshal(trimmed, &single) != nil {
			return 0
		}
		if single.hasURL() || single.hasB64() {
			return 1
		}
		return 0
	case '[':
		var entries []imagePayload
		if json.Unmarshal(trimmed, &entries) != nil {
			return 0
		}
		urls, b64 := 0, 0
		for _, entry := range entries {
			if entry.hasURL() {
				urls++
			}
			if entry.hasB64() {
				b64++
			}
		}
		return max(urls, b64)
	default:
		return 0
	}
}

// imagePayload accepts the OpenAI field names used to carry an image. Some
// compatible providers use the alternative image_url/b64_image spelling; the
// count keeps them apart so a provider that returns both for one image still
// bills once.
type imagePayload struct {
	URL           string `json:"url"`
	B64JSON       string `json:"b64_json"`
	ImageURL      string `json:"image_url"`
	B64Image      string `json:"b64_image"`
	RevisedPrompt string `json:"revised_prompt"`
}

func (p imagePayload) hasURL() bool {
	return strings.TrimSpace(p.URL) != "" || strings.TrimSpace(p.ImageURL) != ""
}

func (p imagePayload) hasB64() bool {
	return strings.TrimSpace(p.B64JSON) != "" || strings.TrimSpace(p.B64Image) != ""
}

// normalizeImagePayloads converts an OpenAI-format data field into typed image
// entries. Both the object and array shapes are accepted, and provider-specific
// url spellings are mapped onto the OpenAI field names.
func normalizeImagePayloads(body []byte) []dto.ImageData {
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil
	}
	trimmed := bytes.TrimSpace(envelope.Data)
	if len(trimmed) == 0 {
		return nil
	}
	var entries []imagePayload
	switch trimmed[0] {
	case '{':
		var single imagePayload
		if json.Unmarshal(trimmed, &single) != nil {
			return nil
		}
		if !single.hasURL() && !single.hasB64() {
			return nil
		}
		entries = []imagePayload{single}
	case '[':
		if json.Unmarshal(trimmed, &entries) != nil {
			return nil
		}
	default:
		return nil
	}
	images := make([]dto.ImageData, 0, len(entries))
	for _, entry := range entries {
		if !entry.hasURL() && !entry.hasB64() {
			continue
		}
		url := entry.URL
		if url == "" {
			url = entry.ImageURL
		}
		b64 := entry.B64JSON
		if b64 == "" {
			b64 = entry.B64Image
		}
		images = append(images, dto.ImageData{Url: url, B64Json: b64, RevisedPrompt: entry.RevisedPrompt})
	}
	return images
}
