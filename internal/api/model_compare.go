package api

import (
	"net/http"
	"strconv"
	"time"

	"org-portal/internal/service"

	"github.com/gin-gonic/gin"
)

// comparisonTrialCost is how many trial calls one comparison consumes. Both
// sides run upstream, so the daily and per-minute trial limits are charged for
// two calls from the same buckets the single-model trial uses.
const comparisonTrialCost = 2

// handleTrialModelComparison runs the public model comparison under the same
// access rules as the single-model trial: the administrator decides whether a
// visitor must sign in, signed-in callers need CSRF, and trial rate and daily
// limits apply to both upstream calls.
func (a *App) handleTrialModelComparison(c *gin.Context) {
	var req struct {
		ModelAID  int64  `json:"model_a_id"`
		ModelBID  int64  `json:"model_b_id"`
		Prompt    string `json:"prompt"`
		MaxTokens int    `json:"max_tokens"`
		service.ChatOptions
	}
	if !bindJSON(c, &req) {
		return
	}
	user := currentUser(c)
	if user == nil && a.settings.TrialRequireLogin() {
		fail(c, service.ErrTrialLoginRequired)
		return
	}
	if user != nil {
		if !a.requireCSRF(c) {
			return
		}
		key := strconv.FormatInt(user.ID, 10)
		if !a.limiter.AllowTokens("trial:rpm:user:"+key, a.settings.TrialRPM(), comparisonTrialCost, time.Minute) {
			fail(c, service.ErrRateLimited)
			return
		}
		if !a.limiter.AllowTokens("trial:day:user:"+key, a.settings.TrialDailyLimit(), comparisonTrialCost, 24*time.Hour) {
			fail(c, service.ErrTrialQuota)
			return
		}
	} else {
		clientIP := c.ClientIP()
		if !a.limiter.AllowTokens("trial:rpm:"+clientIP, a.settings.TrialRPM(), comparisonTrialCost, time.Minute) {
			fail(c, service.ErrRateLimited)
			return
		}
		if !a.limiter.AllowTokens("trial:day:"+clientIP, a.settings.TrialDailyLimit(), comparisonTrialCost, 24*time.Hour) {
			fail(c, service.ErrTrialQuota)
			return
		}
	}
	result, err := a.llm.CompareModels(c.Request.Context(), service.ModelComparisonInput{
		ModelAID:  req.ModelAID,
		ModelBID:  req.ModelBID,
		Prompt:    req.Prompt,
		MaxTokens: req.MaxTokens,
		Options:   req.ChatOptions,
	})
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, result)
}
