package adaptor

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	relaycommon "org-portal/internal/service/relay/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

// geminiTextAdaptor speaks the Gemini generateContent protocol.
type geminiTextAdaptor struct{}

func (geminiTextAdaptor) Protocol() string          { return model.ChannelProviderGemini }
func (geminiTextAdaptor) Format() types.RelayFormat { return types.RelayFormatGemini }

func (geminiTextAdaptor) Headers(apiKey string, _ bool) map[string]string {
	return map[string]string{"x-goog-api-key": apiKey}
}

func (geminiTextAdaptor) Endpoint(baseURL, upstreamModel string, stream bool) string {
	return geminiEndpoint(baseURL, upstreamModel, stream)
}

func (geminiTextAdaptor) DecodeResponse(payload []byte) (any, error) {
	var response dto.GeminiChatResponse
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (geminiTextAdaptor) DecodeStreamChunk(data string) (any, error) {
	var response dto.GeminiChatResponse
	if err := json.Unmarshal([]byte(data), &response); err != nil {
		return nil, err
	}
	return &response, nil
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

// geminiImageAdaptor speaks the Gemini Imagen predict protocol. It is a port
// of the new-api Gemini adaptor (relay/channel/gemini) so org-portal behaves
// the same for Imagen models while keeping the private protocol out of the
// generic OpenAI path.
type geminiImageAdaptor struct{}

func (geminiImageAdaptor) Endpoint(target ImageTarget) string {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if strings.Contains(base, ":predict") {
		return base
	}
	version := "/v1beta"
	if strings.HasSuffix(base, "/v1beta") || strings.HasSuffix(base, "/v1") {
		version = ""
	}
	return base + version + "/models/" + url.PathEscape(target.UpstreamModel) + ":predict"
}

func (geminiImageAdaptor) Headers(target ImageTarget) map[string]string {
	return map[string]string{"x-goog-api-key": target.APIKey}
}

// Encode maps the OpenAI image parameters onto Gemini Imagen's request. The
// size-to-aspect-ratio table and the quality-to-imageSize mapping mirror the
// new-api adaptor exactly.
func (geminiImageAdaptor) Encode(raw []byte, target ImageTarget, requested int) ([]byte, error) {
	if !strings.HasPrefix(target.UpstreamModel, "imagen") {
		return nil, common.NewError(400, "unsupported_request", "Only Imagen models generate images through Gemini")
	}
	var request dto.ImageRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, common.NewFieldError(400, "invalid_request", "The request body must be a JSON object", nil)
	}
	if strings.TrimSpace(request.Prompt) == "" {
		return nil, common.NewFieldError(400, "invalid_prompt", "Enter a prompt first", map[string]string{"prompt": "Enter a prompt"})
	}
	parameters := dto.GeminiImageParameters{
		SampleCount:      requested,
		AspectRatio:      imagenAspectRatio(request.Size),
		PersonGeneration: "allow_adult",
	}
	if request.Quality != "" {
		parameters.ImageSize = imagenImageSize(request.Quality)
	}
	body, err := json.Marshal(dto.GeminiImageRequest{
		Instances:  []dto.GeminiImageInstance{{Prompt: request.Prompt}},
		Parameters: parameters,
	})
	if err != nil {
		return nil, common.NewFieldError(400, "invalid_request", "The request body could not be encoded", nil)
	}
	return body, nil
}

// Decode converts Imagen predictions into the OpenAI image shape so callers
// and the trial console use one response format. Each generated image is
// billed once and counted as 258 prompt tokens, matching new-api.
func (geminiImageAdaptor) Decode(body []byte, requested int) (*relaycommon.ImageResult, error) {
	var response dto.GeminiImageResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, common.NewError(502, "upstream_error", "The model provider returned an invalid response")
	}
	if len(response.Predictions) == 0 {
		return nil, common.NewError(502, "upstream_error", "The model provider returned no images")
	}
	data := make([]dto.ImageData, 0, len(response.Predictions))
	for _, prediction := range response.Predictions {
		if prediction.RaiFilteredReason != "" {
			continue
		}
		if strings.TrimSpace(prediction.BytesBase64Encoded) == "" {
			continue
		}
		data = append(data, dto.ImageData{B64Json: prediction.BytesBase64Encoded})
	}
	if len(data) == 0 {
		return nil, common.NewError(502, "upstream_error", "The model provider filtered every generated image")
	}
	openAIResponse, err := json.Marshal(dto.ImageResponse{Created: time.Now().Unix(), Data: data})
	if err != nil {
		return nil, common.NewError(502, "upstream_error", "The model provider response could not be converted")
	}
	const tokensPerImage = 258
	return &relaycommon.ImageResult{
		Body:   openAIResponse,
		Images: data,
		Usage: relaycommon.ChatUsage{
			ImageCount:       len(data),
			PromptTokens:     tokensPerImage * len(data),
			CompletionTokens: 0,
			TotalTokens:      tokensPerImage * len(data),
		},
	}, nil
}

// imagenAspectRatio accepts either an explicit "w:h" ratio or one of the OpenAI
// size values and maps it onto Imagen's aspect ratios.
func imagenAspectRatio(rawSize string) string {
	size := strings.TrimSpace(rawSize)
	if strings.Contains(size, ":") {
		return size
	}
	switch size {
	case "1536x1024":
		return "3:2"
	case "1024x1536":
		return "2:3"
	case "1024x1792":
		return "9:16"
	case "1792x1024":
		return "16:9"
	default:
		return "1:1"
	}
}

// imagenImageSize keeps the new-api quality mapping: HD/high selects 2K and
// every other value selects 1K.
func imagenImageSize(quality string) string {
	switch quality {
	case "hd", "high", "2K":
		return "2K"
	default:
		return "1K"
	}
}
