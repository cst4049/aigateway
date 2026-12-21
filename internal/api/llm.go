package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

func (a *App) handlePublicSession(c *gin.Context) {
	user := currentUser(c)
	trialRequireLogin := a.settings.TrialRequireLogin()
	if user == nil {
		respond(c, http.StatusOK, gin.H{"authenticated": false, "memberships": []any{}, "trial_require_login": trialRequireLogin})
		return
	}
	memberships, err := a.auth.Memberships(user.ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{
		"authenticated":       true,
		"user":                toUserView(user),
		"memberships":         memberships,
		"csrf_token":          security.DeriveCSRF(a.cfg.CSRFSecret, sessionToken(c)),
		"trial_require_login": trialRequireLogin,
	})
}

func (a *App) handleCatalogModels(c *gin.Context) {
	views, err := a.llm.ListCatalog()
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handlePublicModelSeries(c *gin.Context) {
	views, err := a.llm.ListPublicModelSeries()
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

type filterOptionView struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

// handlePublicModelFilterOptions returns the fixed model plaza filter
// options. The option sets do not depend on the current catalog contents.
func (a *App) handlePublicModelFilterOptions(c *gin.Context) {
	typeLabels := map[int]string{
		model.ModelTypeText:  "Text",
		model.ModelTypeAudio: "Audio",
		model.ModelTypeImage: "Image",
		model.ModelTypeVideo: "Video",
		model.ModelTypeOther: "Other",
	}
	types := make([]filterOptionView, 0, len(model.SupportedModelTypes()))
	for _, value := range model.SupportedModelTypes() {
		types = append(types, filterOptionView{Value: value, Label: typeLabels[value]})
	}

	providerLabels := map[string]string{
		model.ChannelProviderOpenAI:    "OpenAI",
		model.ChannelProviderGemini:    "Google Gemini",
		model.ChannelProviderAnthropic: "Anthropic",
		model.CatalogProviderOther:     "Other",
	}
	providers := make([]filterOptionView, 0, len(model.SupportedCatalogProviderCategories()))
	for _, value := range model.SupportedCatalogProviderCategories() {
		providers = append(providers, filterOptionView{Value: value, Label: providerLabels[value]})
	}

	billingLabels := map[string]string{
		model.BillingModeToken:    "Per 1M tokens",
		model.BillingModeImage:    "Per image",
		model.BillingModeDuration: "Per second",
	}
	billingModes := make([]filterOptionView, 0, len(model.SupportedBillingModes()))
	for _, value := range model.SupportedBillingModes() {
		billingModes = append(billingModes, filterOptionView{Value: value, Label: billingLabels[value]})
	}

	respond(c, http.StatusOK, gin.H{
		"types":         types,
		"providers":     providers,
		"billing_modes": billingModes,
	})
}

func (a *App) handleCatalogModel(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	view, _, _, err := a.llm.CatalogModel(modelID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleModelHealth(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	view, err := a.llm.ModelHealth(modelID, c.Query("window"))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleTrialChat(c *gin.Context) {
	var req struct {
		ModelID   int64                 `json:"model_id"`
		RouteID   int64                 `json:"route_id"`
		Messages  []service.ChatMessage `json:"messages"`
		MaxTokens int                   `json:"max_tokens"`
		Stream    bool                  `json:"stream"`
		service.ChatOptions
	}
	if !bindJSON(c, &req) {
		return
	}
	if req.ModelID > 0 && req.RouteID > 0 {
		fail(c, service.NewError(400, "invalid_request", "Choose a model or a smart route, not both"))
		return
	}
	user := currentUser(c)
	if user == nil && a.settings.TrialRequireLogin() {
		fail(c, service.ErrTrialLoginRequired)
		return
	}
	var items []model.Model
	if req.RouteID > 0 {
		resolved, _, err := a.llm.TrialRoute(nil, req.RouteID)
		if err != nil {
			fail(c, err)
			return
		}
		items = resolved
	} else {
		_, resolvedItem, _, err := a.llm.CatalogModel(req.ModelID)
		if err != nil {
			fail(c, err)
			return
		}
		items = []model.Model{*resolvedItem}
	}
	// Trial limits come from the operations settings; no trial key is needed.
	// Signed-in visitors are limited per account, guests per client address.
	if user != nil {
		if !a.requireCSRF(c) {
			return
		}
		key := strconv.FormatInt(user.ID, 10)
		if !a.trialAllowed(c, "trial:rpm:user:"+key, "trial:day:user:"+key) {
			return
		}
	} else {
		clientIP := c.ClientIP()
		if !a.trialAllowed(c, "trial:rpm:"+clientIP, "trial:day:"+clientIP) {
			return
		}
	}
	if req.Stream {
		stream := &eventStream{c: c}
		emit := stream.emit
		_, _, _, _, streamErr := a.llm.ChatCandidatesStream(c.Request.Context(), nil, items, req.Messages, req.MaxTokens, req.ChatOptions, emit)
		if streamErr != nil {
			if stream.started {
				_ = emitErrorEvent(emit, streamErr)
				_ = emitDone(c, emit)
			} else {
				fail(c, streamErr)
			}
			return
		}
		_ = emitDone(c, emit)
		return
	}
	var result *service.ChatResult
	// ChatCandidates also fails over across the channels serving one model,
	// so a trial keeps working when the first upstream is unavailable.
	result, _, _, _, err := a.llm.ChatCandidates(c.Request.Context(), nil, items, req.Messages, req.MaxTokens, req.ChatOptions)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, result)
}

// trialImageRequest is the image trial body shared by the public and console
// endpoints. TokenID is only read by the console variant.
type trialImageRequest struct {
	TokenID int64  `json:"token_id"`
	ModelID int64  `json:"model_id"`
	Prompt  string `json:"prompt"`
	N       *uint  `json:"n"`
	Size    string `json:"size"`
	Quality string `json:"quality"`
}

// trialImageResponse is the image trial answer in the OpenAI image shape plus
// the billable quantity, so the page can render the images and the usage
// together.
type trialImageResponse struct {
	Model string            `json:"model"`
	Data  []dto.ImageData   `json:"data"`
	Usage service.ChatUsage `json:"usage"`
}

// handleTrialImage runs one public image generation. It shares the chat
// trial's login gate and rate limits and is free, because no API key or plan
// is involved.
func (a *App) handleTrialImage(c *gin.Context) {
	var req trialImageRequest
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
		if !a.trialAllowed(c, "trial:rpm:user:"+key, "trial:day:user:"+key) {
			return
		}
	} else {
		clientIP := c.ClientIP()
		if !a.trialAllowed(c, "trial:rpm:"+clientIP, "trial:day:"+clientIP) {
			return
		}
	}
	_, item, _, err := a.llm.CatalogModel(req.ModelID)
	if err != nil {
		fail(c, err)
		return
	}
	if item.Type != model.ModelTypeImage {
		fail(c, service.NewError(400, "invalid_model_type", "The selected model does not generate images"))
		return
	}
	imageReq, raw, requested, err := buildImageRequest(item.Name, req.Prompt, req.N, req.Size, req.Quality)
	if err != nil {
		fail(c, err)
		return
	}
	result, _, _, err := a.llm.ImageRoute(c.Request.Context(), item, imageReq, raw, requested)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, trialImageResponse{Model: item.Name, Data: result.Images, Usage: result.Usage})
}

// trialAllowed applies the per-minute and per-day trial budgets for one key.
func (a *App) trialAllowed(c *gin.Context, rpmKey, dayKey string) bool {
	if !a.limiter.Allow(rpmKey, a.settings.TrialRPM(), time.Minute) {
		fail(c, service.ErrRateLimited)
		return false
	}
	if !a.limiter.Allow(dayKey, a.settings.TrialDailyLimit(), 24*time.Hour) {
		fail(c, service.ErrTrialQuota)
		return false
	}
	return true
}

// buildImageRequest validates the trial image fields and returns the typed
// request, the raw OpenAI body the adaptors forward, and the validated image
// quantity used for the up-front cost estimate.
func buildImageRequest(modelName, prompt string, n *uint, size, quality string) (*dto.ImageRequest, []byte, int, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, nil, 0, service.NewFieldError(400, "invalid_prompt", "Enter a prompt first", map[string]string{"prompt": "Enter a prompt"})
	}
	if strings.Contains(size, "×") {
		return nil, nil, 0, service.NewFieldError(400, "invalid_size", "Use the format 1024x1024", map[string]string{"size": "Use the format 1024x1024"})
	}
	imageReq := &dto.ImageRequest{Model: modelName, Prompt: prompt, N: n, Size: size, Quality: quality}
	requested, err := imageReq.ImageCount(false)
	if err != nil {
		return nil, nil, 0, service.NewFieldError(400, "invalid_image_count", err.Error(), map[string]string{"n": err.Error()})
	}
	raw, err := json.Marshal(imageReq)
	if err != nil {
		return nil, nil, 0, service.NewError(400, "invalid_request", "The request body could not be encoded")
	}
	return imageReq, raw, requested, nil
}

// imagePayloadOutput renders the stored image response body for the payload
// viewer. Image answers are already JSON, so they are stored verbatim.
func imagePayloadOutput(result *service.ImageResult, err error) string {
	if err == nil && result != nil && len(result.Body) > 0 {
		return string(result.Body)
	}
	if err == nil {
		err = service.ErrUpstream
	}
	encoded, marshalErr := json.Marshal(gin.H{"error": openAIErrorBody(err)["error"]})
	if marshalErr != nil {
		return "{}"
	}
	return string(encoded)
}

// handleTokenChat serves the OpenAI-compatible endpoint authenticated by an
// organization API token instead of a browser session.
func (a *App) handleTokenChat(c *gin.Context) {
	requestID := newRequestID()
	c.Header("X-Request-Id", requestID)
	authorization := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(authorization) < 7 || !strings.EqualFold(authorization[:6], "bearer") || authorization[6] != ' ' {
		failOpenAI(c, service.ErrInvalidToken)
		return
	}
	tokenValue := strings.TrimSpace(authorization[7:])
	if tokenValue == "" {
		failOpenAI(c, service.ErrInvalidToken)
		return
	}
	token, err := a.llm.ResolveToken(tokenValue)
	if err != nil {
		failOpenAI(c, err)
		return
	}
	begin := time.Now()
	raw, readErr := c.GetRawData()
	var req dto.GeneralOpenAIRequest
	if readErr != nil || json.Unmarshal(raw, &req) != nil {
		invalid := service.NewError(400, "invalid_request", "The request body is invalid")
		trace := requestTrace(c, requestID, nil, false)
		_ = a.llm.RecordRejectedTrace(token, "", "invalid_request", trace)
		if a.settings.StoreRequestPayloads() {
			a.saveUsagePayload(requestID, string(raw), payloadOutput(nil, invalid, false), false)
		}
		failOpenAI(c, invalid)
		return
	}
	stream := req.Stream != nil && *req.Stream
	var payloadResult *service.ChatResult
	var payloadErr error
	streamOwnsPayload := false
	defer func() {
		if streamOwnsPayload || !a.settings.StoreRequestPayloads() {
			return
		}
		a.saveUsagePayload(requestID, string(raw), payloadOutput(payloadResult, payloadErr, stream), stream)
	}()
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		payloadErr = service.NewError(400, "model_required", "The model field is required")
		_ = a.llm.RecordRejectedTrace(token, "", "model_required", requestTrace(c, requestID, nil, stream))
		failOpenAI(c, payloadErr)
		return
	}
	req.Model = modelName
	if byokMatch, matchErr := a.llm.MatchBYOK(token, modelName); matchErr != nil {
		payloadErr = matchErr
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = modelName
		trace.HTTPStatus = serviceErrorStatus(matchErr, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(matchErr, "model_not_found"), trace)
		failOpenAI(c, matchErr)
		return
	} else if byokMatch != nil {
		a.handleTokenBYOKChat(c, token, byokMatch, modelName, &req, raw, requestID, begin, stream, &payloadResult, &payloadErr, &streamOwnsPayload)
		return
	}
	items, routeName, err := a.llm.ResolveTokenModels(token, modelName)
	if err != nil {
		payloadErr = err
		trace := requestTrace(c, requestID, nil, stream)
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(err, "model_not_found"), trace)
		failOpenAI(c, err)
		return
	}
	primary := &items[0]
	// A route may contain models with different prices. Reserve the highest
	// price estimate so a fallback cannot run past the account checks. TPM
	// reserves the prompt only; measured usage is added when the call settles.
	estimate := a.llm.EstimateCostMicrosForRequest(primary, &req)
	promptTokens := a.llm.EstimatePromptTokensForRequest(&req)
	for i := 1; i < len(items); i++ {
		estimate = max(estimate, a.llm.EstimateCostMicrosForRequest(&items[i], &req))
	}
	trace := requestTrace(c, requestID, nil, stream)
	trace.RequestedModel = routeName
	plan, err := a.llm.CheckCall(token, primary, estimate, promptTokens)
	if err != nil {
		payloadErr = err
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, primary, trace, serviceErrorCode(err, "insufficient_quota"))
		failOpenAI(c, err)
		return
	}
	start := time.Now()
	if stream {
		streamOwnsPayload = true
		a.serveChatStream(c, token, plan, items, routeName, &req, raw, requestID, start)
		return
	}
	result, item, channel, attempts, err := a.llm.ChatRoute(c.Request.Context(), token, items, &req)
	payloadResult = result
	payloadErr = err
	latency := time.Since(start).Milliseconds()
	trace = requestTrace(c, requestID, channel, false)
	trace.RequestedModel = routeName
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = latency
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if item == nil {
		item = primary
	}
	if err != nil {
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
		failOpenAI(c, err)
		return
	}
	if result.Response == nil {
		payloadErr = service.ErrUpstream
		_ = a.llm.RecordFailedCall(token, plan, item, trace, "upstream_error")
		failOpenAI(c, service.ErrUpstream)
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	trace.UpstreamRequestID = result.UpstreamRequestID
	if err := a.llm.SettleCharge(token, plan, item, result.Usage, trace); err != nil {
		payloadErr = err
		failOpenAI(c, err)
		return
	}
	c.JSON(http.StatusOK, result.Response)
}

// handleTokenImage serves the OpenAI-compatible image generation endpoint
// authenticated by an organization API token. The request is forwarded in the
// OpenAI image shape; each provider adaptor only changes what its vendor
// requires, and billing settles on the image count returned by the provider.
func (a *App) handleTokenImage(c *gin.Context) {
	requestID := newRequestID()
	c.Header("X-Request-Id", requestID)
	authorization := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(authorization) < 7 || !strings.EqualFold(authorization[:6], "bearer") || authorization[6] != ' ' {
		failOpenAI(c, service.ErrInvalidToken)
		return
	}
	tokenValue := strings.TrimSpace(authorization[7:])
	if tokenValue == "" {
		failOpenAI(c, service.ErrInvalidToken)
		return
	}
	token, err := a.llm.ResolveToken(tokenValue)
	if err != nil {
		failOpenAI(c, err)
		return
	}
	begin := time.Now()
	raw, readErr := c.GetRawData()
	var req dto.ImageRequest
	if readErr != nil || json.Unmarshal(raw, &req) != nil {
		invalid := service.NewError(400, "invalid_request", "The request body is invalid")
		_ = a.llm.RecordRejectedTrace(token, "", "invalid_request", requestTrace(c, requestID, nil, false))
		if a.settings.StoreRequestPayloads() {
			a.saveUsagePayload(requestID, string(raw), imagePayloadOutput(nil, invalid), false)
		}
		failOpenAI(c, invalid)
		return
	}
	var payloadResult *service.ImageResult
	var payloadErr error
	defer func() {
		if !a.settings.StoreRequestPayloads() {
			return
		}
		a.saveUsagePayload(requestID, string(raw), imagePayloadOutput(payloadResult, payloadErr), false)
	}()
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		payloadErr = service.NewError(400, "model_required", "The model field is required")
		_ = a.llm.RecordRejectedTrace(token, "", "model_required", requestTrace(c, requestID, nil, false))
		failOpenAI(c, payloadErr)
		return
	}
	req.Model = modelName
	if req.Stream != nil && *req.Stream {
		payloadErr = service.NewError(400, "unsupported_request", "Streaming image responses are not supported")
		_ = a.llm.RecordRejectedTrace(token, modelName, "unsupported_request", requestTrace(c, requestID, nil, false))
		failOpenAI(c, payloadErr)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		payloadErr = service.NewFieldError(400, "invalid_prompt", "Enter a prompt first", map[string]string{"prompt": "Enter a prompt"})
		_ = a.llm.RecordRejectedTrace(token, modelName, "invalid_prompt", requestTrace(c, requestID, nil, false))
		failOpenAI(c, payloadErr)
		return
	}
	if strings.Contains(req.Size, "×") {
		payloadErr = service.NewFieldError(400, "invalid_size", "Use the format 1024x1024", map[string]string{"size": "Use the format 1024x1024"})
		_ = a.llm.RecordRejectedTrace(token, modelName, "invalid_size", requestTrace(c, requestID, nil, false))
		failOpenAI(c, payloadErr)
		return
	}
	// Some providers carry the real count inside a "parameters" object. Parse
	// it so a wrapped count is bounded before it reaches billing.
	if rawParameters, ok := req.Extra["parameters"]; ok {
		var parameters dto.ImageBillingParameters
		if json.Unmarshal(rawParameters, &parameters) != nil {
			payloadErr = service.NewFieldError(400, "invalid_request", "parameters must be an object", map[string]string{"parameters": "parameters must be an object"})
			_ = a.llm.RecordRejectedTrace(token, modelName, "invalid_request", requestTrace(c, requestID, nil, false))
			failOpenAI(c, payloadErr)
			return
		}
		req.BillingParameters = &parameters
	}
	requested, err := req.ImageCount(false)
	if err != nil {
		payloadErr = service.NewFieldError(400, "invalid_image_count", err.Error(), map[string]string{"n": err.Error()})
		_ = a.llm.RecordRejectedTrace(token, modelName, "invalid_image_count", requestTrace(c, requestID, nil, false))
		failOpenAI(c, payloadErr)
		return
	}
	items, routeName, err := a.llm.ResolveTokenModels(token, modelName)
	if err != nil {
		payloadErr = err
		trace := requestTrace(c, requestID, nil, false)
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, modelName, serviceErrorCode(err, "model_not_found"), trace)
		failOpenAI(c, err)
		return
	}
	primary := &items[0]
	if primary.Type != model.ModelTypeImage {
		payloadErr = service.NewError(400, "invalid_model_type", "The selected model does not generate images")
		trace := requestTrace(c, requestID, nil, false)
		trace.HTTPStatus = http.StatusBadRequest
		_ = a.llm.RecordRejectedTrace(token, modelName, "invalid_model_type", trace)
		failOpenAI(c, payloadErr)
		return
	}
	// Reserve the price of the requested quantity; settlement uses the count
	// the provider actually returned.
	estimate := a.llm.CostMicros(primary, service.ChatUsage{ImageCount: requested})
	trace := requestTrace(c, requestID, nil, false)
	trace.RequestedModel = routeName
	plan, err := a.llm.CheckCall(token, primary, estimate, 0)
	if err != nil {
		payloadErr = err
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, primary, trace, serviceErrorCode(err, "insufficient_quota"))
		failOpenAI(c, err)
		return
	}
	start := time.Now()
	result, channel, attempts, err := a.llm.ImageRoute(c.Request.Context(), primary, &req, raw, requested)
	payloadResult = result
	payloadErr = err
	item := primary
	trace = requestTrace(c, requestID, channel, false)
	trace.RequestedModel = routeName
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = time.Since(start).Milliseconds()
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if err != nil {
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
		failOpenAI(c, err)
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	if result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if err := a.llm.SettleCharge(token, plan, item, result.Usage, trace); err != nil {
		payloadErr = err
		failOpenAI(c, err)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", result.Body)
}

// serveChatStream forwards upstream SSE frames to the client and settles the
// charge once the stream ends. It never writes a JSON body, because response
// headers are committed by the first event.
func (a *App) serveChatStream(c *gin.Context, token *model.APIToken, plan *service.ChargePlan, items []model.Model, routeName string, req *dto.GeneralOpenAIRequest, raw []byte, requestID string, start time.Time) {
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

	result, item, channel, attempts, err := a.llm.ChatRouteStream(c.Request.Context(), token, items, req, emit)
	payloadResult = result
	payloadErr = err
	if item == nil {
		item = &items[0]
	}
	latency := time.Since(start).Milliseconds()
	trace := requestTrace(c, requestID, channel, true)
	trace.RequestedModel = routeName
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = latency
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if err != nil {
		// Tokens already produced by the provider are billed even when the
		// downstream connection broke or the upstream stream failed midway.
		if result != nil && !result.Usage.Empty() {
			trace.HTTPStatus = http.StatusOK
			trace.UpstreamStatus = result.UpstreamStatus
			if settleErr := a.llm.SettleCharge(token, plan, item, result.Usage, trace); settleErr != nil {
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
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	if err := a.llm.SettleCharge(token, plan, item, result.Usage, trace); err != nil {
		payloadErr = err
		if started {
			_ = emitErrorEvent(emit, err)
			_ = emitDone(c, emit)
			return
		}
		failOpenAI(c, err)
		return
	}
	_ = emitDone(c, emit)
}

// newRequestID returns the gateway request id used to correlate the call log,
// the optional input/output payload and the X-Request-Id response header.
func newRequestID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "req_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return "req_" + hex.EncodeToString(raw)
}

// requestTrace captures the client metadata and channel used by one call.
func requestTrace(c *gin.Context, requestID string, channel *model.Channel, stream bool) service.CallTrace {
	trace := service.CallTrace{
		RequestID: requestID,
		IsStream:  stream,
		ClientIP:  c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
	}
	if channel != nil {
		trace.ChannelID = channel.ID
		trace.ChannelName = channel.DisplayName
		if trace.ChannelName == "" {
			trace.ChannelName = channel.Name
		}
		trace.ChannelProvider = channel.Provider
	}
	return trace
}

// payloadOutput renders the stored response body. Non-streaming responses keep
// the full provider completion; streaming responses keep the aggregated
// content because their wire format is a sequence of SSE frames.
func payloadOutput(result *service.ChatResult, err error, stream bool) string {
	body := gin.H{}
	if stream {
		body["stream"] = true
	}
	if result != nil {
		body["content"] = result.Content
		body["model"] = result.Model
		body["usage"] = result.Usage
	}
	if err != nil {
		body["error"] = openAIErrorBody(err)["error"]
	}
	if !stream && result != nil && result.Response != nil && err == nil {
		body["response"] = result.Response
	}
	if len(body) == 0 {
		body["error"] = openAIErrorBody(service.ErrUpstream)["error"]
	}
	encoded, marshalErr := json.Marshal(body)
	if marshalErr != nil {
		return "{}"
	}
	return string(encoded)
}

// saveUsagePayload writes one request/response pair when administrators have
// enabled content storage. Storage failures never affect the client response.
func (a *App) saveUsagePayload(requestID, input, output string, stream bool) {
	if !a.settings.StoreRequestPayloads() {
		return
	}
	if err := a.llm.SaveUsagePayload(requestID, input, output, stream); err != nil {
		log.Printf("store usage payload %s: %v", requestID, err)
	}
}

func emitErrorEvent(emit func([]byte) error, err error) error {
	payload, marshalErr := json.Marshal(openAIErrorBody(err))
	if marshalErr != nil {
		return marshalErr
	}
	return emit(payload)
}

func emitDone(c *gin.Context, emit func([]byte) error) error {
	if err := emit([]byte("[DONE]")); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

func failOpenAI(c *gin.Context, err error) {
	c.AbortWithStatusJSON(openAIErrorStatus(err), openAIErrorBody(err))
}

func openAIErrorStatus(err error) int {
	status := http.StatusBadRequest
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) && serviceErr.Status > 0 {
		status = serviceErr.Status
	}
	return status
}

func openAIErrorBody(err error) gin.H {
	code := "invalid_request"
	message := "The request could not be processed"
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) {
		code = serviceErr.Code
		message = serviceErr.Message
	}
	return gin.H{"error": gin.H{
		"message": message,
		"type":    code,
		"code":    code,
	}}
}

// serviceErrorCode returns the stable error code recorded in call logs.
func serviceErrorCode(err error, fallback string) string {
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) {
		return serviceErr.Code
	}
	return fallback
}

// serviceErrorStatus returns the HTTP status sent to the caller and recorded
// in the call log.
func serviceErrorStatus(err error, fallback int) int {
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) && serviceErr.Status > 0 {
		return serviceErr.Status
	}
	return fallback
}

// serviceUpstreamStatus returns the provider's raw status when it answered
// with a non-2xx code.
func serviceUpstreamStatus(err error) int {
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) {
		return serviceErr.UpstreamStatus
	}
	return 0
}

// serviceUpstreamRequestID returns the provider's own request id when it sent
// one, so a gateway call can be traced across systems even when it failed.
func serviceUpstreamRequestID(err error) string {
	var serviceErr *service.Error
	if errors.As(err, &serviceErr) {
		return serviceErr.UpstreamRequestID
	}
	return ""
}

func completionID() string {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "chatcmpl-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return "chatcmpl-" + hex.EncodeToString(raw)
}

func (a *App) handleListChannels(c *gin.Context) {
	views, err := a.llm.ListChannels(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleChannelHealth(c *gin.Context) {
	channelID, ok := pathID(c, "channelId")
	if !ok {
		return
	}
	view, err := a.llm.ChannelHealth(currentUser(c), channelID, c.Query("window"))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleMonitorHealth(c *gin.Context) {
	view, err := a.llm.MonitorHealth(currentUser(c), c.Query("window"))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleMonitorSystem(c *gin.Context) {
	view, err := a.systemMonitor.SystemResources(c.Query("window"))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// handleListSystemAlerts returns the platform-health alert history shown on
// the system alerts page.
func (a *App) handleListSystemAlerts(c *gin.Context) {
	page, pageSize := pagination(c)
	views, total, err := a.systemAlerts.List(page, pageSize, c.Query("status"), c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, views, total, page, pageSize)
}

type channelModelRequest struct {
	ModelID       int64  `json:"model_id"`
	UpstreamModel string `json:"upstream_model"`
	RPM           int    `json:"rpm"`
	TPM           int    `json:"tpm"`
	ContextLength int    `json:"context_length"`
}

type channelRequest struct {
	Name         string                `json:"name"`
	DisplayName  string                `json:"display_name"`
	Description  string                `json:"description"`
	Provider     string                `json:"provider"`
	Protocol     string                `json:"protocol"`
	BaseURL      string                `json:"base_url"`
	APIKey       string                `json:"api_key"`
	Status       string                `json:"status"`
	ProbeEnabled *bool                 `json:"probe_enabled"`
	Models       []int64               `json:"models"`
	ModelLinks   []channelModelRequest `json:"model_links"`
}

func (req channelRequest) input() service.ChannelInput {
	var modelLinks []service.ChannelModelInput
	if req.ModelLinks != nil {
		modelLinks = make([]service.ChannelModelInput, 0, len(req.ModelLinks))
		for _, link := range req.ModelLinks {
			modelLinks = append(modelLinks, service.ChannelModelInput{
				ModelID:       link.ModelID,
				UpstreamModel: link.UpstreamModel,
				RPM:           link.RPM,
				TPM:           link.TPM,
				ContextLength: link.ContextLength,
			})
		}
	}
	input := service.ChannelInput{
		Name:         req.Name,
		DisplayName:  req.DisplayName,
		Description:  req.Description,
		Provider:     req.Provider,
		Protocol:     req.Protocol,
		BaseURL:      req.BaseURL,
		APIKey:       req.APIKey,
		Status:       req.Status,
		ProbeEnabled: req.ProbeEnabled,
		Models:       req.Models,
	}
	if req.ModelLinks != nil {
		input.ModelLinks = modelLinks
	}
	return input
}

func (a *App) handleCreateChannel(c *gin.Context) {
	var req channelRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateChannel(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateChannel(c *gin.Context) {
	channelID, ok := pathID(c, "channelId")
	if !ok {
		return
	}
	var req channelRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateChannel(currentUser(c), channelID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteChannel(c *gin.Context) {
	channelID, ok := pathID(c, "channelId")
	if !ok {
		return
	}
	if err := a.llm.DeleteChannel(currentUser(c), channelID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleListModels(c *gin.Context) {
	views, err := a.llm.ListModels(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

type modelRequest struct {
	Type          int     `json:"type"`
	SeriesID      int64   `json:"series_id"`
	Labels        string  `json:"labels"`
	Name          string  `json:"name"`
	DisplayName   string  `json:"display_name"`
	Description   string  `json:"description"`
	InputPrice    float64 `json:"input_price"`
	OutputPrice   float64 `json:"output_price"`
	BillingMode   string  `json:"billing_mode"`
	UnitPrice     float64 `json:"unit_price"`
	Currency      string  `json:"currency"`
	ContextLength int     `json:"context_length"`
	MaxOutput     int     `json:"max_output"`
	RPM           int     `json:"rpm"`
	TPM           int     `json:"tpm"`
	Status        string  `json:"status"`
}

func (req modelRequest) input() service.ModelInput {
	return service.ModelInput{
		Type:          req.Type,
		SeriesID:      req.SeriesID,
		Labels:        req.Labels,
		Name:          req.Name,
		DisplayName:   req.DisplayName,
		Description:   req.Description,
		InputPrice:    req.InputPrice,
		OutputPrice:   req.OutputPrice,
		BillingMode:   req.BillingMode,
		UnitPrice:     req.UnitPrice,
		Currency:      req.Currency,
		ContextLength: req.ContextLength,
		MaxOutput:     req.MaxOutput,
		RPM:           req.RPM,
		TPM:           req.TPM,
		Status:        req.Status,
	}
}

func (a *App) handleCreateModel(c *gin.Context) {
	var req modelRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateModel(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateModel(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	var req modelRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateModel(currentUser(c), modelID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteModel(c *gin.Context) {
	modelID, ok := pathID(c, "modelId")
	if !ok {
		return
	}
	if err := a.llm.DeleteModel(currentUser(c), modelID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

type smartRouteRequest struct {
	Name        string                    `json:"name"`
	DisplayName string                    `json:"display_name"`
	Description string                    `json:"description"`
	Strategy    string                    `json:"strategy"`
	Status      string                    `json:"status"`
	Targets     []smartRouteTargetRequest `json:"targets"`
}

type smartRouteTargetRequest struct {
	ModelID  int64 `json:"model_id"`
	Priority int   `json:"priority"`
	Weight   int   `json:"weight"`
}

func (req smartRouteRequest) input() service.SmartRouteInput {
	targets := make([]service.SmartRouteTargetInput, 0, len(req.Targets))
	for _, target := range req.Targets {
		targets = append(targets, service.SmartRouteTargetInput{
			ModelID:  target.ModelID,
			Priority: target.Priority,
			Weight:   target.Weight,
		})
	}
	return service.SmartRouteInput{
		Name:        req.Name,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Strategy:    req.Strategy,
		Status:      req.Status,
		Targets:     targets,
	}
}

func (a *App) handleListSmartRoutes(c *gin.Context) {
	views, err := a.llm.ListSmartRoutes(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateSmartRoute(c *gin.Context) {
	var req smartRouteRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateSmartRoute(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateSmartRoute(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	var req smartRouteRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateSmartRoute(currentUser(c), routeID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteSmartRoute(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	if err := a.llm.DeleteSmartRoute(currentUser(c), routeID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

// handleCatalogRoutes lists the active smart route aliases callers may request.
func (a *App) handleCatalogRoutes(c *gin.Context) {
	views, err := a.llm.CatalogRoutes()
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

// handleCatalogRoute returns one active smart route for the public trial page.
func (a *App) handleCatalogRoute(c *gin.Context) {
	routeID, ok := pathID(c, "routeId")
	if !ok {
		return
	}
	view, err := a.llm.CatalogRoute(routeID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

type seriesRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

func (req seriesRequest) input() service.SeriesInput {
	return service.SeriesInput{
		Name:        req.Name,
		Description: req.Description,
		SortOrder:   req.SortOrder,
	}
}

func (a *App) handleListModelSeries(c *gin.Context) {
	views, err := a.llm.ListModelSeries(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateModelSeries(c *gin.Context) {
	var req seriesRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateModelSeries(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateModelSeries(c *gin.Context) {
	seriesID, ok := pathID(c, "seriesId")
	if !ok {
		return
	}
	var req seriesRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateModelSeries(currentUser(c), seriesID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteModelSeries(c *gin.Context) {
	seriesID, ok := pathID(c, "seriesId")
	if !ok {
		return
	}
	if err := a.llm.DeleteModelSeries(currentUser(c), seriesID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleListTokens(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	// The member view asks for its own keys even when the caller manages the
	// organization.
	mineOnly := c.Query("mine") == "1" || c.Query("mine") == "true"
	views, err := a.llm.ListOrgTokens(currentUser(c), orgID, mineOnly)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

type tokenRequest struct {
	Name          string   `json:"name"`
	RPM           int      `json:"rpm"`
	TPM           int      `json:"tpm"`
	AllowedModels []string `json:"allowed_models"`
	ExpiresDays   int      `json:"expires_days"`
}

func (req tokenRequest) input() service.TokenInput {
	return service.TokenInput{
		Name:          req.Name,
		RPM:           req.RPM,
		TPM:           req.TPM,
		AllowedModels: req.AllowedModels,
		ExpiresDays:   req.ExpiresDays,
	}
}

func (a *App) handleCreateToken(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req tokenRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateToken(currentUser(c), orgID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateToken(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateToken(currentUser(c), orgID, tokenID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteToken(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	if err := a.llm.DeleteToken(currentUser(c), orgID, tokenID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

type tokenStatusRequest struct {
	Status string `json:"status"`
}

func (a *App) handleSetTokenStatus(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	disabled, err := tokenDisabledStatus(req.Status)
	if err != nil {
		fail(c, err)
		return
	}
	view, err := a.llm.SetTokenStatus(currentUser(c), orgID, tokenID, disabled, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// tokenDisabledStatus maps the API status field onto the disable operation.
// Only "active" and "disabled" are valid; revocation is permanent and handled
// by deleting the token instead.
func tokenDisabledStatus(status string) (bool, error) {
	switch status {
	case "active":
		return false, nil
	case "disabled":
		return true, nil
	default:
		return false, service.NewFieldError(400, "invalid_status", "Choose active or disabled", map[string]string{"status": "Choose active or disabled"})
	}
}

// --- Personal resources ---------------------------------------------------

func (a *App) handleMyTokens(c *gin.Context) {
	views, err := a.llm.ListUserTokens(currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

func (a *App) handleCreateMyToken(c *gin.Context) {
	var req tokenRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.CreateUserToken(currentUser(c), req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusCreated, view)
}

func (a *App) handleUpdateMyToken(c *gin.Context) {
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.UpdateUserToken(currentUser(c), tokenID, req.input(), requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

type tokenTrafficRequest struct {
	RPM int `json:"rpm"`
	TPM int `json:"tpm"`
}

func (a *App) handleSetMyTokenTraffic(c *gin.Context) {
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenTrafficRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetUserTokenTraffic(currentUser(c), tokenID, req.RPM, req.TPM, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleSetTokenTraffic(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenTrafficRequest
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetTokenTraffic(currentUser(c), orgID, tokenID, req.RPM, req.TPM, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteMyTokenTraffic(c *gin.Context) {
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	view, err := a.llm.DeleteUserTokenTraffic(currentUser(c), tokenID, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteTokenTraffic(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	view, err := a.llm.DeleteTokenTraffic(currentUser(c), orgID, tokenID, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleDeleteMyToken(c *gin.Context) {
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	if err := a.llm.DeleteUserToken(currentUser(c), tokenID, requestMeta(c)); err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"ok": true})
}

func (a *App) handleSetMyTokenStatus(c *gin.Context) {
	tokenID, ok := pathID(c, "tokenId")
	if !ok {
		return
	}
	var req tokenStatusRequest
	if !bindJSON(c, &req) {
		return
	}
	disabled, err := tokenDisabledStatus(req.Status)
	if err != nil {
		fail(c, err)
		return
	}
	view, err := a.llm.SetUserTokenStatus(currentUser(c), tokenID, disabled, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleMyWallet(c *gin.Context) {
	view, err := a.llm.Wallet(currentUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleMyTrialModels(c *gin.Context) {
	if currentUser(c).IsStaff() {
		fail(c, service.ErrAdminPersonal)
		return
	}
	views, err := a.llm.ListTrialModels()
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, views)
}

// trialChatRequest is the console chat body. It selects one API key and either
// a catalog model, a smart route, or one of the caller's personal BYOK models.
type trialChatRequest struct {
	TokenID   int64                 `json:"token_id"`
	ModelID   int64                 `json:"model_id"`
	RouteID   int64                 `json:"route_id"`
	ModelName string                `json:"model_name"`
	Messages  []service.ChatMessage `json:"messages"`
	MaxTokens int                   `json:"max_tokens"`
	Stream    bool                  `json:"stream"`
	service.ChatOptions
}

// handleMyTrialChat runs the console trial with one of the caller's personal
// API keys. The selected key authorizes the model, applies its rate and daily
// limits, and determines who pays for a platform model.
func (a *App) handleMyTrialChat(c *gin.Context) {
	user := currentUser(c)
	if user.IsStaff() {
		fail(c, service.ErrAdminPersonal)
		return
	}
	a.serveTrialChat(c, func(req *trialChatRequest) (*model.APIToken, error) {
		return a.llm.ResolveUserToken(user.ID, req.TokenID)
	}, "trial:user:"+strconv.FormatInt(user.ID, 10))
}

// handleOrgMemberTrialChat runs the member-view online chat with one of the
// caller's own organization API keys. The call is billed to the member's
// assigned allowance and recorded against this organization.
func (a *App) handleOrgMemberTrialChat(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	user := currentUser(c)
	a.serveTrialChat(c, func(req *trialChatRequest) (*model.APIToken, error) {
		return a.llm.ResolveMemberToken(user.ID, orgID, req.TokenID)
	}, "trial:org:"+strconv.FormatInt(orgID, 10)+":"+strconv.FormatInt(user.ID, 10))
}

// handleMyTrialImage runs the image trial with one of the caller's personal
// API keys.
func (a *App) handleMyTrialImage(c *gin.Context) {
	user := currentUser(c)
	if user.IsStaff() {
		fail(c, service.ErrAdminPersonal)
		return
	}
	a.serveTrialImage(c, func(req *trialImageRequest) (*model.APIToken, error) {
		return a.llm.ResolveUserToken(user.ID, req.TokenID)
	}, "trial:user:"+strconv.FormatInt(user.ID, 10))
}

// handleOrgMemberTrialImage runs the image trial from the member view with one
// of the caller's own organization API keys.
func (a *App) handleOrgMemberTrialImage(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	user := currentUser(c)
	a.serveTrialImage(c, func(req *trialImageRequest) (*model.APIToken, error) {
		return a.llm.ResolveMemberToken(user.ID, orgID, req.TokenID)
	}, "trial:org:"+strconv.FormatInt(orgID, 10)+":"+strconv.FormatInt(user.ID, 10))
}

// serveTrialImage parses and runs one console image request. resolve chooses
// the API key, which decides who pays and which limits apply.
func (a *App) serveTrialImage(c *gin.Context, resolve func(*trialImageRequest) (*model.APIToken, error), trialLimitKey string) {
	requestID := newRequestID()
	c.Header("X-Request-Id", requestID)
	raw, readErr := c.GetRawData()
	var req trialImageRequest
	if readErr != nil || json.Unmarshal(raw, &req) != nil {
		fail(c, service.NewError(400, "invalid_request", "The request body is invalid"))
		return
	}
	var payloadResult *service.ImageResult
	var payloadErr error
	defer func() {
		if !a.settings.StoreRequestPayloads() {
			return
		}
		a.saveUsagePayload(requestID, string(raw), imagePayloadOutput(payloadResult, payloadErr), false)
	}()
	token, err := resolve(&req)
	if err != nil {
		payloadErr = err
		fail(c, err)
		return
	}
	begin := time.Now()
	if !a.limiter.Allow(trialLimitKey, a.cfg.ChatRPM, time.Minute) {
		payloadErr = service.ErrRateLimited
		trace := requestTrace(c, requestID, nil, false)
		trace.HTTPStatus = http.StatusTooManyRequests
		_ = a.llm.RecordRejectedTrace(token, "", "rate_limited", trace)
		fail(c, payloadErr)
		return
	}
	_, item, channel, err := a.llm.TrialModelForToken(token, req.ModelID)
	if err != nil {
		payloadErr = err
		trace := requestTrace(c, requestID, nil, false)
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, "", serviceErrorCode(err, "model_not_found"), trace)
		fail(c, err)
		return
	}
	if item.Type != model.ModelTypeImage {
		payloadErr = service.NewError(400, "invalid_model_type", "The selected model does not generate images")
		trace := requestTrace(c, requestID, channel, false)
		trace.HTTPStatus = http.StatusBadRequest
		_ = a.llm.RecordRejectedTrace(token, item.Name, "invalid_model_type", trace)
		fail(c, payloadErr)
		return
	}
	imageReq, imageRaw, requested, err := buildImageRequest(item.Name, req.Prompt, req.N, req.Size, req.Quality)
	if err != nil {
		payloadErr = err
		trace := requestTrace(c, requestID, channel, false)
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordRejectedTrace(token, item.Name, serviceErrorCode(err, "invalid_request"), trace)
		fail(c, err)
		return
	}
	estimate := a.llm.CostMicros(item, service.ChatUsage{ImageCount: requested})
	trace := requestTrace(c, requestID, channel, false)
	trace.RequestedModel = item.Name
	plan, err := a.llm.CheckCall(token, item, estimate, 0)
	if err != nil {
		payloadErr = err
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, item, trace, serviceErrorCode(err, "insufficient_quota"))
		fail(c, err)
		return
	}
	start := time.Now()
	result, usedChannel, attempts, err := a.llm.ImageRoute(c.Request.Context(), item, imageReq, imageRaw, requested)
	payloadResult = result
	payloadErr = err
	if usedChannel == nil {
		usedChannel = channel
	}
	trace = requestTrace(c, requestID, usedChannel, false)
	trace.RequestedModel = item.Name
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = time.Since(start).Milliseconds()
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if err != nil {
		_ = a.llm.RecordFailedCall(token, plan, item, trace, serviceErrorCode(err, "upstream_error"))
		fail(c, err)
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	if err := a.llm.SettleCharge(token, plan, item, result.Usage, trace); err != nil {
		payloadErr = err
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, trialImageResponse{Model: item.Name, Data: result.Images, Usage: result.Usage})
}

// serveTrialChat parses and runs one console chat request. resolve chooses the
// API key, which decides who pays and which limits apply.
func (a *App) serveTrialChat(c *gin.Context, resolve func(*trialChatRequest) (*model.APIToken, error), trialLimitKey string) {
	requestID := newRequestID()
	c.Header("X-Request-Id", requestID)
	raw, readErr := c.GetRawData()
	var req trialChatRequest
	if readErr != nil || json.Unmarshal(raw, &req) != nil {
		fail(c, service.NewError(400, "invalid_request", "The request body is invalid"))
		return
	}
	req.ModelName = strings.TrimSpace(req.ModelName)
	selections := 0
	for _, selected := range []bool{req.ModelID > 0, req.RouteID > 0, req.ModelName != ""} {
		if selected {
			selections++
		}
	}
	if selections > 1 {
		fail(c, service.NewError(400, "invalid_request", "Choose a model or a smart route, not both"))
		return
	}
	stream := req.Stream
	var payloadResult *service.ChatResult
	var payloadErr error
	defer func() {
		if !a.settings.StoreRequestPayloads() {
			return
		}
		a.saveUsagePayload(requestID, string(raw), payloadOutput(payloadResult, payloadErr, stream), stream)
	}()
	token, err := resolve(&req)
	if err != nil {
		payloadErr = err
		fail(c, err)
		return
	}
	begin := time.Now()
	if !a.limiter.Allow(trialLimitKey, a.cfg.ChatRPM, time.Minute) {
		payloadErr = service.ErrRateLimited
		trace := requestTrace(c, requestID, nil, stream)
		trace.HTTPStatus = http.StatusTooManyRequests
		_ = a.llm.RecordRejectedTrace(token, "", "rate_limited", trace)
		fail(c, payloadErr)
		return
	}
	if req.ModelName != "" {
		if a.tryTrialBYOK(c, token, req.ModelName, &req, requestID, begin, stream, &payloadResult, &payloadErr) {
			return
		}
		err := service.ErrModelUnavailable
		payloadErr = err
		trace := requestTrace(c, requestID, nil, stream)
		trace.RequestedModel = req.ModelName
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusNotFound)
		_ = a.llm.RecordRejectedTrace(token, req.ModelName, serviceErrorCode(err, "model_not_found"), trace)
		fail(c, err)
		return
	}
	var items []model.Model
	var channel *model.Channel
	routeName := ""
	if req.RouteID > 0 {
		resolved, view, resolveErr := a.llm.TrialRoute(token, req.RouteID)
		if resolveErr != nil {
			payloadErr = resolveErr
			trace := requestTrace(c, requestID, nil, stream)
			trace.HTTPStatus = serviceErrorStatus(resolveErr, http.StatusNotFound)
			_ = a.llm.RecordRejectedTrace(token, "", serviceErrorCode(resolveErr, "model_not_found"), trace)
			fail(c, resolveErr)
			return
		}
		items = resolved
		routeName = view.Name
		if a.tryTrialBYOK(c, token, routeName, &req, requestID, begin, stream, &payloadResult, &payloadErr) {
			return
		}
	} else {
		_, resolvedItem, resolvedChannel, resolveErr := a.llm.TrialModelForToken(token, req.ModelID)
		if resolveErr != nil {
			payloadErr = resolveErr
			trace := requestTrace(c, requestID, nil, stream)
			trace.HTTPStatus = serviceErrorStatus(resolveErr, http.StatusNotFound)
			_ = a.llm.RecordRejectedTrace(token, "", serviceErrorCode(resolveErr, "model_not_found"), trace)
			fail(c, resolveErr)
			return
		}
		if resolvedItem.Type == model.ModelTypeText &&
			a.tryTrialBYOK(c, token, resolvedItem.Name, &req, requestID, begin, stream, &payloadResult, &payloadErr) {
			return
		}
		channel = resolvedChannel
		items = []model.Model{*resolvedItem}
	}
	primary := &items[0]
	// A route may contain models with different prices. Reserve the highest
	// price estimate so a fallback cannot run past the account checks. TPM
	// reserves the prompt only; measured usage is added when the call settles.
	estimate := a.llm.EstimateCostMicros(primary, req.Messages, req.MaxTokens)
	promptTokens := a.llm.EstimatePromptTokensForMessages(req.Messages)
	for i := 1; i < len(items); i++ {
		estimate = max(estimate, a.llm.EstimateCostMicros(&items[i], req.Messages, req.MaxTokens))
	}
	trace := requestTrace(c, requestID, channel, stream)
	trace.RequestedModel = routeName
	plan, err := a.llm.CheckCall(token, primary, estimate, promptTokens)
	if err != nil {
		payloadErr = err
		trace.LatencyMillis = time.Since(begin).Milliseconds()
		trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadRequest)
		_ = a.llm.RecordFailedCall(token, nil, primary, trace, serviceErrorCode(err, "insufficient_quota"))
		fail(c, err)
		return
	}
	start := time.Now()
	if stream {
		a.serveTrialChatStream(c, token, plan, items, primary, routeName, &req, requestID, start, &payloadResult, &payloadErr)
		return
	}
	var result *service.ChatResult
	var served *model.Model
	var usedChannel *model.Channel
	var attempts int
	result, served, usedChannel, attempts, err = a.llm.ChatCandidates(c.Request.Context(), token, items, req.Messages, req.MaxTokens, req.ChatOptions)
	if served == nil {
		served = primary
	}
	payloadResult = result
	payloadErr = err
	trace = requestTrace(c, requestID, usedChannel, false)
	trace.RequestedModel = routeName
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = time.Since(start).Milliseconds()
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if err != nil {
		_ = a.llm.RecordFailedCall(token, plan, served, trace, serviceErrorCode(err, "upstream_error"))
		fail(c, err)
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	if err := a.llm.SettleCharge(token, plan, served, result.Usage, trace); err != nil {
		payloadErr = err
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, result)
}

// serveTrialChatStream relays a console trial conversation as SSE and settles
// the charge once the stream ends. Tokens produced before a client disconnect
// or upstream failure are still billed, matching the data-plane stream path.
func (a *App) serveTrialChatStream(c *gin.Context, token *model.APIToken, plan *service.ChargePlan, items []model.Model, primary *model.Model, routeName string, req *trialChatRequest, requestID string, start time.Time, payloadResult **service.ChatResult, payloadErr *error) {
	stream := &eventStream{c: c}
	emit := stream.emit
	result, served, usedChannel, attempts, err := a.llm.ChatCandidatesStream(c.Request.Context(), token, items, req.Messages, req.MaxTokens, req.ChatOptions, emit)
	if served == nil {
		served = primary
	}
	*payloadResult = result
	*payloadErr = err
	trace := requestTrace(c, requestID, usedChannel, true)
	trace.RequestedModel = routeName
	trace.RoutingAttempts = attempts
	trace.LatencyMillis = time.Since(start).Milliseconds()
	trace.HTTPStatus = serviceErrorStatus(err, http.StatusBadGateway)
	trace.UpstreamStatus = serviceUpstreamStatus(err)
	trace.UpstreamRequestID = serviceUpstreamRequestID(err)
	if result != nil && result.UpstreamRequestID != "" {
		trace.UpstreamRequestID = result.UpstreamRequestID
	}
	if err != nil {
		if result != nil && !result.Usage.Empty() {
			trace.HTTPStatus = http.StatusOK
			trace.UpstreamStatus = result.UpstreamStatus
			if settleErr := a.llm.SettleCharge(token, plan, served, result.Usage, trace); settleErr != nil {
				*payloadErr = settleErr
				_ = a.llm.RecordFailedCall(token, plan, served, trace, serviceErrorCode(settleErr, "settle_failed"))
			}
		} else {
			_ = a.llm.RecordFailedCall(token, plan, served, trace, serviceErrorCode(err, "upstream_error"))
		}
		if stream.started {
			_ = emitErrorEvent(emit, err)
			_ = emitDone(c, emit)
		} else {
			fail(c, err)
		}
		return
	}
	trace.HTTPStatus = http.StatusOK
	trace.UpstreamStatus = result.UpstreamStatus
	if err := a.llm.SettleCharge(token, plan, served, result.Usage, trace); err != nil {
		*payloadErr = err
		if stream.started {
			_ = emitErrorEvent(emit, err)
			_ = emitDone(c, emit)
		} else {
			fail(c, err)
		}
		return
	}
	_ = emitDone(c, emit)
}

// --- Organization quota and member allowances ----------------------------

func (a *App) handleOrgQuota(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	view, err := a.llm.OrgQuota(currentUser(c).ID, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleSetMemberQuota(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req service.MemberQuotaInput
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetMemberQuota(currentUser(c), orgID, userID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

func (a *App) handleSetOrgQuota(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req service.OrgQuotaSettingsInput
	if !bindJSON(c, &req) {
		return
	}
	view, err := a.llm.SetOrgQuotaSettings(currentUser(c), orgID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, view)
}

// --- Administrator balance adjustments -----------------------------------

type balanceRequest struct {
	AmountMicros int64  `json:"amount_micros"`
	Note         string `json:"note"`
}

func (a *App) handleAdminAdjustUserBalance(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req balanceRequest
	if !bindJSON(c, &req) {
		return
	}
	balance, err := a.llm.AdjustUserBalance(currentUser(c), userID, req.AmountMicros, req.Note, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"balance_micros": balance})
}

func (a *App) handleAdminAdjustOrgBalance(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req balanceRequest
	if !bindJSON(c, &req) {
		return
	}
	balance, err := a.llm.AdjustOrgBalance(currentUser(c), orgID, req.AmountMicros, req.Note, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"balance_micros": balance})
}

// --- Staff recharges with an optional payment voucher ----------------------

func (a *App) handleAdminRechargeUser(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	var req service.RechargeInput
	if !bindJSON(c, &req) {
		return
	}
	balance, err := a.llm.RechargeUser(currentUser(c), userID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"balance_micros": balance})
}

func (a *App) handleAdminRechargeOrg(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	var req service.RechargeInput
	if !bindJSON(c, &req) {
		return
	}
	balance, err := a.llm.RechargeOrg(currentUser(c), orgID, req, requestMeta(c))
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"balance_micros": balance})
}

func (a *App) handleAdminUserRecharges(c *gin.Context) {
	userID, ok := pathID(c, "userId")
	if !ok {
		return
	}
	records, err := a.llm.ListWalletRecords(currentUser(c), model.WalletOwnerUser, userID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, records)
}

func (a *App) handleAdminOrgRecharges(c *gin.Context) {
	orgID, ok := pathID(c, "orgId")
	if !ok {
		return
	}
	records, err := a.llm.ListWalletRecords(currentUser(c), model.WalletOwnerOrg, orgID)
	if err != nil {
		fail(c, err)
		return
	}
	respond(c, http.StatusOK, records)
}

// handleAdminWalletRecords lists recharge and adjustment records across every
// wallet so staff can audit payments without opening each user individually.
func (a *App) handleAdminWalletRecords(c *gin.Context) {
	page, pageSize := pagination(c)
	records, total, err := a.llm.ListAllWalletRecords(currentUser(c), service.WalletRecordFilter{
		OwnerType: c.Query("owner_type"),
		Kind:      c.Query("kind"),
		Search:    c.Query("q"),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	respondList(c, records, total, page, pageSize)
}

// handleAdminRechargeVoucher streams the payment proof attached to a recharge.
func (a *App) handleAdminRechargeVoucher(c *gin.Context) {
	transactionID, ok := pathID(c, "transactionId")
	if !ok {
		return
	}
	mime, name, data, err := a.llm.RechargeVoucher(currentUser(c), transactionID)
	if err != nil {
		fail(c, err)
		return
	}
	if name == "" {
		name = "voucher"
	}
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename=%q", name))
	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, mime, data)
}
