package service

import (
	"errors"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

// Service publishes platform notices. Operations staff create and
// maintain them; every signed-in user sees the published ones.
type AnnouncementService struct {
	db    *gorm.DB
	audit *common.AuditService
}

func NewAnnouncementService(db *gorm.DB, audit *common.AuditService) *AnnouncementService {
	return &AnnouncementService{db: db, audit: audit}
}

type AnnouncementInput struct {
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Level       string     `json:"level"`
	DismissRule string     `json:"dismiss_rule"`
	Status      string     `json:"status"`
	Pinned      bool       `json:"pinned"`
	PublishAt   *time.Time `json:"publish_at"`
}

// AnnouncementHistory is one page of the announcement history shown in the
// system announcement center, newest first.
type AnnouncementHistory struct {
	Items   []model.Announcement `json:"items"`
	HasMore bool                 `json:"has_more"`
}

const (
	maxAnnouncementTitle = 120
	maxAnnouncementBody  = 4000
	announcementPageSize = 50
	announcementFeedSize = 20
)

func normalizeAnnouncementInput(input AnnouncementInput) (AnnouncementInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	input.Level = strings.ToLower(strings.TrimSpace(input.Level))
	input.DismissRule = strings.ToLower(strings.TrimSpace(input.DismissRule))
	input.Status = strings.ToLower(strings.TrimSpace(input.Status))
	if input.Title == "" || len([]rune(input.Title)) > maxAnnouncementTitle {
		return input, common.NewFieldError(400, "invalid_title", "Title must be between 1 and 120 characters", map[string]string{"title": "Enter a title of at most 120 characters"})
	}
	if input.Body == "" || len([]rune(input.Body)) > maxAnnouncementBody {
		return input, common.NewFieldError(400, "invalid_body", "Message must be between 1 and 4000 characters", map[string]string{"body": "Enter a message of at most 4000 characters"})
	}
	if input.Level == "" {
		input.Level = model.AnnouncementLevelInfo
	}
	switch input.Level {
	case model.AnnouncementLevelInfo, model.AnnouncementLevelWarning, model.AnnouncementLevelCritical:
	default:
		return input, common.NewFieldError(400, "invalid_level", "Choose info, warning or critical", map[string]string{"level": "Choose a supported level"})
	}
	if input.DismissRule == "" {
		input.DismissRule = model.AnnouncementDismissNever
	}
	switch input.DismissRule {
	case model.AnnouncementDismissNever, model.AnnouncementDismissDaily:
	default:
		return input, common.NewFieldError(400, "invalid_dismiss_rule", "Choose never or daily", map[string]string{"dismiss_rule": "Choose a supported dismiss rule"})
	}
	// An empty status is allowed on edit so the current state is preserved.
	switch input.Status {
	case "", model.AnnouncementStatusPending, model.AnnouncementStatusPublished, model.AnnouncementStatusHidden:
	default:
		return input, common.NewFieldError(400, "invalid_status", "Choose pending, published or hidden", map[string]string{"status": "Choose a supported status"})
	}
	input.PublishAt = utcOrNil(input.PublishAt)
	return input, nil
}

func utcOrNil(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	utc := value.UTC()
	return &utc
}

// ListActive returns the notices shown to signed-in users: published notices
// plus pending notices whose scheduled publish time has arrived. Hidden notices
// are excluded.
func (s *AnnouncementService) ListActive() ([]model.Announcement, error) {
	now := time.Now()
	var items []model.Announcement
	err := s.db.Where("status NOT IN (?, ?, ?) OR (status = ? AND published_at IS NOT NULL AND published_at <= ?)",
		model.AnnouncementStatusPending, model.AnnouncementStatusHidden, "disabled", model.AnnouncementStatusPending, now).
		Order("published_at DESC NULLS LAST, id DESC").
		Limit(announcementPageSize).Find(&items).Error
	return items, err
}

// ListHistory pages through the published notices for the read-only system
// announcement center. A pending notice whose scheduled publish time has
// arrived counts as published; pending and hidden notices are excluded, so the
// center only ever shows notices users may act on.
func (s *AnnouncementService) ListHistory(page, pageSize int) (*AnnouncementHistory, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = announcementFeedSize
	}
	if pageSize > announcementPageSize {
		pageSize = announcementPageSize
	}
	now := time.Now()
	var items []model.Announcement
	err := s.db.Where("status = ? OR (status = ? AND published_at IS NOT NULL AND published_at <= ?)",
		model.AnnouncementStatusPublished, model.AnnouncementStatusPending, now).
		Order("published_at DESC NULLS LAST, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize + 1).
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	hasMore := len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	if items == nil {
		items = []model.Announcement{}
	}
	return &AnnouncementHistory{Items: items, HasMore: hasMore}, nil
}

// ListAll returns every notice for operations staff.
func (s *AnnouncementService) ListAll(actor *model.User) ([]model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	var items []model.Announcement
	err := s.db.Order("created_at DESC, id DESC").
		Limit(announcementPageSize).Find(&items).Error
	return items, err
}

func (s *AnnouncementService) Create(actor *model.User, input AnnouncementInput, meta common.RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	normalized, err := normalizeAnnouncementInput(input)
	if err != nil {
		return nil, err
	}
	item := &model.Announcement{
		Title: normalized.Title, Body: normalized.Body, Level: normalized.Level,
		DismissRule: normalized.DismissRule, Status: normalized.Status,
		Pinned: normalized.Pinned, PublishedAt: normalized.PublishAt,
		CreatedBy: actor.ID,
	}
	// New notices stay pending until an operator publishes them or their
	// scheduled publish time arrives.
	if item.Status == "" {
		item.Status = model.AnnouncementStatusPending
	}
	if item.Status == model.AnnouncementStatusPublished && item.PublishedAt == nil {
		publishedAt := time.Now()
		item.PublishedAt = &publishedAt
	}
	if err := s.db.Create(item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "announcement.create", "announcement", common.Itoa(item.ID), map[string]any{
		"title": item.Title, "status": item.Status,
	}, meta)
	return item, nil
}

func (s *AnnouncementService) Update(actor *model.User, id int64, input AnnouncementInput, meta common.RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	normalized, err := normalizeAnnouncementInput(input)
	if err != nil {
		return nil, err
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	item.Title = normalized.Title
	item.Body = normalized.Body
	item.Level = normalized.Level
	item.DismissRule = normalized.DismissRule
	if normalized.Status != "" {
		item.Status = normalized.Status
	}
	item.Pinned = normalized.Pinned
	item.PublishedAt = normalized.PublishAt
	if item.Status == model.AnnouncementStatusPublished && item.PublishedAt == nil {
		publishedAt := time.Now()
		item.PublishedAt = &publishedAt
	}
	if err := s.db.Save(&item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "announcement.update", "announcement", common.Itoa(item.ID), map[string]any{
		"title": item.Title, "status": item.Status,
	}, meta)
	return &item, nil
}

// SetStatus publishes, withdraws or hides a notice. Withdrawing returns it to
// pending and drops its publish time so it does not immediately re-publish;
// hiding keeps the notice out of the user-facing lists until an operator
// publishes it again.
func (s *AnnouncementService) SetStatus(actor *model.User, id int64, status string, meta common.RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case model.AnnouncementStatusPending, model.AnnouncementStatusPublished, model.AnnouncementStatusHidden:
	default:
		return nil, common.NewFieldError(400, "invalid_status", "Choose pending, published or hidden", map[string]string{"status": "Choose a supported status"})
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	now := time.Now()
	switch status {
	case model.AnnouncementStatusPending:
		item.PublishedAt = nil
	case model.AnnouncementStatusPublished:
		if item.PublishedAt == nil || item.PublishedAt.After(now) {
			item.PublishedAt = &now
		}
	}
	item.Status = status
	if err := s.db.Save(&item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "announcement.status", "announcement", common.Itoa(item.ID), map[string]any{
		"title": item.Title, "status": item.Status,
	}, meta)
	return &item, nil
}

// SetPinned pins or unpins a notice. Only published notices scroll in the
// ticker, so the flag can be set ahead of publishing and takes effect once the
// notice goes live.
func (s *AnnouncementService) SetPinned(actor *model.User, id int64, pinned bool, meta common.RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if err := s.db.Model(&item).Update("pinned", pinned).Error; err != nil {
		return nil, err
	}
	item.Pinned = pinned
	s.audit.Record(actor, nil, "announcement.pin", "announcement", common.Itoa(item.ID), map[string]any{
		"title": item.Title, "pinned": pinned,
	}, meta)
	return &item, nil
}

func (s *AnnouncementService) Delete(actor *model.User, id int64, meta common.RequestMeta) error {
	if actor == nil || !actor.IsStaff() {
		return common.ErrForbidden
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	if err := s.db.Delete(&item).Error; err != nil {
		return err
	}
	s.audit.Record(actor, nil, "announcement.delete", "announcement", common.Itoa(id), map[string]any{
		"title": item.Title,
	}, meta)
	return nil
}
