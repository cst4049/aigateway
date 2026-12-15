package relaycommon

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"

	"org-portal/internal/service/common"
)

// PostUpstream sends one JSON request to an upstream endpoint and returns the
// 2xx body, its status and the provider request id. Credentials are passed as
// headers and never logged.
func PostUpstream(ctx context.Context, client *http.Client, channelID int64, endpoint string, body []byte, headers map[string]string) ([]byte, int, string, error) {
	return PostUpstreamLimited(ctx, client, channelID, endpoint, body, headers, MaxUpstreamBody)
}

// PostUpstreamLimited is PostUpstream with an explicit response body cap, used
// by image relay where inline base64 payloads exceed the chat limit.
func PostUpstreamLimited(ctx context.Context, client *http.Client, channelID int64, endpoint string, body []byte, headers map[string]string, limit int64) ([]byte, int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			log.Printf("channel %d request timed out: %v", channelID, err)
			return nil, 0, "", common.NewError(504, "upstream_timeout", "The model provider did not respond in time")
		}
		log.Printf("channel %d request failed: %v", channelID, err)
		return nil, 0, "", common.ErrUpstream
	}
	defer response.Body.Close()
	upstreamRequestID := common.UpstreamResponseRequestID(response.Header)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		preview := common.ReadUpstreamError(response.Body)
		log.Printf("channel %d upstream returned HTTP %d: %s", channelID, response.StatusCode, preview)
		return nil, response.StatusCode, upstreamRequestID, &common.Error{
			Status:            502,
			Code:              "upstream_error",
			Message:           fmt.Sprintf("The model provider returned HTTP %d", response.StatusCode),
			UpstreamStatus:    response.StatusCode,
			UpstreamRequestID: upstreamRequestID,
		}
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit))
	if err != nil {
		log.Printf("channel %d response read failed: %v", channelID, err)
		return nil, response.StatusCode, upstreamRequestID, common.ErrUpstream
	}
	return payload, response.StatusCode, upstreamRequestID, nil
}
