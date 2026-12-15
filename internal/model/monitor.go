package model

import "time"

// ModelProbe is one minute-level health measurement of a platform model. The
// gateway sends a minimal chat request through the model's channel and records
// whether it answered and how long the round trip took. One row is kept per
// model per minute; later probes in the same minute are ignored.
type ModelProbe struct {
	ID         int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	ModelID    int64     `json:"model_id" gorm:"not null;uniqueIndex:idx_model_probe_minute,priority:1;index:idx_model_probe_recent,priority:1"`
	ChannelID  int64     `json:"channel_id" gorm:"not null;uniqueIndex:idx_model_probe_minute,priority:2;index:idx_model_probe_channel,priority:1"`
	MeasuredAt time.Time `json:"measured_at" gorm:"not null;uniqueIndex:idx_model_probe_minute,priority:3;index:idx_model_probe_recent,priority:2;index:idx_model_probe_time;index:idx_model_probe_channel,priority:2"`
	LatencyMS  int64     `json:"latency_ms" gorm:"not null"`
	Success    bool      `json:"success" gorm:"not null"`
	// ErrorClass is a short, non-secret category such as timeout or
	// http_error. Upstream response bodies and credentials are never stored.
	ErrorClass string    `json:"error_class" gorm:"size:32;not null"`
	CreatedAt  time.Time `json:"created_at"`
}

func (ModelProbe) TableName() string {
	return "model_probes"
}

// SystemMetric is one periodic sample of the host or container the service
// runs in. Sizes are stored in bytes and network rates in bytes per second so
// the monitoring page never needs to know how the sample was collected.
// Containerized marks a deployment whose numbers describe the container's
// cgroup and network namespace rather than the physical host.
type SystemMetric struct {
	ID        int64     `json:"id" gorm:"primaryKey;autoIncrement"`
	SampledAt time.Time `json:"sampled_at" gorm:"not null;uniqueIndex"`

	Hostname      string `json:"hostname" gorm:"size:255"`
	Containerized bool   `json:"containerized"`

	DiskPath       string `json:"disk_path" gorm:"size:512"`
	DiskTotalBytes int64  `json:"disk_total_bytes"`
	DiskUsedBytes  int64  `json:"disk_used_bytes"`
	DiskFreeBytes  int64  `json:"disk_free_bytes"`

	DatabaseName      string `json:"database_name" gorm:"size:128"`
	DatabaseSizeBytes int64  `json:"database_size_bytes"`

	MemoryTotalBytes     int64 `json:"memory_total_bytes"`
	MemoryUsedBytes      int64 `json:"memory_used_bytes"`
	MemoryAvailableBytes int64 `json:"memory_available_bytes"`

	NetworkRXBytes int64   `json:"network_rx_bytes"`
	NetworkTXBytes int64   `json:"network_tx_bytes"`
	NetworkRXRate  float64 `json:"network_rx_rate"`
	NetworkTXRate  float64 `json:"network_tx_rate"`

	CreatedAt time.Time `json:"created_at"`
}

func (SystemMetric) TableName() string {
	return "system_metrics"
}
