package llm

import (
	"errors"
	"net/url"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
)

const (
	maxChannelNameLen = 64
	maxAPIKeyLen      = 4096
	maxChannelModels  = 200
)

// ListChannels returns the platform upstream channels. Channel management is
// restricted to platform administrators.
func (s *Service) ListChannels(actor *model.User) ([]ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.listChannels(scope, owner)
}

func (s *Service) listChannels(scope string, owner int64) ([]ChannelView, error) {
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
func (s *Service) channelModelsByChannel(channelIDs []int64) (map[int64][]ChannelModelView, error) {
	views := make(map[int64][]ChannelModelView, len(channelIDs))
	if len(channelIDs) == 0 {
		return views, nil
	}
	type row struct {
		ChannelID          int64
		ModelID            int64
		Name               string
		DisplayName        string
		Type               int
		UpstreamModel      string
		LinkRPM            *int
		LinkTPM            *int
		LinkContextLength  int
		ModelRPM           *int
		ModelTPM           *int
		ModelContextLength int
	}
	var rows []row
	if err := s.db.Table("channel_models AS cm").
		Select(`cm.channel_id, m.id AS model_id, m.name, m.display_name, m.type,
			cm.upstream_model, cm.rpm AS link_rpm, cm.tpm AS link_tpm,
			cm.context_length AS link_context_length,
			m.rpm AS model_rpm, m.tpm AS model_tpm, m.context_length AS model_context_length`).
		Joins("JOIN models AS m ON m.id = cm.model_id").
		Where("cm.channel_id IN ? AND m.scope = ?", channelIDs, model.ResourceScopePlatform).
		Order("m.display_name ASC, m.name ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		views[item.ChannelID] = append(views[item.ChannelID], buildChannelModelView(channelModelSettings{
			ModelID:            item.ModelID,
			Name:               item.Name,
			DisplayName:        item.DisplayName,
			Type:               item.Type,
			UpstreamModel:      item.UpstreamModel,
			RPM:                item.LinkRPM,
			TPM:                item.LinkTPM,
			ContextLength:      item.LinkContextLength,
			ModelRPM:           item.ModelRPM,
			ModelTPM:           item.ModelTPM,
			ModelContextLength: item.ModelContextLength,
		}))
	}
	return views, nil
}

// channelModelSelection is one validated link between a platform channel and a
// catalog model, including the optional overrides supplied by the form.
type channelModelSelection struct {
	Model model.Model
	Link  ChannelModelInput
}

// channelModelSettings holds the raw and inherited values needed to render one
// channel-model link. The RPM/TPM pointers are null when that level has no
// override.
type channelModelSettings struct {
	ModelID            int64
	Name               string
	DisplayName        string
	Type               int
	UpstreamModel      string
	RPM                *int
	TPM                *int
	ContextLength      int
	ModelRPM           *int
	ModelTPM           *int
	ModelContextLength int
}

func buildChannelModelView(settings channelModelSettings) ChannelModelView {
	effectiveUpstreamModel := strings.TrimSpace(settings.UpstreamModel)
	if effectiveUpstreamModel == "" {
		effectiveUpstreamModel = settings.Name
	}
	// The link override wins per dimension; a null link inherits the catalog
	// model, and a null model value means no upstream limit.
	effectiveRPM := settings.RPM
	if effectiveRPM == nil {
		effectiveRPM = settings.ModelRPM
	}
	effectiveTPM := settings.TPM
	if effectiveTPM == nil {
		effectiveTPM = settings.ModelTPM
	}
	effectiveContextLength := settings.ContextLength
	if effectiveContextLength == 0 {
		effectiveContextLength = settings.ModelContextLength
	}
	return ChannelModelView{
		ModelID:                settings.ModelID,
		Name:                   settings.Name,
		DisplayName:            settings.DisplayName,
		Type:                   settings.Type,
		UpstreamModel:          settings.UpstreamModel,
		RPM:                    settings.RPM,
		TPM:                    settings.TPM,
		ContextLength:          settings.ContextLength,
		EffectiveUpstreamModel: effectiveUpstreamModel,
		EffectiveRPM:           effectiveRPM,
		EffectiveTPM:           effectiveTPM,
		EffectiveContextLength: effectiveContextLength,
	}
}

func channelModelViewForSelection(selection channelModelSelection) ChannelModelView {
	return buildChannelModelView(channelModelSettings{
		ModelID:            selection.Model.ID,
		Name:               selection.Model.Name,
		DisplayName:        selection.Model.DisplayName,
		Type:               selection.Model.Type,
		UpstreamModel:      selection.Link.UpstreamModel,
		RPM:                selection.Link.RPM,
		TPM:                selection.Link.TPM,
		ContextLength:      selection.Link.ContextLength,
		ModelRPM:           selection.Model.RPM,
		ModelTPM:           selection.Model.TPM,
		ModelContextLength: selection.Model.ContextLength,
	})
}

// resolveChannelModelLinks validates the model links a channel selects and
// loads the platform catalog entries they refer to.
func (s *Service) resolveChannelModelLinks(scope string, owner int64, links []ChannelModelInput) ([]channelModelSelection, error) {
	if links == nil {
		return nil, nil
	}
	if len(links) > maxChannelModels {
		return nil, common.NewFieldError(400, "too_many_channel_models", "A channel can serve at most 200 models", map[string]string{"models": "Use at most 200 models"})
	}
	seen := make(map[int64]struct{}, len(links))
	normalized := make([]ChannelModelInput, 0, len(links))
	for _, link := range links {
		link, err := normalizeChannelModelInput(link)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[link.ModelID]; ok {
			return nil, common.NewFieldError(400, "duplicate_channel_model", "A model can only be linked once", map[string]string{"models": "Remove the duplicate model"})
		}
		seen[link.ModelID] = struct{}{}
		normalized = append(normalized, link)
	}
	if len(normalized) == 0 {
		return []channelModelSelection{}, nil
	}
	ids := make([]int64, 0, len(normalized))
	for _, link := range normalized {
		ids = append(ids, link.ModelID)
	}
	var models []model.Model
	if err := applyScope(s.db.Model(&model.Model{}), scope, owner).Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) != len(normalized) {
		return nil, common.NewFieldError(400, "invalid_channel_model", "Choose an existing model", map[string]string{"models": "Choose an existing model"})
	}
	byID := make(map[int64]model.Model, len(models))
	for _, item := range models {
		byID[item.ID] = item
	}
	selections := make([]channelModelSelection, 0, len(normalized))
	for _, link := range normalized {
		selections = append(selections, channelModelSelection{Model: byID[link.ModelID], Link: link})
	}
	return selections, nil
}

func normalizeChannelModelInput(link ChannelModelInput) (ChannelModelInput, error) {
	if link.ModelID <= 0 {
		return link, common.NewFieldError(400, "invalid_channel_model", "Choose an existing model", map[string]string{"models": "Choose an existing model"})
	}
	link.UpstreamModel = strings.TrimSpace(link.UpstreamModel)
	if len(link.UpstreamModel) > maxModelNameLen || (link.UpstreamModel != "" && !modelNamePattern.MatchString(link.UpstreamModel)) {
		return link, common.NewFieldError(400, "invalid_upstream_model", "Upstream model name must use letters, numbers or . _ : / @ + -", map[string]string{"upstream_model": "Use the provider's model identifier"})
	}
	if link.RPM != nil && (*link.RPM < 0 || *link.RPM > settingspkg.MaxTrafficRPM) {
		return link, common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute or leave empty to inherit"})
	}
	if link.TPM != nil && (*link.TPM < 0 || *link.TPM > settingspkg.MaxTrafficTPM) {
		return link, common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute or leave empty to inherit"})
	}
	if link.ContextLength < 0 || link.ContextLength > maxModelTokens {
		return link, common.NewFieldError(400, "invalid_context", "Context length is out of range", map[string]string{"context_length": "Use 0-10000000 or leave empty to inherit"})
	}
	return link, nil
}

// channelInputLinks converts the legacy ID-only selection and the per-link
// selection into one form. The second result reports whether the request
// carried a selection; the third reports whether overrides should be kept from
// the existing links because the caller only supplied IDs.
func channelInputLinks(input ChannelInput) ([]ChannelModelInput, bool, bool) {
	if input.ModelLinks != nil {
		return input.ModelLinks, true, false
	}
	if input.Models == nil {
		return nil, false, false
	}
	links := make([]ChannelModelInput, 0, len(input.Models))
	for _, id := range input.Models {
		links = append(links, ChannelModelInput{ModelID: id})
	}
	return links, true, true
}

// replaceChannelModels rewrites the models a channel serves. Scheduling
// settings live on the model-channel relation, so links that stay keep their
// priority, weight, scheduled flag and ratio when a channel is edited. When the
// caller only supplied model IDs, existing overrides are preserved too.
func replaceChannelModels(tx *gorm.DB, channelID int64, selections []channelModelSelection, preserveOverrides bool) error {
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
	rows := make([]model.ChannelModel, 0, len(selections))
	for _, selection := range selections {
		row := model.ChannelModel{
			ChannelID:     channelID,
			ModelID:       selection.Model.ID,
			Ratio:         1,
			Weight:        100,
			UpstreamModel: selection.Link.UpstreamModel,
			RPM:           selection.Link.RPM,
			TPM:           selection.Link.TPM,
			ContextLength: selection.Link.ContextLength,
			Scheduled:     true,
			Status:        model.ResourceStatusActive,
		}
		if link, ok := byModel[selection.Model.ID]; ok {
			row.Ratio = link.Ratio
			row.Priority = link.Priority
			row.Weight = link.Weight
			row.Scheduled = link.Scheduled
			if preserveOverrides {
				row.UpstreamModel = link.UpstreamModel
				row.RPM = link.RPM
				row.TPM = link.TPM
				row.ContextLength = link.ContextLength
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

func channelModelViews(selections []channelModelSelection) []ChannelModelView {
	views := make([]ChannelModelView, 0, len(selections))
	for _, selection := range selections {
		views = append(views, channelModelViewForSelection(selection))
	}
	return views
}

func selectionModelIDs(selections []channelModelSelection) []int64 {
	ids := make([]int64, 0, len(selections))
	for _, selection := range selections {
		ids = append(ids, selection.Model.ID)
	}
	return ids
}

func (s *Service) CreateChannel(actor *model.User, input ChannelInput, meta common.RequestMeta) (*ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.createChannel(actor, scope, owner, input, meta)
}

func (s *Service) createChannel(actor *model.User, scope string, owner int64, input ChannelInput, meta common.RequestMeta) (*ChannelView, error) {
	input, err := normalizeChannelInput(input, true)
	if err != nil {
		return nil, err
	}
	links, _, _ := channelInputLinks(input)
	selected, err := s.resolveChannelModelLinks(scope, owner, links)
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
		Scope:           scope,
		OwnerUserID:     ownerUserID,
		OrganizationID:  organizationID,
		Name:            input.Name,
		NameKey:         strings.ToLower(input.Name),
		DisplayName:     input.DisplayName,
		Description:     input.Description,
		Provider:        input.Provider,
		Protocol:        input.Protocol,
		BaseURL:         input.BaseURL,
		APIKeyEncrypted: sealed,
		APIKeySuffix:    security.SecretSuffix(input.APIKey),
		Status:          input.Status,
		ProbeEnabled:    *input.ProbeEnabled,
		CreatedBy:       actor.ID,
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&channel).Error; err != nil {
			return err
		}
		return replaceChannelModels(tx, channel.ID, selected, false)
	}); err != nil {
		return nil, err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "channel.create", map[string]any{
		"name": channel.Name, "provider": channel.Provider, "protocol": channel.Protocol, "scope": channel.Scope, "model_ids": selectionModelIDs(selected),
	}, meta)
	for _, item := range selected {
		s.NotifyModelChanged(item.Model.ID)
	}
	view := channelView(&channel, channelModelViews(selected))
	return &view, nil
}

func (s *Service) UpdateChannel(actor *model.User, channelID int64, input ChannelInput, meta common.RequestMeta) (*ChannelView, error) {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return nil, err
	}
	return s.updateChannel(actor, scope, owner, channelID, input, meta)
}

func (s *Service) updateChannel(actor *model.User, scope string, owner, channelID int64, input ChannelInput, meta common.RequestMeta) (*ChannelView, error) {
	input, err := normalizeChannelInput(input, false)
	if err != nil {
		return nil, err
	}
	links, linksProvided, preserveOverrides := channelInputLinks(input)
	var selected []channelModelSelection
	if linksProvided {
		selected, err = s.resolveChannelModelLinks(scope, owner, links)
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
				return common.ErrNotFound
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
			"name":          input.Name,
			"name_key":      strings.ToLower(input.Name),
			"display_name":  input.DisplayName,
			"description":   input.Description,
			"provider":      input.Provider,
			"protocol":      input.Protocol,
			"base_url":      input.BaseURL,
			"status":        input.Status,
			"probe_enabled": *input.ProbeEnabled,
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
		channel.Protocol = input.Protocol
		channel.BaseURL = input.BaseURL
		if input.APIKey != "" {
			channel.APIKeySuffix = security.SecretSuffix(input.APIKey)
		}
		channel.Status = input.Status
		channel.ProbeEnabled = *input.ProbeEnabled
		updated = channel

		if !linksProvided {
			affected = linked
		} else {
			if err := replaceChannelModels(tx, channel.ID, selected, preserveOverrides); err != nil {
				return err
			}
			next := make(map[int64]struct{}, len(selected))
			for _, item := range selected {
				next[item.Model.ID] = struct{}{}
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
				affected = append(affected, item.Model.ID)
			}
		}
		var auditModelIDs any = input.Models
		if linksProvided {
			auditModelIDs = selectionModelIDs(selected)
		}
		s.audit.Record(actor, s.orgPtr(scope, owner), "channel.update", map[string]any{
			"name": channel.Name, "protocol": channel.Protocol, "status": channel.Status, "model_ids": auditModelIDs,
		}, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, modelID := range affected {
		s.NotifyModelChanged(modelID)
	}
	// Reload the persisted links so the response reflects inherited values and
	// overrides kept by an ID-only update.
	byChannel, err := s.channelModelsByChannel([]int64{updated.ID})
	if err != nil {
		return nil, err
	}
	view := channelView(&updated, byChannel[updated.ID])
	return &view, nil
}

func (s *Service) DeleteChannel(actor *model.User, channelID int64, meta common.RequestMeta) error {
	scope, owner, err := adminScope(actor)
	if err != nil {
		return err
	}
	return s.deleteChannel(actor, scope, owner, channelID, meta)
}

func (s *Service) deleteChannel(actor *model.User, scope string, owner, channelID int64, meta common.RequestMeta) error {
	var affected []int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var channel model.Channel
		if err := applyScope(tx.Model(&model.Channel{}), scope, owner).Where("id = ?", channelID).First(&channel).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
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
		s.audit.Record(actor, s.orgPtr(scope, owner), "channel.delete", map[string]any{"name": channel.Name}, meta)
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

func (s *Service) ensureChannelNameFree(scope string, owner int64, name string, excludeID int64) error {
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
		return common.NewFieldError(409, "channel_name_taken", "A channel with this name already exists", map[string]string{"name": "This name is already in use"})
	}
	return nil
}

func normalizeChannelInput(input ChannelInput, creating bool) (ChannelInput, error) {
	input.Name = normalizeName(input.Name, maxChannelNameLen)
	if length := len([]rune(input.Name)); length < 1 || length > maxChannelNameLen {
		return input, common.NewFieldError(400, "invalid_channel_name", "Channel name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	input.DisplayName = normalizeName(input.DisplayName, maxChannelNameLen)
	if input.DisplayName == "" {
		input.DisplayName = input.Name
	}
	if length := len([]rune(input.DisplayName)); length > maxChannelNameLen {
		return input, common.NewFieldError(400, "invalid_display_name", "Display name must be 1-64 characters", map[string]string{"display_name": "Use 1-64 characters"})
	}
	input.Description = strings.TrimSpace(input.Description)
	if len([]rune(input.Description)) > 256 {
		return input, common.NewFieldError(400, "description_too_long", "Description is too long", map[string]string{"description": "Use at most 256 characters"})
	}
	input.Provider = strings.ToLower(strings.TrimSpace(input.Provider))
	if input.Provider == "" {
		input.Provider = model.ChannelProviderOpenAI
	}
	if !model.IsSupportedChannelProvider(input.Provider) {
		return input, common.NewFieldError(400, "invalid_provider", "Choose a supported channel provider", map[string]string{"provider": "Choose a supported channel provider"})
	}
	input.Protocol = strings.ToLower(strings.TrimSpace(input.Protocol))
	if input.Protocol == "" {
		input.Protocol = model.ChannelProtocolOpenAI
	}
	if !model.IsSupportedChannelProtocol(input.Protocol) {
		return input, common.NewFieldError(400, "invalid_protocol", "Choose a supported channel protocol", map[string]string{"protocol": "Choose a supported channel protocol"})
	}
	baseURL, err := normalizeBaseURL(input.BaseURL)
	if err != nil {
		return input, err
	}
	input.BaseURL = baseURL
	input.APIKey = strings.TrimSpace(input.APIKey)
	if input.APIKey == "" && creating {
		return input, common.NewFieldError(400, "invalid_api_key", "API key is required", map[string]string{"api_key": "Enter the upstream API key"})
	}
	if len(input.APIKey) > maxAPIKeyLen {
		return input, common.NewFieldError(400, "invalid_api_key", "API key is too long", map[string]string{"api_key": "API key is too long"})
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
		return "", common.NewFieldError(400, "invalid_base_url", "Base URL is required", map[string]string{"base_url": "Enter the upstream base URL"})
	}
	if len(raw) > 500 {
		return "", common.NewFieldError(400, "invalid_base_url", "Base URL is too long", map[string]string{"base_url": "Base URL is too long"})
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", common.NewFieldError(400, "invalid_base_url", "Base URL must be an http or https URL", map[string]string{"base_url": "Use an http:// or https:// URL"})
	}
	if parsed.User != nil {
		return "", common.NewFieldError(400, "invalid_base_url", "Base URL must not contain credentials", map[string]string{"base_url": "Remove credentials from the URL"})
	}
	return strings.TrimRight(raw, "/"), nil
}

func channelView(channel *model.Channel, models []ChannelModelView) ChannelView {
	if models == nil {
		models = []ChannelModelView{}
	}
	return ChannelView{
		ID:             channel.ID,
		Scope:          channel.Scope,
		OwnerUserID:    channel.OwnerUserID,
		OrganizationID: channel.OrganizationID,
		Name:           channel.Name,
		DisplayName:    channel.DisplayName,
		Description:    channel.Description,
		Provider:       channel.Provider,
		Protocol:       model.ChannelProtocolOrDefault(channel.Protocol),
		BaseURL:        channel.BaseURL,
		APIKeySuffix:   channel.APIKeySuffix,
		Status:         channel.Status,
		ProbeEnabled:   channel.ProbeEnabled,
		ModelCount:     int64(len(models)),
		Models:         models,
		CreatedAt:      channel.CreatedAt,
		UpdatedAt:      channel.UpdatedAt,
	}
}

func (s *Service) findChannel(scope string, owner, channelID int64) (*model.Channel, error) {
	var channel model.Channel
	if err := applyScope(s.db.Model(&model.Channel{}), scope, owner).Where("id = ?", channelID).First(&channel).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	return &channel, nil
}
