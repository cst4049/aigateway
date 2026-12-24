package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"org-portal/internal/model"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
)

// systemAlertChannelWindow is how much probe history a channel alert
// evaluation covers. It matches the default window shown on the monitoring
// page so the alert and the visible health numbers agree.
const systemAlertChannelWindow = time.Hour

// SystemAlertService creates and resolves the platform-health alerts that the
// system alerts page shows. Checks are edge-triggered: one alert is created
// when a condition starts, the alert stays open while the condition holds, and
// recovery stamps ResolvedAt instead of creating another row.
type SystemAlertService struct {
	db       *gorm.DB
	settings *settingspkg.Service
	started  atomic.Bool
	// probeDB optionally points the model_probes queries at a dedicated
	// store (ClickHouse). Channel and alert tables always stay on db.
	probeDB *gorm.DB
	// mu serializes evaluations because the resource sampler and the channel
	// loop run on different goroutines.
	mu sync.Mutex
}

func NewSystemAlertService(db *gorm.DB, settings *settingspkg.Service) *SystemAlertService {
	return &SystemAlertService{db: db, settings: settings}
}

// SetProbeDB routes the model_probes queries to a separate store, used when
// probe history lives in ClickHouse next to the call logs.
func (s *SystemAlertService) SetProbeDB(db *gorm.DB) {
	if s != nil {
		s.probeDB = db
	}
}

type SystemAlertView struct {
	ID             int64      `json:"id"`
	Metric         string     `json:"metric"`
	ChannelID      int64      `json:"channel_id"`
	ChannelName    string     `json:"channel_name"`
	ThresholdValue float64    `json:"threshold_value"`
	Value          float64    `json:"value"`
	Resolved       bool       `json:"resolved"`
	CreatedAt      time.Time  `json:"created_at"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
}

// Start evaluates the channel alerts once per channel-monitor interval. The
// interval is re-read after every run so a settings change applies without a
// restart. Resource alerts are evaluated directly by the system monitor's
// sampler and do not need this loop.
func (s *SystemAlertService) Start(ctx context.Context) {
	if s == nil || !s.started.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.EvaluateChannels()
		for {
			interval := s.settings.ChannelMonitorInterval()
			if interval < time.Minute {
				interval = time.Minute
			}
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.EvaluateChannels()
			}
		}
	}()
}

// EvaluateResources applies the disk and memory thresholds to one sample. A
// disabled threshold (0) resolves the corresponding open alerts.
func (s *SystemAlertService) EvaluateResources(diskPercent, memoryPercent float64) {
	if s == nil || s.settings == nil {
		return
	}
	thresholds := s.settings.AlertThresholds()
	diskThreshold := float64(thresholds.DiskUsagePercent)
	memoryThreshold := float64(thresholds.MemoryUsagePercent)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evaluate(model.SystemAlertMetricDiskUsage, 0, "", diskThreshold, diskPercent, diskThreshold > 0 && diskPercent > diskThreshold)
	s.evaluate(model.SystemAlertMetricMemoryUsage, 0, "", memoryThreshold, memoryPercent, memoryThreshold > 0 && memoryPercent > memoryThreshold)
}

// EvaluateChannels applies the channel success-rate and latency thresholds to
// the probes of the last hour. Channels without recent probes, and checks
// whose threshold has been disabled, resolve their open alerts.
func (s *SystemAlertService) EvaluateChannels() {
	if s == nil || s.settings == nil {
		return
	}
	thresholds := s.settings.AlertThresholds()
	probeHandle := s.db
	if s.probeDB != nil {
		probeHandle = s.probeDB
	}
	var stats []struct {
		ChannelID int64
		Total     int64
		Success   int64
		LatencyMS float64
	}
	if err := probeHandle.Model(&model.ModelProbe{}).
		Select("channel_id, COUNT(*) AS total, SUM(CASE WHEN success THEN 1 ELSE 0 END) AS success, AVG(latency_ms) AS latency_ms").
		Where("measured_at >= ?", time.Now().Add(-systemAlertChannelWindow)).
		Group("channel_id").Scan(&stats).Error; err != nil {
		log.Printf("evaluate channel alerts: %v", err)
		return
	}
	names := map[int64]string{}
	channelIDs := make([]int64, 0, len(stats))
	for _, stat := range stats {
		channelIDs = append(channelIDs, stat.ChannelID)
	}
	if len(channelIDs) > 0 {
		var channels []model.Channel
		if err := s.db.Select("id", "name").Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
			log.Printf("evaluate channel alerts: %v", err)
			return
		}
		for _, channel := range channels {
			names[channel.ID] = channel.Name
		}
	}
	rateThreshold := float64(thresholds.ChannelSuccessRatePercent)
	latencyThreshold := float64(thresholds.ChannelLatencyMS)
	s.mu.Lock()
	defer s.mu.Unlock()
	if rateThreshold <= 0 {
		s.resolveAll(model.SystemAlertMetricChannelSuccessRate)
	}
	if latencyThreshold <= 0 {
		s.resolveAll(model.SystemAlertMetricChannelLatency)
	}
	seen := make(map[int64]bool, len(stats))
	for _, stat := range stats {
		seen[stat.ChannelID] = true
		name := names[stat.ChannelID]
		if rateThreshold > 0 && stat.Total > 0 {
			rate := float64(stat.Success) / float64(stat.Total) * 100
			s.evaluate(model.SystemAlertMetricChannelSuccessRate, stat.ChannelID, name, rateThreshold, rate, rate < rateThreshold)
		}
		if latencyThreshold > 0 {
			s.evaluate(model.SystemAlertMetricChannelLatency, stat.ChannelID, name, latencyThreshold, stat.LatencyMS, stat.LatencyMS > latencyThreshold)
		}
	}
	// A channel that stopped reporting probes keeps no open alert; its health
	// is unknown rather than failing.
	var open []model.SystemAlert
	if err := s.db.Where("metric IN ? AND resolved_at IS NULL",
		[]string{model.SystemAlertMetricChannelSuccessRate, model.SystemAlertMetricChannelLatency}).
		Find(&open).Error; err != nil {
		log.Printf("evaluate channel alerts: %v", err)
		return
	}
	for _, alert := range open {
		if !seen[alert.ChannelID] {
			s.resolve(&alert)
		}
	}
}

// List returns the recorded system alerts, newest first. Status filters to
// "active" or "resolved" alerts; any other value returns everything. Search
// narrows by channel name.
func (s *SystemAlertService) List(page, pageSize int, status, search string) ([]SystemAlertView, int64, error) {
	query := s.db.Model(&model.SystemAlert{})
	switch status {
	case "active":
		query = query.Where("resolved_at IS NULL")
	case "resolved":
		query = query.Where("resolved_at IS NOT NULL")
	}
	if search = strings.TrimSpace(search); search != "" {
		query = query.Where("LOWER(channel_name) LIKE ?", "%"+strings.ToLower(search)+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var alerts []model.SystemAlert
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&alerts).Error; err != nil {
		return nil, 0, err
	}
	views := make([]SystemAlertView, 0, len(alerts))
	for _, alert := range alerts {
		views = append(views, SystemAlertView{
			ID: alert.ID, Metric: alert.Metric, ChannelID: alert.ChannelID, ChannelName: alert.ChannelName,
			ThresholdValue: alert.ThresholdValue, Value: alert.Value,
			Resolved: alert.ResolvedAt != nil, CreatedAt: alert.CreatedAt, ResolvedAt: alert.ResolvedAt,
		})
	}
	return views, total, nil
}

// evaluate compares one check against its open alert. Callers hold s.mu. The
// observed value is refreshed while the condition holds so the page shows the
// latest reading without creating duplicate alerts.
func (s *SystemAlertService) evaluate(metric string, channelID int64, channelName string, threshold, value float64, breached bool) {
	var open model.SystemAlert
	err := s.db.Where("metric = ? AND channel_id = ? AND resolved_at IS NULL", metric, channelID).
		Order("id DESC").First(&open).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		if !breached {
			return
		}
		alert := model.SystemAlert{
			Metric: metric, ChannelID: channelID, ChannelName: channelName,
			ThresholdValue: threshold, Value: value, CreatedAt: time.Now(),
		}
		if err := s.db.Create(&alert).Error; err != nil {
			log.Printf("create system alert: %v", err)
		}
	case err != nil:
		log.Printf("load system alert %s/%d: %v", metric, channelID, err)
	case breached:
		if err := s.db.Model(&model.SystemAlert{}).Where("id = ?", open.ID).Update("value", value).Error; err != nil {
			log.Printf("update system alert %d: %v", open.ID, err)
		}
	default:
		s.resolve(&open)
	}
}

func (s *SystemAlertService) resolve(alert *model.SystemAlert) {
	now := time.Now()
	if err := s.db.Model(&model.SystemAlert{}).Where("id = ? AND resolved_at IS NULL", alert.ID).
		Update("resolved_at", now).Error; err != nil {
		log.Printf("resolve system alert %d: %v", alert.ID, err)
	}
}

func (s *SystemAlertService) resolveAll(metric string) {
	now := time.Now()
	if err := s.db.Model(&model.SystemAlert{}).Where("metric = ? AND resolved_at IS NULL", metric).
		Update("resolved_at", now).Error; err != nil {
		log.Printf("resolve system alerts %s: %v", metric, err)
	}
}
