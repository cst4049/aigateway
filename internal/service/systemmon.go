package service

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const systemMetricRetention = 7 * 24 * time.Hour

var systemMonitorWindows = map[string]time.Duration{
	"1h":  time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

type DiskUsageView struct {
	Path        string  `json:"path"`
	TotalBytes  int64   `json:"total_bytes"`
	UsedBytes   int64   `json:"used_bytes"`
	FreeBytes   int64   `json:"free_bytes"`
	UsedPercent float64 `json:"used_percent"`
}

type DatabaseUsageView struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

type MemoryUsageView struct {
	TotalBytes     int64   `json:"total_bytes"`
	UsedBytes      int64   `json:"used_bytes"`
	AvailableBytes int64   `json:"available_bytes"`
	UsedPercent    float64 `json:"used_percent"`
}

type NetworkUsageView struct {
	ReceivedBytes              int64   `json:"received_bytes"`
	SentBytes                  int64   `json:"sent_bytes"`
	ReceivedRateBytesPerSecond float64 `json:"received_rate_bytes_per_second"`
	SentRateBytesPerSecond     float64 `json:"sent_rate_bytes_per_second"`
}

// SystemMetricView is one resource sample in the shape the monitoring page
// renders. Percentages are derived here so the frontend never divides by zero.
type SystemMetricView struct {
	SampledAt     time.Time         `json:"sampled_at"`
	Hostname      string            `json:"hostname"`
	Containerized bool              `json:"containerized"`
	Disk          DiskUsageView     `json:"disk"`
	Database      DatabaseUsageView `json:"database"`
	Memory        MemoryUsageView   `json:"memory"`
	Network       NetworkUsageView  `json:"network"`
}

// SystemResourcesView contains the newest sample plus the history for the
// selected window.
type SystemResourcesView struct {
	GeneratedAt     time.Time          `json:"generated_at"`
	Window          string             `json:"window"`
	IntervalMinutes int                `json:"interval_minutes"`
	Latest          *SystemMetricView  `json:"latest,omitempty"`
	History         []SystemMetricView `json:"history"`
}

// SystemMonitorService samples disk, database, memory and network usage. The
// sample describes the filesystem, cgroup and network namespace available to
// the process, so a container reports its memory limit and network namespace
// rather than the physical host's.
type SystemMonitorService struct {
	db       *gorm.DB
	settings *settingspkg.Service
	diskPath string
	alerts   *SystemAlertService
	started  atomic.Bool
}

func NewSystemMonitorService(db *gorm.DB, settings *settingspkg.Service, diskPath string, alerts *SystemAlertService) *SystemMonitorService {
	diskPath = strings.TrimSpace(diskPath)
	if diskPath == "" {
		diskPath = "/"
	}
	return &SystemMonitorService{db: db, settings: settings, diskPath: diskPath, alerts: alerts}
}

// Start samples immediately and then once per configured interval. The
// interval is re-read after every sample so a settings change applies without
// a restart.
func (s *SystemMonitorService) Start(ctx context.Context) {
	if !s.started.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.sampleAndLog(ctx)
		for {
			timer := time.NewTimer(s.interval())
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.sampleAndLog(ctx)
			}
		}
	}()
}

func (s *SystemMonitorService) sampleAndLog(ctx context.Context) {
	if err := s.Sample(ctx); err != nil && ctx.Err() == nil {
		log.Printf("sample system metrics: %v", err)
	}
}

// Sample collects and stores one resource measurement. It is exported so
// integration tests can take a deterministic sample without waiting for the
// scheduler.
func (s *SystemMonitorService) Sample(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sample := model.SystemMetric{
		SampledAt: time.Now().UTC().Truncate(time.Second),
	}
	sample.Hostname, _ = os.Hostname()
	sample.Containerized = detectContainerized()

	sample.DiskPath = filepath.Clean(s.diskPath)
	sample.DiskTotalBytes, sample.DiskFreeBytes, sample.DiskUsedBytes = readDiskUsage(sample.DiskPath)
	sample.DatabaseName, sample.DatabaseSizeBytes = s.readDatabaseUsage(ctx)
	sample.MemoryTotalBytes, sample.MemoryUsedBytes, sample.MemoryAvailableBytes = readMemoryUsage()
	sample.NetworkRXBytes, sample.NetworkTXBytes = readNetworkCounters()

	var previous model.SystemMetric
	if err := s.db.Order("sampled_at DESC").First(&previous).Error; err == nil {
		elapsed := sample.SampledAt.Sub(previous.SampledAt).Seconds()
		if elapsed > 0 {
			if sample.NetworkRXBytes >= previous.NetworkRXBytes {
				sample.NetworkRXRate = float64(sample.NetworkRXBytes-previous.NetworkRXBytes) / elapsed
			}
			if sample.NetworkTXBytes >= previous.NetworkTXBytes {
				sample.NetworkTXRate = float64(sample.NetworkTXBytes-previous.NetworkTXBytes) / elapsed
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		log.Printf("load previous system metric: %v", err)
	}

	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "sampled_at"}},
		DoNothing: true,
	}).Create(&sample).Error; err != nil {
		return err
	}
	s.alerts.EvaluateResources(percent(sample.DiskUsedBytes, sample.DiskTotalBytes), percent(sample.MemoryUsedBytes, sample.MemoryTotalBytes))
	s.prune()
	return nil
}

// SystemResources returns the newest sample and the samples in the requested
// window. The history is ascending by time so it can drive a trend later.
func (s *SystemMonitorService) SystemResources(window string) (*SystemResourcesView, error) {
	window, duration, err := resolveSystemWindow(window)
	if err != nil {
		return nil, err
	}
	view := &SystemResourcesView{
		GeneratedAt:     time.Now().UTC(),
		Window:          window,
		IntervalMinutes: s.systemIntervalMinutes(),
		History:         []SystemMetricView{},
	}
	var latest model.SystemMetric
	if err := s.db.Order("sampled_at DESC").First(&latest).Error; err == nil {
		metric := toSystemMetricView(latest)
		view.Latest = &metric
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var rows []model.SystemMetric
	if err := s.db.Where("sampled_at >= ?", time.Now().Add(-duration)).
		Order("sampled_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		view.History = append(view.History, toSystemMetricView(row))
	}
	return view, nil
}

func (s *SystemMonitorService) interval() time.Duration {
	if s.settings == nil {
		return 5 * time.Minute
	}
	interval := s.settings.SystemMonitorInterval()
	if interval < time.Minute {
		return time.Minute
	}
	return interval
}

func (s *SystemMonitorService) systemIntervalMinutes() int {
	if s.settings == nil {
		return 5
	}
	return s.settings.SystemMonitorIntervalMinutes()
}

func (s *SystemMonitorService) prune() {
	if err := s.db.Where("sampled_at < ?", time.Now().Add(-systemMetricRetention)).
		Delete(&model.SystemMetric{}).Error; err != nil {
		log.Printf("prune system metrics: %v", err)
	}
}

func resolveSystemWindow(window string) (string, time.Duration, error) {
	if window == "" {
		window = "24h"
	}
	duration, ok := systemMonitorWindows[window]
	if !ok {
		return "", 0, common.NewFieldError(400, "invalid_monitor_window", "Choose a supported time window", map[string]string{"window": "Use 1h, 6h, 24h or 7d"})
	}
	return window, duration, nil
}

func toSystemMetricView(row model.SystemMetric) SystemMetricView {
	return SystemMetricView{
		SampledAt:     row.SampledAt,
		Hostname:      row.Hostname,
		Containerized: row.Containerized,
		Disk: DiskUsageView{
			Path:        row.DiskPath,
			TotalBytes:  row.DiskTotalBytes,
			UsedBytes:   row.DiskUsedBytes,
			FreeBytes:   row.DiskFreeBytes,
			UsedPercent: percent(row.DiskUsedBytes, row.DiskTotalBytes),
		},
		Database: DatabaseUsageView{
			Name:      row.DatabaseName,
			SizeBytes: row.DatabaseSizeBytes,
		},
		Memory: MemoryUsageView{
			TotalBytes:     row.MemoryTotalBytes,
			UsedBytes:      row.MemoryUsedBytes,
			AvailableBytes: row.MemoryAvailableBytes,
			UsedPercent:    percent(row.MemoryUsedBytes, row.MemoryTotalBytes),
		},
		Network: NetworkUsageView{
			ReceivedBytes:              row.NetworkRXBytes,
			SentBytes:                  row.NetworkTXBytes,
			ReceivedRateBytesPerSecond: row.NetworkRXRate,
			SentRateBytesPerSecond:     row.NetworkTXRate,
		},
	}
}

func percent(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	value := float64(used) / float64(total) * 100
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

// readDiskUsage reports the filesystem that holds path. Inside a container
// that is the filesystem mounted there, which may be the container's writable
// layer or a mounted volume rather than the host's root disk.
func readDiskUsage(path string) (total, free, used int64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		log.Printf("statfs %s: %v", path, err)
		return 0, 0, 0
	}
	total = int64(stat.Blocks) * int64(stat.Bsize)
	free = int64(stat.Bavail) * int64(stat.Bsize)
	used = total - free
	if used < 0 {
		used = 0
	}
	return total, free, used
}

func (s *SystemMonitorService) readDatabaseUsage(ctx context.Context) (string, int64) {
	var row struct {
		Name string
		Size int64
	}
	if err := s.db.WithContext(ctx).
		Raw("SELECT current_database() AS name, pg_database_size(current_database()) AS size").
		Scan(&row).Error; err != nil {
		log.Printf("read database size: %v", err)
		return "", 0
	}
	return row.Name, row.Size
}

// readMemoryUsage prefers the cgroup limit when the process runs in a
// container, because /proc/meminfo reports the host's memory there.
func readMemoryUsage() (total, used, available int64) {
	if limit, current, ok := readCgroupMemory(); ok {
		used = current
		if used > limit {
			used = limit
		}
		return limit, used, limit - used
	}
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, 0
	}
	var memTotal, memAvailable, memFree int64
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			memTotal = value * 1024
		case "MemAvailable":
			memAvailable = value * 1024
		case "MemFree":
			memFree = value * 1024
		}
	}
	if memAvailable == 0 {
		memAvailable = memFree
	}
	total = memTotal
	available = memAvailable
	used = total - available
	if used < 0 {
		used = 0
	}
	return total, used, available
}

func readCgroupMemory() (limit, current int64, ok bool) {
	candidates := []struct {
		limit   string
		current string
	}{
		{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.current"},
		{"/sys/fs/cgroup/memory/memory.limit_in_bytes", "/sys/fs/cgroup/memory/memory.usage_in_bytes"},
	}
	for _, candidate := range candidates {
		limitValue, err := os.ReadFile(candidate.limit)
		if err != nil {
			continue
		}
		limit = parseCgroupValue(string(limitValue))
		current = parseCgroupValue(readFileString(candidate.current))
		// A missing or effectively unlimited cgroup leaves memory accounting to
		// /proc/meminfo. Values above 1 EiB are the kernel's "unlimited" marker.
		if limit <= 0 || limit > 1<<60 || current < 0 {
			continue
		}
		return limit, current, true
	}
	return 0, 0, false
}

func parseCgroupValue(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return -1
	}
	if value == "max" {
		return -1
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return -1
	}
	return parsed
}

func readFileString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// readNetworkCounters sums every non-loopback interface. In a container the
// network namespace normally exposes only eth0, so the totals describe the
// traffic this service actually sees.
func readNetworkCounters() (received, sent int64) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		rx, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		tx, err := strconv.ParseInt(fields[8], 10, 64)
		if err != nil {
			continue
		}
		received += rx
		sent += tx
	}
	return received, sent
}

var (
	containerizedOnce sync.Once
	containerizedFlag bool
)

// detectContainerized checks the usual container markers once per process.
func detectContainerized() bool {
	containerizedOnce.Do(func() {
		if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
			containerizedFlag = true
			return
		}
		for _, path := range []string{"/.dockerenv", "/run/.containerenv"} {
			if _, err := os.Stat(path); err == nil {
				containerizedFlag = true
				return
			}
		}
		cgroup := readFileString("/proc/1/cgroup")
		for _, marker := range []string{"docker", "kubepods", "containerd", "lxc", "podman"} {
			if strings.Contains(cgroup, marker) {
				containerizedFlag = true
				return
			}
		}
	})
	return containerizedFlag
}
