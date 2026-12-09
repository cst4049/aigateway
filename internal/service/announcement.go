package service

import (
	"errors"
	"strings"
	"time"

	"org-portal/internal/model"

	"gorm.io/gorm"
)

// AnnouncementService publishes platform notices. Operations staff create and
// maintain them; every signed-in user sees the active ones.
type AnnouncementService struct {
	db    *gorm.DB
	audit *AuditService
}

func NewAnnouncementService(db *gorm.DB, audit *AuditService) *AnnouncementService {
	return &AnnouncementService{db: db, audit: audit}
}

type AnnouncementInput struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Level  string `json:"level"`
	Status string `json:"status"`
	Pinned bool   `json:"pinned"`
}

const (
	maxAnnouncementTitle = 120
	maxAnnouncementBody  = 2000
	announcementPageSize = 50
)

func normalizeAnnouncementInput(input AnnouncementInput) (AnnouncementInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	input.Level = strings.ToLower(strings.TrimSpace(input.Level))
	input.Status = strings.ToLower(strings.TrimSpace(input.Status))
	if input.Title == "" || len([]rune(input.Title)) > maxAnnouncementTitle {
		return input, NewFieldError(400, "invalid_title", "Title must be between 1 and 120 characters", map[string]string{"title": "Enter a title of at most 120 characters"})
	}
	if input.Body == "" || len([]rune(input.Body)) > maxAnnouncementBody {
		return input, NewFieldError(400, "invalid_body", "Message must be between 1 and 2000 characters", map[string]string{"body": "Enter a message of at most 2000 characters"})
	}
	if input.Level == "" {
		input.Level = model.AnnouncementLevelInfo
	}
	switch input.Level {
	case model.AnnouncementLevelInfo, model.AnnouncementLevelWarning, model.AnnouncementLevelCritical:
	default:
		return input, NewFieldError(400, "invalid_level", "Choose info, warning or critical", map[string]string{"level": "Choose a supported level"})
	}
	if input.Status == "" {
		input.Status = model.AnnouncementStatusActive
	}
	switch input.Status {
	case model.AnnouncementStatusActive, model.AnnouncementStatusDisabled:
	default:
		return input, NewFieldError(400, "invalid_status", "Choose active or disabled", map[string]string{"status": "Choose a supported status"})
	}
	return input, nil
}

// ListActive returns the notices shown to signed-in users.
func (s *AnnouncementService) ListActive() ([]model.Announcement, error) {
	var items []model.Announcement
	err := s.db.Where("status = ?", model.AnnouncementStatusActive).
		Order("pinned DESC, published_at DESC, id DESC").
		Limit(announcementPageSize).Find(&items).Error
	return items, err
}

// ListAll returns every notice for operations staff.
func (s *AnnouncementService) ListAll(actor *model.User) ([]model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	var items []model.Announcement
	err := s.db.Order("pinned DESC, created_at DESC, id DESC").
		Limit(announcementPageSize).Find(&items).Error
	return items, err
}

func (s *AnnouncementService) Create(actor *model.User, input AnnouncementInput, meta RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	normalized, err := normalizeAnnouncementInput(input)
	if err != nil {
		return nil, err
	}
	item := &model.Announcement{
		Title: normalized.Title, Body: normalized.Body, Level: normalized.Level,
		Status: normalized.Status, Pinned: normalized.Pinned, CreatedBy: actor.ID,
	}
	if item.Status == model.AnnouncementStatusActive {
		item.PublishedAt = time.Now()
	}
	if err := s.db.Create(item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "announcement.create", "announcement", itoa(item.ID), map[string]any{
		"title": item.Title, "status": item.Status, "pinned": item.Pinned,
	}, meta)
	return item, nil
}

func (s *AnnouncementService) Update(actor *model.User, id int64, input AnnouncementInput, meta RequestMeta) (*model.Announcement, error) {
	if actor == nil || !actor.IsStaff() {
		return nil, ErrForbidden
	}
	normalized, err := normalizeAnnouncementInput(input)
	if err != nil {
		return nil, err
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	item.Title = normalized.Title
	item.Body = normalized.Body
	item.Level = normalized.Level
	item.Status = normalized.Status
	item.Pinned = normalized.Pinned
	if item.Status == model.AnnouncementStatusActive && item.PublishedAt.IsZero() {
		item.PublishedAt = time.Now()
	}
	if err := s.db.Save(&item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "announcement.update", "announcement", itoa(item.ID), map[string]any{
		"title": item.Title, "status": item.Status, "pinned": item.Pinned,
	}, meta)
	return &item, nil
}

func (s *AnnouncementService) Delete(actor *model.User, id int64, meta RequestMeta) error {
	if actor == nil || !actor.IsStaff() {
		return ErrForbidden
	}
	var item model.Announcement
	if err := s.db.First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.db.Delete(&item).Error; err != nil {
		return err
	}
	s.audit.Record(actor, nil, "announcement.delete", "announcement", itoa(id), map[string]any{
		"title": item.Title,
	}, meta)
	return nil
}
