package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestReadUpstreamError pins the log preview shape: an upstream rejection body
// keeps its message but is flattened to one line and bounded, so a multi-line
// or oversized provider answer cannot flood or break the server log.
func TestReadUpstreamError(t *testing.T) {
	assert.Equal(t, "", ReadUpstreamError(strings.NewReader("")))
	assert.Equal(t, `{"error":{"code":"ModelNotOpen"}}`,
		ReadUpstreamError(strings.NewReader("{\"error\":{\"code\":\"ModelNotOpen\"}}\n")))
	assert.Equal(t, "first line second line",
		ReadUpstreamError(strings.NewReader("first line\n\tsecond line")))
	assert.Len(t, []rune(ReadUpstreamError(strings.NewReader(strings.Repeat("错", 2000)))), 512)
}
