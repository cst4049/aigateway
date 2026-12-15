package adaptor

import (
	"encoding/json"
	"fmt"
	"strings"

	"org-portal/internal/model"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

// claudeTextAdaptor speaks the Anthropic Messages API.
type claudeTextAdaptor struct{}

func (claudeTextAdaptor) Protocol() string          { return model.ChannelProviderAnthropic }
func (claudeTextAdaptor) Format() types.RelayFormat { return types.RelayFormatClaude }

func (claudeTextAdaptor) Headers(apiKey string, _ bool) map[string]string {
	return map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": "2023-06-01",
	}
}

func (claudeTextAdaptor) Endpoint(baseURL, _ string, _ bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch {
	case strings.HasSuffix(base, "/messages"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/messages"
	default:
		return base + "/v1/messages"
	}
}

func (claudeTextAdaptor) DecodeResponse(payload []byte) (any, error) {
	var response dto.ClaudeResponse
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (claudeTextAdaptor) DecodeStreamChunk(data string) (any, error) {
	var response dto.ClaudeResponse
	if err := json.Unmarshal([]byte(data), &response); err != nil {
		return nil, err
	}
	if response.Type == "error" {
		return nil, fmt.Errorf("upstream stream error: %s", data)
	}
	return &response, nil
}
