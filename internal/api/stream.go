package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// eventStream writes OpenAI-compatible SSE frames. Headers are committed only
// when the first event is sent, so a failure before any chunk can still be
// returned as a normal JSON error.
type eventStream struct {
	c       *gin.Context
	started bool
}

func (s *eventStream) emit(payload []byte) error {
	if !s.started {
		s.started = true
		s.c.Header("Content-Type", "text/event-stream")
		s.c.Header("Cache-Control", "no-cache")
		s.c.Header("Connection", "keep-alive")
		s.c.Header("X-Accel-Buffering", "no")
		s.c.Status(http.StatusOK)
	}
	if _, err := s.c.Writer.Write(append([]byte("data: "), payload...)); err != nil {
		return err
	}
	if _, err := s.c.Writer.Write([]byte("\n\n")); err != nil {
		return err
	}
	s.c.Writer.Flush()
	return nil
}
