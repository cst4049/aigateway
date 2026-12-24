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
// relays over their BYOK RPM/TPM limit) always falls back; after an attempt
// only retryable upstream errors or BYOK rate limits fall back.
func byokShouldFallback(match *service.BYOKMatch, err error, attempts int) bool {
	if match == nil {
		return false
	}
	if attempts == 0 {
		return true
	}
	return common.IsRetryableUpstreamError(err) || errors.Is(err, common.ErrRateLimited)
}

// byokTrace builds the call trace for one BYOK attempt. A non-nil route marks
// the relay that answered or was tried last; a non-nil channel is the platform
// channel used by a fallback call. The chain carries the per-attempt records
// from the relay loop plus the platform fallback leg when one ran.
func byokTrace(c *gin.Context, channel *model.Channel, route *model.BYOKRoute, requestID, modelName string, stream bool, attempts int, begin time.Time, chain []service.CallAttempt) service.CallTrace {
	trace := requestTrace(c, requestID, channel, stream)
	trace.RequestedModel = modelName
	trace.RoutingAttempts = attempts
	trace.Attempts = chain
	applyBYOKRouteTrace(&trace, route)
	trace.LatencyMillis = time.Since(begin).Milliseconds()
	trace.E2EMillis = trace.LatencyMillis
	return trace
}

// byokPlatformAttempt describes the platform fallback leg of a BYOK call for
// the routing chain. The channel is known only after the platform route
// returns, so an earlier failure keeps the resolved model name instead.
func byokPlatformAttempt(channel *model.Channel, err error, latency int64) service.CallAttempt {
	attempt := service.CallAttempt{Stage: "platform", Status: "success", LatencyMillis: latency}
	if channel != nil {
		attempt.Name = channel.DisplayName
		if attempt.Name == "" {
			attempt.Name = channel.Name
		}
		attempt.Provider = channel.Provider
	}
	if err != nil {
		attempt.Status = "error"
		attempt.ErrorCode = common.TruncateRunes(err.Error(), 128)
	}
	return attempt
}

func byokSuccessTrace(c *gin.Context, requestID, modelName string, stream bool, attempts int, begin time.Time, result *service.ChatResult, chain []service.CallAttempt) service.CallTrace {
	trace := byokTrace(c, nil, nil, requestID, modelName, stream, attempts, begin, chain)
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	trace.UpstreamRequestID = result.UpstreamRequestID
	return trace
}

func byokErrorTrace(c *gin.Context, channel *model.Channel, route *model.BYOKRoute, requestID, modelName string, stream bool, attempts int, begin time.Time, err error, chain []service.CallAttempt) service.CallTrace {
	trace := byokTrace(c, channel, route, requestID, modelName, stream, attempts, begin, chain)
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	return trace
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
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, stream, 0, begin, err, nil)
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
	writeResult := func(c *gin.Context, result *service.ChatResult) {
		c.JSON(http.StatusOK, result.Response)
	}
	a.runBYOKChat(c, token, match, modelName, req, plan, promptTokens, requestID, begin, writeResult, failOpenAI, payloadResult, payloadErr)
}

// runBYOKChat executes a non-streaming BYOK call and its platform fallback.
func (a *App) runBYOKChat(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, plan *service.ChargePlan, promptTokens int, requestID string, begin time.Time, writeResult func(*gin.Context, *service.ChatResult), failCall func(*gin.Context, error), payloadResult **service.ChatResult, payloadErr *error) {
	item := a.llm.BYOKLogItem(token, modelName)
	result, route, byokModel, attempts, chain, err := a.llm.ChatBYOK(c.Request.Context(), token, match, modelName, req, plan, promptTokens)
	if err == nil && (result == nil || result.Response == nil) {
		err = service.ErrUpstream
	}
	*payloadResult = result
	*payloadErr = err
	if err != nil {
		if byokShouldFallback(match, err, attempts) {
			handled, resolveErr := a.runBYOKFallback(c, token, match, modelName, req, promptTokens, attempts, requestID, begin, chain, writeResult, failCall, payloadResult, payloadErr)
			if handled {
				return
			}
			err = resolveErr
			*payloadErr = err
		}
		trace := byokErrorTrace(c, nil, route, requestID, modelName, false, attempts, begin, err, chain)
		applyCallTiming(&trace, begin, result)
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
		failCall(c, err)
		return
	}
	trace := byokTrace(c, nil, route, requestID, modelName, false, attempts, begin, chain)
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	trace.UpstreamRequestID = result.UpstreamRequestID
	applyCallTiming(&trace, begin, result)
	if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
		*payloadErr = settleErr
		failCall(c, settleErr)
		return
	}
	writeResult(c, result)
}

// runBYOKFallback runs the mapped platform model after a BYOK failure. It
// reports whether the fallback was handled; false means the fallback target
// itself is unavailable, so the caller records the original BYOK failure.
func (a *App) runBYOKFallback(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, promptTokens, byokAttempts int, requestID string, begin time.Time, chain []service.CallAttempt, writeResult func(*gin.Context, *service.ChatResult), failCall func(*gin.Context, error), payloadResult **service.ChatResult, payloadErr *error) (bool, error) {
	fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
	if resolveErr != nil {
		return false, resolveErr
	}
	estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
	fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
	if prepErr != nil {
		*payloadErr = prepErr
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, false, byokAttempts, begin, prepErr, chain)
		trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
		failCall(c, prepErr)
		return true, nil
	}
	platformStarted := time.Now()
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
	// The platform leg joins the chain only when the BYOK stage actually
	// recorded something (a tried or rate-limited relay). With an empty chain
	// no relay was involved at all: the platform call is the whole call, not a
	// fallback, and the chain stays empty like any direct platform call.
	if len(chain) > 0 {
		chain = append(chain, byokPlatformAttempt(channel, routeErr, time.Since(platformStarted).Milliseconds()))
	}
	trace := byokTrace(c, channel, nil, requestID, modelName, false, byokAttempts+platformAttempts, begin, chain)
	trace.HTTPStatus = serviceErrorStatus(routeErr, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(routeErr)
	trace.UpstreamRequestID = serviceUpstreamRequestID(routeErr)
	if platformResult != nil && platformResult.UpstreamRequestID != "" {
		trace.UpstreamRequestID = platformResult.UpstreamRequestID
	}
	applyCallTiming(&trace, begin, platformResult)
	if routeErr != nil {
		_ = a.llm.RecordFailedCall(token, fallbackPlan, usedItem, trace, serviceErrorCode(routeErr, "upstream_error"))
		failCall(c, routeErr)
		return true, nil
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = platformResult.UpstreamStatus
	trace.UpstreamRequestID = platformResult.UpstreamRequestID
	if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
		*payloadErr = settleErr
		failCall(c, settleErr)
		return true, nil
	}
	writeResult(c, platformResult)
	return true, nil
}

// serveBYOKChatStream streams a BYOK answer and handles the platform fallback.
// This wrapper owns request payload storage for the token endpoint.
func (a *App) serveBYOKChatStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, raw []byte, requestID string, begin time.Time, plan *service.ChargePlan, promptTokens int) {
	result, err := a.runBYOKStream(c, token, match, modelName, req, plan, promptTokens, requestID, begin, failOpenAI)
	if a.settings.StoreRequestPayloads() {
		a.saveUsagePayload(requestID, string(raw), payloadOutput(result, err, true), true)
	}
}

// runBYOKStream executes a streaming BYOK call and its platform fallback.
// Once an SSE chunk has been written the stream is committed and no fallback
// is attempted.
func (a *App) runBYOKStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, plan *service.ChargePlan, promptTokens int, requestID string, begin time.Time, failCall func(*gin.Context, error)) (*service.ChatResult, error) {
	stream := &eventStream{c: c}
	emit := stream.emit
	item := a.llm.BYOKLogItem(token, modelName)
	result, route, byokModel, attempts, chain, err := a.llm.ChatBYOKStream(c.Request.Context(), token, match, modelName, req, emit, plan, promptTokens)
	if err == nil && result == nil {
		err = service.ErrUpstream
	}
	payloadErr := err
	if err == nil {
		trace := byokTrace(c, nil, route, requestID, modelName, true, attempts, begin, chain)
		trace.HTTPStatus = http.StatusOK
		trace.UpstreamStatus = result.UpstreamStatus
		trace.UpstreamRequestID = result.UpstreamRequestID
		applyCallTiming(&trace, begin, result)
		if settleErr := a.llm.SettleBYOK(token, plan, item, byokModel, result.Usage, trace); settleErr != nil {
			if stream.started {
				_ = emitErrorEvent(emit, settleErr)
				_ = emitDone(c, emit)
			} else {
				failCall(c, settleErr)
			}
			return result, settleErr
		}
		_ = emitDone(c, emit)
		return result, nil
	}

	canFallback := byokShouldFallback(match, err, attempts) &&
		!stream.started &&
		(result == nil || result.Usage.Empty())
	if canFallback {
		handled, fallbackResult, fallbackErr := a.runBYOKFallbackStream(c, token, match, modelName, req, promptTokens, attempts, requestID, begin, stream, emit, failCall, result, chain)
		if handled {
			return fallbackResult, fallbackErr
		}
		err = fallbackErr
		payloadErr = err
	}

	trace := byokErrorTrace(c, nil, route, requestID, modelName, true, attempts, begin, err, chain)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	applyCallTiming(&trace, begin, result)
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
	if stream.started {
		_ = emitErrorEvent(emit, err)
		_ = emitDone(c, emit)
	} else {
		failCall(c, err)
	}
	return result, payloadErr
}

// runBYOKFallbackStream streams the mapped platform model after a BYOK
// failure. It returns the result and error the caller should store for the
// request payload. A false handled flag means the fallback target is
// unavailable.
func (a *App) runBYOKFallbackStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, promptTokens, byokAttempts int, requestID string, begin time.Time, stream *eventStream, emit func([]byte) error, failCall func(*gin.Context, error), current *service.ChatResult, chain []service.CallAttempt) (bool, *service.ChatResult, error) {
	fallbackItem, resolveErr := a.llm.ResolveBYOKFallback(token, match.FallbackModelID)
	if resolveErr != nil {
		return false, current, resolveErr
	}
	estimate := a.llm.EstimateCostMicrosForRequest(fallbackItem, req)
	fallbackPlan, prepErr := a.llm.CheckCall(token, fallbackItem, estimate, promptTokens)
	if prepErr != nil {
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, true, byokAttempts, begin, prepErr, chain)
		trace.HTTPStatus = serviceErrorStatus(prepErr, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, fallbackItem, trace, serviceErrorCode(prepErr, "insufficient_quota"))
		failCall(c, prepErr)
		return true, current, prepErr
	}
	platformStarted := time.Now()
	platformResult, platformItem, channel, platformAttempts, routeErr := a.llm.ChatRouteStream(c.Request.Context(), token, []model.Model{*fallbackItem}, req, emit)
	if routeErr == nil && platformResult == nil {
		routeErr = service.ErrUpstream
	}
	usedItem := fallbackItem
	if platformItem != nil {
		usedItem = platformItem
	}
	// As in the non-streaming fallback: with nothing recorded at the BYOK
	// stage the platform served the call directly, so no fallback leg joins
	// the chain.
	if len(chain) > 0 {
		chain = append(chain, byokPlatformAttempt(channel, routeErr, time.Since(platformStarted).Milliseconds()))
	}
	trace := byokTrace(c, channel, nil, requestID, modelName, true, byokAttempts+platformAttempts, begin, chain)
	trace.HTTPStatus = serviceErrorStatus(routeErr, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(routeErr)
	trace.UpstreamRequestID = serviceUpstreamRequestID(routeErr)
	if platformResult != nil && platformResult.UpstreamRequestID != "" {
		trace.UpstreamRequestID = platformResult.UpstreamRequestID
	}
	applyCallTiming(&trace, begin, platformResult)
	if routeErr != nil {
		payloadErr := routeErr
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
		if stream.started {
			_ = emitErrorEvent(emit, routeErr)
			_ = emitDone(c, emit)
		} else {
			failCall(c, routeErr)
		}
		return true, platformResult, payloadErr
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = platformResult.UpstreamStatus
	trace.UpstreamRequestID = platformResult.UpstreamRequestID
	if settleErr := a.llm.SettleCharge(token, fallbackPlan, usedItem, platformResult.Usage, trace); settleErr != nil {
		if stream.started {
			_ = emitErrorEvent(emit, settleErr)
			_ = emitDone(c, emit)
		} else {
			failCall(c, settleErr)
		}
		return true, platformResult, settleErr
	}
	_ = emitDone(c, emit)
	return true, platformResult, nil
}

// tryTrialBYOK routes a console trial call through the selected token's
// personal BYOK configuration when a matching BYOK model name exists. It
// reports whether the request was fully handled by the BYOK path.
func (a *App) tryTrialBYOK(c *gin.Context, token *model.APIToken, modelName string, req *trialChatRequest, requestID string, begin time.Time, stream bool, payloadResult **service.ChatResult, payloadErr *error) bool {
	match, err := a.llm.MatchBYOK(token, modelName)
	if err != nil {
		*payloadErr = err
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, stream, 0, begin, err, nil)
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
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, stream, 0, begin, buildErr, nil)
		trace.HTTPStatus = serviceErrorStatus(buildErr, http.StatusBadRequest)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(buildErr, "invalid_request"), trace)
		fail(c, buildErr)
		return
	}
	promptTokens := a.llm.EstimatePromptTokensForRequest(req)
	plan, err := a.llm.CheckBYOKCall(token, promptTokens)
	if err != nil {
		*payloadErr = err
		trace := byokErrorTrace(c, nil, nil, requestID, modelName, stream, 0, begin, err, nil)
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, byokPlan(token), item, trace, serviceErrorCode(err, "insufficient_quota"))
		fail(c, err)
		return
	}
	if stream {
		a.serveTrialBYOKChatStream(c, token, match, modelName, req, requestID, begin, plan, promptTokens, payloadResult, payloadErr)
		return
	}
	writeResult := func(c *gin.Context, result *service.ChatResult) {
		respond(c, http.StatusOK, result)
	}
	a.runBYOKChat(c, token, match, modelName, req, plan, promptTokens, requestID, begin, writeResult, fail, payloadResult, payloadErr)
}

// serveTrialBYOKChatStream streams a trial BYOK answer as SSE and handles the
// platform fallback before the stream commits. The outer trial handler owns
// payload storage for both branches.
func (a *App) serveTrialBYOKChatStream(c *gin.Context, token *model.APIToken, match *service.BYOKMatch, modelName string, req *dto.GeneralOpenAIRequest, requestID string, begin time.Time, plan *service.ChargePlan, promptTokens int, payloadResult **service.ChatResult, payloadErr *error) {
	result, err := a.runBYOKStream(c, token, match, modelName, req, plan, promptTokens, requestID, begin, fail)
	*payloadResult = result
	*payloadErr = err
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
