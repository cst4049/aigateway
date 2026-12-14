package service

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strings"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// ImageResult is one upstream image generation response. Body is the
// OpenAI-format JSON returned to the caller and Images is the same payload in
// typed form for the trial console. Usage carries the billable quantities
// derived from the upstream answer.
type ImageResult struct {
	Body              []byte
	Images            []dto.ImageData
	Usage             ChatUsage
	UpstreamStatus    int
	UpstreamRequestID string
}

// imageTarget is the resolved upstream connection for one image request. The
// catalog model name is separate from the upstream model so a channel can map
// a friendly name onto the vendor's own model id.
type imageTarget struct {
	baseURL       string
	apiKey        string
	upstreamModel string
}

// imageAdaptor translates the OpenAI images request into one provider
// protocol and normalizes the answer back to the OpenAI image shape. requested
// is the already-validated image quantity, so an adaptor never re-derives it
// from an unbounded field.
type imageAdaptor interface {
	Endpoint(target imageTarget) string
	Headers(target imageTarget) map[string]string
	Encode(raw []byte, target imageTarget, requested int) ([]byte, error)
	Decode(body []byte, requested int) (*ImageResult, error)
}

// imageAdaptorFor selects the provider protocol. Every OpenAI-compatible
// provider shares one adaptor; Gemini Imagen is the only private protocol
// among the supported providers today. Anthropic models never generate images.
func imageAdaptorFor(provider string) (imageAdaptor, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case model.ChannelProviderAnthropic:
		return nil, NewError(400, "unsupported_request", "This provider does not generate images")
	case model.ChannelProviderGemini:
		return geminiImageAdaptor{}, nil
	default:
		return openAIImageAdaptor{}, nil
	}
}

// ImageWithRequest relays one OpenAI-format image generation request through
// one channel.
func (s *LLMService) ImageWithRequest(ctx context.Context, channel *model.Channel, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*ImageResult, error) {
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
		log.Printf("channel %d credential decrypt failed: %v", channel.ID, err)
		return nil, ErrChannelCredential
	}
	adaptor, err := imageAdaptorFor(channel.Provider)
	if err != nil {
		return nil, err
	}
	upstreamModel := item.Name
	link, err := s.channelModelLink(channel.ID, item.ID)
	if err != nil {
		log.Printf("channel %d model %d link lookup failed: %v", channel.ID, item.ID, err)
		return nil, err
	}
	if link != nil && strings.TrimSpace(link.UpstreamModel) != "" {
		upstreamModel = strings.TrimSpace(link.UpstreamModel)
	}
	target := imageTarget{baseURL: channel.BaseURL, apiKey: apiKey, upstreamModel: upstreamModel}
	body, err := adaptor.Encode(raw, target, requested)
	if err != nil {
		return nil, err
	}
	payload, upstreamStatus, upstreamRequestID, err := s.postUpstreamLimited(ctx, channel, adaptor.Endpoint(target), body, adaptor.Headers(target), maxUpstreamImageBody)
	if err != nil {
		return nil, err
	}
	result, err := adaptor.Decode(payload, requested)
	if err != nil {
		log.Printf("channel %d returned an invalid image payload (%d bytes): %v", channel.ID, len(payload), err)
		return nil, err
	}
	result.UpstreamStatus = upstreamStatus
	result.UpstreamRequestID = upstreamRequestID
	return result, nil
}

// ImageRoute tries every active channel serving the model in the routing order
// and returns the first usable answer, so an unavailable upstream falls back
// to the next one exactly like a chat call.
func (s *LLMService) ImageRoute(ctx context.Context, item *model.Model, req *dto.ImageRequest, raw []byte, requested int) (*ImageResult, *model.Channel, int, error) {
	if item == nil || req == nil || len(raw) == 0 {
		return nil, nil, 0, ErrModelUnavailable
	}
	channels, err := s.OrderChannelsForModel(item.ID)
	if err != nil {
		return nil, nil, 0, err
	}
	attempts := 0
	var lastErr error
	var lastChannel *model.Channel
	for j := range channels {
		channel := &channels[j]
		lastChannel = channel
		attempts++
		result, err := s.ImageWithRequest(ctx, channel, item, req, raw, requested)
		if err == nil && result != nil {
			return result, channel, attempts, nil
		}
		if err == nil {
			err = ErrUpstream
		}
		lastErr = err
		if !IsRetryableUpstreamError(err) {
			return nil, channel, attempts, lastErr
		}
	}
	if lastErr == nil {
		lastErr = ErrModelUnavailable
	}
	return nil, lastChannel, attempts, lastErr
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
