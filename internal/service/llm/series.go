package llm

import (
	"errors"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

const (
	maxSeriesDescriptionLen = 200
	maxSeriesSortOrder      = 10000
)

// SeriesView is a model display group such as "DeepSeek" or "GLM".
type SeriesView struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	ModelCount  int64  `json:"model_count"`
}

type SeriesInput struct {
	Name        string
	Description string
	SortOrder   int
}

// ListModelSeries returns all display series with their model counts.
func (s *Service) ListModelSeries(actor *model.User) ([]SeriesView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	var series []model.ModelSeries
	if err := s.db.Model(&model.ModelSeries{}).Order("sort_order ASC, id ASC").Find(&series).Error; err != nil {
		return nil, err
	}
	counts := map[int64]int64{}
	rows := []struct {
		SeriesID int64
		Total    int64
	}{}
	if err := s.db.Model(&model.Model{}).
		Select("series_id, COUNT(*) AS total").
		Where("series_id <> 0").
		Group("series_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.SeriesID] = row.Total
	}
	views := make([]SeriesView, 0, len(series))
	for _, item := range series {
		views = append(views, seriesView(&item, counts[item.ID]))
	}
	return views, nil
}

// ListPublicModelSeries returns the display series for the anonymous model
// plaza. Counts include only active platform models served by active channels.
func (s *Service) ListPublicModelSeries() ([]SeriesView, error) {
	var series []model.ModelSeries
	if err := s.db.Model(&model.ModelSeries{}).Order("sort_order ASC, id ASC").Find(&series).Error; err != nil {
		return nil, err
	}
	counts := map[int64]int64{}
	rows := []struct {
		SeriesID int64
		Total    int64
	}{}
	if err := s.db.Model(&model.Model{}).
		Select("series_id, COUNT(*) AS total").
		Where("scope = ? AND status = ?", model.ResourceScopePlatform, model.ResourceStatusActive).
		Where(`EXISTS (
			SELECT 1 FROM channel_models cm
			JOIN channels c ON c.id = cm.channel_id
			WHERE cm.model_id = models.id AND cm.status = ? AND c.status = ?
		)`, model.ResourceStatusActive, model.ResourceStatusActive).
		Where("series_id <> 0").
		Group("series_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.SeriesID] = row.Total
	}
	views := make([]SeriesView, 0, len(series))
	for _, item := range series {
		views = append(views, seriesView(&item, counts[item.ID]))
	}
	return views, nil
}

func (s *Service) CreateModelSeries(actor *model.User, input SeriesInput, meta common.RequestMeta) (*SeriesView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	input, err := normalizeSeriesInput(input)
	if err != nil {
		return nil, err
	}
	if err := s.ensureSeriesNameFree(input.Name, 0); err != nil {
		return nil, err
	}
	item := model.ModelSeries{
		Name:        input.Name,
		NameKey:     strings.ToLower(input.Name),
		Description: input.Description,
		SortOrder:   input.SortOrder,
	}
	if err := s.db.Create(&item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "model_series.create", "model_series", common.Itoa(item.ID), map[string]any{
		"name": item.Name,
	}, meta)
	view := seriesView(&item, 0)
	return &view, nil
}

func (s *Service) UpdateModelSeries(actor *model.User, seriesID int64, input SeriesInput, meta common.RequestMeta) (*SeriesView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	input, err := normalizeSeriesInput(input)
	if err != nil {
		return nil, err
	}
	var updated model.ModelSeries
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var item model.ModelSeries
		if err := tx.Where("id = ?", seriesID).First(&item).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if err := s.ensureSeriesNameFree(input.Name, item.ID); err != nil {
			return err
		}
		if err := tx.Model(&item).Updates(map[string]any{
			"name":        input.Name,
			"name_key":    strings.ToLower(input.Name),
			"description": input.Description,
			"sort_order":  input.SortOrder,
		}).Error; err != nil {
			return err
		}
		item.Name = input.Name
		item.Description = input.Description
		item.SortOrder = input.SortOrder
		updated = item
		s.audit.Record(actor, nil, "model_series.update", "model_series", common.Itoa(item.ID), map[string]any{
			"name": item.Name,
		}, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	var modelCount int64
	if err := s.db.Model(&model.Model{}).Where("series_id = ?", updated.ID).Count(&modelCount).Error; err != nil {
		return nil, err
	}
	view := seriesView(&updated, modelCount)
	return &view, nil
}

func (s *Service) DeleteModelSeries(actor *model.User, seriesID int64, meta common.RequestMeta) error {
	if _, _, err := adminScope(actor); err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var item model.ModelSeries
		if err := tx.Where("id = ?", seriesID).First(&item).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		// Models outlive their grouping; clear the reference instead of
		// deleting catalog entries.
		if err := tx.Model(&model.Model{}).Where("series_id = ?", item.ID).Update("series_id", 0).Error; err != nil {
			return err
		}
		if err := tx.Delete(&item).Error; err != nil {
			return err
		}
		s.audit.Record(actor, nil, "model_series.delete", "model_series", common.Itoa(item.ID), map[string]any{
			"name": item.Name,
		}, meta)
		return nil
	})
}

func (s *Service) ensureSeriesNameFree(name string, excludeID int64) error {
	var count int64
	query := s.db.Model(&model.ModelSeries{}).Where("name_key = ?", strings.ToLower(name))
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return common.NewFieldError(409, "series_name_taken", "A model series with this name already exists", map[string]string{"name": "This name is already in use"})
	}
	return nil
}

func normalizeSeriesInput(input SeriesInput) (SeriesInput, error) {
	input.Name = normalizeName(input.Name, 64)
	if length := len([]rune(input.Name)); length < 1 || length > 64 {
		return input, common.NewFieldError(400, "invalid_series_name", "Series name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	input.Description = strings.TrimSpace(input.Description)
	if len([]rune(input.Description)) > maxSeriesDescriptionLen {
		return input, common.NewFieldError(400, "series_description_too_long", "Description is too long", map[string]string{"description": "Use at most 200 characters"})
	}
	if input.SortOrder < 0 || input.SortOrder > maxSeriesSortOrder {
		return input, common.NewFieldError(400, "invalid_sort_order", "Sort order must be between 0 and 10000", map[string]string{"sort_order": "Use 0-10000"})
	}
	return input, nil
}

func seriesView(item *model.ModelSeries, modelCount int64) SeriesView {
	return SeriesView{
		ID:          item.ID,
		Name:        item.Name,
		Description: item.Description,
		SortOrder:   item.SortOrder,
		ModelCount:  modelCount,
	}
}
