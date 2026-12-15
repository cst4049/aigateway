package llm

import (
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
	maxTopModels          = 5
)

// UsagePoint is one day of call activity in an overview chart.
type UsagePoint struct {
	Date             string `json:"date"`
	Calls            int64  `json:"calls"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CostMicros       int64  `json:"cost_micros"`
	ChargedMicros    int64  `json:"charged_micros"`
}

// ModelUsageView is one row of the most-used-models table.
type ModelUsageView struct {
	ModelName     string `json:"model_name"`
	Calls         int64  `json:"calls"`
	Tokens        int64  `json:"tokens"`
	CostMicros    int64  `json:"cost_micros"`
	ChargedMicros int64  `json:"charged_micros"`
}

// OverviewView summarizes calls and spend for a dashboard window. Count fields
// are only populated for the scope that owns them.
type OverviewView struct {
	Window           string           `json:"window"`
	Calls            int64            `json:"calls"`
	PromptTokens     int64            `json:"prompt_tokens"`
	CompletionTokens int64            `json:"completion_tokens"`
	CostMicros       int64            `json:"cost_micros"`
	ChargedMicros    int64            `json:"charged_micros"`
	DistinctModels   int64            `json:"distinct_models"`
	Series           []UsagePoint     `json:"series"`
	TopModels        []ModelUsageView `json:"top_models"`

	BalanceMicros int64 `json:"balance_micros,omitempty"`

	// Member allowance, filled for the organization member view. The member
	// view shows only the caller's own calls and allocation, never another
	// member's.
	QuotaMicros     int64 `json:"quota_micros"`
	UsedMicros      int64 `json:"used_micros"`
	RemainingMicros int64 `json:"remaining_micros"`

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
	UserID          int64  `json:"user_id"`
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	Role            string `json:"role"`
	UnitID          *int64 `json:"unit_id,omitempty"`
	UnitCode        string `json:"unit_code,omitempty"`
	UnitName        string `json:"unit_name,omitempty"`
	Calls           int64  `json:"calls"`
	Tokens          int64  `json:"tokens"`
	CostMicros      int64  `json:"cost_micros"`
	ChargedMicros   int64  `json:"charged_micros"`
	QuotaMicros     int64  `json:"quota_micros"`
	UsedMicros      int64  `json:"used_micros"`
	RemainingMicros int64  `json:"remaining_micros"`
}

// OrgUsageOverviewView summarizes organization traffic by day and by member.
// Managers receive every active member; a member receives only their own row.
type OrgUsageOverviewView struct {
	Window            string            `json:"window"`
	PeriodStart       time.Time         `json:"period_start"`
	PeriodEnd         time.Time         `json:"period_end"`
	Calls             int64             `json:"calls"`
	PromptTokens      int64             `json:"prompt_tokens"`
	CompletionTokens  int64             `json:"completion_tokens"`
	CostMicros        int64             `json:"cost_micros"`
	ChargedMicros     int64             `json:"charged_micros"`
	DistinctModels    int64             `json:"distinct_models"`
	Series            []UsagePoint      `json:"series"`
	Members           []MemberUsageView `json:"members"`
	QuotaResetMonthly bool              `json:"quota_reset_monthly"`
	CycleStart        *time.Time        `json:"cycle_start,omitempty"`
	CycleEnd          *time.Time        `json:"cycle_end,omitempty"`
}

func usageWindow(raw string) (string, time.Time, int, error) {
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
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))
	return window, start, days, nil
}

// PersonalUsage lists the caller's own pay-as-you-go calls. Organization calls
// are kept out of the personal view so the two dashboards stay isolated.
func (s *Service) PersonalUsage(actor *model.User, modelName string, page, pageSize int) ([]UsageView, int64, error) {
	if actor == nil {
		return nil, 0, common.ErrForbidden
	}
	if actor.IsStaff() {
		return nil, 0, common.ErrAdminPersonal
	}
	query := s.db.Model(&model.UsageLog{}).Where("user_id = ? AND organization_id = 0", actor.ID)
	return s.usageList(query, modelName, page, pageSize, false)
}

// OrgUsage lists calls billed inside one organization. Managers see the whole
// organization; members see only their own calls.
func (s *Service) OrgUsage(userID, orgID int64, modelName string, page, pageSize int) ([]UsageView, int64, error) {
	org, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, 0, err
	}
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, 0, err
	}
	query := s.db.Model(&model.UsageLog{}).Where("organization_id = ?", orgID)
	switch {
	case model.IsOrgManager(member.Role):
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	return s.usageList(query, modelName, page, pageSize, false)
}

// OrgMemberUsage lists the caller's own calls inside one organization. It is
// the member view: even an owner or admin sees only the calls they made here,
// which keeps the member and administrator views isolated.
func (s *Service) OrgMemberUsage(userID, orgID int64, modelName string, page, pageSize int) ([]UsageView, int64, error) {
	if _, _, err := s.orgs.Access(userID, orgID); err != nil {
		return nil, 0, err
	}
	query := s.db.Model(&model.UsageLog{}).Where("organization_id = ? AND user_id = ?", orgID, userID)
	return s.usageList(query, modelName, page, pageSize, false)
}

// AdminUsage lists calls across the platform with optional owner filters.
func (s *Service) AdminUsage(actor *model.User, modelName string, orgID, userID int64, page, pageSize int) ([]UsageView, int64, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	query := s.db.Model(&model.UsageLog{})
	if orgID > 0 {
		query = query.Where("organization_id = ?", orgID)
	}
	if userID > 0 {
		query = query.Where("user_id = ?", userID)
	}
	return s.usageList(query, modelName, page, pageSize, true)
}

func (s *Service) usageList(query *gorm.DB, modelName string, page, pageSize int, withPayload bool) ([]UsageView, int64, error) {
	if term := strings.TrimSpace(modelName); term != "" {
		// Match the requested alias as well as the serving model, so a smart
		// route's calls stay findable by the name the caller sent.
		pattern := "%" + common.EscapeLike(term) + "%"
		query = query.Where("(model_name ILIKE ? OR requested_model ILIKE ?)", pattern, pattern)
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
	views, err := s.usageViews(query.Offset((page-1)*pageSize), pageSize, withPayload)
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
	label, start, days, err := usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(s.db.Model(&model.UsageLog{}).Where("user_id = ? AND organization_id = 0", actor.ID), label, start, days)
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

// OrgOverview summarizes organization activity. Managers see every member's
// calls plus the organization wallet; members see only their own calls.
func (s *Service) OrgOverview(userID, orgID int64, window string) (*OverviewView, error) {
	org, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	label, start, days, err := usageWindow(window)
	if err != nil {
		return nil, err
	}
	canManage := model.IsOrgManager(member.Role)
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	query := s.db.Model(&model.UsageLog{}).Where("organization_id = ?", orgID)
	switch {
	case canManage:
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	overview, err := s.buildOverview(query, label, start, days)
	if err != nil {
		return nil, err
	}
	if canManage {
		overview.BalanceMicros = org.BalanceMicros
	}
	memberCountQuery := s.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", orgID, model.MemberStatusActive)
	unitCountQuery := s.db.Model(&model.OrganizationUnit{}).Where("organization_id = ?", orgID)
	if unitScoped {
		memberCountQuery = memberCountQuery.Where("unit_id IN ?", unitIDs)
		unitCountQuery = unitCountQuery.Where("id IN ?", unitIDs)
	}
	if err := memberCountQuery.Count(&overview.MemberCount).Error; err != nil {
		return nil, err
	}
	if err := unitCountQuery.Count(&overview.UnitCount).Error; err != nil {
		return nil, err
	}
	return overview, nil
}

// OrgMemberOverview summarizes the caller's own calls and assigned allowance
// inside one organization. Managers use the organization overview for the
// whole organization; this view is always limited to the caller.
func (s *Service) OrgMemberOverview(userID, orgID int64, window string) (*OverviewView, error) {
	_, member, err := s.orgs.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	label, start, days, err := usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(
		s.db.Model(&model.UsageLog{}).Where("organization_id = ? AND user_id = ?", orgID, userID),
		label, start, days,
	)
	if err != nil {
		return nil, err
	}
	overview.QuotaMicros = member.QuotaMicros
	overview.UsedMicros = member.UsedMicros
	overview.RemainingMicros = member.RemainingMicros()
	return overview, nil
}

// OrgUsageOverview summarizes the selected period by day and by member.
// Managers see every active member; a member sees only their own row. The
// per-member totals come from the call log, while the allowance columns show
// the current reset cycle, which may be shorter than the selected window.
func (s *Service) OrgUsageOverview(userID, orgID int64, window string) (*OrgUsageOverviewView, error) {
	org, member, err := s.orgs.AccessMember(userID, orgID)
	if err != nil {
		return nil, err
	}
	if common.QuotaResetDue(org) {
		if err := common.ResetMemberUsageIfDue(s.db, orgID); err != nil {
			return nil, err
		}
		org, member, err = s.orgs.AccessMember(userID, orgID)
		if err != nil {
			return nil, err
		}
	}
	label, start, days, err := usageWindow(window)
	if err != nil {
		return nil, err
	}
	canManage := model.IsOrgManager(member.Role)
	unitIDs, _, unitScoped, err := orgpkg.UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	query := s.db.Model(&model.UsageLog{}).Where("organization_id = ?", orgID)
	switch {
	case canManage:
	case unitScoped:
		query = query.Where("unit_id IN ?", unitIDs)
	default:
		query = query.Where("user_id = ?", userID)
	}
	overview, err := s.buildOverview(query, label, start, days)
	if err != nil {
		return nil, err
	}
	view := &OrgUsageOverviewView{
		Window:            label,
		PeriodStart:       start,
		PeriodEnd:         start.AddDate(0, 0, days-1),
		Calls:             overview.Calls,
		PromptTokens:      overview.PromptTokens,
		CompletionTokens:  overview.CompletionTokens,
		CostMicros:        overview.CostMicros,
		ChargedMicros:     overview.ChargedMicros,
		DistinctModels:    overview.DistinctModels,
		Series:            overview.Series,
		QuotaResetMonthly: org.QuotaResetMonthly,
	}
	view.CycleStart, view.CycleEnd = quotaUsagePeriod(org)

	type usageRow struct {
		UserID        int64
		Calls         int64
		Tokens        int64
		CostMicros    int64
		ChargedMicros int64
	}
	var rows []usageRow
	usageQuery := s.db.Model(&model.UsageLog{}).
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
			UserID:          item.UserID,
			Username:        item.Username,
			DisplayName:     item.DisplayName,
			Role:            item.Role,
			UnitID:          item.UnitID,
			UnitCode:        item.UnitCode,
			UnitName:        item.UnitName,
			Calls:           row.Calls,
			Tokens:          row.Tokens,
			CostMicros:      row.CostMicros,
			ChargedMicros:   row.ChargedMicros,
			QuotaMicros:     item.QuotaMicros,
			UsedMicros:      item.UsedMicros,
			RemainingMicros: item.RemainingMicros,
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
	label, start, days, err := usageWindow(window)
	if err != nil {
		return nil, err
	}
	overview, err := s.buildOverview(s.db.Model(&model.UsageLog{}), label, start, days)
	if err != nil {
		return nil, err
	}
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
			return nil, err
		}
	}
	return overview, nil
}

// buildOverview aggregates a usage query into daily points and top models.
// Days without calls are filled with zeroes so charts keep a stable x-axis.
func (s *Service) buildOverview(query *gorm.DB, window string, start time.Time, days int) (*OverviewView, error) {
	overview := &OverviewView{
		Window: window,
		Series: make([]UsagePoint, 0, days),
	}

	var dayRows []struct {
		Day              string
		Calls            int64
		PromptTokens     int64
		CompletionTokens int64
		CostMicros       int64
		ChargedMicros    int64
	}
	if err := query.Session(&gorm.Session{}).
		Select(`TO_CHAR(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
			COUNT(*) AS calls,
			COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
			COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
			COALESCE(SUM(cost_micros), 0) AS cost_micros,
			COALESCE(SUM(charged_micros), 0) AS charged_micros`).
		Where("created_at >= ?", start).
		Group("day").
		Order("day ASC").
		Scan(&dayRows).Error; err != nil {
		return nil, err
	}
	byDay := make(map[string]UsagePoint, len(dayRows))
	for _, row := range dayRows {
		point := UsagePoint{
			Date:             row.Day,
			Calls:            row.Calls,
			PromptTokens:     row.PromptTokens,
			CompletionTokens: row.CompletionTokens,
			CostMicros:       row.CostMicros,
			ChargedMicros:    row.ChargedMicros,
		}
		byDay[row.Day] = point
		overview.Calls += point.Calls
		overview.PromptTokens += point.PromptTokens
		overview.CompletionTokens += point.CompletionTokens
		overview.CostMicros += point.CostMicros
		overview.ChargedMicros += point.ChargedMicros
	}
	for index := 0; index < days; index++ {
		day := start.AddDate(0, 0, index).Format("2006-01-02")
		if point, ok := byDay[day]; ok {
			overview.Series = append(overview.Series, point)
		} else {
			overview.Series = append(overview.Series, UsagePoint{Date: day})
		}
	}

	var modelRows []struct {
		ModelName     string
		Calls         int64
		Tokens        int64
		CostMicros    int64
		ChargedMicros int64
	}
	if err := query.Session(&gorm.Session{}).
		Select(`model_name,
			COUNT(*) AS calls,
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
			Tokens:        row.Tokens,
			CostMicros:    row.CostMicros,
			ChargedMicros: row.ChargedMicros,
		})
	}

	if err := query.Session(&gorm.Session{}).
		Where("created_at >= ?", start).
		Distinct("model_name").
		Count(&overview.DistinctModels).Error; err != nil {
		return nil, err
	}
	return overview, nil
}
