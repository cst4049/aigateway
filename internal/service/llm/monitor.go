package llm

import (
	"context"
	"errors"
	"log"
	"math"
	"sort"
	"sync"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	modelProbeRetention   = 7 * 24 * time.Hour
	modelProbeTimeout     = 20 * time.Second
	modelProbeConcurrency = 4
	healthRecentWindow    = 15 * time.Minute
	healthStaleAfter      = 10 * time.Minute
)

const (
	healthStatusOperational = "operational"
	healthStatusDegraded    = "degraded"
	healthStatusOutage      = "outage"
	healthStatusUnknown     = "unknown"
)

var healthWindows = map[string]time.Duration{
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

type HealthPointView struct {
	At           time.Time `json:"at"`
	Samples      int64     `json:"samples"`
	SuccessRate  float64   `json:"success_rate"`
	AvgLatencyMS float64   `json:"avg_latency_ms"`
	P95LatencyMS float64   `json:"p95_latency_ms"`
	P99LatencyMS float64   `json:"p99_latency_ms"`
}

type ModelHealthView struct {
	ModelID        int64             `json:"model_id"`
	Window         string            `json:"window"`
	Status         string            `json:"status"`
	Samples        int64             `json:"samples"`
	SuccessSamples int64             `json:"success_samples"`
	SuccessRate    float64           `json:"success_rate"`
	AvgLatencyMS   float64           `json:"avg_latency_ms"`
	P95LatencyMS   float64           `json:"p95_latency_ms"`
	P99LatencyMS   float64           `json:"p99_latency_ms"`
	LastMeasuredAt *time.Time        `json:"last_measured_at,omitempty"`
	LastSuccessAt  *time.Time        `json:"last_success_at,omitempty"`
	LastErrorClass string            `json:"last_error_class,omitempty"`
	Series         []HealthPointView `json:"series"`
}

// ChannelHealthModelView is one model's measurements through a single channel.
// The health object has the same shape as the public model health view, so the
// console can reuse its status badges, stats and trend charts.
type ChannelHealthModelView struct {
	ModelID     int64           `json:"model_id"`
	Name        string          `json:"name"`
	DisplayName string          `json:"display_name"`
	Type        int             `json:"type"`
	Health      ModelHealthView `json:"health"`
}

// ChannelHealthView summarises one channel. Its own fields aggregate every
// model served through the channel, while Models keeps the per-model detail.
type ChannelHealthView struct {
	ChannelID          int64                    `json:"channel_id"`
	ChannelName        string                   `json:"channel_name"`
	ChannelDisplayName string                   `json:"channel_display_name"`
	Provider           string                   `json:"provider"`
	Protocol           string                   `json:"protocol"`
	ChannelStatus      string                   `json:"channel_status"`
	ProbeEnabled       bool                     `json:"probe_enabled"`
	Window             string                   `json:"window"`
	Status             string                   `json:"status"`
	Samples            int64                    `json:"samples"`
	SuccessSamples     int64                    `json:"success_samples"`
	SuccessRate        float64                  `json:"success_rate"`
	AvgLatencyMS       float64                  `json:"avg_latency_ms"`
	P95LatencyMS       float64                  `json:"p95_latency_ms"`
	P99LatencyMS       float64                  `json:"p99_latency_ms"`
	LastMeasuredAt     *time.Time               `json:"last_measured_at,omitempty"`
	LastSuccessAt      *time.Time               `json:"last_success_at,omitempty"`
	LastErrorClass     string                   `json:"last_error_class,omitempty"`
	Models             []ChannelHealthModelView `json:"models"`
	Series             []HealthPointView        `json:"series"`
}

// SystemMonitorView powers the platform monitoring page: one aggregate across
// all channels plus a channel list whose models carry their own trend series.
type SystemMonitorView struct {
	Window         string     `json:"window"`
	GeneratedAt    time.Time  `json:"generated_at"`
	Status         string     `json:"status"`
	Samples        int64      `json:"samples"`
	SuccessSamples int64      `json:"success_samples"`
	SuccessRate    float64    `json:"success_rate"`
	AvgLatencyMS   float64    `json:"avg_latency_ms"`
	P95LatencyMS   float64    `json:"p95_latency_ms"`
	P99LatencyMS   float64    `json:"p99_latency_ms"`
	LastMeasuredAt *time.Time `json:"last_measured_at,omitempty"`
	LastSuccessAt  *time.Time `json:"last_success_at,omitempty"`
	ChannelCount   int        `json:"channel_count"`
	ModelCount     int        `json:"model_count"`
	// ChannelIntervalMinutes is the configured probe interval, so the page can
	// describe the schedule without a second settings request.
	ChannelIntervalMinutes int                 `json:"channel_interval_minutes"`
	Channels               []ChannelHealthView `json:"channels"`
}

// healthThresholds scale with the probe interval. A longer configured interval
// must not make healthy channels look stale just because probes are less
// frequent than the defaults assume.
type healthThresholds struct {
	recent time.Duration
	stale  time.Duration
}

func (s *Service) channelMonitorInterval() time.Duration {
	interval := s.settings.ChannelMonitorInterval()
	if interval < time.Minute {
		return time.Minute
	}
	return interval
}

func (s *Service) healthThresholds() healthThresholds {
	interval := s.channelMonitorInterval()
	recent := healthRecentWindow
	if interval > recent {
		recent = interval
	}
	stale := healthStaleAfter
	if interval*2 > stale {
		stale = interval * 2
	}
	return healthThresholds{recent: recent, stale: stale}
}

// StartMonitor probes every active platform model once per configured interval
// and keeps the health history pruned. Probes do not consume balance or token
// quotas; they are infrastructure checks made through the model's channel.
// The interval is re-read after every run so a settings change applies without
// a restart.
func (s *Service) StartMonitor(ctx context.Context) {
	if !s.monitoring.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.probeAll(ctx)
		for {
			timer := time.NewTimer(s.channelMonitorInterval())
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.probeAll(ctx)
			case modelID := <-s.probeQueue:
				timer.Stop()
				if err := s.ProbeModel(ctx, modelID); err != nil && ctx.Err() == nil {
					log.Printf("probe model %d: %v", modelID, err)
				}
			}
		}
	}()
}

// NotifyModelChanged schedules an immediate probe after an administrator
// creates or updates a model. Before StartMonitor it is a no-op.
func (s *Service) NotifyModelChanged(modelID int64) {
	if modelID <= 0 || !s.monitoring.Load() {
		return
	}
	select {
	case s.probeQueue <- modelID:
	default:
	}
}

func (s *Service) probeAll(ctx context.Context) {
	type target struct {
		ModelID   int64
		ChannelID int64
	}
	var targets []target
	err := s.db.Table("channel_models AS cm").
		Select("cm.model_id, cm.channel_id").
		Joins("JOIN models AS m ON m.id = cm.model_id").
		Joins("JOIN channels AS c ON c.id = cm.channel_id").
		Where(`m.scope = ? AND m.status = ? AND m.type = ? AND c.status = ? AND c.probe_enabled = ? AND cm.status = ?`,
			model.ResourceScopePlatform, model.ResourceStatusActive, model.ModelTypeText,
			model.ResourceStatusActive, true, model.ResourceStatusActive).
		Scan(&targets).Error
	if err != nil {
		log.Printf("list models to probe: %v", err)
		return
	}
	sem := make(chan struct{}, modelProbeConcurrency)
	var wg sync.WaitGroup
	for _, item := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if err := s.probeModelChannel(ctx, item.ModelID, item.ChannelID); err != nil && ctx.Err() == nil {
				log.Printf("probe model %d channel %d: %v", item.ModelID, item.ChannelID, err)
			}
		})
	}
	wg.Wait()
	s.pruneProbes()
}

// ProbeModel measures one model on every active channel that serves it. An
// upstream failure is a successful measurement and therefore not an error;
// only storage failures are returned.
func (s *Service) ProbeModel(ctx context.Context, modelID int64) error {
	var targets []model.ChannelModel
	if err := s.db.Where("model_id = ? AND status = ?", modelID, model.ResourceStatusActive).
		Find(&targets).Error; err != nil {
		return err
	}
	var firstErr error
	for _, target := range targets {
		if err := s.probeModelChannel(ctx, modelID, target.ChannelID); err != nil {
			if errors.Is(err, common.ErrModelUnavailable) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Service) probeModelChannel(ctx context.Context, modelID, channelID int64) error {
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrModelUnavailable
		}
		return err
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive || item.Type != model.ModelTypeText {
		return nil
	}
	var channel model.Channel
	if err := s.db.First(&channel, channelID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrModelUnavailable
		}
		return err
	}
	if channel.Status != model.ResourceStatusActive || !channel.ProbeEnabled {
		return nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, modelProbeTimeout)
	defer cancel()
	start := time.Now()
	_, chatErr := s.Chat(probeCtx, &channel, &item, []ChatMessage{{Role: "user", Content: "ping"}}, 1, ChatOptions{})
	latency := time.Since(start).Milliseconds()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	probe := model.ModelProbe{
		ModelID:    item.ID,
		ChannelID:  channel.ID,
		MeasuredAt: time.Now().UTC().Truncate(time.Minute),
		LatencyMS:  latency,
		Success:    chatErr == nil,
		ErrorClass: probeErrorClass(chatErr),
	}
	if s.isClickHouseLogs() {
		// The ReplacingMergeTree key (model_id, channel_id, measured_at)
		// replaces the PostgreSQL unique index dedup.
		return s.probeDB().Exec(
			"INSERT INTO model_probes (model_id, channel_id, measured_at, latency_ms, success, error_class) VALUES (?, ?, ?, ?, ?, ?)",
			probe.ModelID, probe.ChannelID, probe.MeasuredAt, probe.LatencyMS, probe.Success, probe.ErrorClass,
		).Error
	}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "model_id"}, {Name: "channel_id"}, {Name: "measured_at"}},
		DoNothing: true,
	}).Create(&probe).Error
}

func probeErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var serviceErr *common.Error
	if errors.As(err, &serviceErr) {
		switch serviceErr.Code {
		case "upstream_timeout":
			return "timeout"
		case "channel_credential_invalid":
			return "credential"
		case "upstream_error":
			return "http_error"
		case "upstream_empty":
			return "empty_response"
		}
	}
	return "error"
}

// probeDB returns the handle that owns model_probes: the ClickHouse log store
// when call logs live there, the main database otherwise.
func (s *Service) probeDB() *gorm.DB {
	if s.isClickHouseLogs() {
		return s.logs.DB()
	}
	return s.db
}

// probeSuccessExpr counts successful probes in each dialect: ClickHouse has no
// FILTER clause but ships countIf.
func (s *Service) probeSuccessExpr() string {
	if s.isClickHouseLogs() {
		return "countIf(success)"
	}
	return "COUNT(*) FILTER (WHERE success)"
}

func (s *Service) pruneProbes() {
	if s.isClickHouseLogs() {
		// Retention is enforced by the table TTL, so there is nothing to prune.
		return
	}
	if err := s.db.Where("measured_at < ?", time.Now().Add(-modelProbeRetention)).
		Delete(&model.ModelProbe{}).Error; err != nil {
		log.Printf("prune model probes: %v", err)
	}
}

// ModelHealth returns the summary and chart series for one platform model.
func (s *Service) ModelHealth(modelID int64, window string) (*ModelHealthView, error) {
	window, duration, err := resolveHealthWindow(window, "24h")
	if err != nil {
		return nil, err
	}
	var item model.Model
	if err := s.db.Where("id = ? AND scope = ?", modelID, model.ResourceScopePlatform).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrModelUnavailable
		}
		return nil, err
	}
	var probes []model.ModelProbe
	if err := s.probeDB().Where("model_id = ? AND measured_at >= ?", item.ID, time.Now().Add(-duration)).
		Order("measured_at ASC").Find(&probes).Error; err != nil {
		return nil, err
	}
	return buildModelHealth(item.ID, window, duration, probes, s.healthThresholds()), nil
}

func resolveHealthWindow(window, fallback string) (string, time.Duration, error) {
	if window == "" {
		window = fallback
	}
	duration, ok := healthWindows[window]
	if !ok {
		return "", 0, common.NewFieldError(400, "invalid_health_window", "Choose a supported time window", map[string]string{"window": "Use 1h, 6h, 24h or 7d"})
	}
	return window, duration, nil
}

// ChannelHealth returns the live measurements for one channel and each model it
// serves. Channel management is restricted to platform administrators.
func (s *Service) ChannelHealth(actor *model.User, channelID int64, window string) (*ChannelHealthView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	window, duration, err := resolveHealthWindow(window, "1h")
	if err != nil {
		return nil, err
	}
	channel, err := s.findChannel(scope, owner, channelID)
	if err != nil {
		return nil, err
	}
	probes, err := s.channelProbes([]int64{channel.ID}, time.Now().Add(-duration))
	if err != nil {
		return nil, err
	}
	views, err := s.buildChannelHealthViews([]model.Channel{*channel}, window, duration, probes, s.healthThresholds())
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// MonitorHealth returns the platform-wide health summary and every channel
// with its per-model measurements and trend series.
func (s *Service) MonitorHealth(actor *model.User, window string) (*SystemMonitorView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	window, duration, err := resolveHealthWindow(window, "24h")
	if err != nil {
		return nil, err
	}
	var channels []model.Channel
	if err := applyScope(s.db.Model(&model.Channel{}), scope, owner).Order("name ASC").Find(&channels).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ID)
	}
	probes, err := s.channelProbes(ids, time.Now().Add(-duration))
	if err != nil {
		return nil, err
	}
	views, err := s.buildChannelHealthViews(channels, window, duration, probes, s.healthThresholds())
	if err != nil {
		return nil, err
	}
	overall := buildModelHealth(0, window, duration, probes, s.healthThresholds())
	view := &SystemMonitorView{
		Window:                 window,
		GeneratedAt:            time.Now().UTC(),
		Status:                 overall.Status,
		Samples:                overall.Samples,
		SuccessRate:            overall.SuccessRate,
		AvgLatencyMS:           overall.AvgLatencyMS,
		P95LatencyMS:           overall.P95LatencyMS,
		P99LatencyMS:           overall.P99LatencyMS,
		LastMeasuredAt:         overall.LastMeasuredAt,
		LastSuccessAt:          overall.LastSuccessAt,
		ChannelCount:           len(channels),
		ChannelIntervalMinutes: s.settings.ChannelMonitorIntervalMinutes(),
		Channels:               views,
	}
	view.SuccessSamples = overall.SuccessSamples
	distinctModels := make(map[int64]struct{})
	for _, channel := range views {
		for _, item := range channel.Models {
			distinctModels[item.ModelID] = struct{}{}
		}
	}
	view.ModelCount = len(distinctModels)
	return view, nil
}

func (s *Service) channelProbes(channelIDs []int64, since time.Time) ([]model.ModelProbe, error) {
	if len(channelIDs) == 0 {
		return nil, nil
	}
	var probes []model.ModelProbe
	if err := s.probeDB().Where("channel_id IN ? AND measured_at >= ?", channelIDs, since).
		Order("channel_id ASC, model_id ASC, measured_at ASC").Find(&probes).Error; err != nil {
		return nil, err
	}
	return probes, nil
}

func (s *Service) buildChannelHealthViews(channels []model.Channel, window string, duration time.Duration, probes []model.ModelProbe, thresholds healthThresholds) ([]ChannelHealthView, error) {
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ID)
	}
	modelsByChannel, err := s.channelModelsByChannel(ids)
	if err != nil {
		return nil, err
	}
	probesByChannel := make(map[int64][]model.ModelProbe, len(channels))
	for _, probe := range probes {
		probesByChannel[probe.ChannelID] = append(probesByChannel[probe.ChannelID], probe)
	}
	views := make([]ChannelHealthView, 0, len(channels))
	for _, channel := range channels {
		channelProbes := probesByChannel[channel.ID]
		overall := buildModelHealth(channel.ID, window, duration, channelProbes, thresholds)
		view := ChannelHealthView{
			ChannelID:          channel.ID,
			ChannelName:        channel.Name,
			ChannelDisplayName: channel.DisplayName,
			Provider:           channel.Provider,
			Protocol:           model.ChannelProtocolOrDefault(channel.Protocol),
			ChannelStatus:      channel.Status,
			ProbeEnabled:       channel.ProbeEnabled,
			Window:             window,
			Status:             overall.Status,
			Samples:            overall.Samples,
			SuccessSamples:     overall.SuccessSamples,
			SuccessRate:        overall.SuccessRate,
			AvgLatencyMS:       overall.AvgLatencyMS,
			P95LatencyMS:       overall.P95LatencyMS,
			P99LatencyMS:       overall.P99LatencyMS,
			LastMeasuredAt:     overall.LastMeasuredAt,
			LastSuccessAt:      overall.LastSuccessAt,
			LastErrorClass:     overall.LastErrorClass,
			Models:             []ChannelHealthModelView{},
			Series:             overall.Series,
		}
		probesByModel := make(map[int64][]model.ModelProbe, len(channelProbes))
		for _, probe := range channelProbes {
			probesByModel[probe.ModelID] = append(probesByModel[probe.ModelID], probe)
		}
		for _, item := range modelsByChannel[channel.ID] {
			health := buildModelHealth(item.ModelID, window, duration, probesByModel[item.ModelID], thresholds)
			view.Models = append(view.Models, ChannelHealthModelView{
				ModelID:     item.ModelID,
				Name:        item.Name,
				DisplayName: item.DisplayName,
				Type:        item.Type,
				Health:      *health,
			})
		}
		views = append(views, view)
	}
	return views, nil
}

func buildModelHealth(modelID int64, window string, duration time.Duration, probes []model.ModelProbe, thresholds healthThresholds) *ModelHealthView {
	view := &ModelHealthView{
		ModelID: modelID,
		Window:  window,
		Status:  healthStatusUnknown,
		Series:  []HealthPointView{},
	}
	if len(probes) == 0 {
		return view
	}

	now := time.Now()
	recentSince := now.Add(-thresholds.recent)
	latencies := make([]float64, 0, len(probes))
	recentTotal := 0
	recentSuccess := 0
	var latencySum float64
	var lastMeasured, lastSuccess time.Time
	var lastProbe *model.ModelProbe
	for i := range probes {
		probe := &probes[i]
		view.Samples++
		if lastProbe == nil || probe.MeasuredAt.After(lastProbe.MeasuredAt) {
			lastProbe = probe
		}
		if lastMeasured.IsZero() || probe.MeasuredAt.After(lastMeasured) {
			lastMeasured = probe.MeasuredAt
		}
		if probe.Success {
			view.SuccessSamples++
			latencySum += float64(probe.LatencyMS)
			latencies = append(latencies, float64(probe.LatencyMS))
			if lastSuccess.IsZero() || probe.MeasuredAt.After(lastSuccess) {
				lastSuccess = probe.MeasuredAt
			}
		}
		if !probe.MeasuredAt.Before(recentSince) {
			recentTotal++
			if probe.Success {
				recentSuccess++
			}
		}
	}

	view.SuccessRate = float64(view.SuccessSamples) / float64(view.Samples)
	if !lastMeasured.IsZero() {
		measured := lastMeasured
		view.LastMeasuredAt = &measured
	}
	if !lastSuccess.IsZero() {
		success := lastSuccess
		view.LastSuccessAt = &success
	}
	if lastProbe != nil && !lastProbe.Success {
		view.LastErrorClass = lastProbe.ErrorClass
	}
	if view.SuccessSamples > 0 {
		view.AvgLatencyMS = latencySum / float64(view.SuccessSamples)
		sort.Float64s(latencies)
		view.P95LatencyMS = percentile(latencies, 0.95)
		view.P99LatencyMS = percentile(latencies, 0.99)
	}

	if view.LastMeasuredAt == nil || now.Sub(*view.LastMeasuredAt) > thresholds.stale || recentTotal == 0 {
		view.Status = healthStatusUnknown
	} else {
		rate := float64(recentSuccess) / float64(recentTotal)
		switch {
		case rate >= 0.95:
			view.Status = healthStatusOperational
		case rate >= 0.8:
			view.Status = healthStatusDegraded
		default:
			view.Status = healthStatusOutage
		}
	}

	view.Series = buildHealthSeries(probes, healthBucket(duration))
	return view
}

func buildHealthSeries(probes []model.ModelProbe, bucket time.Duration) []HealthPointView {
	type accumulator struct {
		at        time.Time
		samples   int64
		success   int64
		latency   float64
		latencies []float64
	}
	order := make([]time.Time, 0, len(probes))
	byBucket := make(map[time.Time]*accumulator, len(probes))
	for _, probe := range probes {
		at := probe.MeasuredAt.Truncate(bucket)
		acc, ok := byBucket[at]
		if !ok {
			acc = &accumulator{at: at}
			byBucket[at] = acc
			order = append(order, at)
		}
		acc.samples++
		if probe.Success {
			acc.success++
			acc.latency += float64(probe.LatencyMS)
			acc.latencies = append(acc.latencies, float64(probe.LatencyMS))
		}
	}

	points := make([]HealthPointView, 0, len(order))
	for _, at := range order {
		acc := byBucket[at]
		point := HealthPointView{
			At:          acc.at,
			Samples:     acc.samples,
			SuccessRate: float64(acc.success) / float64(acc.samples),
		}
		if acc.success > 0 {
			point.AvgLatencyMS = acc.latency / float64(acc.success)
			sort.Float64s(acc.latencies)
			point.P95LatencyMS = percentile(acc.latencies, 0.95)
			point.P99LatencyMS = percentile(acc.latencies, 0.99)
		}
		points = append(points, point)
	}
	sort.Slice(points, func(i, j int) bool {
		return points[i].At.Before(points[j].At)
	})
	return points
}

func healthBucket(window time.Duration) time.Duration {
	switch {
	case window <= time.Hour:
		return time.Minute
	case window <= 6*time.Hour:
		return 5 * time.Minute
	case window <= 24*time.Hour:
		return 10 * time.Minute
	default:
		return time.Hour
	}
}

// percentile uses the nearest-rank method on an ascending slice.
func percentile(sorted []float64, ratio float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(ratio * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}
