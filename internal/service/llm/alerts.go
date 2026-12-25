package llm

import (
	"errors"
	"log"
	"math"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Service stores balance thresholds and the notifications they produce.
// Rules are evaluated after a charge or a balance change and are re-armed once
// the watched value recovers above the threshold.
type AlertService struct {
	db *gorm.DB
}

func NewAlertService(db *gorm.DB) *AlertService {
	return &AlertService{db: db}
}

type AlertRuleInput struct {
	Scope           string `json:"scope"`
	OrganizationID  int64  `json:"organization_id"`
	Metric          string `json:"metric"`
	ThresholdMicros int64  `json:"threshold_micros"`
	// Enabled is optional on create (defaults to true) and keeps the current
	// value when omitted on update.
	Enabled *bool `json:"enabled"`
}

type AlertRuleUpdate struct {
	ThresholdMicros int64 `json:"threshold_micros"`
	Enabled         *bool `json:"enabled"`
}

type AlertRuleView struct {
	ID               int64     `json:"id"`
	Scope            string    `json:"scope"`
	OwnerID          int64     `json:"owner_id"`
	OrganizationID   int64     `json:"organization_id"`
	OrganizationName string    `json:"organization_name,omitempty"`
	Metric           string    `json:"metric"`
	ThresholdMicros  int64     `json:"threshold_micros"`
	Enabled          bool      `json:"enabled"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type AlertView struct {
	ID               int64     `json:"id"`
	RuleID           int64     `json:"rule_id"`
	Metric           string    `json:"metric"`
	OrganizationID   int64     `json:"organization_id"`
	OrganizationName string    `json:"organization_name,omitempty"`
	ThresholdMicros  int64     `json:"threshold_micros"`
	ValueMicros      int64     `json:"value_micros"`
	Read             bool      `json:"read"`
	CreatedAt        time.Time `json:"created_at"`
}

// ListRules returns the personal rules of the caller plus the organization
// balance rules of every organization the caller can manage.
func (s *AlertService) ListRules(actor *model.User) ([]AlertRuleView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	managedOrgIDs, err := s.managedOrgIDs(actor.ID)
	if err != nil {
		return nil, err
	}
	query := s.db.Where("scope = ? AND owner_id = ?", model.AlertScopeUser, actor.ID)
	if len(managedOrgIDs) > 0 {
		query = query.Or("scope = ? AND owner_id IN ?", model.AlertScopeOrg, managedOrgIDs)
	}
	var rules []model.AlertRule
	if err := query.Order("scope ASC, organization_id ASC, metric ASC").Find(&rules).Error; err != nil {
		return nil, err
	}
	return s.ruleViews(rules)
}

// SaveRule creates or updates the single rule identified by its owner and
// metric, then evaluates it immediately so a threshold above the current
// balance produces an alert right away.
func (s *AlertService) SaveRule(actor *model.User, input AlertRuleInput) (*AlertRuleView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	scope, ownerID, orgID, err := s.ruleTarget(actor, input.Metric, input.OrganizationID)
	if err != nil {
		return nil, err
	}
	if err := validateAlertThreshold(input.ThresholdMicros); err != nil {
		return nil, err
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	var rule model.AlertRule
	err = s.db.Where("scope = ? AND owner_id = ? AND organization_id = ? AND metric = ?",
		scope, ownerID, orgID, input.Metric).First(&rule).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		rule = model.AlertRule{
			Scope: scope, OwnerID: ownerID, OrganizationID: orgID, Metric: input.Metric,
			ThresholdMicros: input.ThresholdMicros, Enabled: enabled, Armed: true,
			CreatedBy: actor.ID,
		}
		if err := s.db.Create(&rule).Error; err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		thresholdChanged := rule.ThresholdMicros != input.ThresholdMicros
		rule.ThresholdMicros = input.ThresholdMicros
		rule.Enabled = enabled
		if thresholdChanged || !rule.Enabled {
			rule.Armed = true
		}
		if err := s.db.Save(&rule).Error; err != nil {
			return nil, err
		}
	}
	if rule.Enabled {
		s.evaluateRule(rule.ID)
	}
	return s.ruleView(rule)
}

func (s *AlertService) UpdateRule(actor *model.User, ruleID int64, input AlertRuleUpdate) (*AlertRuleView, error) {
	if actor == nil {
		return nil, common.ErrForbidden
	}
	var rule model.AlertRule
	if err := s.db.First(&rule, ruleID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if err := s.authorizeRule(actor, &rule); err != nil {
		return nil, err
	}
	if err := validateAlertThreshold(input.ThresholdMicros); err != nil {
		return nil, err
	}
	thresholdChanged := rule.ThresholdMicros != input.ThresholdMicros
	rule.ThresholdMicros = input.ThresholdMicros
	if input.Enabled != nil {
		rule.Enabled = *input.Enabled
	}
	if thresholdChanged || !rule.Enabled {
		rule.Armed = true
	}
	if err := s.db.Save(&rule).Error; err != nil {
		return nil, err
	}
	if rule.Enabled {
		s.evaluateRule(rule.ID)
	}
	return s.ruleView(rule)
}

func (s *AlertService) DeleteRule(actor *model.User, ruleID int64) error {
	if actor == nil {
		return common.ErrForbidden
	}
	var rule model.AlertRule
	if err := s.db.First(&rule, ruleID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	if err := s.authorizeRule(actor, &rule); err != nil {
		return err
	}
	return s.db.Delete(&rule).Error
}

// ListAlerts returns the notifications delivered to one user, newest first.
func (s *AlertService) ListAlerts(userID int64, page, pageSize int) ([]AlertView, int64, error) {
	if userID <= 0 {
		return nil, 0, common.ErrForbidden
	}
	query := s.db.Model(&model.Alert{}).Where("user_id = ?", userID)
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
	var alerts []model.Alert
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&alerts).Error; err != nil {
		return nil, 0, err
	}
	views := make([]AlertView, 0, len(alerts))
	for _, alert := range alerts {
		views = append(views, AlertView{
			ID: alert.ID, RuleID: alert.RuleID, Metric: alert.Metric,
			OrganizationID: alert.OrganizationID, OrganizationName: alert.OrganizationName,
			ThresholdMicros: alert.ThresholdMicros, ValueMicros: alert.ValueMicros,
			Read: alert.ReadAt != nil, CreatedAt: alert.CreatedAt,
		})
	}
	return views, total, nil
}

func (s *AlertService) UnreadCount(userID int64) (int64, error) {
	if userID <= 0 {
		return 0, common.ErrForbidden
	}
	var count int64
	err := s.db.Model(&model.Alert{}).Where("user_id = ? AND read_at IS NULL", userID).Count(&count).Error
	return count, err
}

// MarkAllRead clears the unread badge by stamping every pending alert.
func (s *AlertService) MarkAllRead(userID int64) (int64, error) {
	if userID <= 0 {
		return 0, common.ErrForbidden
	}
	result := s.db.Model(&model.Alert{}).
		Where("user_id = ? AND read_at IS NULL", userID).
		Update("read_at", time.Now())
	return result.RowsAffected, result.Error
}

// MarkRead stamps one notification as read for its recipient.
func (s *AlertService) MarkRead(userID, alertID int64) error {
	if userID <= 0 {
		return common.ErrForbidden
	}
	var alert model.Alert
	err := s.db.Select("id", "user_id", "read_at").Where("id = ? AND user_id = ?", alertID, userID).First(&alert).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return common.ErrNotFound
	}
	if err != nil {
		return err
	}
	if alert.ReadAt != nil {
		return nil
	}
	return s.db.Model(&model.Alert{}).Where("id = ? AND user_id = ?", alertID, userID).Update("read_at", time.Now()).Error
}

// DeleteAlert removes one notification for its recipient only. System
// announcements are stored separately and cannot be removed here.
func (s *AlertService) DeleteAlert(userID, alertID int64) error {
	if userID <= 0 {
		return common.ErrForbidden
	}
	result := s.db.Where("id = ? AND user_id = ?", alertID, userID).Delete(&model.Alert{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return common.ErrNotFound
	}
	return nil
}

// EvaluateUser re-checks every enabled personal rule of one user.
func (s *AlertService) EvaluateUser(userID int64) {
	if userID <= 0 {
		return
	}
	var rules []model.AlertRule
	if err := s.db.Where("scope = ? AND owner_id = ? AND enabled = ?", model.AlertScopeUser, userID, true).
		Find(&rules).Error; err != nil {
		log.Printf("load alert rules for user %d: %v", userID, err)
		return
	}
	for _, rule := range rules {
		s.evaluateRule(rule.ID)
	}
}

// EvaluateOrg re-checks every enabled balance rule of one organization.
func (s *AlertService) EvaluateOrg(orgID int64) {
	if orgID <= 0 {
		return
	}
	var rules []model.AlertRule
	if err := s.db.Where("scope = ? AND owner_id = ? AND enabled = ?", model.AlertScopeOrg, orgID, true).
		Find(&rules).Error; err != nil {
		log.Printf("load alert rules for organization %d: %v", orgID, err)
		return
	}
	for _, rule := range rules {
		s.evaluateRule(rule.ID)
	}
}

// evaluateRule locks the rule, compares the watched value with the threshold,
// and creates one alert per recipient on the armed falling edge.
func (s *AlertService) evaluateRule(ruleID int64) {
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var rule model.AlertRule
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rule, ruleID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if !rule.Enabled {
			return nil
		}
		value, applicable, orgName, err := s.currentValue(tx, &rule)
		if err != nil || !applicable {
			return err
		}
		if value >= rule.ThresholdMicros {
			if rule.Armed {
				return nil
			}
			return tx.Model(&model.AlertRule{}).Where("id = ?", rule.ID).Update("armed", true).Error
		}
		if !rule.Armed {
			return nil
		}
		recipients, err := s.recipients(tx, &rule)
		if err != nil || len(recipients) == 0 {
			return err
		}
		now := time.Now()
		for _, userID := range recipients {
			alert := model.Alert{
				UserID: userID, RuleID: rule.ID, Metric: rule.Metric,
				OrganizationID: rule.OrganizationID, OrganizationName: orgName,
				ThresholdMicros: rule.ThresholdMicros, ValueMicros: value, CreatedAt: now,
			}
			if err := tx.Create(&alert).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.AlertRule{}).Where("id = ?", rule.ID).Update("armed", false).Error
	})
	if err != nil {
		log.Printf("evaluate alert rule %d: %v", ruleID, err)
	}
}

// currentValue resolves the value a rule watches. The second result is false
// when the metric does not apply, such as a member allowance that was cleared.
func (s *AlertService) currentValue(tx *gorm.DB, rule *model.AlertRule) (int64, bool, string, error) {
	switch rule.Metric {
	case model.AlertMetricBalance:
		var user model.User
		if err := tx.Select("id", "balance_micros").First(&user, rule.OwnerID).Error; err != nil {
			return 0, false, "", err
		}
		return user.BalanceMicros, true, "", nil
	case model.AlertMetricMemberQuota:
		var member model.OrganizationMember
		err := tx.Where("organization_id = ? AND user_id = ? AND status = ?",
			rule.OrganizationID, rule.OwnerID, model.MemberStatusActive).First(&member).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, false, "", nil
		}
		if err != nil {
			return 0, false, "", err
		}
		if !member.HasAllowance() {
			return 0, false, "", nil
		}
		orgName, err := s.organizationName(tx, rule.OrganizationID)
		if err != nil {
			return 0, false, "", err
		}
		// The watched value is the smaller of the remainings, so an alert
		// fires when either the daily or the monthly quota runs low. A nil
		// quota is unlimited and reads as MaxInt64.
		now := time.Now()
		value := int64(math.MaxInt64)
		value = min(value, member.DailyRemainingMicros(now))
		value = min(value, member.MonthlyRemainingMicros(now))
		return value, true, orgName, nil
	case model.AlertMetricOrgBalance:
		var org model.Organization
		if err := tx.Select("id", "name", "balance_micros").First(&org, rule.OrganizationID).Error; err != nil {
			return 0, false, "", err
		}
		return org.BalanceMicros, true, org.Name, nil
	default:
		return 0, false, "", nil
	}
}

func (s *AlertService) recipients(tx *gorm.DB, rule *model.AlertRule) ([]int64, error) {
	if rule.Scope == model.AlertScopeUser {
		return []int64{rule.OwnerID}, nil
	}
	var ids []int64
	err := tx.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ? AND role IN ?",
			rule.OrganizationID, model.MemberStatusActive, []string{model.OrgRoleOwner, model.OrgRoleAdmin}).
		Pluck("user_id", &ids).Error
	return ids, err
}

// ruleTarget maps a metric to its scope and owner after checking that the
// caller may configure that rule.
func (s *AlertService) ruleTarget(actor *model.User, rawMetric string, orgID int64) (string, int64, int64, error) {
	metric := strings.ToLower(strings.TrimSpace(rawMetric))
	switch metric {
	case model.AlertMetricBalance:
		if actor.IsStaff() {
			return "", 0, 0, common.ErrAdminPersonal
		}
		return model.AlertScopeUser, actor.ID, 0, nil
	case model.AlertMetricMemberQuota:
		if actor.IsStaff() {
			return "", 0, 0, common.ErrAdminPersonal
		}
		if orgID <= 0 {
			return "", 0, 0, common.NewFieldError(400, "invalid_organization", "Choose an organization", map[string]string{"organization_id": "Choose an organization"})
		}
		if _, err := s.memberRole(actor.ID, orgID); err != nil {
			return "", 0, 0, err
		}
		return model.AlertScopeUser, actor.ID, orgID, nil
	case model.AlertMetricOrgBalance:
		if orgID <= 0 {
			return "", 0, 0, common.NewFieldError(400, "invalid_organization", "Choose an organization", map[string]string{"organization_id": "Choose an organization"})
		}
		role, err := s.memberRole(actor.ID, orgID)
		if err != nil {
			return "", 0, 0, err
		}
		if model.OrgRoleRank(role) < model.OrgRoleRank(model.OrgRoleAdmin) {
			return "", 0, 0, common.ErrForbidden
		}
		return model.AlertScopeOrg, orgID, orgID, nil
	default:
		return "", 0, 0, common.NewFieldError(400, "invalid_metric", "Choose a supported alert type", map[string]string{"metric": "Choose a supported alert type"})
	}
}

func (s *AlertService) authorizeRule(actor *model.User, rule *model.AlertRule) error {
	if rule.Scope == model.AlertScopeUser {
		if actor.IsStaff() || rule.OwnerID != actor.ID {
			return common.ErrForbidden
		}
		return nil
	}
	role, err := s.memberRole(actor.ID, rule.OrganizationID)
	if err != nil {
		return err
	}
	if model.OrgRoleRank(role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	return nil
}

func (s *AlertService) memberRole(userID, orgID int64) (string, error) {
	var member model.OrganizationMember
	err := s.db.Select("role").Where("organization_id = ? AND user_id = ? AND status = ?",
		orgID, userID, model.MemberStatusActive).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", common.ErrForbidden
	}
	if err != nil {
		return "", err
	}
	return member.Role, nil
}

func (s *AlertService) managedOrgIDs(userID int64) ([]int64, error) {
	var ids []int64
	err := s.db.Model(&model.OrganizationMember{}).
		Where("user_id = ? AND status = ? AND role IN ?",
			userID, model.MemberStatusActive, []string{model.OrgRoleOwner, model.OrgRoleAdmin}).
		Pluck("organization_id", &ids).Error
	return ids, err
}

func validateAlertThreshold(value int64) error {
	if value <= 0 || value > common.MaxWalletAmountMicros {
		return common.NewFieldError(400, "invalid_threshold", "Enter an amount greater than zero", map[string]string{"threshold": "Enter an amount greater than zero"})
	}
	return nil
}

func (s *AlertService) organizationName(tx *gorm.DB, orgID int64) (string, error) {
	if orgID <= 0 {
		return "", nil
	}
	var org model.Organization
	if err := tx.Select("id", "name").First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return org.Name, nil
}

func (s *AlertService) ruleViews(rules []model.AlertRule) ([]AlertRuleView, error) {
	orgIDs := make([]int64, 0, len(rules))
	seen := make(map[int64]struct{}, len(rules))
	for _, rule := range rules {
		if rule.OrganizationID <= 0 {
			continue
		}
		if _, ok := seen[rule.OrganizationID]; ok {
			continue
		}
		seen[rule.OrganizationID] = struct{}{}
		orgIDs = append(orgIDs, rule.OrganizationID)
	}
	names := map[int64]string{}
	if len(orgIDs) > 0 {
		var orgs []model.Organization
		if err := s.db.Select("id", "name").Where("id IN ?", orgIDs).Find(&orgs).Error; err != nil {
			return nil, err
		}
		for _, org := range orgs {
			names[org.ID] = org.Name
		}
	}
	views := make([]AlertRuleView, 0, len(rules))
	for _, rule := range rules {
		views = append(views, AlertRuleView{
			ID: rule.ID, Scope: rule.Scope, OwnerID: rule.OwnerID,
			OrganizationID: rule.OrganizationID, OrganizationName: names[rule.OrganizationID],
			Metric: rule.Metric, ThresholdMicros: rule.ThresholdMicros, Enabled: rule.Enabled,
			CreatedAt: rule.CreatedAt, UpdatedAt: rule.UpdatedAt,
		})
	}
	return views, nil
}

func (s *AlertService) ruleView(rule model.AlertRule) (*AlertRuleView, error) {
	views, err := s.ruleViews([]model.AlertRule{rule})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}
