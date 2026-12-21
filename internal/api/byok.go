package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service"
	"org-portal/internal/service/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

// byokModelsRequest accepts either a JSON string ("a b") or an array of model
// names. Both forms are split on whitespace and commas by the service.
type byokModelsRequest []string

func (m *byokModelsRequest) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*m = []string{value}
		return nil
	}
	if string(data) == "null" {
		*m = nil
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	*m = list
	return nil
}

type byokRouteRequest struct {
	Name           string            `json:"name"`
	Provider       string            `json:"provider"`
	BaseURL        string            `json:"base_url"`
	APIKey         string            `json:"api_key"`
	Enabled        *bool             `json:"enabled"`
	Priority       *int              `json:"priority"`
	Models         byokModelsRequest `json:"models"`
	FallbackModels map[string]int64  `json:"fallback_models"`
}

func (r byokRouteRequest) input() service.BYOKRouteInput {
	return service.BYOKRouteInput{
		Name:           r.Name,
		Provider:       r.Provider,
		BaseURL:        r.BaseURL,
		APIKey:         r.APIKey,
		Enabled:        r.Enabled,
		Priority:       r.Priority,
		Models:         []string(r.Models),
		FallbackModels: r.FallbackModels,
	}
}

func (a *App) handleGetBYOK(c *gin.Context) {
	view, err := a.llm.GetBYOK(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleUpdateBYOKSettings(c *gin.Context) {
	var req struct {
		FallbackMode string `json:"fallback_mode"`
	}
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateBYOKSettings(currentUser(c), req.FallbackMode, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleCreateBYOKRoute(c *gin.Context) {
	var req byokRouteRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateBYOKRoute(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateBYOKRoute(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	var req byokRouteRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateBYOKRoute(currentUser(c), routeID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

type byokRouteStatusRequest struct {
	Enabled *bool  `json:"enabled"`
	Status  string `json:"status"`
}

func (a *App) handleSetBYOKRouteStatus(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	var req byokRouteStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	enabled := false
	switch {
	case req.Enabled != nil:
		enabled = *req.Enabled
	case strings.EqualFold(strings.TrimSpace(req.Status), model.ResourceStatusActive):
		enabled = true
	case strings.EqualFold(strings.TrimSpace(req.Status), model.ResourceStatusDisabled):
		enabled = false
	default:
		fail(c, service.NewFieldError(400, "invalid_status", "Choose active or disabled", map[string]string{"status": "Choose active or disabled"}))
		return
	}
	view, err := a.llm.SetBYOKRouteEnabled(currentUser(c), routeID, enabled, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteBYOKRoute(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	if err := a.llm.DeleteBYOKRoute(currentUser(c), routeID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

// handleTokenBYOKChat runs the personal BYOK branch of /v1/chat/completions.
// The platform rate limits are reserved first; successful BYOK calls settle as
// a zero-cost call-log row. When the user allows platform fallback and every
// relay fails retryably, the mapped platform model is called and billed
// normally.
func (a *App) handleTokenBYOKChat(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, raw []byte, requestID string, begin time.Time, stream bool, payloadResult **service.ChatResult, payloadErr *error, streamOwnsPayload *bool) {
	item := a.llm.BYOKLogItem(token, modelName)
	promptTokens := a.llm.EstimatePromptTokensForRequest(req)
	plan, err := a.llm.CheckBYOKCall(token, promptTokens)
	if err != nil {
		*payloadErr = err
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = modelName
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, byokPlan(token), item, trace, serviceErrorCode(err, "insufficient_quota"))
		failOpenAI(c, err)
		return
	}
	if stream {
		*streamOwnsPayload = true
		a.serveBYOKChatStream(c, token, match, modelName, req, raw, requestID, begin, plan)
		return
	}

	result, route, attempts, err := a.llm.ChatBYOK(c.Request.Context(), token, match, modelName, req)
	if err == nil && (result == nil || result.Response == nil) {
		err = service.ErrUpstream
	}
	*payloadResult = result
	*payloadErr = err
	if err != nil {
		if match.FallbackMode == model.BYOKFallbackPlatform && common.IsRetryableUpstreamError(err) {
			fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, modelName)
			if resolveErr == nil {
				estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
				fallbackPlan, prepErr := a.llm.PrepareFallbackCharge(token, fallbackItem, estimate, plan)
				if prepErr != nil {
					*payloadErr = prepErr
					trace := requestTrace(c, requestID, nil, false)
					trace.RequestedModel = modelName
					trace.RoutingAttempts = attempts
					trace.LatencyMillis = time.Since(begin).Milliseconds()
					trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
					_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
					failOpenAI(c, prepErr)
					return
				}
				platformResult, platformItem, channel, platformAttempts, routeErr := a.llm.ChatRoute(c.Request.Context(), token, []model.Model{*fallbackItem}, req)
				if routeErr == nil && (platformResult == nil || platformResult.Response == nil) {
					routeErr = service.ErrUpstream
				}
				*payloadResult = platformResult
				*payloadErr = routeErr
				usedItem := fallbackItem
				if platformItem != nil {
					usedItem = platformItem
				}
				trace := requestTrace(c, requestID, channel, false)
				trace.RequestedModel = modelName
				trace.RoutingAttempts = attempts + platformAttempts
				trace.LatencyMillis = time.Since(begin).Milliseconds()
				trace.HTTPStatus = serviceErrorStatus(routeErr, http.StatusBadGateway)
				trace.UpstreamStatus = serviceUpstreamStatus(routeErr)
				trace.UpstreamRequestID = serviceUpstreamRequestID(routeErr)
				if routeErr != nil {
					_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(routeErr, "upstream_error"))
					failOpenAI(c, routeErr)
					return
				}
				trace.HTTPStatus = http.StatusOK
				trace.UpstreamStatus = platformResult.UpstreamStatus
				trace.UpstreamRequestID = platformResult.UpstreamRequestID
				if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
					*payloadErr = settleErr
					failOpenAI(c, settleErr)
					return
				}
				c.JSON(http.StatusOK, platformResult.Response)
				return
			}
		}
		trace := requestTrace(c, requestID, nil, false)
		trace.RequestedModel = modelName
		trace.RoutingAttempts = attempts
		applyBYOKRouteTrace(&trace, route)
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
		trace.UpstreamStatus = serviceUpstreamStatus(err)
		trace.UpstreamRequestID = serviceUpstreamRequestID(err)
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
		failOpenAI(c, err)
		return
	}

	trace := requestTrace(c, requestID, nil, false)
	trace.RequestedModel = modelName
	trace.RoutingAttempts = attempts
	applyBYOKRouteTrace(&trace, route)
	trace.LatencyMillis = time.Since(begin).Milliseconds()
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	trace.UpstreamRequestID = result.UpstreamRequestID
	if settleErr := a.llm.SettleBYOK(token, plan, item, result.Usage, trace); settleErr != nil {
		*payloadErr = settleErr
		failOpenAI(c, settleErr)
		return
	}
	c.JSON(http.StatusOK, result.Response)
}

// serveBYOKChatStream streams a BYOK answer and handles the optional platform
// fallback. Once an SSE chunk has been written the stream is committed and no
// fallback is attempted.
func (a *App) serveBYOKChatStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, raw []byte, requestID string, begin time.Time, plan *service.ChargePlan) {
	var payloadResult *service.ChatResult
	var payloadErr error
	defer func() {
		if !a.settings.StoreRequestPayloads() {
			return
		}
		a.saveUsagePayload(requestID, string(raw), payloadOutput(payloadResult, payloadErr, true), true)
	}()
	started := false
	ensureHeaders := func() {
		if started {
			return
		}
		started = true
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
	}
	writeRaw := func(data []byte) error {
		ensureHeaders()
		if _, err := c.Writer.Write(data); err != nil {
			return err
		}
		return nil
	}
	emit := func(payload []byte) error {
		if err := writeRaw(append([]byte("data: "), payload...)); err != nil {
			return err
		}
		if err := writeRaw([]byte("\n\n")); err != nil {
			return err
		}
		c.Writer.Flush()
		return nil
	}

	item := a.llm.BYOKLogItem(token, modelName)
	result, route, byokAttempts, err := a.llm.ChatBYOKStream(c.Request.Context(), token, match, modelName, req, emit)
	if err == nil && result == nil {
		err = service.ErrUpstream
	}
	payloadResult = result
	payloadErr = err
	if err == nil {
		trace := requestTrace(c, requestID, nil, true)
		trace.RequestedModel = modelName
		trace.RoutingAttempts = byokAttempts
		applyBYOKRouteTrace(&trace, route)
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = http.StatusOK
		trace.UpstreamStatus = result.UpstreamStatus
		trace.UpstreamRequestID = result.UpstreamRequestID
		if settleErr := a.llm.SettleBYOK(token, plan, item, result.Usage, trace); settleErr != nil {
			payloadErr = settleErr
			if started {
				_ = emitErrorEvent(emit, settleErr)
				_ = emitDone(c, emit)
				return
			}
			failOpenAI(c, settleErr)
			return
		}
		_ = emitDone(c, emit)
		return
	}

	canFallback := match.FallbackMode == model.BYOKFallbackPlatform &&
		!started &&
		(result == nil || result.Usage.Empty()) &&
		common.IsRetryableUpstreamError(err)
	if canFallback {
		fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, modelName)
		if resolveErr == nil {
			estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
			fallbackPlan, prepErr := a.llm.PrepareFallbackCharge(token, fallbackItem, estimate, plan)
			if prepErr != nil {
				payloadErr = prepErr
				trace := requestTrace(c, requestID, nil, true)
				trace.RequestedModel = modelName
				trace.RoutingAttempts = byokAttempts
				trace.LatencyMillis = time.Since(begin).Milliseconds()
				trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
				_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
				failOpenAI(c, prepErr)
				return
			}
			platformResult, platformItem, channel, platformAttempts, routeErr := a.llm.ChatRouteStream(c.Request.Context(), token, []model.Model{*fallbackItem}, req, emit)
			if routeErr == nil && platformResult == nil {
				routeErr = service.ErrUpstream
			}
			payloadResult = platformResult
			payloadErr = routeErr
			usedItem := fallbackItem
			if platformItem != nil {
				usedItem = platformItem
			}
			trace := requestTrace(c, requestID, channel, true)
			trace.RequestedModel = modelName
			trace.RoutingAttempts = byokAttempts + platformAttempts
			trace.LatencyMillis = time.Since(begin).Milliseconds()
			trace.HTTPStatus = serviceErrorStatus(routeErr, http.StatusBadGateway)
			trace.UpstreamStatus = serviceUpstreamStatus(routeErr)
			trace.UpstreamRequestID = serviceUpstreamRequestID(routeErr)
			if platformResult != nil && platformResult.UpstreamRequestID != "" {
				trace.UpstreamRequestID = platformResult.UpstreamRequestID
			}
			if routeErr != nil {
				if platformResult != nil && !platformResult.Usage.Empty() {
					trace.HTTPStatus = http.StatusOK
					trace.UpstreamStatus = platformResult.UpstreamStatus
					if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
						payloadErr = settleErr
						_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(settleErr, "settle_failed"))
					}
				} else {
					_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(routeErr, "upstream_error"))
				}
				if started {
					_ = emitErrorEvent(emit, routeErr)
					_ = emitDone(c, emit)
					return
				}
				failOpenAI(c, routeErr)
				return
			}
			trace.HTTPStatus = http.StatusOK
			trace.UpstreamStatus = platformResult.UpstreamStatus
			trace.UpstreamRequestID = platformResult.UpstreamRequestID
			if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
				payloadErr = settleErr
				if started {
					_ = emitErrorEvent(emit, settleErr)
					_ = emitDone(c, emit)
					return
				}
				failOpenAI(c, settleErr)
				return
			}
			_ = emitDone(c, emit)
			return
		}
	}

	trace := requestTrace(c, requestID, nil, true)
	trace.RequestedModel = modelName
	trace.RoutingAttempts = byokAttempts
	applyBYOKRouteTrace(&trace, route)
	trace.LatencyMillis = time.Since(begin).Milliseconds()
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if result != nil && !result.Usage.Empty() {
		trace.HTTPStatus = http.StatusOK
		trace.UpstreamStatus = result.UpstreamStatus
		if settleErr := a.llm.SettleBYOK(token, plan, item, result.Usage, trace); settleErr != nil {
			payloadErr = settleErr
			_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(settleErr, "settle_failed"))
		}
	} else {
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
	}
	if started {
		_ = emitErrorEvent(emit, err)
		_ = emitDone(c, emit)
		return
	}
	failOpenAI(c, err)
}

func byokPlan(token *model.APIToken) *service.ChargePlan {
	userID := int64(0)
	if token != nil {
		userID = token.UserID
	}
	return &service.ChargePlan{Source: service.BillingSourceBYOK, UserID: userID}
}

func applyBYOKRouteTrace(trace *service.CallTrace, route *model.BYOKRoute) {
	if trace == nil || route == nil {
		return
	}
	trace.ChannelID = 0
	trace.ChannelName = route.Name
	trace.ChannelProvider = route.Provider
}
