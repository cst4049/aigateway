package common

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// TruncateRunes bounds a string at a UTF-8 boundary.
func TruncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

// TruncateBytes bounds a string at a byte boundary. It is used for stored
// technical fields such as a user agent, not for user-visible text.
func TruncateBytes(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

// ReadUpstreamError consumes a bounded amount of an error body so the
// connection can be reused and returns a single-line preview for logs.
// Providers explain rejections in this body (an unactivated model, a bad
// parameter, a quota problem), so without it an upstream 5xx is opaque.
func ReadUpstreamError(body io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 8<<10))
	return TruncateRunes(strings.Join(strings.Fields(string(raw)), " "), 512)
}

// UpstreamResponseRequestID extracts the provider's own request id from the
// common response headers. It is stored on the call log for cross-system
// tracing and is empty when the provider sends none.
func UpstreamResponseRequestID(header http.Header) string {
	for _, key := range []string{"x-request-id", "request-id", "x-oneapi-request-id", "openai-request-id"} {
		if value := strings.TrimSpace(header.Get(key)); value != "" {
			return TruncateRunes(value, 128)
		}
	}
	return ""
}

// IsRetryableUpstreamError reports whether a smart route may try another model
// after this failure. Request-shape and policy errors are not retried because
// another model would reject them identically; provider outages, timeouts,
// rate limits and model-unavailable answers are.
func IsRetryableUpstreamError(err error) bool {
	if err == nil {
		return false
	}
	var serviceErr *Error
	if !errors.As(err, &serviceErr) {
		return true
	}
	switch serviceErr.Code {
	case "invalid_request", "unsupported_request", "model_required",
		"insufficient_quota", "member_quota_not_assigned", "member_quota_exhausted",
		"invalid_token", "token_quota_exceeded":
		return false
	case "upstream_empty", "upstream_timeout":
		// These arrive with a 2xx upstream status or none at all; another
		// model may still answer correctly.
		return true
	}
	if serviceErr.UpstreamStatus > 0 {
		return upstreamStatusRetryable(serviceErr.UpstreamStatus)
	}
	return serviceErr.Status >= http.StatusInternalServerError
}

// upstreamStatusRetryable treats provider-side availability failures as
// retryable. A 400 or 422 means the request itself is wrong and another model
// would not change that.
func upstreamStatusRetryable(status int) bool {
	switch {
	case status == http.StatusRequestTimeout, status == http.StatusTooManyRequests:
		return true
	case status == http.StatusUnauthorized, status == http.StatusPaymentRequired,
		status == http.StatusForbidden, status == http.StatusNotFound:
		return true
	case status == http.StatusConflict, status == http.StatusTooEarly:
		return true
	case status >= http.StatusInternalServerError:
		return true
	default:
		return false
	}
}

// Itoa formats a resource ID for storage and audit targets.
func Itoa(id int64) string {
	return strconv.FormatInt(id, 10)
}

// EscapeLike escapes the LIKE wildcards in user-supplied search text so the
// term is matched literally.
func EscapeLike(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}
