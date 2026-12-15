package llm

import (
	"errors"
	"strings"

	"org-portal/internal/model"
	"org-portal/internal/service/common"

	"gorm.io/gorm"
)

// ModelSchedulingView is the channel scheduling configuration of one catalog
// model. Strategy is the saved policy strategy, or auto when no policy exists.
// A disabled policy keeps its strategy and selection but routes like a missing
// policy until it is enabled again.
type ModelSchedulingView struct {
	ModelID          int64                   `json:"model_id"`
	ModelName        string                  `json:"model_name"`
	ModelDisplayName string                  `json:"model_display_name"`
	Strategy         string                  `json:"strategy"`
	HasPolicy        bool                    `json:"has_policy"`
	Enabled          bool                    `json:"enabled"`
	Channels         []SchedulingChannelView `json:"channels"`
}

// SchedulingChannelView is one channel serving a model with its scheduling
// settings. Priority and Weight belong to the model-channel relation.
type SchedulingChannelView struct {
	ChannelID          int64  `json:"channel_id"`
	ChannelName        string `json:"channel_name"`
	ChannelDisplayName string `json:"channel_display_name"`
	ChannelStatus      string `json:"channel_status"`
	Scheduled          bool   `json:"scheduled"`
	Priority           int    `json:"priority"`
	Weight             int    `json:"weight"`
}

type ModelSchedulingInput struct {
	// Strategy is normalized to lower case. An empty value removes the model
	// policy so automatic routing across all channels applies. Auto itself is
	// not stored: a missing policy already means auto.
	Strategy string
	// Enabled is nil to keep a new policy enabled. Disabling a policy keeps the
	// saved strategy and channel selection but routes like a missing policy.
	Enabled *bool
	// Channels is nil to leave the selection and per-channel settings
	// unchanged. Otherwise it is the complete list of channels selected for
	// scheduling: listed links are enabled with the given priority and weight,
	// and every other link of the model is left out of scheduling.
	Channels []SchedulingChannelInput
}

type SchedulingChannelInput struct {
	ChannelID int64
	Priority  int
	Weight    int
}

const (
	minSchedulingPriority = -1000
	maxSchedulingPriority = 1000
	maxSchedulingWeight   = 1000
)

// ListModelScheduling returns every platform model with its effective routing
// strategy and channel order. Channel scheduling is a platform administrator
// concern, so only platform models and channels are listed.
func (s *Service) ListModelScheduling(actor *model.User) ([]ModelSchedulingView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	var models []model.Model
	if err := s.db.Where("scope = ?", model.ResourceScopePlatform).
		Order("display_name ASC, name ASC").Find(&models).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(models))
	for _, item := range models {
		ids = append(ids, item.ID)
	}
	channelsByModel, err := s.schedulingChannels(ids)
	if err != nil {
		return nil, err
	}
	policies, err := s.modelRoutingPolicies(ids)
	if err != nil {
		return nil, err
	}
	views := make([]ModelSchedulingView, 0, len(models))
	for _, item := range models {
		policy, hasPolicy := policies[item.ID]
		views = append(views, ModelSchedulingView{
			ModelID:          item.ID,
			ModelName:        item.Name,
			ModelDisplayName: item.DisplayName,
			Strategy:         schedulingStrategy(policy, hasPolicy),
			HasPolicy:        hasPolicy,
			Enabled:          hasPolicy && policy.Enabled,
			Channels:         channelsByModel[item.ID],
		})
	}
	return views, nil
}

// UpdateModelScheduling stores the strategy, enabled state and per-channel
// order for one model. An empty strategy removes the policy so automatic
// routing across all channels applies again.
func (s *Service) UpdateModelScheduling(actor *model.User, modelID int64, input ModelSchedulingInput, meta common.RequestMeta) (*ModelSchedulingView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	var item model.Model
	if err := s.db.Where("id = ? AND scope = ?", modelID, model.ResourceScopePlatform).
		First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	strategy := strings.ToLower(strings.TrimSpace(input.Strategy))
	if strategy != "" && (!model.IsModelRoutingStrategy(strategy) || strategy == model.ModelRoutingAuto) {
		// Auto is not a stored policy: a model without a policy already routes
		// automatically across all of its channels.
		return nil, common.NewFieldError(400, "invalid_routing_strategy", "Choose a supported routing strategy", map[string]string{"strategy": "Choose a supported strategy"})
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	channels, err := normalizeSchedulingChannels(input.Channels)
	if err != nil {
		return nil, err
	}
	if input.Channels != nil && len(channels) == 0 {
		// Clearing every channel would leave the model unroutable. Models with
		// no linked channel may still store a strategy.
		var links int64
		if err := s.db.Model(&model.ChannelModel{}).
			Where("model_id = ? AND status = ?", item.ID, model.ResourceStatusActive).
			Count(&links).Error; err != nil {
			return nil, err
		}
		if links > 0 {
			return nil, common.NewFieldError(400, "scheduling_channel_required", "Select at least one channel", map[string]string{"channels": "Select at least one channel"})
		}
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if strategy == "" {
			if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelRoutingPolicy{}).Error; err != nil {
				return err
			}
		} else {
			policy := model.ModelRoutingPolicy{ModelID: item.ID, Strategy: strategy, Enabled: enabled, CreatedBy: actor.ID}
			if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelRoutingPolicy{}).Error; err != nil {
				return err
			}
			if err := tx.Create(&policy).Error; err != nil {
				return err
			}
			if !enabled {
				// The column default is true, so a disabled policy is written
				// back explicitly; GORM treats the zero bool as "use default".
				if err := tx.Model(&model.ModelRoutingPolicy{}).Where("model_id = ?", item.ID).
					Update("enabled", false).Error; err != nil {
					return err
				}
			}
		}
		if input.Channels != nil {
			// The request carries the complete selection, so every link starts
			// disabled and the listed channels are enabled with their settings.
			if err := tx.Model(&model.ChannelModel{}).Where("model_id = ?", item.ID).
				Update("scheduled", false).Error; err != nil {
				return err
			}
			for _, channel := range channels {
				result := tx.Model(&model.ChannelModel{}).
					Where("model_id = ? AND channel_id = ?", item.ID, channel.ChannelID).
					Updates(map[string]any{"scheduled": true, "priority": channel.Priority, "weight": channel.Weight})
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected == 0 {
					return common.NewFieldError(400, "invalid_scheduling_channel", "Configure only channels that serve this model", map[string]string{"channels": "This channel does not serve the model"})
				}
			}
		}
		payload := map[string]any{"model_id": item.ID, "strategy": strategy, "enabled": strategy != "" && enabled, "channels": len(channels)}
		s.audit.Record(actor, nil, "scheduling.update", "model", common.Itoa(item.ID), payload, meta)
		return nil
	}); err != nil {
		return nil, err
	}
	view, err := s.modelSchedulingView(&item)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// DeleteModelScheduling clears the model policy and resets every channel link
// to the default order, so automatic routing across all channels and the
// default priority/weight apply again.
func (s *Service) DeleteModelScheduling(actor *model.User, modelID int64, meta common.RequestMeta) (*ModelSchedulingView, error) {
	if _, _, err := adminScope(actor); err != nil {
		return nil, err
	}
	var item model.Model
	if err := s.db.Where("id = ? AND scope = ?", modelID, model.ResourceScopePlatform).
		First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_id = ?", item.ID).Delete(&model.ModelRoutingPolicy{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.ChannelModel{}).Where("model_id = ?", item.ID).
			Updates(map[string]any{"scheduled": true, "priority": 0, "weight": 100}).Error; err != nil {
			return err
		}
		s.audit.Record(actor, nil, "scheduling.delete", "model", common.Itoa(item.ID), map[string]any{"model_id": item.ID}, meta)
		return nil
	}); err != nil {
		return nil, err
	}
	view, err := s.modelSchedulingView(&item)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

func (s *Service) modelSchedulingView(item *model.Model) (ModelSchedulingView, error) {
	channels, err := s.schedulingChannels([]int64{item.ID})
	if err != nil {
		return ModelSchedulingView{}, err
	}
	policies, err := s.modelRoutingPolicies([]int64{item.ID})
	if err != nil {
		return ModelSchedulingView{}, err
	}
	policy, hasPolicy := policies[item.ID]
	return ModelSchedulingView{
		ModelID:          item.ID,
		ModelName:        item.Name,
		ModelDisplayName: item.DisplayName,
		Strategy:         schedulingStrategy(policy, hasPolicy),
		HasPolicy:        hasPolicy,
		Enabled:          hasPolicy && policy.Enabled,
		Channels:         channels[item.ID],
	}, nil
}

// schedulingStrategy reports the saved strategy of a policy, or auto when the
// model has no policy. Disabled policies keep their saved strategy here; the
// routing path resolves them to auto.
func schedulingStrategy(policy model.ModelRoutingPolicy, hasPolicy bool) string {
	if hasPolicy && model.IsModelRoutingStrategy(policy.Strategy) {
		return policy.Strategy
	}
	return model.ModelRoutingAuto
}

// schedulingChannels loads every channel serving each model, including
// disabled channels so administrators can still order them.
func (s *Service) schedulingChannels(modelIDs []int64) (map[int64][]SchedulingChannelView, error) {
	views := make(map[int64][]SchedulingChannelView, len(modelIDs))
	if len(modelIDs) == 0 {
		return views, nil
	}
	type row struct {
		ModelID       int64
		ChannelID     int64
		Name          string
		DisplayName   string
		ChannelStatus string
		LinkScheduled bool
		LinkPriority  int
		LinkWeight    int
	}
	var rows []row
	if err := s.db.Table("channel_models AS cm").
		Select("cm.model_id, cm.channel_id, c.name, c.display_name, c.status AS channel_status, cm.scheduled AS link_scheduled, cm.priority AS link_priority, cm.weight AS link_weight").
		Joins("JOIN channels AS c ON c.id = cm.channel_id").
		Where("cm.model_id IN ? AND cm.status = ? AND c.scope = ?", modelIDs, model.ResourceStatusActive, model.ResourceScopePlatform).
		Order("cm.priority DESC, cm.weight DESC, c.name ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		views[item.ModelID] = append(views[item.ModelID], SchedulingChannelView{
			ChannelID:          item.ChannelID,
			ChannelName:        item.Name,
			ChannelDisplayName: item.DisplayName,
			ChannelStatus:      item.ChannelStatus,
			Scheduled:          item.LinkScheduled,
			Priority:           item.LinkPriority,
			Weight:             item.LinkWeight,
		})
	}
	return views, nil
}

func (s *Service) modelRoutingPolicies(modelIDs []int64) (map[int64]model.ModelRoutingPolicy, error) {
	policies := make(map[int64]model.ModelRoutingPolicy, len(modelIDs))
	if len(modelIDs) == 0 {
		return policies, nil
	}
	var rows []model.ModelRoutingPolicy
	if err := s.db.Where("model_id IN ?", modelIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		policies[row.ModelID] = row
	}
	return policies, nil
}

func normalizeSchedulingChannels(input []SchedulingChannelInput) ([]SchedulingChannelInput, error) {
	if input == nil {
		return nil, nil
	}
	seen := make(map[int64]struct{}, len(input))
	result := make([]SchedulingChannelInput, 0, len(input))
	for _, item := range input {
		if item.ChannelID <= 0 {
			return nil, common.NewFieldError(400, "invalid_scheduling_channel", "Choose an existing channel", map[string]string{"channels": "Choose an existing channel"})
		}
		if _, ok := seen[item.ChannelID]; ok {
			return nil, common.NewFieldError(400, "duplicate_scheduling_channel", "A channel can only be configured once", map[string]string{"channels": "Remove the duplicate channel"})
		}
		seen[item.ChannelID] = struct{}{}
		if item.Priority < minSchedulingPriority || item.Priority > maxSchedulingPriority {
			return nil, common.NewFieldError(400, "invalid_priority", "Priority must be between -1000 and 1000", map[string]string{"priority": "Use -1000 to 1000"})
		}
		if item.Weight < 0 || item.Weight > maxSchedulingWeight {
			return nil, common.NewFieldError(400, "invalid_weight", "Weight must be between 0 and 1000", map[string]string{"weight": "Use 0 to 1000"})
		}
		result = append(result, item)
	}
	return result, nil
}
