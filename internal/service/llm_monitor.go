package service

import (
	"context"
	"errors"
	"log"
	"math"
	"sort"
	"sync"
	"time"

	"org-portal/internal/model"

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
	Series         []HealthPointView `json:"series"`
}

// StartMonitor probes every active platform model once per interval and keeps
// the health history pruned. Probes do not consume balance or token quotas;
// they are infrastructure checks made through the model's channel.
func (s *LLMService) StartMonitor(ctx context.Context, interval time.Duration) {
	if interval < 10*time.Second {
		interval = time.Minute
	}
	if !s.monitoring.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.probeAll(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.probeAll(ctx)
			case modelID := <-s.probeQueue:
				if err := s.ProbeModel(ctx, modelID); err != nil && ctx.Err() == nil {
					log.Printf("probe model %d: %v", modelID, err)
				}
			}
		}
	}()
}

// NotifyModelChanged schedules an immediate probe after an administrator
// creates or updates a model. Before StartMonitor it is a no-op.
func (s *LLMService) NotifyModelChanged(modelID int64) {
	if modelID <= 0 || !s.monitoring.Load() {
		return
	}
	select {
	case s.probeQueue <- modelID:
	default:
	}
}

func (s *LLMService) probeAll(ctx context.Context) {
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
func (s *LLMService) ProbeModel(ctx context.Context, modelID int64) error {
	var targets []model.ChannelModel
	if err := s.db.Where("model_id = ? AND status = ?", modelID, model.ResourceStatusActive).
		Find(&targets).Error; err != nil {
		return err
	}
	var firstErr error
	for _, target := range targets {
		if err := s.probeModelChannel(ctx, modelID, target.ChannelID); err != nil {
			if errors.Is(err, ErrModelUnavailable) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *LLMService) probeModelChannel(ctx context.Context, modelID, channelID int64) error {
	var item model.Model
	if err := s.db.First(&item, modelID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrModelUnavailable
		}
		return err
	}
	if item.Scope != model.ResourceScopePlatform || item.Status != model.ResourceStatusActive || item.Type != model.ModelTypeText {
		return nil
	}
	var channel model.Channel
	if err := s.db.First(&channel, channelID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrModelUnavailable
		}
		return err
	}
	if channel.Status != model.ResourceStatusActive || !channel.ProbeEnabled {
		return nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, modelProbeTimeout)
	defer cancel()
	start := time.Now()
	_, chatErr := s.Chat(probeCtx, &channel, &item, []ChatMessage{{Role: "user", Content: "ping"}}, 1)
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
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "model_id"}, {Name: "channel_id"}, {Name: "measured_at"}},
		DoNothing: true,
	}).Create(&probe).Error
}

func probeErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var serviceErr *Error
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

func (s *LLMService) pruneProbes() {
	if err := s.db.Where("measured_at < ?", time.Now().Add(-modelProbeRetention)).
		Delete(&model.ModelProbe{}).Error; err != nil {
		log.Printf("prune model probes: %v", err)
	}
}

// ModelHealth returns the summary and chart series for one platform model.
func (s *LLMService) ModelHealth(modelID int64, window string) (*ModelHealthView, error) {
	if window == "" {
		window = "24h"
	}
	duration, ok := healthWindows[window]
	if !ok {
		return nil, NewFieldError(400, "invalid_health_window", "Choose a supported time window", map[string]string{"window": "Use 1h, 6h, 24h or 7d"})
	}
	var item model.Model
	if err := s.db.Where("id = ? AND scope = ?", modelID, model.ResourceScopePlatform).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrModelUnavailable
		}
		return nil, err
	}
	var probes []model.ModelProbe
	if err := s.db.Where("model_id = ? AND measured_at >= ?", item.ID, time.Now().Add(-duration)).
		Order("measured_at ASC").Find(&probes).Error; err != nil {
		return nil, err
	}
	return buildModelHealth(item.ID, window, duration, probes), nil
}

func buildModelHealth(modelID int64, window string, duration time.Duration, probes []model.ModelProbe) *ModelHealthView {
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
	recentSince := now.Add(-healthRecentWindow)
	latencies := make([]float64, 0, len(probes))
	recentTotal := 0
	recentSuccess := 0
	var latencySum float64
	for i := range probes {
		probe := &probes[i]
		view.Samples++
		view.LastMeasuredAt = &probe.MeasuredAt
		if probe.Success {
			view.SuccessSamples++
			latencySum += float64(probe.LatencyMS)
			latencies = append(latencies, float64(probe.LatencyMS))
			view.LastSuccessAt = &probe.MeasuredAt
		}
		if !probe.MeasuredAt.Before(recentSince) {
			recentTotal++
			if probe.Success {
				recentSuccess++
			}
		}
	}

	view.SuccessRate = float64(view.SuccessSamples) / float64(view.Samples)
	if view.SuccessSamples > 0 {
		view.AvgLatencyMS = latencySum / float64(view.SuccessSamples)
		sort.Float64s(latencies)
		view.P95LatencyMS = percentile(latencies, 0.95)
		view.P99LatencyMS = percentile(latencies, 0.99)
	}

	if view.LastMeasuredAt == nil || now.Sub(*view.LastMeasuredAt) > healthStaleAfter || recentTotal == 0 {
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
