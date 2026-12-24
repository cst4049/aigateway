package logstore

import (
	"fmt"
	"strings"
	"time"

	"org-portal/internal/model"

	chdriver "gorm.io/driver/clickhouse"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// usageLogsDDL mirrors model.UsageLog using ClickHouse types. Strings are
// unbounded String columns instead of AutoMigrate's FixedString(n), and bool
// is the native Bool type so database/sql scans it back into *bool. Rows are
// partitioned by month and deduplicated by their primary key after retries.
const usageLogsDDL = `CREATE TABLE IF NOT EXISTS usage_logs (
	id Int64,
	request_id String,
	upstream_request_id String,
	user_id Int64,
	organization_id Int64,
	organization_name String,
	caller_username String,
	caller_user_display String,
	unit_id Int64,
	unit_code String,
	unit_name String,
	token_id Int64,
	token_name String,
	token_prefix String,
	model_id Int64,
	model_name String,
	model_display_name String,
	requested_model String,
	routing_attempts Int32,
	routing_chain String,
	channel_id Int64,
	channel_name String,
	channel_provider String,
	prompt_tokens Int32,
	completion_tokens Int32,
	image_count Int32,
	duration_millis Int64,
	latency_millis Int64,
	ttft_millis Int64,
	tpot_millis Float64,
	e2_e_millis Int64,
	cache_hit_tokens Int32,
	cache_write_tokens Int32,
	cost_micros Int64,
	charged_micros Int64,
	billing_source String,
	status String,
	error_code String,
	http_status Int32,
	upstream_status Int32,
	is_stream Bool,
	client_ip String,
	user_agent String,
	-- Recorded bodies dominate the row size, so they get a stronger codec
	-- than the default LZ4; compression and decompression stay server-side.
	input String CODEC(ZSTD(3)),
	output String CODEC(ZSTD(3)),
	input_bytes Int64,
	output_bytes Int64,
	created_at DateTime64(3, 'UTC')
) ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(created_at)
ORDER BY (created_at, id)`

// modelProbesDDL mirrors model.ModelProbe. The ReplacingMergeTree key replaces
// the PostgreSQL unique index that dedupes one probe per model/channel/minute,
// and the TTL takes over the seven-day pruning job.
const modelProbesDDL = `CREATE TABLE IF NOT EXISTS model_probes (
	model_id Int64,
	channel_id Int64,
	measured_at DateTime64(3, 'UTC'),
	latency_ms Int64,
	success Bool,
	error_class String
) ENGINE = ReplacingMergeTree
ORDER BY (model_id, channel_id, measured_at)
TTL measured_at + INTERVAL 7 DAY`

func openClickHouse(dsn string, opts Options) (*Store, error) {
	if !hasClickHouseScheme(dsn) {
		return nil, fmt.Errorf("log url must start with clickhouse://, http://, https:// or tcp://")
	}
	gdb, err := gorm.Open(chdriver.Open(dsn), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("open clickhouse log store: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("clickhouse log handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// GORM's naming strategy turns E2EMillis into e2_e_millis (as PostgreSQL
	// already does), so keep the schema aligned and migrate tables created
	// before the column was renamed.
	for _, statement := range []string{
		usageLogsDDL,
		modelProbesDDL,
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS e2_e_millis Int64 AFTER cache_write_tokens",
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS routing_chain String AFTER routing_attempts",
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS input String CODEC(ZSTD(3)) AFTER user_agent",
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS output String CODEC(ZSTD(3)) AFTER input",
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS input_bytes Int64 AFTER output",
		"ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS output_bytes Int64 AFTER input_bytes",
		"ALTER TABLE usage_logs DROP COLUMN IF EXISTS e2e_millis",
	} {
		if err := gdb.Exec(statement).Error; err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("prepare clickhouse log tables: %w", err)
		}
	}

	return newAsyncStore(gdb, DialectClickHouse, func(logs []*model.UsageLog) error {
		return insertUsageLogs(gdb, logs)
	}, opts, sqlDB.Close), nil
}

// usageLogColumns follows usageLogsDDL and model.UsageLog field order.
var usageLogColumns = []string{
	"id", "request_id", "upstream_request_id", "user_id", "organization_id",
	"organization_name", "caller_username", "caller_user_display", "unit_id",
	"unit_code", "unit_name", "token_id", "token_name", "token_prefix",
	"model_id", "model_name", "model_display_name", "requested_model",
	"routing_attempts", "routing_chain", "channel_id", "channel_name",
	"channel_provider",
	"prompt_tokens", "completion_tokens", "image_count", "duration_millis",
	"latency_millis", "ttft_millis", "tpot_millis", "e2_e_millis",
	"cache_hit_tokens", "cache_write_tokens", "cost_micros", "charged_micros",
	"billing_source", "status", "error_code", "http_status", "upstream_status",
	"is_stream", "client_ip", "user_agent", "input", "output", "input_bytes",
	"output_bytes", "created_at",
}

func usageLogValues(entry *model.UsageLog) []any {
	return []any{
		entry.ID, entry.RequestID, entry.UpstreamRequestID, entry.UserID,
		entry.OrganizationID, entry.OrganizationName, entry.CallerUsername,
		entry.CallerUserDisplay, entry.UnitID, entry.UnitCode, entry.UnitName,
		entry.TokenID, entry.TokenName, entry.TokenPrefix, entry.ModelID,
		entry.ModelName, entry.ModelDisplayName, entry.RequestedModel,
		entry.RoutingAttempts, entry.RoutingChain, entry.ChannelID,
		entry.ChannelName, entry.ChannelProvider, entry.PromptTokens,
		entry.CompletionTokens,
		entry.ImageCount, entry.DurationMillis, entry.LatencyMillis,
		entry.TTFTMillis, entry.TPOTMillis, entry.E2EMillis,
		entry.CacheHitTokens, entry.CacheWriteTokens, entry.CostMicros,
		entry.ChargedMicros, entry.BillingSource, entry.Status, entry.ErrorCode,
		entry.HTTPStatus, entry.UpstreamStatus, entry.IsStream, entry.ClientIP,
		entry.UserAgent, entry.Input, entry.Output, entry.InputBytes,
		entry.OutputBytes, entry.CreatedAt,
	}
}

// insertUsageLogs bypasses gorm.Create: the ClickHouse dialector prepares one
// row and reuses it for the rest of the batch, which silently fails against
// newer ClickHouse servers. A single multi-row INSERT keeps the batch atomic
// per request and avoids that prepared-statement path.
func insertUsageLogs(db *gorm.DB, logs []*model.UsageLog) error {
	if len(logs) == 0 {
		return nil
	}
	rowPlaceholder := "(" + strings.TrimSuffix(strings.Repeat("?,", len(usageLogColumns)), ",") + ")"
	var sql strings.Builder
	sql.WriteString("INSERT INTO usage_logs (")
	sql.WriteString(strings.Join(usageLogColumns, ", "))
	sql.WriteString(") VALUES ")
	args := make([]any, 0, len(logs)*len(usageLogColumns))
	for i, entry := range logs {
		if i > 0 {
			sql.WriteByte(',')
		}
		sql.WriteString(rowPlaceholder)
		args = append(args, usageLogValues(entry)...)
	}
	return db.Exec(sql.String(), args...).Error
}

func hasClickHouseScheme(dsn string) bool {
	lower := strings.ToLower(dsn)
	for _, prefix := range []string{"clickhouse://", "http://", "https://", "tcp://"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
