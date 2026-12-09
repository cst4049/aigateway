package service

import (
	"errors"
	"net/url"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/security"

	"gorm.io/gorm"
)

const (
	maxChannelNameLen = 64
	maxAPIKeyLen      = 4096
	maxChannelModels  = 200
)

// ListChannels returns the platform upstream channels. Channel management is
// restricted to platform administrators.
func (s *LLMService) ListChannels(actor *model.User) ([]ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.listChannels(scope, owner)
}

func (s *LLMService) listChannels(scope string, owner int64) ([]ChannelView, error) {
	var channels []model.Channel
	if err := applyScope(s.db.Model(&model.Channel{}), scope, owner).Order("name ASC").Find(&channels).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ID)
	}
	modelsByChannel, err := s.channelModelsByChannel(ids)
	if err != nil {
		return nil, err
	}
	views := make([]ChannelView, 0, len(channels))
	for _, channel := range channels {
		views = append(views, channelView(&channel, modelsByChannel[channel.ID]))
	}
	return views, nil
}

// channelModelsByChannel loads the catalog models each channel serves.
func (s *LLMService) channelModelsByChannel(channelIDs []int64) (map[int64][]ChannelModelView, error) {
	views := make(map[int64][]ChannelModelView, len(channelIDs))
	if len(channelIDs) == 0 {
		return views, nil
	}
	type row struct {
		ChannelID   int64
		ModelID     int64
		Name        string
		DisplayName string
		Type        int
	}
	var rows []row
	if err := s.db.Table("channel_models AS cm").
		Select("cm.channel_id, m.id AS model_id, m.name, m.display_name, m.type").
		Joins("JOIN models AS m ON m.id = cm.model_id").
		Where("cm.channel_id IN ? AND m.scope = ?", channelIDs, model.ResourceScopePlatform).
		Order("m.display_name ASC, m.name ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		views[item.ChannelID] = append(views[item.ChannelID], ChannelModelView{
			ModelID:     item.ModelID,
			Name:        item.Name,
			DisplayName: item.DisplayName,
			Type:        item.Type,
		})
	}
	return views, nil
}

// resolveChannelModels validates the model IDs a channel selects. Models are
// platform catalog entries and are configured independently of channels.
func (s *LLMService) resolveChannelModels(scope string, owner int64, ids []int64) ([]model.Model, error) {
	if ids == nil {
		return nil, nil
	}
	if len(ids) > maxChannelModels {
		return nil, NewFieldError(400, "too_many_channel_models", "A channel can serve at most 200 models", map[string]string{"models": "Use at most 200 models"})
	}
	seen := make(map[int64]struct{}, len(ids))
	unique := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, NewFieldError(400, "invalid_channel_model", "Choose an existing model", map[string]string{"models": "Choose an existing model"})
		}
		if _, ok := seen[id]; ok {
			return nil, NewFieldError(400, "duplicate_channel_model", "A model can only be linked once", map[string]string{"models": "Remove the duplicate model"})
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return []model.Model{}, nil
	}
	var models []model.Model
	if err := applyScope(s.db.Model(&model.Model{}), scope, owner).Where("id IN ?", unique).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) != len(unique) {
		return nil, NewFieldError(400, "invalid_channel_model", "Choose an existing model", map[string]string{"models": "Choose an existing model"})
	}
	return models, nil
}

// replaceChannelModels rewrites the models a channel serves. Scheduling
// settings live on the model-channel relation, so links that stay keep their
// priority, weight, scheduled flag and ratio when a channel is edited.
func replaceChannelModels(tx *gorm.DB, channelID int64, models []model.Model) error {
	var existing []model.ChannelModel
	if err := tx.Where("channel_id = ?", channelID).Find(&existing).Error; err != nil {
		return err
	}
	byModel := make(map[int64]model.ChannelModel, len(existing))
	for _, link := range existing {
		byModel[link.ModelID] = link
	}
	if err := tx.Where("channel_id = ?", channelID).Delete(&model.ChannelModel{}).Error; err != nil {
		return err
	}
	rows := make([]model.ChannelModel, 0, len(models))
	for _, item := range models {
		row := model.ChannelModel{
			ChannelID: channelID,
			ModelID:   item.ID,
			Ratio:     1,
			Weight:    100,
			Scheduled: true,
			Status:    model.ResourceStatusActive,
		}
		if link, ok := byModel[item.ID]; ok {
			row.Ratio = link.Ratio
			row.Priority = link.Priority
			row.Weight = link.Weight
			row.Scheduled = link.Scheduled
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

func channelModelViews(models []model.Model) []ChannelModelView {
	views := make([]ChannelModelView, 0, len(models))
	for _, item := range models {
		views = append(views, ChannelModelView{
			ModelID:     item.ID,
			Name:        item.Name,
			DisplayName: item.DisplayName,
			Type:        item.Type,
		})
	}
	return views
}

func (s *LLMService) CreateChannel(actor *model.User, input ChannelInput, meta RequestMeta) (*ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.createChannel(actor, scope, owner, input, meta)
}

func (s *LLMService) createChannel(actor *model.User, scope string, owner int64, input ChannelInput, meta RequestMeta) (*ChannelView, error) {
	input, err := normalizeChannelInput(input, true)
	if err != nil {
		return nil, err
	}
	models, err := s.resolveChannelModels(scope, owner, input.Models)
	if err != nil {
		return nil, err
	}
	if err := s.ensureChannelNameFree(scope, owner, input.Name, 0); err != nil {
		return nil, err
	}
	sealed, err := s.box.Seal(input.APIKey)
	if err != nil {
		return nil, err
	}
	organizationID, ownerUserID := ownerColumns(scope, owner)
	channel := model.Channel{
		Scope:            scope,
		OwnerUserID:      ownerUserID,
		OrganizationID:   organizationID,
		Name:             input.Name,
		NameKey:          strings.ToLower(input.Name),
		DisplayName:      input.DisplayName,
		Description:      input.Description,
		Provider:         input.Provider,
		BaseURL:          input.BaseURL,
		APIKeyEncrypted:  sealed,
		APIKeySuffix:     security.SecretSuffix(input.APIKey),
		Status:           input.Status,
		ProbeEnabled:     *input.ProbeEnabled,
		PurchaseDiscount: input.PurchaseDiscount,
		SaleMultiplier:   input.SaleMultiplier,
		CreatedBy:        actor.ID,
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&channel).Error; err != nil {
			return err
		}
		return replaceChannelModels(tx, channel.ID, models)
	}); err != nil {
		return nil, err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "channel.create", "channel", itoa(channel.ID), map[string]any{
		"name": channel.Name, "provider": channel.Provider, "scope": channel.Scope, "model_ids": modelIDs(models),
	}, meta)
	for _, item := range models {
		s.NotifyModelChanged(item.ID)
	}
	view := channelView(&channel, channelModelViews(models))
	return &view, nil
}

func (s *LLMService) UpdateChannel(actor *model.User, channelID int64, input ChannelInput, meta RequestMeta) (*ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.updateChannel(actor, scope, owner, channelID, input, meta)
}

func (s *LLMService) updateChannel(actor *model.User, scope string, owner, channelID int64, input ChannelInput, meta RequestMeta) (*ChannelView, error) {
	input, err := normalizeChannelInput(input, false)
	if err != nil {
		return nil, err
	}
	var selected []model.Model
	if input.Models != nil {
		selected, err = s.resolveChannelModels(scope, owner, input.Models)
		if err != nil {
			return nil, err
		}
	}
	var updated model.Channel
	var affected []int64
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var channel model.Channel
		if err := applyScope(tx.Model(&model.Channel{}), scope, owner).Where("id = ?", channelID).First(&channel).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := s.ensureChannelNameFree(scope, owner, input.Name, channel.ID); err != nil {
			return err
		}
		var linked []int64
		if err := tx.Model(&model.ChannelModel{}).Where("channel_id = ?", channel.ID).
			Pluck("model_id", &linked).Error; err != nil {
			return err
		}
		updates := map[string]any{
			"name":              input.Name,
			"name_key":          strings.ToLower(input.Name),
			"display_name":      input.DisplayName,
			"description":       input.Description,
			"provider":          input.Provider,
			"base_url":          input.BaseURL,
			"status":            input.Status,
			"probe_enabled":     *input.ProbeEnabled,
			"purchase_discount": input.PurchaseDiscount,
			"sale_multiplier":   input.SaleMultiplier,
		}
		if input.APIKey != "" {
			sealed, err := s.box.Seal(input.APIKey)
			if err != nil {
				return err
			}
			updates["api_key_encrypted"] = sealed
			updates["api_key_suffix"] = security.SecretSuffix(input.APIKey)
		}
		if err := tx.Model(&channel).Updates(updates).Error; err != nil {
			return err
		}
		channel.Name = input.Name
		channel.DisplayName = input.DisplayName
		channel.Description = input.Description
		channel.Provider = input.Provider
		channel.BaseURL = input.BaseURL
		if input.APIKey != "" {
			channel.APIKeySuffix = security.SecretSuffix(input.APIKey)
		}
		channel.Status = input.Status
		channel.ProbeEnabled = *input.ProbeEnabled
		channel.PurchaseDiscount = input.PurchaseDiscount
		channel.SaleMultiplier = input.SaleMultiplier
		updated = channel

		if input.Models == nil {
			affected = linked
		} else {
			if err := replaceChannelModels(tx, channel.ID, selected); err != nil {
				return err
			}
			next := make(map[int64]struct{}, len(selected))
			for _, item := range selected {
				next[item.ID] = struct{}{}
			}
			affected = make([]int64, 0, len(linked)+len(selected))
			for _, modelID := range linked {
				if _, ok := next[modelID]; ok {
					affected = append(affected, modelID)
					continue
				}
				// The channel no longer serves this model, so its measurements
				// for this upstream are stale.
				if err := tx.Where("channel_id = ? AND model_id = ?", channel.ID, modelID).Delete(&model.ModelProbe{}).Error; err != nil {
					return err
				}
			}
			for _, item := range selected {
				affected = append(affected, item.ID)
			}
		}
		s.audit.Record(actor, s.orgPtr(scope, owner), "channel.update", "channel", itoa(channel.ID), map[string]any{
			"name": channel.Name, "status": channel.Status, "model_ids": input.Models,
		}, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, modelID := range affected {
		s.NotifyModelChanged(modelID)
	}
	viewModels := channelModelViews(selected)
	if input.Models == nil {
		byChannel, err := s.channelModelsByChannel([]int64{updated.ID})
		if err != nil {
			return nil, err
		}
		viewModels = byChannel[updated.ID]
	}
	view := channelView(&updated, viewModels)
	return &view, nil
}

func (s *LLMService) DeleteChannel(actor *model.User, channelID int64, meta RequestMeta) error {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return err
	}
	return s.deleteChannel(actor, scope, owner, channelID, meta)
}

func (s *LLMService) deleteChannel(actor *model.User, scope string, owner, channelID int64, meta RequestMeta) error {
	var affected []int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var channel model.Channel
		if err := applyScope(tx.Model(&model.Channel{}), scope, owner).Where("id = ?", channelID).First(&channel).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.Model(&model.ChannelModel{}).Where("channel_id = ?", channel.ID).
			Pluck("model_id", &affected).Error; err != nil {
			return err
		}
		// Models are independent catalog entries: removing a channel only
		// removes its serving links and that channel's measurements.
		if err := tx.Where("channel_id = ?", channel.ID).Delete(&model.ChannelModel{}).Error; err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", channel.ID).Delete(&model.ModelProbe{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&channel).Error; err != nil {
			return err
		}
		s.audit.Record(actor, s.orgPtr(scope, owner), "channel.delete", "channel", itoa(channel.ID), map[string]any{"name": channel.Name}, meta)
		return nil
	})
	if err != nil {
		return err
	}
	for _, modelID := range affected {
		s.NotifyModelChanged(modelID)
	}
	return nil
}

func (s *LLMService) ensureChannelNameFree(scope string, owner int64, name string, excludeID int64) error {
	var count int64
	query := applyScope(s.db.Model(&model.Channel{}), scope, owner).
		Where("name_key = ?", strings.ToLower(name))
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return NewFieldError(409, "channel_name_taken", "A channel with this name already exists", map[string]string{"name": "This name is already in use"})
	}
	return nil
}

func normalizeChannelInput(input ChannelInput, creating bool) (ChannelInput, error) {
	input.Name = normalizeName(input.Name, maxChannelNameLen)
	if length := len([]rune(input.Name)); length < 1 || length > maxChannelNameLen {
		return input, NewFieldError(400, "invalid_channel_name", "Channel name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	input.DisplayName = normalizeName(input.DisplayName, maxChannelNameLen)
	if input.DisplayName == "" {
		input.DisplayName = input.Name
	}
	if length := len([]rune(input.DisplayName)); length > maxChannelNameLen {
		return input, NewFieldError(400, "invalid_display_name", "Display name must be 1-64 characters", map[string]string{"display_name": "Use 1-64 characters"})
	}
	input.Description = strings.TrimSpace(input.Description)
	if len([]rune(input.Description)) > 256 {
		return input, NewFieldError(400, "description_too_long", "Description is too long", map[string]string{"description": "Use at most 256 characters"})
	}
	input.Provider = strings.ToLower(strings.TrimSpace(input.Provider))
	if input.Provider == "" {
		input.Provider = model.ChannelProviderOpenAI
	}
	switch input.Provider {
	case model.ChannelProviderOpenAI, model.ChannelProviderAnthropic, model.ChannelProviderGemini:
	default:
		return input, NewFieldError(400, "invalid_provider", "Choose an OpenAI, Anthropic or Gemini compatible channel", map[string]string{"provider": "Choose OpenAI, Anthropic or Gemini compatible"})
	}
	baseURL, err := normalizeBaseURL(input.BaseURL)
	if err != nil {
		return input, err
	}
	input.BaseURL = baseURL
	input.APIKey = strings.TrimSpace(input.APIKey)
	if input.APIKey == "" && creating {
		return input, NewFieldError(400, "invalid_api_key", "API key is required", map[string]string{"api_key": "Enter the upstream API key"})
	}
	if len(input.APIKey) > maxAPIKeyLen {
		return input, NewFieldError(400, "invalid_api_key", "API key is too long", map[string]string{"api_key": "API key is too long"})
	}
	if input.PurchaseDiscount == 0 {
		input.PurchaseDiscount = 1
	}
	if input.PurchaseDiscount < 0.01 || input.PurchaseDiscount > 1 {
		return input, NewFieldError(400, "invalid_purchase_discount", "Purchase discount must be between 0.01 and 1", map[string]string{"purchase_discount": "Use a multiplier between 0.01 and 1"})
	}
	if input.SaleMultiplier == 0 {
		input.SaleMultiplier = 1
	}
	if input.SaleMultiplier < 0.01 || input.SaleMultiplier > 10 {
		return input, NewFieldError(400, "invalid_sale_multiplier", "Sale multiplier must be between 0.01 and 10", map[string]string{"sale_multiplier": "Use a multiplier between 0.01 and 10"})
	}
	input.Status = normalizeStatus(input.Status)
	if input.ProbeEnabled == nil {
		enabled := true
		input.ProbeEnabled = &enabled
	}
	return input, nil
}

func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", NewFieldError(400, "invalid_base_url", "Base URL is required", map[string]string{"base_url": "Enter the upstream base URL"})
	}
	if len(raw) > 500 {
		return "", NewFieldError(400, "invalid_base_url", "Base URL is too long", map[string]string{"base_url": "Base URL is too long"})
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", NewFieldError(400, "invalid_base_url", "Base URL must be an http or https URL", map[string]string{"base_url": "Use an http:// or https:// URL"})
	}
	if parsed.User != nil {
		return "", NewFieldError(400, "invalid_base_url", "Base URL must not contain credentials", map[string]string{"base_url": "Remove credentials from the URL"})
	}
	return strings.TrimRight(raw, "/"), nil
}

func channelView(channel *model.Channel, models []ChannelModelView) ChannelView {
	if models == nil {
		models = []ChannelModelView{}
	}
	return ChannelView{
		ID:               channel.ID,
		Scope:            channel.Scope,
		OwnerUserID:      channel.OwnerUserID,
		OrganizationID:   channel.OrganizationID,
		Name:             channel.Name,
		DisplayName:      channel.DisplayName,
		Description:      channel.Description,
		Provider:         channel.Provider,
		BaseURL:          channel.BaseURL,
		APIKeySuffix:     channel.APIKeySuffix,
		Status:           channel.Status,
		ProbeEnabled:     channel.ProbeEnabled,
		ModelCount:       int64(len(models)),
		Models:           models,
		PurchaseDiscount: channel.PurchaseDiscount,
		SaleMultiplier:   channel.SaleMultiplier,
		CreatedAt:        channel.CreatedAt,
		UpdatedAt:        channel.UpdatedAt,
	}
}

func modelIDs(models []model.Model) []int64 {
	ids := make([]int64, 0, len(models))
	for _, item := range models {
		ids = append(ids, item.ID)
	}
	return ids
}

func (s *LLMService) findChannel(scope string, owner, channelID int64) (*model.Channel, error) {
	var channel model.Channel
	if err := applyScope(s.db.Model(&model.Channel{}), scope, owner).Where("id = ?", channelID).First(&channel).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &channel, nil
}
