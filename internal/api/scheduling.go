package api

import (
	"net/http"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// handleListModelScheduling returns the routing strategy and channel order of
// every platform model for the smart scheduling page.
func (a *App) handleListModelScheduling(c *gin.Context) {
	views, err := a.llm.ListModelScheduling(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

type modelSchedulingRequest struct {
	Strategy string `json:"strategy"`
	// Enabled is omitted to keep a new policy enabled.
	Enabled *bool `json:"enabled"`
	// Channels is omitted to leave the per-channel order untouched.
	Channels *[]schedulingChannelRequest `json:"channels"`
}

type schedulingChannelRequest struct {
	ChannelID int64 `json:"channel_id"`
	Priority  int   `json:"priority"`
	Weight    int   `json:"weight"`
}

func (a *App) handleUpdateModelScheduling(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	var req modelSchedulingRequest
	if !bindJSON(c, &req) {
		return
	}
	var channels []service.SchedulingChannelInput
	if req.Channels != nil {
		channels = make([]service.SchedulingChannelInput, 0, len(*req.Channels))
		for _, item := range *req.Channels {
			channels = append(channels, service.SchedulingChannelInput{
				ChannelID: item.ChannelID,
				Priority:  item.Priority,
				Weight:    item.Weight,
			})
		}
	}
	view, err := a.llm.UpdateModelScheduling(currentUser(c), modelID, service.ModelSchedulingInput{
		Strategy: req.Strategy,
		Enabled:  req.Enabled,
		Channels: channels,
	}, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleDeleteModelScheduling removes one model policy so it routes
// automatically across all of its channels again.
func (a *App) handleDeleteModelScheduling(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	view, err := a.llm.DeleteModelScheduling(currentUser(c), modelID, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}
