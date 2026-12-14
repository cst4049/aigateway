package service

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestImageResponseCount pins the new-api billing rule: an object-shaped data
// field is one image when it carries a url or b64_json, an array is the larger
// of the url and b64_json counts, and a payload-less or malformed answer bills
// nothing so the caller keeps the requested quantity.
func TestImageResponseCount(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{name: "object url", body: `{"data":{"url":"https://cdn/a.png"}}`, want: 1},
		{name: "object b64", body: `{"data":{"b64_json":"AAAA"}}`, want: 1},
		{name: "object both", body: `{"data":{"url":"https://cdn/a.png","b64_json":"AAAA"}}`, want: 1},
		{name: "object empty", body: `{"data":{}}`, want: 0},
		{name: "array urls", body: `{"data":[{"url":"a"},{"url":"b"}]}`, want: 2},
		{name: "array b64", body: `{"data":[{"b64_json":"a"},{"b64_json":"b"},{"b64_json":"c"}]}`, want: 3},
		{name: "array mixed takes max", body: `{"data":[{"url":"a"},{"b64_json":"b"},{"b64_json":"c"}]}`, want: 2},
		{name: "array skips empty entries", body: `{"data":[{"url":"a"},{}]}`, want: 1},
		{name: "provider alias fields", body: `{"data":[{"image_url":"a"},{"b64_image":"b"}]}`, want: 1},
		{name: "missing data", body: `{"created":1}`, want: 0},
		{name: "malformed", body: `not json`, want: 0},
		{name: "scalar data", body: `{"data":3}`, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, imageResponseCount([]byte(tc.body)))
		})
	}
}

func TestOpenAIImageAdaptorRewritesModelAndKeepsUnknownFields(t *testing.T) {
	adaptor := openAIImageAdaptor{}
	target := imageTarget{baseURL: "https://api.example.com/v1", apiKey: "sk", upstreamModel: "vendor-image-1"}
	body, err := adaptor.Encode([]byte(`{"model":"friendly","prompt":"a cat","n":2,"seed":42,"response_format":"b64_json"}`), target, 2)
	require.NoError(t, err)

	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &payload))
	assert.Equal(t, `"vendor-image-1"`, string(payload["model"]))
	assert.Equal(t, `42`, string(payload["seed"]), "provider-specific fields must survive the rewrite")
	assert.Equal(t, `2`, string(payload["n"]))
	assert.Equal(t, "https://api.example.com/v1/images/generations", adaptor.Endpoint(target))
	assert.Equal(t, "Bearer sk", adaptor.Headers(target)["Authorization"])

	// A base URL that already points at the endpoint is not doubled.
	assert.Equal(t, "https://api.example.com/v1/images/generations", adaptor.Endpoint(imageTarget{baseURL: "https://api.example.com/v1/images/generations"}))
}

func TestOpenAIImageAdaptorDecode(t *testing.T) {
	adaptor := openAIImageAdaptor{}
	body := []byte(`{"created":1,"data":[{"url":"https://cdn/a.png"},{"url":"https://cdn/b.png"}],"usage":{"prompt_tokens":0}}`)
	result, err := adaptor.Decode(body, 1)
	require.NoError(t, err)
	assert.Equal(t, 2, result.Usage.ImageCount)
	require.Len(t, result.Images, 2)
	assert.Equal(t, "https://cdn/a.png", result.Images[0].Url)

	// A payload with no image keeps the requested quantity, matching new-api.
	result, err = adaptor.Decode([]byte(`{"created":1,"data":[]}`), 3)
	require.NoError(t, err)
	assert.Equal(t, 3, result.Usage.ImageCount)

	// The image API reports input/output token names; they map onto the
	// canonical prompt/completion fields for token-billed models.
	result, err = adaptor.Decode([]byte(`{"data":[{"b64_json":"AAAA"}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`), 1)
	require.NoError(t, err)
	assert.Equal(t, 10, result.Usage.PromptTokens)
	assert.Equal(t, 5, result.Usage.CompletionTokens)
	assert.Equal(t, 15, result.Usage.TotalTokens)

	// An error object carried with a 2xx status is an upstream failure.
	_, err = adaptor.Decode([]byte(`{"error":{"message":"quota exceeded"}}`), 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "quota exceeded")

	_, err = adaptor.Decode([]byte(`not json`), 1)
	require.Error(t, err)
}

func TestGeminiImageAdaptorConvertsRequestAndResponse(t *testing.T) {
	adaptor := geminiImageAdaptor{}
	target := imageTarget{
		baseURL:       "https://generativelanguage.googleapis.com",
		apiKey:        "key",
		upstreamModel: "imagen-3.0-generate-002",
	}
	body, err := adaptor.Encode([]byte(`{"model":"imagen-3.0-generate-002","prompt":"a cat","n":2,"size":"1792x1024","quality":"hd"}`), target, 2)
	require.NoError(t, err)

	var request dto.GeminiImageRequest
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Instances, 1)
	assert.Equal(t, "a cat", request.Instances[0].Prompt)
	assert.Equal(t, 2, request.Parameters.SampleCount)
	assert.Equal(t, "16:9", request.Parameters.AspectRatio)
	assert.Equal(t, "allow_adult", request.Parameters.PersonGeneration)
	assert.Equal(t, "2K", request.Parameters.ImageSize)
	assert.Equal(t, "https://generativelanguage.googleapis.com/v1beta/models/imagen-3.0-generate-002:predict", adaptor.Endpoint(target))
	assert.Equal(t, "key", adaptor.Headers(target)["x-goog-api-key"])

	// The endpoint tolerates a base URL that already carries the API version.
	assert.Equal(t, "https://generativelanguage.googleapis.com/v1beta/models/imagen-3.0-generate-002:predict",
		adaptor.Endpoint(imageTarget{baseURL: "https://generativelanguage.googleapis.com/v1beta", upstreamModel: "imagen-3.0-generate-002"}))

	// A non-Imagen Gemini model cannot answer an image request.
	_, err = adaptor.Encode([]byte(`{"prompt":"a cat"}`), imageTarget{upstreamModel: "gemini-2.5-pro"}, 1)
	require.Error(t, err)

	// Responses become the OpenAI image shape; filtered predictions are
	// dropped and each surviving image is billed once.
	response := []byte(`{"predictions":[{"bytesBase64Encoded":"AAAA"},{"raiFilteredReason":"blocked","bytesBase64Encoded":""},{"bytesBase64Encoded":"BBBB"}]}`)
	result, err := adaptor.Decode(response, 3)
	require.NoError(t, err)
	require.Len(t, result.Images, 2)
	assert.Equal(t, 2, result.Usage.ImageCount)
	assert.Equal(t, 516, result.Usage.PromptTokens)
	var openAI dto.ImageResponse
	require.NoError(t, json.Unmarshal(result.Body, &openAI))
	require.Len(t, openAI.Data, 2)
	assert.Equal(t, "AAAA", openAI.Data[0].B64Json)

	// Every prediction filtered is a clear failure rather than an empty 200.
	_, err = adaptor.Decode([]byte(`{"predictions":[{"raiFilteredReason":"blocked"}]}`), 1)
	require.Error(t, err)
}
