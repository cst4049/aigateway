package llm

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

const (
	overviewDateLayout        = "2006-01-02"
	overviewMinuteLayout      = "2006-01-02T15:04"
	maxOverviewRangeDays      = 366
	maxOverviewBuckets        = 2000
	overviewHealthWindow      = "24h"
	overviewGranularityMinute = "minute"
	overviewGranularityHour   = "hour"
	overviewGranularityDay    = "day"
	overviewGranularityMonth  = "month"
	overviewGranularityYear   = "year"
)

type overviewRange struct {
	start        time.Time
	endExclusive time.Time
	startLabel   string
	endLabel     string
	allTime      bool
}

// OverviewCompare holds the period metrics used for the month-over-month
// comparison shown beside each operations KPI.
type OverviewCompare struct {
	Calls                int64   `json:"calls"`
	PromptTokens         int64   `json:"prompt_tokens"`
	CompletionTokens     int64   `json:"completion_tokens"`
	ChargedMicros        int64   `json:"charged_micros"`
	RechargeAmountMicros int64   `json:"recharge_amount_micros"`
	RechargeCount        int64   `json:"recharge_count"`
	ActiveOrgCount       int64   `json:"active_org_count"`
	ActiveUserCount      int64   `json:"active_user_count"`
	ActiveChannelCount   int64   `json:"active_channel_count"`
	ActiveModelCount     int64   `json:"active_model_count"`
	SuccessCalls         int64   `json:"success_calls"`
	SuccessRate          float64 `json:"success_rate"`
}

// ChannelHealthSummary counts platform channels by their current probe health.
type ChannelHealthSummary struct {
	Total       int64 `json:"total"`
	Operational int64 `json:"operational"`
	Degraded    int64 `json:"degraded"`
	Outage      int64 `json:"outage"`
	Unknown     int64 `json:"unknown"`
}

// ProbeLatencyView is one row of the slowest channel-model latency ranking,
// averaged over health probes inside the overview range.
type ProbeLatencyView struct {
	ChannelID    int64   `json:"channel_id"`
	ChannelName  string  `json:"channel_name"`
	ModelID      int64   `json:"model_id"`
	ModelName    string  `json:"model_name"`
	AvgLatencyMS float64 `json:"avg_latency_ms"`
	Probes       int64   `json:"probes"`
	SuccessRate  float64 `json:"success_rate"`
}

// AdminOverviewRange summarizes the platform over an inclusive UTC range and
// compares its key metrics with the matching range in the previous calendar
// month. The range may be dates or datetimes; granularity is minute, hour,
// day, month or year, and defaults from the range length when empty or
// "auto".
func (s *Service) AdminOverviewRange(actor *model.User, from, to, granularity string) (*OverviewView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	base := s.logQuery()
	dateRange, err := s.parseOverviewRange(from, to)
	if err != nil {
		return nil, err
	}
	start := dateRange.start
	endExclusive := dateRange.endExclusive
	startLabel := dateRange.startLabel
	endLabel := dateRange.endLabel
	if dateRange.allTime {
		start, endExclusive, err = s.overviewAllTimeBounds(base)
		if err != nil {
			return nil, err
		}
	}
	resolvedGranularity, err := resolveOverviewGranularity(granularity, endExclusive.Sub(start))
	if err != nil {
		return nil, err
	}
	if s.countOverviewBuckets(start, endExclusive, resolvedGranularity) > maxOverviewBuckets {
		return nil, invalidOverviewGranularityError()
	}
	if dateRange.allTime {
		startLabel = s.overviewRangeBoundLabel(start, resolvedGranularity)
		endLabel = s.overviewRangeBoundLabel(endExclusive.Add(-time.Second), resolvedGranularity)
	}

	scoped := base.Where("created_at < ?", endExclusive)
	overview, err := s.buildOverviewSeries(scoped, mvScopeAll(), "custom", start, endExclusive, resolvedGranularity)
	if err != nil {
		return nil, err
	}
	if err := s.buildAdminBreakdown(scoped, mvScopeAll(), start, endExclusive, overview); err != nil {
		return nil, err
	}
	if err := s.fillPlatformCounts(overview); err != nil {
		return nil, err
	}
	if err := s.fillProbeLatencyRanks(start, endExclusive, overview); err != nil {
		return nil, err
	}

	currentStats, err := s.adminRangeStats(start, endExclusive)
	if err != nil {
		return nil, err
	}
	currentRecharge, err := s.rangeRechargeSummary(start, endExclusive)
	if err != nil {
		return nil, err
	}
	health, err := s.adminChannelHealthSummary()
	if err != nil {
		return nil, err
	}

	prevStart := shiftMonth(start, -1)
	prevEndExclusive := shiftMonth(endExclusive, -1)
	prevStats, err := s.adminRangeStats(prevStart, prevEndExclusive)
	if err != nil {
		return nil, err
	}
	prevRecharge, err := s.rangeRechargeSummary(prevStart, prevEndExclusive)
	if err != nil {
		return nil, err
	}

	overview.RangeStart = startLabel
	overview.RangeEnd = endLabel
	overview.SuccessCalls = currentStats.SuccessCalls
	overview.SuccessRate = ratio(currentStats.SuccessCalls, currentStats.Calls)
	overview.RechargeAmountMicros = currentRecharge.AmountMicros
	overview.RechargeCount = currentRecharge.Total
	overview.ActiveOrgCount = currentStats.ActiveOrgCount
	overview.ActiveUserCount = currentStats.ActiveUserCount
	overview.ActiveChannelCount = currentStats.ActiveChannelCount
	overview.ActiveModelCount = currentStats.ActiveModelCount
	overview.ChannelHealth = health
	overview.Previous = &OverviewCompare{
		Calls:                prevStats.Calls,
		PromptTokens:         prevStats.PromptTokens,
		CompletionTokens:     prevStats.CompletionTokens,
		ChargedMicros:        prevStats.ChargedMicros,
		RechargeAmountMicros: prevRecharge.AmountMicros,
		RechargeCount:        prevRecharge.Total,
		ActiveOrgCount:       prevStats.ActiveOrgCount,
		ActiveUserCount:      prevStats.ActiveUserCount,
		ActiveChannelCount:   prevStats.ActiveChannelCount,
		ActiveModelCount:     prevStats.ActiveModelCount,
		SuccessCalls:         prevStats.SuccessCalls,
		SuccessRate:          ratio(prevStats.SuccessCalls, prevStats.Calls),
	}
	return overview, nil
}

// fillProbeLatencyRanks averages probe latency per channel-model pair inside
// the range, slowest first, for the operations dashboard ranking. Probes are
// read from the probe store (ClickHouse when call logs live there) while
// channel and model names resolve from the main database.
func (s *Service) fillProbeLatencyRanks(start, endExclusive time.Time, overview *OverviewView) error {
	type rankRow struct {
		ChannelID  int64
		ModelID    int64
		AvgLatency float64
		Probes     int64
		Successes  int64
	}
	successExpr := "SUM(CASE WHEN success THEN 1 ELSE 0 END)"
	if s.isClickHouseLogs() {
		successExpr = "countIf(success)"
	}
	var rows []rankRow
	if err := s.probeDB().Model(&model.ModelProbe{}).
		Select("channel_id, model_id, AVG(latency_ms) AS avg_latency, COUNT(*) AS probes, "+successExpr+" AS successes").
		Where("measured_at >= ? AND measured_at < ?", start, endExclusive).
		Group("channel_id, model_id").Order("avg_latency DESC").Limit(maxTopBreakdown).
		Scan(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	channelIDs := make([]int64, 0, len(rows))
	modelIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		channelIDs = append(channelIDs, row.ChannelID)
		modelIDs = append(modelIDs, row.ModelID)
	}
	channelNames := map[int64]string{}
	var channels []model.Channel
	if err := s.db.Select("id", "name").Where("id IN ?", channelIDs).Find(&channels).Error; err != nil {
		return err
	}
	for _, channel := range channels {
		channelNames[channel.ID] = channel.Name
	}
	modelNames := map[int64]string{}
	var models []model.Model
	if err := s.db.Select("id", "name", "display_name").Where("id IN ?", modelIDs).Find(&models).Error; err != nil {
		return err
	}
	for _, item := range models {
		name := item.DisplayName
		if name == "" {
			name = item.Name
		}
		modelNames[item.ID] = name
	}

	views := make([]ProbeLatencyView, 0, len(rows))
	for _, row := range rows {
		channelName := channelNames[row.ChannelID]
		if channelName == "" {
			channelName = fmt.Sprintf("Channel #%d", row.ChannelID)
		}
		modelName := modelNames[row.ModelID]
		if modelName == "" {
			modelName = fmt.Sprintf("Model #%d", row.ModelID)
		}
		views = append(views, ProbeLatencyView{
			ChannelID:    row.ChannelID,
			ChannelName:  channelName,
			ModelID:      row.ModelID,
			ModelName:    modelName,
			AvgLatencyMS: row.AvgLatency,
			Probes:       row.Probes,
			SuccessRate:  ratio(row.Successes, row.Probes),
		})
	}
	overview.TopChannelModelLatency = views
	return nil
}

func (s *Service) parseOverviewRange(from, to string) (overviewRange, error) {
	fromText := strings.TrimSpace(from)
	toText := strings.TrimSpace(to)
	if fromText == "" && toText == "" {
		return overviewRange{allTime: true}, nil
	}
	if fromText == "" || toText == "" {
		return overviewRange{}, invalidOverviewRangeError()
	}
	if startDate, err := time.ParseInLocation(overviewDateLayout, fromText, s.tz); err == nil {
		if endDate, err := time.ParseInLocation(overviewDateLayout, toText, s.tz); err == nil {
			start := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, s.tz)
			end := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, s.tz)
			if end.Before(start) {
				return overviewRange{}, invalidOverviewRangeError()
			}
			endExclusive := end.AddDate(0, 0, 1)
			if endExclusive.Sub(start) > maxOverviewRangeDays*24*time.Hour {
				return overviewRange{}, invalidOverviewRangeError()
			}
			return overviewRange{
				start:        start,
				endExclusive: endExclusive,
				startLabel:   start.Format(overviewDateLayout),
				endLabel:     end.Format(overviewDateLayout),
			}, nil
		}
	}
	start, startHasTime, err := s.parseOverviewInstant(fromText)
	if err != nil {
		return overviewRange{}, invalidOverviewRangeError()
	}
	end, endHasTime, err := s.parseOverviewInstant(toText)
	if err != nil {
		return overviewRange{}, invalidOverviewRangeError()
	}
	endExclusive := end.AddDate(0, 0, 1)
	if endHasTime {
		endExclusive = end.Add(time.Minute)
	}
	if !endExclusive.After(start) || endExclusive.Sub(start) > maxOverviewRangeDays*24*time.Hour {
		return overviewRange{}, invalidOverviewRangeError()
	}
	labelLayout := overviewDateLayout
	if startHasTime || endHasTime {
		labelLayout = overviewMinuteLayout
	}
	return overviewRange{
		start:        start,
		endExclusive: endExclusive,
		startLabel:   start.Format(labelLayout),
		endLabel:     end.Format(labelLayout),
	}, nil
}

// overviewAllTimeBounds derives the inclusive bounds for an unfiltered range
// from the records visible in the scoped query. A scope with no records gets
// the current day in the display timezone so the trend chart still renders a
// stable axis.
func (s *Service) overviewAllTimeBounds(base *gorm.DB) (time.Time, time.Time, error) {
	var bounds struct {
		Total int64
		MinAt sql.NullTime
		MaxAt sql.NullTime
	}
	if err := base.Session(&gorm.Session{}).
		Select("COUNT(*) AS total, MIN(created_at) AS min_at, MAX(created_at) AS max_at").
		Scan(&bounds).Error; err != nil {
		return time.Time{}, time.Time{}, err
	}
	// ClickHouse returns the column default (1970) for MIN over an empty table
	// instead of NULL, so the row count decides whether bounds are real.
	if bounds.Total > 0 && bounds.MinAt.Valid && bounds.MaxAt.Valid {
		start := bounds.MinAt.Time.In(s.tz)
		endExclusive := bounds.MaxAt.Time.In(s.tz).Add(time.Second)
		return start, endExclusive, nil
	}
	now := time.Now().In(s.tz)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.tz)
	return start, start.AddDate(0, 0, 1), nil
}

func (s *Service) overviewRangeBoundLabel(value time.Time, granularity string) string {
	value = value.In(s.tz)
	if granularity == overviewGranularityMinute || granularity == overviewGranularityHour {
		return value.Format(overviewMinuteLayout)
	}
	return value.Format(overviewDateLayout)
}

func (s *Service) parseOverviewInstant(value string) (time.Time, bool, error) {
	layouts := []struct {
		layout  string
		hasTime bool
	}{
		{time.RFC3339Nano, true},
		{"2006-01-02T15:04:05", true},
		{"2006-01-02T15:04", true},
		{"2006-01-02 15:04:05", true},
		{"2006-01-02 15:04", true},
		{overviewDateLayout, false},
	}
	for _, candidate := range layouts {
		parsed, err := time.ParseInLocation(candidate.layout, value, s.tz)
		if err == nil {
			return parsed.In(s.tz), candidate.hasTime, nil
		}
	}
	return time.Time{}, false, invalidOverviewRangeError()
}

func invalidOverviewRangeError() error {
	return common.NewError(400, "invalid_range", "Choose a valid date range within 366 days")
}

func invalidOverviewGranularityError() error {
	return common.NewError(400, "invalid_granularity", "Choose a supported aggregation interval for this range")
}

func resolveOverviewGranularity(raw string, duration time.Duration) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "", "auto":
		return defaultOverviewGranularity(duration), nil
	case overviewGranularityMinute, overviewGranularityHour, overviewGranularityDay, overviewGranularityMonth, overviewGranularityYear:
		return value, nil
	default:
		return "", invalidOverviewGranularityError()
	}
}

// defaultOverviewGranularity picks the bucket size that keeps a trend chart
// readable and matches the span: hour-scale spans use minutes, day-scale spans
// use hours, month-scale spans use days, year-scale spans use months and
// multi-year spans use years.
func defaultOverviewGranularity(duration time.Duration) string {
	switch {
	case duration < 24*time.Hour:
		return overviewGranularityMinute
	case duration <= 3*24*time.Hour:
		return overviewGranularityHour
	case duration >= 2*365*24*time.Hour:
		return overviewGranularityYear
	case duration >= 180*24*time.Hour:
		return overviewGranularityMonth
	default:
		return overviewGranularityDay
	}
}

func (s *Service) overviewBucketSQL(granularity string, clickhouse bool) string {
	zone := s.tz.String()
	if clickhouse {
		// ClickHouse formatDateTime formats in the column's timezone; the zone
		// argument pins buckets to the display timezone just like the
		// PostgreSQL expression.
		switch granularity {
		case overviewGranularityMinute:
			return fmt.Sprintf("formatDateTime(created_at, '%%Y-%%m-%%d %%H:%%i', '%s')", zone)
		case overviewGranularityHour:
			return fmt.Sprintf("formatDateTime(created_at, '%%Y-%%m-%%d %%H:00', '%s')", zone)
		case overviewGranularityMonth:
			return fmt.Sprintf("formatDateTime(created_at, '%%Y-%%m', '%s')", zone)
		case overviewGranularityYear:
			return fmt.Sprintf("formatDateTime(created_at, '%%Y', '%s')", zone)
		default:
			return fmt.Sprintf("formatDateTime(created_at, '%%Y-%%m-%%d', '%s')", zone)
		}
	}
	switch granularity {
	case overviewGranularityMinute:
		return fmt.Sprintf("TO_CHAR(date_trunc('minute', created_at AT TIME ZONE '%s'), 'YYYY-MM-DD HH24:MI')", zone)
	case overviewGranularityHour:
		return fmt.Sprintf("TO_CHAR(date_trunc('hour', created_at AT TIME ZONE '%s'), 'YYYY-MM-DD HH24') || ':00'", zone)
	case overviewGranularityMonth:
		return fmt.Sprintf("TO_CHAR(date_trunc('month', created_at AT TIME ZONE '%s'), 'YYYY-MM')", zone)
	case overviewGranularityYear:
		return fmt.Sprintf("TO_CHAR(date_trunc('year', created_at AT TIME ZONE '%s'), 'YYYY')", zone)
	default:
		return fmt.Sprintf("TO_CHAR(created_at AT TIME ZONE '%s', 'YYYY-MM-DD')", zone)
	}
}

func (s *Service) truncateOverviewTime(value time.Time, granularity string) time.Time {
	value = value.In(s.tz)
	switch granularity {
	case overviewGranularityMinute:
		return time.Date(value.Year(), value.Month(), value.Day(), value.Hour(), value.Minute(), 0, 0, s.tz)
	case overviewGranularityHour:
		return time.Date(value.Year(), value.Month(), value.Day(), value.Hour(), 0, 0, 0, s.tz)
	case overviewGranularityMonth:
		return time.Date(value.Year(), value.Month(), 1, 0, 0, 0, 0, s.tz)
	case overviewGranularityYear:
		return time.Date(value.Year(), 1, 1, 0, 0, 0, 0, s.tz)
	default:
		return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, s.tz)
	}
}

func nextOverviewBucket(value time.Time, granularity string) time.Time {
	switch granularity {
	case overviewGranularityMinute:
		return value.Add(time.Minute)
	case overviewGranularityHour:
		return value.Add(time.Hour)
	case overviewGranularityMonth:
		return value.AddDate(0, 1, 0)
	case overviewGranularityYear:
		return value.AddDate(1, 0, 0)
	default:
		return value.AddDate(0, 0, 1)
	}
}

func (s *Service) overviewBucketLabel(value time.Time, granularity string) string {
	value = value.In(s.tz)
	switch granularity {
	case overviewGranularityMinute:
		return value.Format("2006-01-02 15:04")
	case overviewGranularityHour:
		return value.Format("2006-01-02 15:00")
	case overviewGranularityMonth:
		return value.Format("2006-01")
	case overviewGranularityYear:
		return value.Format("2006")
	default:
		return value.Format("2006-01-02")
	}
}

func (s *Service) countOverviewBuckets(start, endExclusive time.Time, granularity string) int {
	count := 0
	for bucket := s.truncateOverviewTime(start, granularity); bucket.Before(endExclusive); bucket = nextOverviewBucket(bucket, granularity) {
		count++
		if count > maxOverviewBuckets {
			break
		}
	}
	return count
}

// shiftMonth moves an instant by whole months and clamps the day to the target
// month's last day, so the previous-month comparison stays aligned for ranges
// ending on the 29th to 31st.
func shiftMonth(date time.Time, months int) time.Time {
	date = date.UTC()
	first := time.Date(date.Year(), date.Month()+time.Month(months), 1, date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), time.UTC)
	lastDay := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	day := date.Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(first.Year(), first.Month(), day, date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), time.UTC)
}

func ratio(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) / float64(total)
}

type adminRangeStatsRow struct {
	Calls              int64
	SuccessCalls       int64
	PromptTokens       int64
	CompletionTokens   int64
	ChargedMicros      int64
	ActiveOrgCount     int64
	ActiveUserCount    int64
	ActiveChannelCount int64
	ActiveModelCount   int64
}

func (s *Service) adminRangeStats(start, endExclusive time.Time) (adminRangeStatsRow, error) {
	var row adminRangeStatsRow
	selectSQL := `COUNT(*) AS calls,
			COUNT(*) FILTER (WHERE status = 'success') AS success_calls,
			COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
			COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
			COALESCE(SUM(charged_micros), 0) AS charged_micros,
			COUNT(DISTINCT organization_id) FILTER (WHERE organization_id > 0) AS active_org_count,
			COUNT(DISTINCT user_id) FILTER (WHERE user_id > 0) AS active_user_count,
			COUNT(DISTINCT channel_id) FILTER (WHERE channel_id > 0) AS active_channel_count,
			COUNT(DISTINCT model_name) FILTER (WHERE model_name <> '') AS active_model_count`
	if s.isClickHouseLogs() {
		selectSQL = `COUNT(*) AS calls,
			countIf(status = 'success') AS success_calls,
			COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
			COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
			COALESCE(SUM(charged_micros), 0) AS charged_micros,
			uniqExactIf(organization_id, organization_id > 0) AS active_org_count,
			uniqExactIf(user_id, user_id > 0) AS active_user_count,
			uniqExactIf(channel_id, channel_id > 0) AS active_channel_count,
			uniqExactIf(model_name, model_name <> '') AS active_model_count`
	}
	err := s.logQuery().
		Select(selectSQL).
		Where("created_at >= ? AND created_at < ?", start, endExclusive).
		Scan(&row).Error
	if err != nil {
		return row, err
	}
	return row, nil
}

type rangeRechargeRow struct {
	Total        int64
	AmountMicros int64
}

func (s *Service) rangeRechargeSummary(start, endExclusive time.Time) (rangeRechargeRow, error) {
	var row rangeRechargeRow
	err := s.db.Model(&model.WalletTransaction{}).
		Select(`COUNT(*) AS total, COALESCE(SUM(amount_micros), 0) AS amount_micros`).
		Where("kind IN ? AND created_at >= ? AND created_at < ?",
			[]string{model.WalletKindTopup, model.WalletKindAdminTopup}, start, endExclusive).
		Scan(&row).Error
	if err != nil {
		return row, err
	}
	return row, nil
}

// adminChannelHealthSummary counts platform channels by their live probe
// health, using the same status rules as the monitoring page.
func (s *Service) adminChannelHealthSummary() (*ChannelHealthSummary, error) {
	var channels []model.Channel
	if err := s.db.Where("scope = ?", model.ResourceScopePlatform).Find(&channels).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ID)
	}
	duration := 24 * time.Hour
	probes, err := s.channelProbes(ids, time.Now().Add(-duration))
	if err != nil {
		return nil, err
	}
	byChannel := make(map[int64][]model.ModelProbe, len(channels))
	for _, probe := range probes {
		byChannel[probe.ChannelID] = append(byChannel[probe.ChannelID], probe)
	}
	summary := &ChannelHealthSummary{Total: int64(len(channels))}
	thresholds := s.healthThresholds()
	for _, channel := range channels {
		health := buildModelHealth(channel.ID, overviewHealthWindow, duration, byChannel[channel.ID], thresholds)
		switch health.Status {
		case healthStatusOperational:
			summary.Operational++
		case healthStatusDegraded:
			summary.Degraded++
		case healthStatusOutage:
			summary.Outage++
		default:
			summary.Unknown++
		}
	}
	return summary, nil
}
