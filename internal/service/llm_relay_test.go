package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestReadUpstreamError pins the log preview shape: an upstream rejection body
// keeps its message but is flattened to one line and bounded, so a multi-line
// or oversized provider answer cannot flood or break the server log.
func TestReadUpstreamError(t *testing.T) {
	assert.Equal(t, "", readUpstreamError(strings.NewReader("")))
	assert.Equal(t, `{"error":{"code":"ModelNotOpen"}}`,
		readUpstreamError(strings.NewReader("{\"error\":{\"code\":\"ModelNotOpen\"}}\n")))
	assert.Equal(t, "first line second line",
		readUpstreamError(strings.NewReader("first line\n\tsecond line")))
	assert.Len(t, []rune(readUpstreamError(strings.NewReader(strings.Repeat("错", 2000)))), 512)
}
