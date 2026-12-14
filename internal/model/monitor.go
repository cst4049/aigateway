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
