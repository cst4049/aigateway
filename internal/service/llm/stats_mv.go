package llm

import (
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
)

// mvScope carries the org/user filters an overview series can apply to the
// usage_daily_stats materialized view. A nil scope means the caller's filter
// has no representation in the view — department (unit) scoping above all —
// and the series keeps querying usage_logs live.
type mvScope struct {
	orgID    int64
	userID   int64
	personal bool
}

// apply folds the scope into a query against the view.
func (m *mvScope) apply(query *gorm.DB) *gorm.DB {
	if m == nil {
		return query
	}
	if m.personal {
		return query.Where("organization_id = 0 AND user_id = ?", m.userID)
	}
	if m.orgID > 0 {
		query = query.Where("organization_id = ?", m.orgID)
	}
	if m.userID > 0 {
		query = query.Where("user_id = ?", m.userID)
	}
	return query
}

// mvScopeAll covers every call on the platform.
func mvScopeAll() *mvScope { return &mvScope{} }

// mvScopePersonal narrows the series to one account's personal space
// (organization_id = 0).
func mvScopePersonal(userID int64) *mvScope {
	return &mvScope{userID: userID, personal: true}
}

// mvScopeOrg narrows the series to one organization, optionally to one
// member's calls inside it.
func mvScopeOrg(orgID, userID int64) *mvScope {
	return &mvScope{orgID: orgID, userID: userID}
}

// mvScopeForOrg mirrors an organization usage query in the materialized view:
// managers see the whole organization, members only their own calls, and
// department-scoped callers get nil because the view has no unit dimension.
func mvScopeForOrg(orgID int64, member *model.OrganizationMember, userID int64, unitScoped bool) *mvScope {
	if unitScoped {
		return nil
	}
	if model.IsOrgManager(member.Role) {
		return mvScopeOrg(orgID, 0)
	}
	return mvScopeOrg(orgID, userID)
}

// overviewBucketRow is one filled time bucket of an overview series. The
// realtime path fills Bucket with the database's formatted label; the
// materialized-view path aggregates hour rows and labels them in Go.
type overviewBucketRow struct {
	Bucket           string
	Calls            int64
	SuccessCalls     int64
	PromptTokens     int64
	CompletionTokens int64
	CostMicros       int64
	ChargedMicros    int64
	AvgLatencyMillis float64
}

// mvSeriesRows reads one overview series from the usage_daily_stats
// materialized view. The view stores UTC-hour rows per
// (organization, user, token), so the query sums every key within an hour and
// the loop re-buckets the
// hours into the display-timezone day, month or year labels the caller asked
// for — the same truncate/label helpers the realtime path uses, which keeps
// bucket labels identical between the two sources.
//
// Buckets are hour-aligned: a display-timezone boundary always falls on a UTC
// hour boundary (offsets are whole hours), so day and coarser windows sum
// exactly the rows the live query would; a custom range that starts or ends
// mid-hour includes the whole boundary hour.
func (s *Service) mvSeriesRows(scope *mvScope, start, endExclusive time.Time, granularity string) ([]overviewBucketRow, error) {
	query := s.logs.DB().Table("usage_daily_stats").
		Select(`stat_hour,
			SUM(calls) AS calls,
			SUM(success_calls) AS success_calls,
			SUM(prompt_tokens) AS prompt_tokens,
			SUM(completion_tokens) AS completion_tokens,
			SUM(cost_micros) AS cost_micros,
			SUM(charged_micros) AS charged_micros,
			SUM(latency_millis) AS latency_millis`).
		// Partial merge rows still exist per (organization, user); the GROUP
		// BY forces ClickHouse to fold them into one row per hour.
		Where("stat_hour >= ? AND stat_hour < ?", start.UTC().Truncate(time.Hour), endExclusive.UTC()).
		Group("stat_hour")
	query = scope.apply(query)

	var hours []struct {
		StatHour         time.Time
		Calls            int64
		SuccessCalls     int64
		PromptTokens     int64
		CompletionTokens int64
		CostMicros       int64
		ChargedMicros    int64
		LatencyMillis    int64
	}
	if err := query.Scan(&hours).Error; err != nil {
		return nil, err
	}

	// Several hour rows land in the same display-timezone bucket, so they
	// merge into one row per label; the average latency comes from the summed
	// millis over the summed calls. Row order is irrelevant — the series is
	// assembled from the label map, buckets are filled in fixed order later.
	byBucket := make(map[string]*overviewBucketRow, len(hours))
	for _, hour := range hours {
		bucket := s.truncateOverviewTime(hour.StatHour.In(s.tz), granularity)
		label := s.overviewBucketLabel(bucket, granularity)
		row, ok := byBucket[label]
		if !ok {
			row = &overviewBucketRow{Bucket: label}
			byBucket[label] = row
		}
		row.Calls += hour.Calls
		row.SuccessCalls += hour.SuccessCalls
		row.PromptTokens += hour.PromptTokens
		row.CompletionTokens += hour.CompletionTokens
		row.CostMicros += hour.CostMicros
		row.ChargedMicros += hour.ChargedMicros
		if hour.Calls > 0 {
			row.AvgLatencyMillis = float64(hour.LatencyMillis) / float64(hour.Calls)
		}
	}
	rows := make([]overviewBucketRow, 0, len(byBucket))
	for _, row := range byBucket {
		rows = append(rows, *row)
	}
	return rows, nil
}

// mvTopTokens ranks API keys by spend from the materialized view, matching
// the log-table ranking it replaces (charged first, ten rows). The view has
// no token names, so they resolve from the main database; a key deleted
// after its calls shows up without a name.
func (s *Service) mvTopTokens(scope *mvScope, start, endExclusive time.Time, limit int) ([]TokenUsageView, error) {
	query := s.logs.DB().Table("usage_daily_stats").
		Select(`token_id,
			SUM(calls) AS calls,
			SUM(success_calls) AS success_calls,
			SUM(prompt_tokens) AS prompt_tokens,
			SUM(completion_tokens) AS completion_tokens,
			SUM(cost_micros) AS cost_micros,
			SUM(charged_micros) AS charged_micros`).
		Where("stat_hour >= ? AND stat_hour < ?", start.UTC().Truncate(time.Hour), endExclusive.UTC()).
		Group("token_id").
		Order("charged_micros DESC").
		Limit(limit)
	query = scope.apply(query)

	var rows []struct {
		TokenID          int64
		Calls            int64
		SuccessCalls     int64
		PromptTokens     int64
		CompletionTokens int64
		CostMicros       int64
		ChargedMicros    int64
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]TokenUsageView, 0, len(rows))
	if len(rows) == 0 {
		return views, nil
	}

	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.TokenID)
	}
	var tokens []model.APIToken
	if err := s.db.Select("id, name").Where("id IN ?", ids).Find(&tokens).Error; err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(tokens))
	for _, token := range tokens {
		names[token.ID] = token.Name
	}
	for _, row := range rows {
		views = append(views, TokenUsageView{
			TokenID:       row.TokenID,
			TokenName:     names[row.TokenID],
			Calls:         row.Calls,
			SuccessCalls:  row.SuccessCalls,
			Tokens:        row.PromptTokens + row.CompletionTokens,
			CostMicros:    row.CostMicros,
			ChargedMicros: row.ChargedMicros,
		})
	}
	return views, nil
}

// mvTopModels ranks models by one metric from the materialized view. The view
// has no model names, so they resolve from the main database; a model
// deleted after its calls shows up without a name. The order clause is
// always one of the fixed clauses in buildOverviewSeries, never user input.
func (s *Service) mvTopModels(scope *mvScope, start, endExclusive time.Time, order string, limit int) ([]ModelUsageView, error) {
	query := s.logs.DB().Table("usage_daily_stats").
		Select(`model_id,
			SUM(calls) AS calls,
			SUM(success_calls) AS success_calls,
			SUM(prompt_tokens) AS prompt_tokens,
			SUM(completion_tokens) AS completion_tokens,
			SUM(cost_micros) AS cost_micros,
			SUM(charged_micros) AS charged_micros`).
		Where("stat_hour >= ? AND stat_hour < ?", start.UTC().Truncate(time.Hour), endExclusive.UTC()).
		Group("model_id").
		Order(order).
		Limit(limit)
	query = scope.apply(query)

	var rows []struct {
		ModelID          int64
		Calls            int64
		SuccessCalls     int64
		PromptTokens     int64
		CompletionTokens int64
		CostMicros       int64
		ChargedMicros    int64
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]ModelUsageView, 0, len(rows))
	if len(rows) == 0 {
		return views, nil
	}

	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ModelID)
	}
	var models []model.Model
	if err := s.db.Select("id, name, display_name").Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(models))
	for _, item := range models {
		name := item.DisplayName
		if name == "" {
			name = item.Name
		}
		names[item.ID] = name
	}
	for _, row := range rows {
		views = append(views, ModelUsageView{
			ModelName:     names[row.ModelID],
			Calls:         row.Calls,
			SuccessCalls:  row.SuccessCalls,
			Tokens:        row.PromptTokens + row.CompletionTokens,
			CostMicros:    row.CostMicros,
			ChargedMicros: row.ChargedMicros,
		})
	}
	return views, nil
}

// mvTopChannels ranks channels by one metric from the materialized view,
// success counts included. Channel names resolve from the main database the
// same way as model names. The order clause is always one of the fixed
// clauses in buildAdminBreakdown, never user input.
func (s *Service) mvTopChannels(scope *mvScope, start, endExclusive time.Time, order string, limit int) ([]ChannelUsageView, error) {
	query := s.logs.DB().Table("usage_daily_stats").
		Select(`channel_id,
			SUM(calls) AS calls,
			SUM(success_calls) AS success_calls,
			SUM(prompt_tokens) AS prompt_tokens,
			SUM(completion_tokens) AS completion_tokens,
			SUM(cost_micros) AS cost_micros,
			SUM(charged_micros) AS charged_micros`).
		Where("stat_hour >= ? AND stat_hour < ?", start.UTC().Truncate(time.Hour), endExclusive.UTC()).
		Group("channel_id").
		Order(order).
		Limit(limit)
	query = scope.apply(query)

	var rows []struct {
		ChannelID        int64
		Calls            int64
		SuccessCalls     int64
		PromptTokens     int64
		CompletionTokens int64
		CostMicros       int64
		ChargedMicros    int64
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]ChannelUsageView, 0, len(rows))
	if len(rows) == 0 {
		return views, nil
	}

	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ChannelID)
	}
	var channels []model.Channel
	if err := s.db.Select("id, name, provider").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	names := make(map[int64][2]string, len(channels))
	for _, channel := range channels {
		names[channel.ID] = [2]string{channel.Name, channel.Provider}
	}
	for _, row := range rows {
		name := names[row.ChannelID]
		views = append(views, ChannelUsageView{
			ChannelID:       row.ChannelID,
			ChannelName:     name[0],
			ChannelProvider: name[1],
			Calls:           row.Calls,
			SuccessCalls:    row.SuccessCalls,
			Tokens:          row.PromptTokens + row.CompletionTokens,
			CostMicros:      row.CostMicros,
			ChargedMicros:   row.ChargedMicros,
		})
	}
	return views, nil
}
