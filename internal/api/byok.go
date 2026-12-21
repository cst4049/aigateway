package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service"
	"org-portal/internal/service/common"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

type byokModelRequest struct {
	Name            string  `json:"name"`
	FallbackModelID int64   `json:"fallback_model_id"`
	RPM             int     `json:"rpm"`
	TPM             int     `json:"tpm"`
	BillingMode     string  `json:"billing_mode"`
	InputPrice      float64 `json:"input_price"`
	OutputPrice     float64 `json:"output_price"`
	UnitPrice       float64 `json:"unit_price"`
	Currency        string  `json:"currency"`
}

type byokRouteRequest struct {
	Name     string             `json:"name"`
	Provider string             `json:"provider"`
	BaseURL  string             `json:"base_url"`
	APIKey   string             `json:"api_key"`
	Enabled  *bool              `json:"enabled"`
	Models   []byokModelRequest `json:"models"`
}

func (r byokRouteRequest) input() service.BYOKRouteInput {
	models := make([]service.BYOKModelInput, 0, len(r.Models))
	for _, item := range r.Models {
		models = append(models, service.BYOKModelInput{
			Name:            item.Name,
			FallbackModelID: item.FallbackModelID,
			RPM:             item.RPM,
			TPM:             item.TPM,
			BillingMode:     item.BillingMode,
			InputPrice:      item.InputPrice,
			OutputPrice:     item.OutputPrice,
			UnitPrice:       item.UnitPrice,
			Currency:        item.Currency,
		})
	}
	return service.BYOKRouteInput{
		Name:     r.Name,
		Provider: r.Provider,
		BaseURL:  r.BaseURL,
		APIKey:   r.APIKey,
		Enabled:  r.Enabled,
		Models:   models,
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

type byokSettingTargetRequest struct {
	BYOKID   int64 `json:"byok_id"`
	Priority int   `json:"priority"`
	Weight   int   `json:"weight"`
}

type byokSettingsRequest struct {
	Strategy           string                     `json:"strategy"`
	Enabled            *bool                      `json:"enabled"`
	FallbackToPlatform *bool                      `json:"fallback_to_platform"`
	Targets            []byokSettingTargetRequest `json:"targets"`
}

func (a *App) handleUpdateBYOKSettings(c *gin.Context) {
	var req byokSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	var targets []service.BYOKSettingTargetInput
	if req.Targets != nil {
		targets = make([]service.BYOKSettingTargetInput, 0, len(req.Targets))
		for _, item := range req.Targets {
			targets = append(targets, service.BYOKSettingTargetInput{
				BYOKID: item.BYOKID, Priority: item.Priority, Weight: item.Weight,
			})
		}
	}
	view, err := a.llm.UpdateBYOKSettings(currentUser(c), service.BYOKSettingsInput{
		Strategy:           req.Strategy,
		Enabled:            req.Enabled,
		FallbackToPlatform: req.FallbackToPlatform,
		Targets:            targets,
	}, requestMeta(c))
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

// byokShouldFallback reports whether a BYOK call result should invoke the
// mapped platform fallback. No upstream attempt at all (no enabled relay, all
// relays over their BYOK RPM/TPM limit) falls back when allowed; after an
// attempt only retryable upstream errors or BYOK rate limits fall back.
func byokShouldFallback(match *service.BYOKMatch, err error, attempts int) bool {
	if match == nil || !match.FallbackToPlatform {
		return false
	}
	if attempts == 0 {
		return true
	}
	return common.IsRetryableUpstreamError(err) || errors.Is(err, common.ErrRateLimited)
}

// handleTokenBYOKChat runs the personal BYOK branch of /v1/chat/completions.
// Successful BYOK calls record the configured reference cost in the call log
// with a zero platform charge, bypassing platform balance checks and traffic
// control. When all relays are unavailable or fail and fallback is enabled,
// the mapped platform model runs the original platform flow (balance check,
// platform traffic limits, billing).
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
		a.serveBYOKChatStream(c, token, match, modelName, req, raw, requestID, begin, plan, promptTokens)
		return
	}

	result, route, byokModel, attempts, err := a.llm.ChatBYOK(c.Request.Context(), token, match, modelName, req, plan, promptTokens)
	if err == nil && (result == nil || result.Response == nil) {
		err = service.ErrUpstream
	}
	*payloadResult = result
	*payloadErr = err
	if err != nil {
		if byokShouldFallback(match, err, attempts) {
			fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
			if resolveErr == nil {
				estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
				fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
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
			err = resolveErr
			*payloadErr = err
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
	if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
		*payloadErr = settleErr
		failOpenAI(c, settleErr)
		return
	}
	c.JSON(http.StatusOK, result.Response)
}

// serveBYOKChatStream streams a BYOK answer and handles the platform fallback.
// Once an SSE chunk has been written the stream is committed and no fallback
// is attempted.
func (a *App) serveBYOKChatStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, raw []byte, requestID string, begin time.Time, plan *service.ChargePlan, promptTokens int) {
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
	result, route, byokModel, byokAttempts, err := a.llm.ChatBYOKStream(c.Request.Context(), token, match, modelName, req, emit, plan, promptTokens)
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
		if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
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

	canFallback := byokShouldFallback(match, err, byokAttempts) &&
		!started &&
		(result == nil || result.Usage.Empty())
	if canFallback {
		fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
		if resolveErr == nil {
			estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
			fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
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
		err = resolveErr
		payloadErr = err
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
		if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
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

// tryTrialBYOK routes a console trial call through the selected token's
// personal BYOK configuration when a matching BYOK model name exists. It
// reports whether the request was fully handled by the BYOK path.
func (a *App) tryTrialBYOK(c *gin.Context, token *model.APIToken, modelName string, req *trialChatRequest, requestID string, begin time.Time, stream bool, payloadResult **service.ChatResult, payloadErr *error) bool {
	match, err := a.llm.MatchBYOK(token, modelName)
	if err != nil {
		*payloadErr = err
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = modelName
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(err, "model_not_found"), trace)
		fail(c, err)
		return true
	}
	if match == nil {
		return false
	}
	a.serveTrialBYOKChat(c, token, match, modelName, req, requestID, begin, stream, payloadResult, payloadErr)
	return true
}

// serveTrialBYOKChat runs the trial BYOK branch. Successful BYOK calls log the
// configured reference cost with a zero platform charge; when the relays are
// unavailable or fail and fallback is allowed, the mapped platform model runs
// the normal trial platform flow and billing.
func (a *App) serveTrialBYOKChat(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, trialReq *trialChatRequest, requestID string, begin time.Time, stream bool, payloadResult **service.ChatResult, payloadErr *error) {
	item := a.llm.BYOKLogItem(token, modelName)
	req, buildErr := a.llm.TrialChatRequest(item, trialReq.Messages, trialReq.MaxTokens, trialReq.ChatOptions, stream)
	if buildErr != nil {
		*payloadErr = buildErr
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = modelName
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(buildErr, http.StatusBadRequest)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(buildErr, "invalid_request"), trace)
		fail(c, buildErr)
		return
	}
	promptTokens := a.llm.EstimatePromptTokensForRequest(req)
	plan, err := a.llm.CheckBYOKCall(token, promptTokens)
	if err != nil {
		*payloadErr = err
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = modelName
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, byokPlan(token), item, trace, serviceErrorCode(err, "insufficient_quota"))
		fail(c, err)
		return
	}
	if stream {
		a.serveTrialBYOKChatStream(c, token, match, modelName, req, requestID, begin, plan, promptTokens, payloadResult, payloadErr)
		return
	}

	result, route, byokModel, attempts, err := a.llm.ChatBYOK(c.Request.Context(), token, match, modelName, req, plan, promptTokens)
	if err == nil && (result == nil || result.Response == nil) {
		err = service.ErrUpstream
	}
	*payloadResult = result
	*payloadErr = err
	if err != nil {
		if byokShouldFallback(match, err, attempts) {
			fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
			if resolveErr == nil {
				estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
				fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
				if prepErr != nil {
					*payloadErr = prepErr
					trace := requestTrace(c, requestID, nil, false)
					trace.RequestedModel = modelName
					trace.RoutingAttempts = attempts
					trace.LatencyMillis = time.Since(begin).Milliseconds()
					trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
					_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
					fail(c, prepErr)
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
				if platformResult != nil && platformResult.UpstreamRequestID != "" {
					trace.UpstreamRequestID = platformResult.UpstreamRequestID
				}
				if routeErr != nil {
					_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(routeErr, "upstream_error"))
					fail(c, routeErr)
					return
				}
				trace.HTTPStatus = http.StatusOK
				trace.UpstreamStatus = platformResult.UpstreamStatus
				trace.UpstreamRequestID = platformResult.UpstreamRequestID
				if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
					*payloadErr = settleErr
					fail(c, settleErr)
					return
				}
				respond(c, http.StatusOK, platformResult)
				return
			}
			err = resolveErr
			*payloadErr = err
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
		fail(c, err)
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
	if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
		*payloadErr = settleErr
		fail(c, settleErr)
		return
	}
	respond(c, http.StatusOK, result)
}

// serveTrialBYOKChatStream streams a trial BYOK answer as SSE and handles the
// platform fallback before the stream commits. The outer trial handler owns
// payload storage for both branches.
func (a *App) serveTrialBYOKChatStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, requestID string, begin time.Time, plan *service.ChargePlan, promptTokens int, payloadResult **service.ChatResult, payloadErr *error) {
	stream := &eventStream{c: c}
	emit := stream.emit

	item := a.llm.BYOKLogItem(token, modelName)
	result, route, byokModel, byokAttempts, err := a.llm.ChatBYOKStream(c.Request.Context(), token, match, modelName, req, emit, plan, promptTokens)
	if err == nil && result == nil {
		err = service.ErrUpstream
	}
	*payloadResult = result
	*payloadErr = err
	if err == nil {
		trace := requestTrace(c, requestID, nil, true)
		trace.RequestedModel = modelName
		trace.RoutingAttempts = byokAttempts
		applyBYOKRouteTrace(&trace, route)
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = http.StatusOK
		trace.UpstreamStatus = result.UpstreamStatus
		trace.UpstreamRequestID = result.UpstreamRequestID
		if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
			*payloadErr = settleErr
			if stream.started {
				_ = emitErrorEvent(emit, settleErr)
				_ = emitDone(c, emit)
			} else {
				fail(c, settleErr)
			}
			return
		}
		_ = emitDone(c, emit)
		return
	}

	canFallback := byokShouldFallback(match, err, byokAttempts) &&
		!stream.started &&
		(result == nil || result.Usage.Empty())
	if canFallback {
		fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
		if resolveErr == nil {
			estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
			fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
			if prepErr != nil {
				*payloadErr = prepErr
				trace := requestTrace(c, requestID, nil, true)
				trace.RequestedModel = modelName
				trace.RoutingAttempts = byokAttempts
				trace.LatencyMillis = time.Since(begin).Milliseconds()
				trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
				_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
				fail(c, prepErr)
				return
			}
			platformResult, platformItem, channel, platformAttempts, routeErr := a.llm.ChatRouteStream(c.Request.Context(), token, []model.Model{*fallbackItem}, req, emit)
			if routeErr == nil && platformResult == nil {
				routeErr = service.ErrUpstream
			}
			*payloadResult = platformResult
			*payloadErr = routeErr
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
						*payloadErr = settleErr
						_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(settleErr, "settle_failed"))
					}
				} else {
					_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(routeErr, "upstream_error"))
				}
				if stream.started {
					_ = emitErrorEvent(emit, routeErr)
					_ = emitDone(c, emit)
				} else {
					fail(c, routeErr)
				}
				return
			}
			trace.HTTPStatus = http.StatusOK
			trace.UpstreamStatus = platformResult.UpstreamStatus
			trace.UpstreamRequestID = platformResult.UpstreamRequestID
			if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
				*payloadErr = settleErr
				if stream.started {
					_ = emitErrorEvent(emit, settleErr)
					_ = emitDone(c, emit)
				} else {
					fail(c, settleErr)
				}
				return
			}
			_ = emitDone(c, emit)
			return
		}
		err = resolveErr
		*payloadErr = err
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
		if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
			*payloadErr = settleErr
			_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(settleErr, "settle_failed"))
		}
	} else {
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
	}
	if stream.started {
		_ = emitErrorEvent(emit, err)
		_ = emitDone(c, emit)
		return
	}
	fail(c, err)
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
