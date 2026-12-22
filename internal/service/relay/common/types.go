package relaycommon

import (
	"time"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// ChatUsage is the billable usage of one text or image call, in the fixed-point
// shape billing consumes.
type ChatUsage struct {
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	TotalTokens      int   `json:"total_tokens"`
	ImageCount       int   `json:"image_count"`
	DurationMillis   int64 `json:"duration_millis"`
	CacheHitTokens   int   `json:"cache_hit_tokens"`
	CacheWriteTokens int   `json:"cache_write_tokens"`
}

// Empty reports whether a usage record carries no measurable work.
func (u ChatUsage) Empty() bool {
	return u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 &&
		u.ImageCount == 0 && u.DurationMillis == 0
}

// ChatResult is the outcome of one relayed text call.
type ChatResult struct {
	Content string    `json:"content"`
	Model   string    `json:"model"`
	Usage   ChatUsage `json:"usage"`
	// Response is the full OpenAI-format completion returned to gateway
	// clients. It keeps message content, tool calls, reasoning and finish
	// reason exactly as the provider produced them.
	Response *dto.OpenAITextResponse `json:"-"`
	// UpstreamStatus is the HTTP status the provider returned for a successful
	// call, so the call log can show the exact status code.
	UpstreamStatus int `json:"-"`
	// UpstreamRequestID is the provider's request id when it sends one.
	UpstreamRequestID string `json:"-"`
	// FirstTokenAt is when the first non-empty output token arrived while
	// streaming. It is zero for non-streaming calls.
	FirstTokenAt time.Time `json:"-"`
}

// ChatStreamEmitter receives one complete OpenAI chat.completion.chunk payload
// (JSON, without the SSE "data:" prefix). Returning an error stops the stream,
// which happens when the downstream client disconnects.
type ChatStreamEmitter func(payload []byte) error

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

const (
	// MaxUpstreamBody bounds a non-streaming chat response body.
	MaxUpstreamBody = 4 << 20
	// MaxUpstreamImageBody bounds an image response body. Image answers carry
	// inline base64 payloads (roughly 1.4x the binary size), so a single
	// response can legitimately exceed the chat cap.
	MaxUpstreamImageBody = 64 << 20
)
