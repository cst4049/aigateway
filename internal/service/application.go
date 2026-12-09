package service

import (
	"errors"
	"strings"
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrApplicationPending = NewError(409, "application_pending", "You already have a pending organization application")
	ErrApplicationClosed  = NewError(409, "application_closed", "This application has already been reviewed")
)

type ApplicationService struct {
	db       *gorm.DB
	audit    *AuditService
	settings *SettingsService
}

func NewApplicationService(db *gorm.DB, audit *AuditService, settings *SettingsService) *ApplicationService {
	return &ApplicationService{db: db, audit: audit, settings: settings}
}

func (s *ApplicationService) Create(user *model.User, proposedName, description string, meta RequestMeta) (*ApplicationView, error) {
	if user == nil {
		return nil, ErrForbidden
	}
	if user.IsStaff() {
		return nil, ErrAdminPersonal
	}
	proposedName = NormalizeOrgName(proposedName)
	if err := ValidateOrgName(proposedName); err != nil {
		return nil, err
	}
	description = strings.TrimSpace(description)
	if err := ValidateDescription(description, 500); err != nil {
		return nil, err
	}
	key := OrgNameKey(proposedName)
	application := model.OrganizationApplication{
		ApplicantUserID: user.ID,
		ProposedName:    proposedName,
		ProposedNameKey: key,
		Description:     description,
		Status:          model.ApplicationStatusPending,
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var pending int64
		if err := tx.Model(&model.OrganizationApplication{}).
			Where("applicant_user_id = ? AND status = ?", user.ID, model.ApplicationStatusPending).
			Count(&pending).Error; err != nil {
			return err
		}
		if pending > 0 {
			return ErrApplicationPending
		}
		var existing int64
		if err := tx.Model(&model.Organization{}).Where("name_key = ?", key).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return NewFieldError(409, "org_name_taken", "An organization with this name already exists", map[string]string{"proposed_name": "This name is already taken"})
		}
		return tx.Create(&application).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(user, nil, "application.create", "application", itoa(application.ID), map[string]any{"name": proposedName}, meta)
	return toApplicationView(application, user.DisplayName), nil
}

func (s *ApplicationService) ListMine(userID int64) ([]ApplicationView, error) {
	var applications []model.OrganizationApplication
	if err := s.db.Where("applicant_user_id = ?", userID).Order("created_at DESC").Limit(50).Find(&applications).Error; err != nil {
		return nil, err
	}
	views := make([]ApplicationView, 0, len(applications))
	for _, application := range applications {
		views = append(views, *toApplicationView(application, ""))
	}
	return views, nil
}

func (s *ApplicationService) Cancel(user *model.User, applicationID int64, meta RequestMeta) error {
	result := s.db.Model(&model.OrganizationApplication{}).
		Where("id = ? AND applicant_user_id = ? AND status = ?", applicationID, user.ID, model.ApplicationStatusPending).
		Update("status", model.ApplicationStatusCanceled)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	s.audit.Record(user, nil, "application.cancel", "application", itoa(applicationID), nil, meta)
	return nil
}

func (s *ApplicationService) ListForReview(actor *model.User, status string, page, pageSize int) ([]ApplicationView, int64, error) {
	if !actor.IsStaff() {
		return nil, 0, ErrForbidden
	}
	base := func() *gorm.DB {
		query := s.db.Table("organization_applications AS a")
		if status != "" && status != "all" {
			query = query.Where("a.status = ?", status)
		}
		return query
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	type row struct {
		ID              int64
		ApplicantUserID int64
		ApplicantName   string
		ProposedName    string
		Description     string
		Status          string
		ReviewerID      *int64
		ReviewNote      string
		OrganizationID  *int64
		CreatedAt       time.Time
		ReviewedAt      *time.Time
	}
	var rows []row
	err := base().
		Select("a.*, u.display_name AS applicant_name").
		Joins("LEFT JOIN users AS u ON u.id = a.applicant_user_id").
		Order("a.created_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	views := make([]ApplicationView, 0, len(rows))
	for _, item := range rows {
		views = append(views, ApplicationView{
			ID:              item.ID,
			ApplicantUserID: item.ApplicantUserID,
			ApplicantName:   item.ApplicantName,
			ProposedName:    item.ProposedName,
			Description:     item.Description,
			Status:          item.Status,
			ReviewerID:      item.ReviewerID,
			ReviewNote:      item.ReviewNote,
			OrganizationID:  item.OrganizationID,
			CreatedAt:       item.CreatedAt,
			ReviewedAt:      item.ReviewedAt,
		})
	}
	return views, total, nil
}

func (s *ApplicationService) Review(actor *model.User, applicationID int64, approve bool, note string, meta RequestMeta) (*ApplicationView, error) {
	if !actor.IsStaff() {
		return nil, ErrForbidden
	}
	note = strings.TrimSpace(note)
	if err := ValidateDescription(note, 500); err != nil {
		return nil, err
	}
	var result model.OrganizationApplication
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&result, applicationID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if result.Status != model.ApplicationStatusPending {
			return ErrApplicationClosed
		}
		now := time.Now()
		reviewerID := actor.ID
		if !approve {
			return tx.Model(&result).Updates(map[string]any{
				"status":      model.ApplicationStatusRejected,
				"reviewer_id": reviewerID,
				"review_note": note,
				"reviewed_at": now,
			}).Error
		}
		var applicant model.User
		if err := tx.First(&applicant, result.ApplicantUserID).Error; err != nil {
			return NewError(400, "applicant_missing", "The applicant account no longer exists")
		}
		if applicant.Status != model.UserStatusActive {
			return NewError(400, "applicant_disabled", "The applicant account is disabled")
		}
		if applicant.IsStaff() {
			return ErrAdminPersonal
		}
		var duplicates int64
		if err := tx.Model(&model.Organization{}).Where("name_key = ?", result.ProposedNameKey).Count(&duplicates).Error; err != nil {
			return err
		}
		if duplicates > 0 {
			return NewError(409, "org_name_taken", "An organization with this name already exists")
		}
		if err := lockUser(tx, applicant.ID); err != nil {
			return err
		}
		count, err := ActiveOrgCount(tx, applicant.ID)
		if err != nil {
			return err
		}
		if count >= s.settings.MaxOrgs() {
			return NewError(400, "applicant_max_orgs", "The applicant has reached the maximum number of organizations")
		}
		org := model.Organization{
			Name:        result.ProposedName,
			NameKey:     result.ProposedNameKey,
			Description: result.Description,
			Status:      model.OrgStatusActive,
			OwnerUserID: applicant.ID,
			CreatedBy:   actor.ID,
		}
		if err := tx.Create(&org).Error; err != nil {
			return err
		}
		member := model.OrganizationMember{
			OrganizationID: org.ID,
			UserID:         applicant.ID,
			Role:           model.OrgRoleOwner,
			Status:         model.MemberStatusActive,
			JoinedAt:       now,
		}
		if err := tx.Create(&member).Error; err != nil {
			return err
		}
		if err := tx.Model(&result).Updates(map[string]any{
			"status":          model.ApplicationStatusApproved,
			"reviewer_id":     reviewerID,
			"review_note":     note,
			"organization_id": org.ID,
			"reviewed_at":     now,
		}).Error; err != nil {
			return err
		}
		result.OrganizationID = &org.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	result.ReviewNote = note
	result.ReviewerID = &actor.ID
	now := time.Now()
	result.ReviewedAt = &now
	s.audit.Record(actor, result.OrganizationID, "application.review", "application", itoa(applicationID), map[string]any{"approved": approve}, meta)
	return toApplicationView(result, ""), nil
}

func toApplicationView(application model.OrganizationApplication, applicantName string) *ApplicationView {
	return &ApplicationView{
		ID:              application.ID,
		ApplicantUserID: application.ApplicantUserID,
		ApplicantName:   applicantName,
		ProposedName:    application.ProposedName,
		Description:     application.Description,
		Status:          application.Status,
		ReviewerID:      application.ReviewerID,
		ReviewNote:      application.ReviewNote,
		OrganizationID:  application.OrganizationID,
		CreatedAt:       application.CreatedAt,
		ReviewedAt:      application.ReviewedAt,
	}
}
