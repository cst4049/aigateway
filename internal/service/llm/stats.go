package llm

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	orgpkg "org-portal/internal/service/org"

	"gorm.io/gorm"
)

const (
	defaultOverviewWindow = "7d"
	maxTopModels          = 10
	maxTopBreakdown       = 10
)

// UsagePoint is one bucket of call activity in an overview chart. Date is
// formatted as YYYY-MM, YYYY-MM-DD, YYYY-MM-DD HH:00 or YYYY-MM-DD HH:MM
// depending on Granularity.
type UsagePoint struct {
	Date             string  `json:"date"`
	Calls            int64   `json:"calls"`
	PromptTokens     int64   `json:"prompt_tokens"`
	CompletionTokens int64   `json:"completion_tokens"`
	CostMicros       int64   `json:"cost_micros"`
	ChargedMicros    int64   `json:"charged_micros"`
	AvgLatencyMillis float64 `json:"avg_latency_millis"`
}

// ModelUsageView is one row of the most-used-models table.
type ModelUsageView struct {
	ModelName     string `json:"model_name"`
	Calls         int64  `json:"calls"`
	SuccessCalls  int64  `json:"success_calls"`
	Tokens        int64  `json:"tokens"`
	CostMicros    int64  `json:"cost_micros"`
	ChargedMicros int64  `json:"charged_micros"`
}

// TokenUsageView is one row of the API-key ranking, keyed by the token that
// authenticated the request.
type TokenUsageView struct {
	TokenID       int64  `json:"token_id"`
	TokenName     string `json:"token_name"`
	Calls         int64  `json:"calls"`
	SuccessCalls  int64  `json:"success_calls"`
	Tokens        int64  `json:"tokens"`
	CostMicros    int64  `json:"cost_micros"`
	ChargedMicros int64  `json:"charged_micros"`
}

// ChannelUsageView is one row of the channel ranking. Calls includes every
// routed attempt while SuccessCalls counts only successful calls.
type ChannelUsageView struct {
	ChannelID       int64  `json:"channel_id"`
	ChannelName     string `json:"channel_name"`
	ChannelProvider string `json:"channel_provider"`
	Calls           int64  `json:"calls"`
	SuccessCalls    int64  `json:"success_calls"`
	Tokens          int64  `json:"tokens"`
	CostMicros      int64  `json:"cost_micros"`
	ChargedMicros   int64  `json:"charged_micros"`
}

// OrganizationUsageView is one row of the organization ranking.
type OrganizationUsageView struct {
	OrganizationID   int64  `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	Calls            int64  `json:"calls"`
	Tokens           int64  `json:"tokens"`
	CostMicros       int64  `json:"cost_micros"`
	ChargedMicros    int64  `json:"charged_micros"`
}

// UserUsageView is one row of the user ranking, keyed by the caller who made
// the requests.
type UserUsageView struct {
	UserID        int64  `json:"user_id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	Calls         int64  `json:"calls"`
	SuccessCalls  int64  `json:"success_calls"`
	Tokens        int64  `json:"tokens"`
	CostMicros    int64  `json:"cost_micros"`
	ChargedMicros int64  `json:"charged_micros"`
}

// OverviewView summarizes calls and spend for a dashboard window. Count fields
// are only populated for the scope that owns them.
type OverviewView struct {
	Window              string                  `json:"window"`
	Calls               int64                   `json:"calls"`
	PromptTokens        int64                   `json:"prompt_tokens"`
	CompletionTokens    int64                   `json:"completion_tokens"`
	CostMicros          int64                   `json:"cost_micros"`
	ChargedMicros       int64                   `json:"charged_micros"`
	DistinctModels      int64                   `json:"distinct_models"`
	Series              []UsagePoint            `json:"series"`
	TopModels           []ModelUsageView        `json:"top_models"`
	TopModelsByAmount   []ModelUsageView        `json:"top_models_by_amount,omitempty"`
	TopTokens           []TokenUsageView        `json:"top_tokens"`
	TopChannels         []ChannelUsageView      `json:"top_channels"`
	TopChannelsByAmount []ChannelUsageView      `json:"top_channels_by_amount,omitempty"`
	TopOrganizations    []OrganizationUsageView `json:"top_organizations"`
	// TopOrganizationsBy* rank the same organization totals by the selected
	// metric for the operations dashboard. Each list holds the top 10.
	TopOrganizationsByAmount []OrganizationUsageView `json:"top_organizations_by_amount,omitempty"`
	TopOrganizationsByTokens []OrganizationUsageView `json:"top_organizations_by_tokens,omitempty"`
	TopOrganizationsByCalls  []OrganizationUsageView `json:"top_organizations_by_calls,omitempty"`
	TopUsers                 []UserUsageView         `json:"top_users"`
	// TopUsersBy* rank callers by the selected metric, each holding top 10.
	TopUsersByAmount []UserUsageView `json:"top_users_by_amount,omitempty"`
	TopUsersByTokens []UserUsageView `json:"top_users_by_tokens,omitempty"`
	TopUsersByCalls  []UserUsageView `json:"top_users_by_calls,omitempty"`
	// TopMembersBy* rank organization members by their usage inside the
	// organization. Each list holds the top 10 in the caller's visible scope.
	TopMembers         []UserUsageView `json:"top_members,omitempty"`
	TopMembersByAmount []UserUsageView `json:"top_members_by_amount,omitempty"`
	TopMembersByTokens []UserUsageView `json:"top_members_by_tokens,omitempty"`
	TopMembersByCalls  []UserUsageView `json:"top_members_by_calls,omitempty"`

	// Custom-range operations overview fields. RangeStart and RangeEnd are the
	// inclusive UTC bounds; Previous holds the same metrics for the matching
	// range in the previous calendar month.
	RangeStart           string                `json:"range_start,omitempty"`
	RangeEnd             string                `json:"range_end,omitempty"`
	Granularity          string                `json:"granularity,omitempty"`
	SuccessCalls         int64                 `json:"success_calls"`
	SuccessRate          float64               `json:"success_rate"`
	RechargeAmountMicros int64                 `json:"recharge_amount_micros"`
	RechargeCount        int64                 `json:"recharge_count"`
	ActiveOrgCount       int64                 `json:"active_org_count"`
	ActiveUserCount      int64                 `json:"active_user_count"`
	ActiveChannelCount   int64                 `json:"active_channel_count"`
	ActiveModelCount     int64                 `json:"active_model_count"`
	Previous             *OverviewCompare      `json:"previous,omitempty"`
	ChannelHealth        *ChannelHealthSummary `json:"channel_health,omitempty"`
	// TopChannelModelLatency ranks probe-measured average latency per
	// channel-model pair inside the range, slowest first, top 10.
	TopChannelModelLatency []ProbeLatencyView `json:"top_channel_model_latency,omitempty"`

	BalanceMicros int64 `json:"balance_micros,omitempty"`

	// Member daily and monthly quotas, filled for the organization member
	// view. The member view shows only the caller's own calls and counters,
	// never another member's.
	DailyQuotaMicros   *int64 `json:"daily_quota_micros"`
	DailyUsedMicros    int64  `json:"daily_used_micros"`
	MonthlyQuotaMicros *int64 `json:"monthly_quota_micros"`
	MonthlyUsedMicros  int64  `json:"monthly_used_micros"`

	MemberCount  int64 `json:"member_count,omitempty"`
	UnitCount    int64 `json:"unit_count,omitempty"`
	UserCount    int64 `json:"user_count,omitempty"`
	OrgCount     int64 `json:"org_count,omitempty"`
	ChannelCount int64 `json:"channel_count,omitempty"`
	ModelCount   int64 `json:"model_count,omitempty"`
}

// MemberUsageView is one member's activity over the selected period, together
// with the allowance state that is currently in force.
type MemberUsageView struct {
	UserID             int64  `json:"user_id"`
	Username           string `json:"username"`
	DisplayName        string `json:"display_name"`
	Role               string `json:"role"`
	UnitID             *int64 `json:"unit_id,omitempty"`
	UnitCode           string `json:"unit_code,omitempty"`
	UnitName           string `json:"unit_name,omitempty"`
	Calls              int64  `json:"calls"`
	Tokens             int64  `json:"tokens"`
	CostMicros         int64  `json:"cost_micros"`
	ChargedMicros      int64  `json:"charged_micros"`
	DailyQuotaMicros   *int64 `json:"daily_quota_micros"`
	DailyUsedMicros    int64  `json:"daily_used_micros"`
	MonthlyQuotaMicros *int64 `json:"monthly_quota_micros"`
	MonthlyUsedMicros  int64  `json:"monthly_used_micros"`
}

// OrgUsageOverviewView summarizes organization traffic by day and by member.
// Managers receive every active member; a member receives only their own row.
type OrgUsageOverviewView struct {
	Window           string            `json:"window"`
	PeriodStart      time.Time         `json:"period_start"`
	PeriodEnd        time.Time         `json:"period_end"`
	Calls            int64             `json:"calls"`
	PromptTokens     int64             `json:"prompt_tokens"`
	CompletionTokens int64             `json:"completion_tokens"`
	CostMicros       int64             `json:"cost_micros"`
	ChargedMicros    int64             `json:"charged_micros"`
	DistinctModels   int64             `json:"distinct_models"`
	Series           []UsagePoint      `json:"series"`
	Members          []MemberUsageView `json:"members"`
}

func (s *Service) usageWindow(raw string) (string, time.Time, int, error) {
	window := strings.TrimSpace(raw)
	if window == "" {
		window = defaultOverviewWindow
	}
	days := 0
	switch window {
	case "7d":
		days = 7
	case "30d":
		days = 30
	case "90d":
		days = 90
	default:
		return "", time.Time{}, 0, common.NewError(400, "invalid_window", "Overview window must be 7d, 30d or 90d")
	}
	now := time.Now().In(s.tz)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.tz).AddDate(0, 0, -(days - 1))
	return window, start, days, nil
}

// usageRange parses the optional from/to bounds of a log list. A date-only
// value is read in the display timezone: the start is that day's midnight and
// the end covers through the last moment of that day. A timestamp is used as
// an exclusive bound as written. Zero times mean unbounded.
func (s *Service) usageRange(from, to string) (time.Time, time.Time, error) {
	var start, end time.Time
	for _, bound := range []struct {
		raw    string
		target *time.Time
	}{
		{from, &start},
		{to, &end},
	} {
		raw := strings.TrimSpace(bound.raw)
		if raw == "" {
			continue
		}
		if value, err := time.ParseInLocation("2006-01-02", raw, s.tz); err == nil {
			if bound.target == &end {
				value = value.AddDate(0, 0, 1)
			}
			*bound.target = value
			continue
		}
		value, err := time.ParseInLocation("2006-01-02T15:04:05", raw, s.tz)
		if err != nil {
			value, err = time.ParseInLocation("2006-01-02T15:04", raw, s.tz)
		}
		if err != nil {
			value, err = time.Parse(time.RFC3339, raw)
		}
		if err != nil {
			return time.Time{}, time.Time{}, common.NewError(400, "invalid_range", "from/to must be a date (YYYY-MM-DD) or a timestamp")
		}
		*bound.target = value
	}
	if !start.IsZero() && !end.IsZero() && !end.After(start) {
		return time.Time{}, time.Time{}, common.NewError(400, "invalid_range", "to must be after from")
	}
	return start, end, nil
}

// PersonalUsage lists the caller's own pay-as-you-go calls. Organization calls
// are kept out of the personal view so the two dashboards stay isolated.
func (s *Service) PersonalUsage(actor *model.User, modelName, from, to string, page, pageSize int) ([]UsageView, int64, error) {
	if actor == nil {
		return nil, 0, common.ErrForbidden
	}
	if actor.IsStaff() {
		return nil, 0, common.ErrAdminPersonal
	}
	query := s.logQuery().Where("user_id = ? AND organization_id = 0", actor.ID)
	return s.usageList(query, modelName, from, to, page, pageSize)
}

// OrgUsage lists calls billed inside one organization. Managers see the whole
// organization; members see only their own calls.
func (s *Service) OrgUsage(userID, orgID int64, modelName, from, to string, page, pageSize int) ([]UsageView, int64, error) {
	org, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, 0, err
	}
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, 0, err
	}
	query := s.logQuery().Where("organization_id = ?", orgID)
	switch {
	case model.IsOrgManager(member.Role):
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	return s.usageList(query, modelName, from, to, page, pageSize)
}

// OrgMemberUsage lists the caller's own calls inside one organization. It is
// the member view: even an owner or admin sees only the calls they made here,
// which keeps the member and administrator views isolated.
func (s *Service) OrgMemberUsage(userID, orgID int64, modelName, from, to string, page, pageSize int) ([]UsageView, int64, error) {
	if _, _, err := s.orgs.Access(userID, orgID); err != nil {
		return nil, 0, err
	}
	query := s.logQuery().Where("organization_id = ? AND user_id = ?", orgID, userID)
	return s.usageList(query, modelName, from, to, page, pageSize)
}

// AdminUsage lists calls across the platform with optional owner filters.
func (s *Service) AdminUsage(actor *model.User, modelName string, orgID, userID int64, from, to string, page, pageSize int) ([]UsageView, int64, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	query := s.logQuery()
	if orgID > 0 {
		query = query.Where("organization_id = ?", orgID)
	}
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	return s.usageList(query, modelName, from, to, page, pageSize)
}

func (s *Service) usageList(query *gorm.DB, modelName, from, to string, page, pageSize int) ([]UsageView, int64, error) {
	start, end, err := s.usageRange(from, to)
	if err != nil {
		return nil, 0, err
	}
	if !start.IsZero() {
		query = query.Where("created_at >= ?", start)
	}
	if !end.IsZero() {
		query = query.Where("created_at < ?", end)
	}
	if term := strings.TrimSpace(modelName); term != "" {
		// Match the requested alias as well as the serving model, so a smart
		// route's calls stay findable by the name the caller sent. LOWER keeps
		// the search portable between PostgreSQL and ClickHouse.
		pattern := "%" + common.EscapeLike(strings.ToLower(term)) + "%"
		query = query.Where("(LOWER(model_name) LIKE ? OR LOWER(requested_model) LIKE ?)", pattern, pattern)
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
	views, err := s.usageViews(query.Offset((page-1)*pageSize), pageSize)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// PersonalOverview summarizes the caller's personal calls and wallet balance.
func (s *Service) PersonalOverview(actor *model.User, window string) (*OverviewView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	if actor.IsStaff() {
		return nil, common.ErrAdminPersonal
	}
	label, start, days, err := s.usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(
		s.logQuery().Where("user_id = ? AND organization_id = 0", actor.ID),
		mvScopePersonal(actor.ID), label, start, days,
	)
	if err != nil {
		return nil, err
	}
	var user model.User
	if err := s.db.Select("id", "balance_micros").First(&user, actor.ID).Error; err != nil {
		return nil, err
	}
	overview.BalanceMicros = user.BalanceMicros
	return overview, nil
}

// PersonalOverviewRange summarizes the caller's personal calls over an
// inclusive UTC range. An empty from/to pair means all time in scope.
func (s *Service) PersonalOverviewRange(actor *model.User, from, to, granularity string) (*OverviewView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	if actor.IsStaff() {
		return nil, common.ErrAdminPersonal
	}
	scope := s.logQuery().Where("user_id = ? AND organization_id = 0", actor.ID)
	overview, err := s.buildScopedOverviewRange(scope, mvScopePersonal(actor.ID), from, to, granularity)
	if err != nil {
		return nil, err
	}
	var user model.User
	if err := s.db.Select("id", "balance_micros").First(&user, actor.ID).Error; err != nil {
		return nil, err
	}
	overview.BalanceMicros = user.BalanceMicros
	return overview, nil
}

// buildScopedOverviewRange aggregates a scoped usage query over a custom range
// or, when both endpoints are empty, across every record visible in the scope.
// The mv scope mirrors the query's org/user filter for the materialized view;
// nil keeps the series on the log table.
func (s *Service) buildScopedOverviewRange(scope *gorm.DB, mv *mvScope, from, to, granularity string) (*OverviewView, error) {
	dateRange, err := s.parseOverviewRange(from, to)
	if err != nil {
		return nil, err
	}
	start := dateRange.start
	endExclusive := dateRange.endExclusive
	startLabel := dateRange.startLabel
	endLabel := dateRange.endLabel
	if dateRange.allTime {
		start, endExclusive, err = s.overviewAllTimeBounds(scope)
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
	query := scope.Where("created_at < ?", endExclusive)
	overview, err := s.buildOverviewSeries(query, mv, "custom", start, endExclusive, resolvedGranularity)
	if err != nil {
		return nil, err
	}
	overview.RangeStart = startLabel
	overview.RangeEnd = endLabel
	return overview, nil
}

// OrgOverview summarizes organization activity. Managers see every member's
// calls plus the organization wallet; members see only their own calls.
func (s *Service) OrgOverview(userID, orgID int64, window string) (*OverviewView, error) {
	org, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	label, start, days, err := s.usageWindow(window)
	if err != nil {
		return nil, err
	}
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	query := s.orgOverviewUsageQuery(orgID, userID, member, unitIDs, unitScoped)
	overview, err := s.buildOverview(query, mvScopeForOrg(orgID, member, userID, unitScoped), label, start, days)
	if err != nil {
		return nil, err
	}
	if err := s.fillOrgOverview(org, member, unitIDs, unitScoped, query, start, overview); err != nil {
		return nil, err
	}
	return overview, nil
}

// OrgOverviewRange summarizes organization activity over an inclusive UTC
// range. The range may be dates or datetimes; granularity is minute, hour,
// day, month or year, and defaults from the range length when empty or
// "auto".
func (s *Service) OrgOverviewRange(userID, orgID int64, from, to, granularity string) (*OverviewView, error) {
	org, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	scope := s.orgOverviewUsageQuery(orgID, userID, member, unitIDs, unitScoped)
	mv := mvScopeForOrg(orgID, member, userID, unitScoped)
	dateRange, err := s.parseOverviewRange(from, to)
	if err != nil {
		return nil, err
	}
	start := dateRange.start
	endExclusive := dateRange.endExclusive
	startLabel := dateRange.startLabel
	endLabel := dateRange.endLabel
	if dateRange.allTime {
		start, endExclusive, err = s.overviewAllTimeBounds(scope)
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
	query := scope.Where("created_at < ?", endExclusive)
	overview, err := s.buildOverviewSeries(query, mv, "custom", start, endExclusive, resolvedGranularity)
	if err != nil {
		return nil, err
	}
	if err := s.fillOrgOverview(org, member, unitIDs, unitScoped, query, start, overview); err != nil {
		return nil, err
	}
	overview.RangeStart = startLabel
	overview.RangeEnd = endLabel
	return overview, nil
}

func (s *Service) orgOverviewUsageQuery(orgID, userID int64, member *model.OrganizationMember, unitIDs []int64, unitScoped bool) *gorm.DB {
	query := s.logQuery().Where("organization_id = ?", orgID)
	switch {
	case model.IsOrgManager(member.Role):
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	return query
}

// fillOrgOverview adds member rankings, the wallet balance and the unfiltered
// global counts shared by the windowed and custom-range organization overviews.
func (s *Service) fillOrgOverview(
	org *model.Organization,
	member *model.OrganizationMember,
	unitIDs []int64,
	unitScoped bool,
	query *gorm.DB,
	start time.Time,
	overview *OverviewView,
) error {
	memberByCalls, err := topMembersBy(s, query, start, "calls DESC, user_id ASC")
	if err != nil {
		return err
	}
	memberByAmount, err := topMembersBy(s, query, start, "charged_micros DESC, user_id ASC")
	if err != nil {
		return err
	}
	memberByTokens, err := topMembersBy(s, query, start, "tokens DESC, user_id ASC")
	if err != nil {
		return err
	}
	overview.TopMembers = memberByCalls
	overview.TopMembersByCalls = memberByCalls
	overview.TopMembersByAmount = memberByAmount
	overview.TopMembersByTokens = memberByTokens
	if model.IsOrgManager(member.Role) {
		overview.BalanceMicros = org.BalanceMicros
	}
	memberCountQuery := s.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", org.ID, model.MemberStatusActive)
	unitCountQuery := s.db.Model(&model.OrganizationUnit{}).Where("organization_id = ?", org.ID)
	if unitScoped {
		memberCountQuery = memberCountQuery.Where("unit_id IN ?", unitIDs)
		unitCountQuery = unitCountQuery.Where("id IN ?", unitIDs)
	}
	if err := memberCountQuery.Count(&overview.MemberCount).Error; err != nil {
		return err
	}
	return unitCountQuery.Count(&overview.UnitCount).Error
}

// OrgMemberOverview summarizes the caller's own calls and assigned allowance
// inside one organization. Managers use the organization overview for the
// whole organization; this view is always limited to the caller.
func (s *Service) OrgMemberOverview(userID, orgID int64, window string) (*OverviewView, error) {
	_, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	label, start, days, err := s.usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(
		s.logQuery().Where("organization_id = ? AND user_id = ?", orgID, userID),
		mvScopeOrg(orgID, userID), label, start, days,
	)
	if err != nil {
		return nil, err
	}
	overview.DailyQuotaMicros = member.DailyQuotaMicros
	overview.DailyUsedMicros = member.EffectiveDailyUsed(time.Now())
	overview.MonthlyQuotaMicros = member.MonthlyQuotaMicros
	overview.MonthlyUsedMicros = member.EffectiveMonthlyUsed(time.Now())
	return overview, nil
}

// OrgMemberOverviewRange summarizes the caller's own calls inside one
// organization over an inclusive UTC range. An empty from/to pair means all
// time in scope.
func (s *Service) OrgMemberOverviewRange(userID, orgID int64, from, to, granularity string) (*OverviewView, error) {
	_, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	scope := s.logQuery().Where("organization_id = ? AND user_id = ?", orgID, userID)
	overview, err := s.buildScopedOverviewRange(scope, mvScopeOrg(orgID, userID), from, to, granularity)
	if err != nil {
		return nil, err
	}
	overview.DailyQuotaMicros = member.DailyQuotaMicros
	overview.DailyUsedMicros = member.EffectiveDailyUsed(time.Now())
	overview.MonthlyQuotaMicros = member.MonthlyQuotaMicros
	overview.MonthlyUsedMicros = member.EffectiveMonthlyUsed(time.Now())
	return overview, nil
}

// OrgUsageOverview summarizes the selected period by day and by member.
// Managers see every active member; a member sees only their own row. The
// per-member totals come from the call log, while the quota columns show the
// current day and month, which may be shorter than the selected window.
func (s *Service) OrgUsageOverview(userID, orgID int64, window string) (*OrgUsageOverviewView, error) {
	org, member, err := s.orgs.AccessMember(userID, orgID)
	if err != nil {
		return nil, err
	}
	label, start, days, err := s.usageWindow(window)
	if err != nil {
		return nil, err
	}
	canManage := model.IsOrgManager(member.Role)
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	query := s.logQuery().Where("organization_id = ?", orgID)
	switch {
	case canManage:
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	overview, err := s.buildOverview(query, mvScopeForOrg(orgID, member, userID, unitScoped), label, start, days)
	if err != nil {
		return nil, err
	}
	view := &OrgUsageOverviewView{
		Window:           label,
		PeriodStart:      start,
		PeriodEnd:        start.AddDate(0, 0, days-1),
		Calls:            overview.Calls,
		PromptTokens:     overview.PromptTokens,
		CompletionTokens: overview.CompletionTokens,
		CostMicros:       overview.CostMicros,
		ChargedMicros:    overview.ChargedMicros,
		DistinctModels:   overview.DistinctModels,
		Series:           overview.Series,
	}

	type usageRow struct {
		UserID        int64
		Calls         int64
		Tokens        int64
		CostMicros    int64
		ChargedMicros int64
	}
	var rows []usageRow
	usageQuery := s.logQuery().
		Select(`user_id, COUNT(*) AS calls,
			COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`).
		Where("organization_id = ? AND created_at >= ?", orgID, start)
	switch {
	case canManage:
	case unitScoped:
		usageQuery = usageQuery.Where("unit_id IN ?", unitIDs)
	default:
		usageQuery = usageQuery.Where("user_id = ?", userID)
	}
	if err := usageQuery.Group("user_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	byUser := make(map[int64]usageRow, len(rows))
	for _, row := range rows {
		byUser[row.UserID] = row
	}

	onlyUserID := int64(0)
	var unitFilter []int64
	switch {
	case canManage:
	case unitScoped:
		unitFilter = unitIDs
	default:
		onlyUserID = userID
	}
	members, err := s.memberQuotaViews(orgID, onlyUserID, unitFilter)
	if err != nil {
		return nil, err
	}
	view.Members = make([]MemberUsageView, 0, len(members))
	for _, item := range members {
		row := byUser[item.UserID]
		view.Members = append(view.Members, MemberUsageView{
			UserID:             item.UserID,
			Username:           item.Username,
			DisplayName:        item.DisplayName,
			Role:               item.Role,
			UnitID:             item.UnitID,
			UnitCode:           item.UnitCode,
			UnitName:           item.UnitName,
			Calls:              row.Calls,
			Tokens:             row.Tokens,
			CostMicros:         row.CostMicros,
			ChargedMicros:      row.ChargedMicros,
			DailyQuotaMicros:   item.DailyQuotaMicros,
			DailyUsedMicros:    item.DailyUsedMicros,
			MonthlyQuotaMicros: item.MonthlyQuotaMicros,
			MonthlyUsedMicros:  item.MonthlyUsedMicros,
		})
	}
	// The usage overview ranks members by amount actually charged. Ties fall
	// back to call count and then name so the order stays stable.
	sort.SliceStable(view.Members, func(i, j int) bool {
		left, right := view.Members[i], view.Members[j]
		if left.ChargedMicros != right.ChargedMicros {
			return left.ChargedMicros > right.ChargedMicros
		}
		if left.Calls != right.Calls {
			return left.Calls > right.Calls
		}
		return left.DisplayName < right.DisplayName
	})
	return view, nil
}

// AdminOverview summarizes the whole platform for the administrator dashboard.
func (s *Service) AdminOverview(actor *model.User, window string) (*OverviewView, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	label, start, days, err := s.usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(s.logQuery(), mvScopeAll(), label, start, days)
	if err != nil {
		return nil, err
	}
	if err := s.buildAdminBreakdown(s.logQuery(), mvScopeAll(), start, start.AddDate(0, 0, days), overview); err != nil {
		return nil, err
	}
	if err := s.fillPlatformCounts(overview); err != nil {
		return nil, err
	}
	return overview, nil
}

// fillPlatformCounts records the platform-wide inventory totals. They are not
// scoped to a time window.
func (s *Service) fillPlatformCounts(overview *OverviewView) error {
	counts := []struct {
		query *gorm.DB
		dest  *int64
	}{
		{s.db.Model(&model.User{}), &overview.UserCount},
		{s.db.Model(&model.Organization{}), &overview.OrgCount},
		{s.db.Model(&model.Channel{}).Where("scope = ?", model.ResourceScopePlatform), &overview.ChannelCount},
		{s.db.Model(&model.Model{}).Where("scope = ?", model.ResourceScopePlatform), &overview.ModelCount},
	}
	for _, count := range counts {
		if err := count.query.Count(count.dest).Error; err != nil {
			return err
		}
	}
	return nil
}

// buildOverview aggregates a usage query into daily points and top models.
// Days without calls are filled with zeroes so charts keep a stable x-axis.
func (s *Service) buildOverview(query *gorm.DB, mv *mvScope, window string, start time.Time, days int) (*OverviewView, error) {
	return s.buildOverviewSeries(query, mv, window, start, start.AddDate(0, 0, days), "day")
}

// buildOverviewSeries aggregates a usage query into one point per time bucket.
// Empty buckets are filled with zeroes so charts keep a stable x-axis.
//
// The series rows come from the usage_daily_stats materialized view whenever
// the caller's scope is expressible in it and the granularity is an hour or
// coarser; minute buckets and scoped-out callers (department scoping) query
// usage_logs live. The per-model, per-token and distinct-model breakdowns
// always stay on the log table: the view has no such dimensions.
func (s *Service) buildOverviewSeries(query *gorm.DB, mv *mvScope, window string, start, endExclusive time.Time, granularity string) (*OverviewView, error) {
	overview := &OverviewView{
		Window:      window,
		Granularity: granularity,
	}

	var bucketRows []overviewBucketRow
	if mv != nil && granularity != overviewGranularityMinute && s.isClickHouseLogs() {
		rows, err := s.mvSeriesRows(mv, start, endExclusive, granularity)
		if err != nil {
			return nil, err
		}
		bucketRows = rows
	} else {
		if err := query.Session(&gorm.Session{}).
			Select(fmt.Sprintf(`%s AS bucket,
				COUNT(*) AS calls,
				COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0) AS success_calls,
				COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
				COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
				COALESCE(SUM(cost_micros), 0) AS cost_micros,
				COALESCE(SUM(charged_micros), 0) AS charged_micros,
				COALESCE(AVG(latency_millis), 0) AS avg_latency_millis`, s.overviewBucketSQL(granularity, s.isClickHouseLogs()))).
			Where("created_at >= ?", start).
			Group("bucket").
			Order("bucket ASC").
			Scan(&bucketRows).Error; err != nil {
			return nil, err
		}
	}
	byBucket := make(map[string]UsagePoint, len(bucketRows))
	for _, row := range bucketRows {
		point := UsagePoint{
			Date:             row.Bucket,
			Calls:            row.Calls,
			PromptTokens:     row.PromptTokens,
			CompletionTokens: row.CompletionTokens,
			CostMicros:       row.CostMicros,
			ChargedMicros:    row.ChargedMicros,
			AvgLatencyMillis: row.AvgLatencyMillis,
		}
		byBucket[row.Bucket] = point
		overview.Calls += point.Calls
		overview.SuccessCalls += row.SuccessCalls
		overview.PromptTokens += point.PromptTokens
		overview.CompletionTokens += point.CompletionTokens
		overview.CostMicros += point.CostMicros
		overview.ChargedMicros += point.ChargedMicros
	}
	overview.Series = make([]UsagePoint, 0)
	for bucket := s.truncateOverviewTime(start, granularity); bucket.Before(endExclusive); bucket = nextOverviewBucket(bucket, granularity) {
		label := s.overviewBucketLabel(bucket, granularity)
		if point, ok := byBucket[label]; ok {
			overview.Series = append(overview.Series, point)
		} else {
			overview.Series = append(overview.Series, UsagePoint{Date: label})
		}
	}

	// Top models by calls and by spend. The materialized view serves both
	// when the scope is expressible in it; the log table stays the fallback.
	if mv != nil && s.isClickHouseLogs() {
		topModels, err := s.mvTopModels(mv, start, endExclusive, "calls DESC, model_id ASC", maxTopModels)
		if err != nil {
			return nil, err
		}
		overview.TopModels = topModels
		topModelsByAmount, err := s.mvTopModels(mv, start, endExclusive, "charged_micros DESC, model_id ASC", maxTopModels)
		if err != nil {
			return nil, err
		}
		overview.TopModelsByAmount = topModelsByAmount
	} else {
		var modelRows []struct {
			ModelName     string
			Calls         int64
			SuccessCalls  int64
			Tokens        int64
			CostMicros    int64
			ChargedMicros int64
		}
		if err := query.Session(&gorm.Session{}).
			Select(`model_name,
				COUNT(*) AS calls,
				COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0) AS success_calls,
				COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
				COALESCE(SUM(cost_micros), 0) AS cost_micros,
				COALESCE(SUM(charged_micros), 0) AS charged_micros`).
			Where("created_at >= ?", start).
			Group("model_name").
			Order("calls DESC").
			Limit(maxTopModels).
			Scan(&modelRows).Error; err != nil {
			return nil, err
		}
		overview.TopModels = make([]ModelUsageView, 0, len(modelRows))
		for _, row := range modelRows {
			overview.TopModels = append(overview.TopModels, ModelUsageView{
				ModelName:     row.ModelName,
				Calls:         row.Calls,
				SuccessCalls:  row.SuccessCalls,
				Tokens:        row.Tokens,
				CostMicros:    row.CostMicros,
				ChargedMicros: row.ChargedMicros,
			})
		}

		// Same model totals ranked by spend; the calls-ranked list above is
		// capped at ten and may miss models that cost more but were called
		// less.
		var modelSpendRows []struct {
			ModelName     string
			Calls         int64
			SuccessCalls  int64
			Tokens        int64
			CostMicros    int64
			ChargedMicros int64
		}
		if err := query.Session(&gorm.Session{}).
			Select(`model_name,
				COUNT(*) AS calls,
				COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0) AS success_calls,
				COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
				COALESCE(SUM(cost_micros), 0) AS cost_micros,
				COALESCE(SUM(charged_micros), 0) AS charged_micros`).
			Where("created_at >= ?", start).
			Group("model_name").
			Order("charged_micros DESC, model_name ASC").
			Limit(maxTopModels).
			Scan(&modelSpendRows).Error; err != nil {
			return nil, err
		}
		overview.TopModelsByAmount = make([]ModelUsageView, 0, len(modelSpendRows))
		for _, row := range modelSpendRows {
			overview.TopModelsByAmount = append(overview.TopModelsByAmount, ModelUsageView{
				ModelName:     row.ModelName,
				Calls:         row.Calls,
				SuccessCalls:  row.SuccessCalls,
				Tokens:        row.Tokens,
				CostMicros:    row.CostMicros,
				ChargedMicros: row.ChargedMicros,
			})
		}
	}

	// Top API keys by spend. The materialized view serves the ranking when
	// the scope is expressible in it; the log table stays the fallback (and
	// keeps the token-name snapshots for keys deleted after their calls).
	// Grouping by id and name together keeps unnamed or deleted tokens from
	// collapsing into a single row.
	if mv != nil && s.isClickHouseLogs() {
		topTokens, err := s.mvTopTokens(mv, start, endExclusive, maxTopModels)
		if err != nil {
			return nil, err
		}
		overview.TopTokens = topTokens
	} else {
		var tokenRows []struct {
			TokenID       int64
			TokenName     string
			Calls         int64
			SuccessCalls  int64
			Tokens        int64
			CostMicros    int64
			ChargedMicros int64
		}
		if err := query.Session(&gorm.Session{}).
			Select(`token_id,
				MAX(token_name) AS token_name,
				COUNT(*) AS calls,
				COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0) AS success_calls,
				COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
				COALESCE(SUM(cost_micros), 0) AS cost_micros,
				COALESCE(SUM(charged_micros), 0) AS charged_micros`).
			Where("created_at >= ?", start).
			Group("token_id").
			Order("charged_micros DESC").
			Limit(maxTopModels).
			Scan(&tokenRows).Error; err != nil {
			return nil, err
		}
		overview.TopTokens = make([]TokenUsageView, 0, len(tokenRows))
		for _, row := range tokenRows {
			overview.TopTokens = append(overview.TopTokens, TokenUsageView{
				TokenID:       row.TokenID,
				TokenName:     row.TokenName,
				Calls:         row.Calls,
				SuccessCalls:  row.SuccessCalls,
				Tokens:        row.Tokens,
				CostMicros:    row.CostMicros,
				ChargedMicros: row.ChargedMicros,
			})
		}
	}

	if s.isClickHouseLogs() {
		if err := query.Session(&gorm.Session{}).
			Where("created_at >= ?", start).
			Select("uniqExact(model_name)").
			Scan(&overview.DistinctModels).Error; err != nil {
			return nil, err
		}
	} else if err := query.Session(&gorm.Session{}).
		Where("created_at >= ?", start).
		Distinct("model_name").
		Count(&overview.DistinctModels).Error; err != nil {
		return nil, err
	}
	return overview, nil
}

// buildAdminBreakdown ranks the busiest channels, organizations and users for
// the administrator dashboard. Each ranking aggregates the same usage rows as
// the overview so totals stay consistent with the KPI tiles. The channel
// rankings read the materialized view when the mv scope is set and fall back
// to the log table otherwise.
func (s *Service) buildAdminBreakdown(query *gorm.DB, mv *mvScope, start, endExclusive time.Time, overview *OverviewView) error {
	if mv != nil && s.isClickHouseLogs() {
		topChannels, err := s.mvTopChannels(mv, start, endExclusive, "calls DESC, channel_id ASC", maxTopBreakdown)
		if err != nil {
			return err
		}
		overview.TopChannels = topChannels
		topChannelsByAmount, err := s.mvTopChannels(mv, start, endExclusive, "charged_micros DESC, channel_id ASC", maxTopBreakdown)
		if err != nil {
			return err
		}
		overview.TopChannelsByAmount = topChannelsByAmount
	} else {
		if err := s.realtimeTopChannels(query, start, overview); err != nil {
			return err
		}
	}
	orgByCalls, err := topOrganizationsBy(query, start, "calls DESC, organization_id ASC")
	if err != nil {
		return err
	}
	orgByAmount, err := topOrganizationsBy(query, start, "charged_micros DESC, organization_id ASC")
	if err != nil {
		return err
	}
	orgByTokens, err := topOrganizationsBy(query, start, "tokens DESC, organization_id ASC")
	if err != nil {
		return err
	}
	overview.TopOrganizations = orgByCalls
	overview.TopOrganizationsByCalls = orgByCalls
	overview.TopOrganizationsByAmount = orgByAmount
	overview.TopOrganizationsByTokens = orgByTokens

	userByCalls, err := topUsersBy(s, query, start, "calls DESC, user_id ASC")
	if err != nil {
		return err
	}
	userByAmount, err := topUsersBy(s, query, start, "charged_micros DESC, user_id ASC")
	if err != nil {
		return err
	}
	userByTokens, err := topUsersBy(s, query, start, "tokens DESC, user_id ASC")
	if err != nil {
		return err
	}
	overview.TopUsers = userByCalls
	overview.TopUsersByCalls = userByCalls
	overview.TopUsersByAmount = userByAmount
	overview.TopUsersByTokens = userByTokens
	return nil
}

// realtimeTopChannels fills the channel rankings from the log table: the
// fallback for deployments without the materialized view, and the source of
// the channel-name snapshots.
func (s *Service) realtimeTopChannels(query *gorm.DB, start time.Time, overview *OverviewView) error {
	var channelRows []struct {
		ChannelID       int64
		ChannelName     string
		ChannelProvider string
		Calls           int64
		SuccessCalls    int64
		Tokens          int64
		CostMicros      int64
		ChargedMicros   int64
	}
	successExpr := `COUNT(*) FILTER (WHERE status = 'success')`
	if s.isClickHouseLogs() {
		successExpr = `countIf(status = 'success')`
	}
	if err := query.Session(&gorm.Session{}).
		Select(fmt.Sprintf(`channel_id,
			MAX(channel_name) AS channel_name,
			MAX(channel_provider) AS channel_provider,
			COUNT(*) AS calls,
			%s AS success_calls,
			COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`, successExpr)).
		Where("created_at >= ? AND channel_id > 0", start).
		Group("channel_id").
		Order("calls DESC, channel_id ASC").
		Limit(maxTopBreakdown).
		Scan(&channelRows).Error; err != nil {
		return err
	}
	overview.TopChannels = make([]ChannelUsageView, 0, len(channelRows))
	for _, row := range channelRows {
		overview.TopChannels = append(overview.TopChannels, ChannelUsageView{
			ChannelID:       row.ChannelID,
			ChannelName:     row.ChannelName,
			ChannelProvider: row.ChannelProvider,
			Calls:           row.Calls,
			SuccessCalls:    row.SuccessCalls,
			Tokens:          row.Tokens,
			CostMicros:      row.CostMicros,
			ChargedMicros:   row.ChargedMicros,
		})
	}

	// The same channel totals ranked by spend; the calls-ranked list is capped
	// at ten and may miss channels that cost more but were called less.
	var channelSpendRows []struct {
		ChannelID       int64
		ChannelName     string
		ChannelProvider string
		Calls           int64
		Tokens          int64
		CostMicros      int64
		ChargedMicros   int64
	}
	if err := query.Session(&gorm.Session{}).
		Select(`channel_id,
			MAX(channel_name) AS channel_name,
			MAX(channel_provider) AS channel_provider,
			COUNT(*) AS calls,
			COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`).
		Where("created_at >= ? AND channel_id > 0", start).
		Group("channel_id").
		Order("charged_micros DESC, channel_id ASC").
		Limit(maxTopBreakdown).
		Scan(&channelSpendRows).Error; err != nil {
		return err
	}
	overview.TopChannelsByAmount = make([]ChannelUsageView, 0, len(channelSpendRows))
	for _, row := range channelSpendRows {
		overview.TopChannelsByAmount = append(overview.TopChannelsByAmount, ChannelUsageView{
			ChannelID:       row.ChannelID,
			ChannelName:     row.ChannelName,
			ChannelProvider: row.ChannelProvider,
			Calls:           row.Calls,
			Tokens:          row.Tokens,
			CostMicros:      row.CostMicros,
			ChargedMicros:   row.ChargedMicros,
		})
	}
	return nil
}

// topUsersBy ranks personal-space users by one metric, grouping by user_id and
// counting only organization_id = 0. The order clause is always one of the
// fixed clauses in buildAdminBreakdown, never user input.
func topUsersBy(s *Service, query *gorm.DB, start time.Time, order string) ([]UserUsageView, error) {
	return topUsersByScope(s, query, start, "organization_id = 0 AND user_id > 0", order)
}

// topMembersBy ranks organization members inside the already-scoped usage
// query by one metric. The order clause is always a fixed internal value.
func topMembersBy(s *Service, query *gorm.DB, start time.Time, order string) ([]UserUsageView, error) {
	return topUsersByScope(s, query, start, "user_id > 0", order)
}

func topUsersByScope(s *Service, query *gorm.DB, start time.Time, scope, order string) ([]UserUsageView, error) {
	var rows []struct {
		UserID        int64
		Username      string
		DisplayName   string
		Calls         int64
		SuccessCalls  int64
		Tokens        int64
		CostMicros    int64
		ChargedMicros int64
	}
	if err := query.Session(&gorm.Session{}).
		Select(`user_id,
			MAX(caller_username) AS username,
			MAX(caller_user_display) AS display_name,
			COUNT(*) AS calls,
			COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0) AS success_calls,
			COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`).
		Where("created_at >= ? AND "+scope, start).
		Group("user_id").
		Order(order).
		Limit(maxTopBreakdown).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	missing := make([]int64, 0)
	for _, row := range rows {
		if row.Username == "" || row.DisplayName == "" {
			missing = append(missing, row.UserID)
		}
	}
	if len(missing) > 0 {
		var users []struct {
			ID          int64
			Username    string
			DisplayName string
		}
		if err := s.db.Model(&model.User{}).
			Select("id, username, display_name").
			Where("id IN ?", missing).
			Scan(&users).Error; err != nil {
			return nil, err
		}
		names := make(map[int64]struct {
			username    string
			displayName string
		}, len(users))
		for _, user := range users {
			names[user.ID] = struct {
				username    string
				displayName string
			}{user.Username, user.DisplayName}
		}
		for index := range rows {
			name, ok := names[rows[index].UserID]
			if !ok {
				continue
			}
			if rows[index].Username == "" {
				rows[index].Username = name.username
			}
			if rows[index].DisplayName == "" {
				rows[index].DisplayName = name.displayName
			}
		}
	}
	views := make([]UserUsageView, 0, len(rows))
	for _, row := range rows {
		views = append(views, UserUsageView{
			UserID:        row.UserID,
			Username:      row.Username,
			DisplayName:   row.DisplayName,
			Calls:         row.Calls,
			SuccessCalls:  row.SuccessCalls,
			Tokens:        row.Tokens,
			CostMicros:    row.CostMicros,
			ChargedMicros: row.ChargedMicros,
		})
	}
	return views, nil
}

// topOrganizationsBy ranks organization usage for one metric. The order clause
// is always one of the fixed clauses in buildAdminBreakdown, never user input.
func topOrganizationsBy(query *gorm.DB, start time.Time, order string) ([]OrganizationUsageView, error) {
	var rows []struct {
		OrganizationID   int64
		OrganizationName string
		Calls            int64
		Tokens           int64
		CostMicros       int64
		ChargedMicros    int64
	}
	if err := query.Session(&gorm.Session{}).
		Select(`organization_id,
			MAX(organization_name) AS organization_name,
			COUNT(*) AS calls,
			COALESCE(SUM(prompt_tokens + completion_tokens), 0) AS tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`).
		Where("created_at >= ? AND organization_id > 0", start).
		Group("organization_id").
		Order(order).
		Limit(maxTopBreakdown).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]OrganizationUsageView, 0, len(rows))
	for _, row := range rows {
		views = append(views, OrganizationUsageView{
			OrganizationID:   row.OrganizationID,
			OrganizationName: row.OrganizationName,
			Calls:            row.Calls,
			Tokens:           row.Tokens,
			CostMicros:       row.CostMicros,
			ChargedMicros:    row.ChargedMicros,
		})
	}
	return views, nil
}
