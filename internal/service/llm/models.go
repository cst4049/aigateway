package llm

import (
	"errors"
	"regexp"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
)

const (
	maxModelNameLen        = 128
	maxModelLabelsLen      = 256
	maxModelDescriptionLen = 500
	maxModelPrice          = 10000000
	maxModelTokens         = 10000000
)

var modelNamePattern = regexp.MustCompile(`^[A-Za-z0-9._:/@+-]{1,128}$`)

// ListModels returns the platform model catalog. Model management is
// restricted to platform administrators.
func (s *Service) ListModels(actor *model.User) ([]ModelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.listModels(scope, owner)
}

func (s *Service) listModels(scope string, owner int64) ([]ModelView, error) {
	var models []model.Model
	if err := applyScope(s.db.Model(&model.Model{}), scope, owner).
		Order("display_name ASC, name ASC").Find(&models).Error; err != nil {
		return nil, err
	}
	seriesNames, err := s.seriesNames()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(models))
	for _, item := range models {
		ids = append(ids, item.ID)
	}
	links, err := s.modelChannelViews(scope, owner, ids)
	if err != nil {
		return nil, err
	}
	views := make([]ModelView, 0, len(models))
	for _, item := range models {
		views = append(views, modelView(&item, seriesNames[item.SeriesID], links[item.ID]))
	}
	return views, nil
}

func (s *Service) CreateModel(actor *model.User, input ModelInput, meta common.RequestMeta) (*ModelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.createModel(actor, scope, owner, input, meta)
}

func (s *Service) createModel(actor *model.User, scope string, owner int64, input ModelInput, meta common.RequestMeta) (*ModelView, error) {
	input, err := normalizeModelInput(input)
	if err != nil {
		return nil, err
	}
	seriesName, err := s.seriesName(input.SeriesID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureModelNameFree(scope, owner, strings.ToLower(input.Name), 0); err != nil {
		return nil, err
	}
	organizationID, ownerUserID := ownerColumns(scope, owner)
	item := model.Model{
		Scope:          scope,
		OwnerUserID:    ownerUserID,
		OrganizationID: organizationID,
		Type:           input.Type,
		SeriesID:       input.SeriesID,
		Labels:         input.Labels,
		Name:           input.Name,
		NameKey:        strings.ToLower(input.Name),
		DisplayName:    input.DisplayName,
		Description:    input.Description,
		InputPrice:     input.InputPrice,
		OutputPrice:    input.OutputPrice,
		BillingMode:    input.BillingMode,
		UnitPrice:      input.UnitPrice,
		Currency:       input.Currency,
		ContextLength:  input.ContextLength,
		MaxOutput:      input.MaxOutput,
		RPM:            input.RPM,
		TPM:            input.TPM,
		Status:         input.Status,
		CreatedBy:      actor.ID,
	}
	if err := s.db.Create(&item).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "model.create", map[string]any{
		"name": item.Name, "series_id": item.SeriesID, "scope": item.Scope, "billing_mode": item.BillingMode,
	}, meta)
	s.NotifyModelChanged(item.ID)
	view := modelView(&item, seriesName, []ModelChannelView{})
	return &view, nil
}

func (s *Service) UpdateModel(actor *model.User, modelID int64, input ModelInput, meta common.RequestMeta) (*ModelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.updateModel(actor, scope, owner, modelID, input, meta)
}

func (s *Service) updateModel(actor *model.User, scope string, owner, modelID int64, input ModelInput, meta common.RequestMeta) (*ModelView, error) {
	input, err := normalizeModelInput(input)
	if err != nil {
		return nil, err
	}
	seriesName, err := s.seriesName(input.SeriesID)
	if err != nil {
		return nil, err
	}
	var updated model.Model
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var item model.Model
		if err := applyScope(tx.Model(&model.Model{}), scope, owner).Where("id = ?", modelID).First(&item).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if err := s.ensureModelNameFree(scope, owner, strings.ToLower(input.Name), item.ID); err != nil {
			return err
		}
		targetChanged := item.Name != input.Name
		updates := map[string]any{
			"type":           input.Type,
			"series_id":      input.SeriesID,
			"labels":         input.Labels,
			"name":           input.Name,
			"name_key":       strings.ToLower(input.Name),
			"display_name":   input.DisplayName,
			"description":    input.Description,
			"input_price":    input.InputPrice,
			"output_price":   input.OutputPrice,
			"billing_mode":   input.BillingMode,
			"unit_price":     input.UnitPrice,
			"currency":       input.Currency,
			"context_length": input.ContextLength,
			"max_output":     input.MaxOutput,
			"rpm":            input.RPM,
			"tpm":            input.TPM,
			"status":         input.Status,
		}
		if err := tx.Model(&item).Updates(updates).Error; err != nil {
			return err
		}
		if targetChanged {
			// Health history belongs to one upstream channel and model name; a
			// different target starts a new measurement series.
			if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelProbe{}).Error; err != nil {
				return err
			}
		}
		item.Type = input.Type
		item.SeriesID = input.SeriesID
		item.Labels = input.Labels
		item.Name = input.Name
		item.NameKey = strings.ToLower(input.Name)
		item.DisplayName = input.DisplayName
		item.Description = input.Description
		item.InputPrice = input.InputPrice
		item.OutputPrice = input.OutputPrice
		item.BillingMode = input.BillingMode
		item.UnitPrice = input.UnitPrice
		item.Currency = input.Currency
		item.ContextLength = input.ContextLength
		item.MaxOutput = input.MaxOutput
		item.RPM = input.RPM
		item.TPM = input.TPM
		item.Status = input.Status
		updated = item
		s.audit.Record(actor, s.orgPtr(scope, owner), "model.update", map[string]any{
			"name": item.Name, "status": item.Status, "billing_mode": item.BillingMode,
		}, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.NotifyModelChanged(updated.ID)
	links, err := s.modelChannelViews(scope, owner, []int64{updated.ID})
	if err != nil {
		return nil, err
	}
	view := modelView(&updated, seriesName, links[updated.ID])
	return &view, nil
}

func (s *Service) DeleteModel(actor *model.User, modelID int64, meta common.RequestMeta) error {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return err
	}
	return s.deleteModel(actor, scope, owner, modelID, meta)
}

func (s *Service) deleteModel(actor *model.User, scope string, owner, modelID int64, meta common.RequestMeta) error {
	var item model.Model
	if err := applyScope(s.db.Model(&model.Model{}), scope, owner).Where("id = ?", modelID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_id = ?", item.ID).Delete(&model.ChannelModel{}).Error; err != nil {
			return err
		}
		if err := tx.Where("model_id = ?", item.ID).Delete(&model.SmartRouteTarget{}).Error; err != nil {
			return err
		}
		if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelRoutingPolicy{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&item).Error; err != nil {
			return err
		}
		return tx.Where("model_id = ?", item.ID).Delete(&model.ModelProbe{}).Error
	}); err != nil {
		return err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "model.delete", map[string]any{"name": item.Name}, meta)
	return nil
}

func (s *Service) ensureModelNameFree(scope string, owner int64, nameKey string, excludeID int64) error {
	var count int64
	query := applyScope(s.db.Model(&model.Model{}), scope, owner).Where("name_key = ?", nameKey)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	// A platform model name must stay distinct from smart route aliases, so a
	// request name always resolves to exactly one meaning.
	if scope == model.ResourceScopePlatform {
		var routeCount int64
		if err := s.db.Model(&model.SmartRoute{}).Where("name_key = ?", nameKey).Count(&routeCount).Error; err != nil {
			return err
		}
		count += routeCount
	}
	if count > 0 {
		return common.NewFieldError(409, "model_exists", "A model or smart route with this name already exists", map[string]string{"name": "A model or smart route with this name already exists"})
	}
	return nil
}

// modelChannelViews loads the channel links for the given models.
func (s *Service) modelChannelViews(scope string, owner int64, modelIDs []int64) (map[int64][]ModelChannelView, error) {
	views := make(map[int64][]ModelChannelView, len(modelIDs))
	if len(modelIDs) == 0 {
		return views, nil
	}
	type row struct {
		ModelID     int64
		ChannelID   int64
		Ratio       float64
		Status      string
		Name        string
		DisplayName string
		Priority    int
		Weight      int
	}
	var rows []row
	query := s.db.Table("channel_models AS cm").
		Select("cm.model_id, cm.channel_id, cm.ratio, cm.status, c.name, c.display_name, cm.priority, cm.weight").
		Joins("JOIN channels AS c ON c.id = cm.channel_id").
		Where("cm.model_id IN ?", modelIDs)
	if scope == model.ResourceScopeUser {
		query = query.Where("c.scope = ? AND c.owner_user_id = ?", scope, owner)
	} else {
		query = query.Where("c.scope = ? AND c.organization_id = ?", scope, owner)
	}
	if err := query.Order("cm.priority DESC, cm.weight DESC, cm.ratio ASC, cm.id ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		views[item.ModelID] = append(views[item.ModelID], ModelChannelView{
			ChannelID:          item.ChannelID,
			ChannelName:        item.Name,
			ChannelDisplayName: item.DisplayName,
			Ratio:              item.Ratio,
			Status:             item.Status,
			Priority:           item.Priority,
			Weight:             item.Weight,
		})
	}
	return views, nil
}

func normalizeModelInput(input ModelInput) (ModelInput, error) {
	if input.Type == 0 {
		input.Type = model.ModelTypeText
	}
	if input.Type < model.ModelTypeText || input.Type > model.ModelTypeOther {
		return input, common.NewFieldError(400, "invalid_model_type", "Choose a supported model type", map[string]string{"type": "Choose a supported model type"})
	}
	pricing, err := normalizeModelPricing(modelPricing{
		BillingMode: input.BillingMode,
		InputPrice:  input.InputPrice,
		OutputPrice: input.OutputPrice,
		UnitPrice:   input.UnitPrice,
		Currency:    input.Currency,
	}, defaultBillingMode(input.Type))
	if err != nil {
		return input, err
	}
	input.BillingMode = pricing.BillingMode
	input.InputPrice = pricing.InputPrice
	input.OutputPrice = pricing.OutputPrice
	input.UnitPrice = pricing.UnitPrice
	input.Currency = pricing.Currency
	if input.SeriesID < 0 {
		return input, common.NewFieldError(400, "invalid_series", "The model series is invalid", map[string]string{"series_id": "Choose an existing model series"})
	}
	input.Name = strings.TrimSpace(input.Name)
	if !modelNamePattern.MatchString(input.Name) {
		return input, common.NewFieldError(400, "invalid_model_name", "Model name must use letters, numbers or . _ : / @ + -", map[string]string{"name": "Use the upstream model identifier"})
	}
	input.DisplayName = normalizeName(input.DisplayName, 64)
	if length := len([]rune(input.DisplayName)); length < 1 || length > 64 {
		return input, common.NewFieldError(400, "invalid_display_name", "Display name must be 1-64 characters", map[string]string{"display_name": "Use 1-64 characters"})
	}
	input.Labels = normalizeName(input.Labels, maxModelLabelsLen)
	if len([]rune(input.Labels)) > maxModelLabelsLen {
		return input, common.NewFieldError(400, "labels_too_long", "Labels are too long", map[string]string{"labels": "Use at most 256 characters"})
	}
	input.Description = strings.TrimSpace(input.Description)
	if len([]rune(input.Description)) > maxModelDescriptionLen {
		return input, common.NewFieldError(400, "description_too_long", "Description is too long", map[string]string{"description": "Use at most 500 characters"})
	}
	if input.ContextLength < 0 || input.ContextLength > maxModelTokens || input.MaxOutput < 0 || input.MaxOutput > maxModelTokens {
		return input, common.NewFieldError(400, "invalid_context", "Context length is out of range", map[string]string{"context_length": "Use 0-10000000"})
	}
	if input.RPM != nil && (*input.RPM < 0 || *input.RPM > settingspkg.MaxTrafficRPM) {
		return input, common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; empty means no model-specific limit, zero blocks calls"})
	}
	if input.TPM != nil && (*input.TPM < 0 || *input.TPM > settingspkg.MaxTrafficTPM) {
		return input, common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; empty means no model-specific limit, zero blocks calls"})
	}
	input.Status = normalizeStatus(input.Status)
	return input, nil
}

func modelView(item *model.Model, seriesName string, channels []ModelChannelView) ModelView {
	if channels == nil {
		channels = []ModelChannelView{}
	}
	return ModelView{
		ID:             item.ID,
		Scope:          item.Scope,
		OwnerUserID:    item.OwnerUserID,
		OrganizationID: item.OrganizationID,
		Type:           item.Type,
		SeriesID:       item.SeriesID,
		SeriesName:     seriesName,
		Labels:         item.Labels,
		Name:           item.Name,
		DisplayName:    item.DisplayName,
		Description:    item.Description,
		InputPrice:     item.InputPrice,
		OutputPrice:    item.OutputPrice,
		BillingMode:    item.BillingMode,
		UnitPrice:      item.UnitPrice,
		Currency:       item.Currency,
		ContextLength:  item.ContextLength,
		MaxOutput:      item.MaxOutput,
		RPM:            item.RPM,
		TPM:            item.TPM,
		Status:         item.Status,
		Channels:       channels,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}

type modelPricing struct {
	BillingMode string
	InputPrice  float64
	OutputPrice float64
	UnitPrice   float64
	Currency    string
}

// normalizeModelPricing applies the billing rules shared by platform models
// and BYOK model rows: mode defaults to defaultMode, prices stay within the
// shared bound and currency is limited to CNY or USD.
func normalizeModelPricing(pricing modelPricing, defaultMode string) (modelPricing, error) {
	pricing.BillingMode = strings.ToLower(strings.TrimSpace(pricing.BillingMode))
	if pricing.BillingMode == "" {
		pricing.BillingMode = defaultMode
	}
	switch pricing.BillingMode {
	case model.BillingModeToken, model.BillingModeImage, model.BillingModeDuration:
	default:
		return pricing, common.NewFieldError(400, "invalid_billing_mode", "Choose a supported billing mode", map[string]string{"billing_mode": "Choose tokens, images or seconds"})
	}
	if pricing.InputPrice < 0 || pricing.InputPrice > maxModelPrice || pricing.OutputPrice < 0 || pricing.OutputPrice > maxModelPrice {
		return pricing, common.NewFieldError(400, "invalid_price", "Price must be between 0 and 10000000", map[string]string{"input_price": "Use a price between 0 and 10000000"})
	}
	if pricing.UnitPrice < 0 || pricing.UnitPrice > maxModelPrice {
		return pricing, common.NewFieldError(400, "invalid_unit_price", "Unit price must be between 0 and 10000000", map[string]string{"unit_price": "Use a price between 0 and 10000000"})
	}
	pricing.Currency = strings.ToUpper(strings.TrimSpace(pricing.Currency))
	if pricing.Currency == "" {
		pricing.Currency = "CNY"
	}
	if pricing.Currency != "CNY" && pricing.Currency != "USD" {
		return pricing, common.NewFieldError(400, "invalid_currency", "Currency must be CNY or USD", map[string]string{"currency": "Choose CNY or USD"})
	}
	return pricing, nil
}

// defaultBillingMode picks the natural unit for a model family. Text models
// bill tokens, image models bill per image, and audio/video models bill per
// second. The administrator can override it when a model differs.
func defaultBillingMode(modelType int) string {
	switch modelType {
	case model.ModelTypeImage:
		return model.BillingModeImage
	case model.ModelTypeAudio, model.ModelTypeVideo:
		return model.BillingModeDuration
	default:
		return model.BillingModeToken
	}
}

// seriesNames indexes all display series by ID for model list rendering.
func (s *Service) seriesNames() (map[int64]string, error) {
	var series []model.ModelSeries
	if err := s.db.Model(&model.ModelSeries{}).Select("id", "name").Find(&series).Error; err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(series))
	for _, item := range series {
		names[item.ID] = item.Name
	}
	return names, nil
}

// seriesName validates a model's series assignment and returns its display
// name. Zero means the model is not grouped.
func (s *Service) seriesName(seriesID int64) (string, error) {
	if seriesID == 0 {
		return "", nil
	}
	var item model.ModelSeries
	if err := s.db.Model(&model.ModelSeries{}).Where("id = ?", seriesID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", common.NewFieldError(400, "series_not_found", "The selected model series does not exist", map[string]string{"series_id": "Choose an existing model series"})
		}
		return "", err
	}
	return item.Name, nil
}
