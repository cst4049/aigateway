package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"org-portal/internal/model"
	"org-portal/internal/security"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxTokenNameLen       = 64
	maxTokenRPM           = MaxTrafficRPM
	maxTokenTPM           = MaxTrafficTPM
	maxTokenDailyLimit    = 1000000
	maxAllowedModels      = 50
	maxTokenExpiryDays    = 365
	tokenKeyPrefix        = "sk-"
	tokenKeyBytes         = 32
	tokenDisplayKeyPrefix = 11
)

func (s *LLMService) ListTokens(actor *model.User, orgID int64) ([]TokenView, error) {
	scope, owner, err := s.managementScope(actor, orgID)
	if err != nil {
		return nil, err
	}
	return s.listTokens(scope, owner)
}

func (s *LLMService) ListUserTokens(actor *model.User) ([]TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.listTokens(scope, owner)
}

// applyTokenScope limits a token query to one API token space. Personal tokens
// belong to a user; platform and organization tokens belong to an organization.
func applyTokenScope(query *gorm.DB, scope string, owner int64) *gorm.DB {
	if scope == model.ResourceScopeUser {
		return query.Where("scope = ? AND user_id = ?", scope, owner)
	}
	return query.Where("scope = ? AND organization_id = ?", scope, owner)
}

func (s *LLMService) listTokens(scope string, owner int64) ([]TokenView, error) {
	var tokens []model.APIToken
	if err := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).
		Order("created_at DESC").Find(&tokens).Error; err != nil {
		return nil, err
	}
	return s.tokenViews(tokens), nil
}

// tokenViews expands stored tokens into their API shape and attaches the
// creator and department names. Names are looked up in batches so listing a
// whole page of tokens stays at a constant number of queries.
func (s *LLMService) tokenViews(tokens []model.APIToken) []TokenView {
	userIDs := make([]int64, 0, len(tokens))
	unitIDs := make([]int64, 0, len(tokens))
	seenUsers := make(map[int64]struct{}, len(tokens))
	seenUnits := make(map[int64]struct{}, len(tokens))
	for _, token := range tokens {
		if token.UserID > 0 {
			if _, ok := seenUsers[token.UserID]; !ok {
				seenUsers[token.UserID] = struct{}{}
				userIDs = append(userIDs, token.UserID)
			}
		}
		if token.UnitID > 0 {
			if _, ok := seenUnits[token.UnitID]; !ok {
				seenUnits[token.UnitID] = struct{}{}
				unitIDs = append(unitIDs, token.UnitID)
			}
		}
	}
	users := make(map[int64]model.User, len(userIDs))
	if len(userIDs) > 0 {
		var rows []model.User
		if err := s.db.Select("id", "username", "display_name").Where("id IN ?", userIDs).Find(&rows).Error; err != nil {
			rows = nil
		}
		for _, user := range rows {
			users[user.ID] = user
		}
	}
	units := make(map[int64]model.OrganizationUnit, len(unitIDs))
	if len(unitIDs) > 0 {
		var rows []model.OrganizationUnit
		if err := s.db.Select("id", "name").Where("id IN ?", unitIDs).Find(&rows).Error; err != nil {
			rows = nil
		}
		for _, unit := range rows {
			units[unit.ID] = unit
		}
	}
	views := make([]TokenView, 0, len(tokens))
	caps := s.tokenParentCaps(tokens)
	for i := range tokens {
		view := tokenView(&tokens[i])
		view.EffectiveRPM, view.EffectiveTPM = effectiveTokenLimits(&tokens[i], caps[tokens[i].ID][0], caps[tokens[i].ID][1])
		if user, ok := users[view.UserID]; ok {
			view.UserName = user.Username
			view.UserDisplayName = user.DisplayName
		}
		if unit, ok := units[view.UnitID]; ok {
			view.UnitName = unit.Name
		}
		views = append(views, view)
	}
	return views
}

// tokenParentCaps resolves the highest limit each listed token may use. A
// personal key follows the personal default; an organization key is capped by
// both the tenant limit and the member that bills for it, so the smaller value
// wins; platform keys have no parent, which an empty entry means.
func (s *LLMService) tokenParentCaps(tokens []model.APIToken) map[int64][2]int {
	caps := make(map[int64][2]int, len(tokens))
	userRPM, userTPM := s.settings.UserDefaultRPM(), s.settings.UserDefaultTPM()
	seenOrgs := make(map[int64]struct{})
	orgIDs := make([]int64, 0)
	for _, token := range tokens {
		switch token.Scope {
		case model.ResourceScopeUser:
			caps[token.ID] = [2]int{userRPM, userTPM}
		case model.ResourceScopeOrg:
			if _, ok := seenOrgs[token.OrganizationID]; !ok {
				seenOrgs[token.OrganizationID] = struct{}{}
				orgIDs = append(orgIDs, token.OrganizationID)
			}
		}
	}
	if len(orgIDs) == 0 {
		return caps
	}
	var orgs []model.Organization
	if err := s.db.Select("id", "rpm", "tpm").Where("id IN ?", orgIDs).Find(&orgs).Error; err != nil {
		orgs = nil
	}
	orgByID := make(map[int64]model.Organization, len(orgs))
	for _, org := range orgs {
		orgByID[org.ID] = org
	}
	var members []model.OrganizationMember
	if err := s.db.Select("organization_id", "user_id", "rpm", "tpm").
		Where("organization_id IN ? AND status = ?", orgIDs, model.MemberStatusActive).
		Find(&members).Error; err != nil {
		members = nil
	}
	memberByKey := make(map[[2]int64]model.OrganizationMember, len(members))
	for _, member := range members {
		memberByKey[[2]int64{member.OrganizationID, member.UserID}] = member
	}
	for _, token := range tokens {
		if token.Scope != model.ResourceScopeOrg {
			continue
		}
		org := orgByID[token.OrganizationID]
		orgRPM, orgTPM := s.tenantEffectiveLimits(&org)
		rpm, tpm := orgRPM, orgTPM
		if member, ok := memberByKey[[2]int64{token.OrganizationID, token.BillingUserID}]; ok {
			rpm, tpm = memberEffectiveLimits(&member, orgRPM, orgTPM)
		}
		caps[token.ID] = [2]int{rpm, tpm}
	}
	return caps
}

// effectiveTokenLimits returns the limit a token actually uses: the smaller of
// its configured value and the parent cap. A zero configured value inherits the
// cap; a zero cap means the token has no parent and stays unlimited.
func effectiveTokenLimits(token *model.APIToken, capRPM, capTPM int) (int, int) {
	rpm, tpm := capRPM, capTPM
	if token.RPM > 0 && (rpm == 0 || token.RPM < rpm) {
		rpm = token.RPM
	}
	if token.TPM > 0 && (tpm == 0 || token.TPM < tpm) {
		tpm = token.TPM
	}
	return rpm, tpm
}

func (s *LLMService) tokenView(token *model.APIToken) TokenView {
	return s.tokenViews([]model.APIToken{*token})[0]
}

func (s *LLMService) CreateToken(actor *model.User, orgID int64, input TokenInput, meta RequestMeta) (*TokenCreatedView, error) {
	scope, owner, err := s.managementScope(actor, orgID)
	if err != nil {
		return nil, err
	}
	return s.createToken(actor, scope, owner, input, meta)
}

func (s *LLMService) CreateUserToken(actor *model.User, input TokenInput, meta RequestMeta) (*TokenCreatedView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.createToken(actor, scope, owner, input, meta)
}

func (s *LLMService) createToken(actor *model.User, scope string, owner int64, input TokenInput, meta RequestMeta) (*TokenCreatedView, error) {
	input, err := normalizeTokenInput(input)
	if err != nil {
		return nil, err
	}
	if input.Free && scope != model.ResourceScopePlatform {
		return nil, NewFieldError(400, "invalid_free_token", "Only platform tokens can be marked free", map[string]string{"free": "Free tokens are configured by the platform administrator"})
	}
	billingUserID, err := s.resolveBillingUser(scope, owner, actor, input.BillingUserID, 0)
	if err != nil {
		return nil, err
	}
	if err := s.validateTokenTraffic(scope, owner, billingUserID, input.RPM, input.TPM); err != nil {
		return nil, err
	}
	unitID := int64(0)
	organizationID := int64(0)
	if scope == model.ResourceScopeOrg {
		organizationID = owner
		// Record the creator's department on the key, so the organization can
		// later attribute spend without depending on the membership row.
		var member model.OrganizationMember
		if err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", owner, actor.ID, model.MemberStatusActive).
			First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrInvalidBillingUser
			}
			return nil, err
		}
		if member.UnitID != nil && *member.UnitID > 0 {
			unitID = *member.UnitID
		}
	}
	raw := tokenKeyPrefix + mustRandomToken(tokenKeyBytes)
	token := model.APIToken{
		Scope:          scope,
		OrganizationID: organizationID,
		UnitID:         unitID,
		UserID:         actor.ID,
		BillingUserID:  billingUserID,
		Name:           input.Name,
		KeyHash:        security.SHA256Hex(raw),
		KeyPrefix:      raw[:tokenDisplayKeyPrefix],
		RPM:            input.RPM,
		TPM:            input.TPM,
		DailyLimit:     input.DailyLimit,
		Free:           input.Free,
		AllowedModels:  encodeAllowedModels(input.AllowedModels),
		Status:         model.TokenStatusActive,
	}
	if input.ExpiresDays > 0 {
		expires := time.Now().Add(time.Duration(input.ExpiresDays) * 24 * time.Hour)
		token.ExpiresAt = &expires
	}
	if err := s.db.Create(&token).Error; err != nil {
		return nil, err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.create", "token", itoa(token.ID), map[string]any{
		"name": token.Name, "rpm": token.RPM, "tpm": token.TPM, "daily_limit": token.DailyLimit,
		"free": token.Free, "billing_user_id": token.BillingUserID,
		"unit_id": token.UnitID,
	}, meta)
	return &TokenCreatedView{Token: s.tokenView(&token), Key: raw}, nil
}

func (s *LLMService) UpdateToken(actor *model.User, orgID, tokenID int64, input TokenInput, meta RequestMeta) (*TokenView, error) {
	scope, owner, err := s.managementScope(actor, orgID)
	if err != nil {
		return nil, err
	}
	return s.updateToken(actor, scope, owner, tokenID, input, meta)
}

func (s *LLMService) UpdateUserToken(actor *model.User, tokenID int64, input TokenInput, meta RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.updateToken(actor, scope, owner, tokenID, input, meta)
}

func (s *LLMService) updateToken(actor *model.User, scope string, owner, tokenID int64, input TokenInput, meta RequestMeta) (*TokenView, error) {
	input, err := normalizeTokenInput(input)
	if err != nil {
		return nil, err
	}
	if input.Free && scope != model.ResourceScopePlatform {
		return nil, NewFieldError(400, "invalid_free_token", "Only platform tokens can be marked free", map[string]string{"free": "Free tokens are configured by the platform administrator"})
	}
	var token model.APIToken
	if err := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	billingUserID, err := s.resolveBillingUser(scope, owner, actor, input.BillingUserID, token.BillingUserID)
	if err != nil {
		return nil, err
	}
	if err := s.validateTokenTraffic(scope, owner, billingUserID, input.RPM, input.TPM); err != nil {
		return nil, err
	}
	err = s.db.Model(&token).Updates(map[string]any{
		"name":            input.Name,
		"rpm":             input.RPM,
		"tpm":             input.TPM,
		"daily_limit":     input.DailyLimit,
		"free":            input.Free,
		"billing_user_id": billingUserID,
		"allowed_models":  encodeAllowedModels(input.AllowedModels),
	}).Error
	if err != nil {
		return nil, err
	}
	token.Name = input.Name
	token.RPM = input.RPM
	token.TPM = input.TPM
	token.DailyLimit = input.DailyLimit
	token.Free = input.Free
	token.BillingUserID = billingUserID
	token.AllowedModels = encodeAllowedModels(input.AllowedModels)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.update", "token", itoa(token.ID), map[string]any{
		"name": token.Name, "rpm": token.RPM, "tpm": token.TPM, "daily_limit": token.DailyLimit,
		"billing_user_id": token.BillingUserID,
	}, meta)
	view := s.tokenView(&token)
	return &view, nil
}

// DeleteToken permanently removes an organization or platform token.
func (s *LLMService) DeleteToken(actor *model.User, orgID, tokenID int64, meta RequestMeta) error {
	scope, owner, err := s.managementScope(actor, orgID)
	if err != nil {
		return err
	}
	return s.deleteToken(actor, scope, owner, tokenID, meta)
}

// DeleteUserToken permanently removes one of the caller's personal tokens.
func (s *LLMService) DeleteUserToken(actor *model.User, tokenID int64, meta RequestMeta) error {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return err
	}
	return s.deleteToken(actor, scope, owner, tokenID, meta)
}

func (s *LLMService) deleteToken(actor *model.User, scope string, owner, tokenID int64, meta RequestMeta) error {
	var token model.APIToken
	if err := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if err := s.db.Delete(&token).Error; err != nil {
		return err
	}
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.delete", "token", itoa(token.ID), map[string]any{
		"name": token.Name,
	}, meta)
	return nil
}

// SetTokenStatus disables or re-enables an organization or platform token.
// Disabling keeps the key and its history but makes every call fail until it
// is enabled again.
func (s *LLMService) SetTokenStatus(actor *model.User, orgID, tokenID int64, disabled bool, meta RequestMeta) (*TokenView, error) {
	scope, owner, err := s.managementScope(actor, orgID)
	if err != nil {
		return nil, err
	}
	return s.setTokenStatus(actor, scope, owner, tokenID, disabled, meta)
}

// SetUserTokenStatus disables or re-enables one of the caller's personal tokens.
func (s *LLMService) SetUserTokenStatus(actor *model.User, tokenID int64, disabled bool, meta RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.setTokenStatus(actor, scope, owner, tokenID, disabled, meta)
}

func (s *LLMService) setTokenStatus(actor *model.User, scope string, owner, tokenID int64, disabled bool, meta RequestMeta) (*TokenView, error) {
	var token model.APIToken
	if err := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if token.Status == model.TokenStatusRevoked {
		return nil, NewFieldError(409, "token_revoked", "A revoked token cannot be enabled", map[string]string{"status": "This token has been revoked"})
	}
	status := model.TokenStatusActive
	action := "token.enable"
	if disabled {
		status = model.TokenStatusDisabled
		action = "token.disable"
	}
	if token.Status != status {
		if err := s.db.Model(&token).Update("status", status).Error; err != nil {
			return nil, err
		}
		token.Status = status
		s.audit.Record(actor, s.orgPtr(scope, owner), action, "token", itoa(token.ID), map[string]any{
			"name": token.Name,
		}, meta)
	}
	view := s.tokenView(&token)
	return &view, nil
}

// resolveBillingUser validates the member whose allocations pay for an
// organization token. Personal and platform tokens never have one. An empty
// request keeps the existing member on update and otherwise falls back to the
// creator.
func (s *LLMService) resolveBillingUser(scope string, owner int64, actor *model.User, requested, existing int64) (int64, error) {
	if scope != model.ResourceScopeOrg {
		return 0, nil
	}
	candidate := requested
	if candidate == 0 {
		candidate = existing
	}
	if candidate == 0 {
		candidate = actor.ID
	}
	var count int64
	if err := s.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND user_id = ? AND status = ?", owner, candidate, model.MemberStatusActive).
		Count(&count).Error; err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, ErrInvalidBillingUser
	}
	return candidate, nil
}

func normalizeTokenInput(input TokenInput) (TokenInput, error) {
	input.Name = normalizeName(input.Name, maxTokenNameLen)
	if length := len([]rune(input.Name)); length < 1 || length > maxTokenNameLen {
		return input, NewFieldError(400, "invalid_token_name", "Token name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	if input.RPM < 0 || input.RPM > maxTokenRPM {
		return input, NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; 0 inherits the parent limit"})
	}
	if input.TPM < 0 || input.TPM > maxTokenTPM {
		return input, NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; 0 inherits the parent limit"})
	}
	if input.DailyLimit < 0 || input.DailyLimit > maxTokenDailyLimit {
		return input, NewFieldError(400, "invalid_daily_limit", "Daily limit must be between 0 and 1000000", map[string]string{"daily_limit": "Use 0-1000000 requests per day"})
	}
	if input.ExpiresDays < 0 || input.ExpiresDays > maxTokenExpiryDays {
		return input, NewFieldError(400, "invalid_expiry", "Expiry must be between 0 and 365 days", map[string]string{"expires_days": "Use 0-365 days"})
	}
	if input.BillingUserID < 0 {
		return input, ErrInvalidBillingUser
	}
	if len(input.AllowedModels) > maxAllowedModels {
		return input, NewFieldError(400, "too_many_models", "At most 50 models can be allowed", map[string]string{"allowed_models": "Select at most 50 models"})
	}
	allowed := make([]string, 0, len(input.AllowedModels))
	seen := make(map[string]struct{}, len(input.AllowedModels))
	for _, name := range input.AllowedModels {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !modelNamePattern.MatchString(name) {
			return input, NewFieldError(400, "invalid_allowed_model", "Allowed model name is invalid", map[string]string{"allowed_models": fmt.Sprintf("%q is not a valid model name", name)})
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		allowed = append(allowed, name)
	}
	input.AllowedModels = allowed
	return input, nil
}

func tokenView(token *model.APIToken) TokenView {
	used := token.DailyUsedCount
	if token.DailyUsedDate != time.Now().UTC().Format("2006-01-02") {
		used = 0
	}
	return TokenView{
		ID:             token.ID,
		Scope:          token.Scope,
		OrganizationID: token.OrganizationID,
		UnitID:         token.UnitID,
		UserID:         token.UserID,
		BillingUserID:  token.BillingUserID,
		Name:           token.Name,
		KeyPrefix:      token.KeyPrefix,
		RPM:            token.RPM,
		TPM:            token.TPM,
		DailyLimit:     token.DailyLimit,
		Free:           token.Free,
		AllowedModels:  decodeAllowedModels(token.AllowedModels),
		Status:         token.Status,
		ExpiresAt:      token.ExpiresAt,
		LastUsedAt:     token.LastUsedAt,
		DailyUsedCount: used,
		CreatedAt:      token.CreatedAt,
	}
}

func encodeAllowedModels(models []string) string {
	if len(models) == 0 {
		return ""
	}
	raw, err := json.Marshal(models)
	if err != nil {
		return ""
	}
	return string(raw)
}

func decodeAllowedModels(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var models []string
	if err := json.Unmarshal([]byte(raw), &models); err != nil {
		return []string{}
	}
	return models
}

func mustRandomToken(n int) string {
	value, err := security.RandomToken(n)
	if err != nil {
		panic(fmt.Sprintf("generate token: %v", err))
	}
	return value
}

// ResolveToken validates a raw API token presented on the OpenAI-compatible endpoint.
func (s *LLMService) ResolveToken(raw string) (*model.APIToken, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, tokenKeyPrefix) || len(raw) < 20 {
		return nil, ErrInvalidToken
	}
	var token model.APIToken
	if err := s.db.Where("key_hash = ?", security.SHA256Hex(raw)).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}
	if token.Status != model.TokenStatusActive {
		return nil, ErrInvalidToken
	}
	if token.Trial {
		// Legacy trial keys were retired when trial limits moved to the
		// operations settings. Rejecting them keeps a previously issued key
		// from bypassing the trial's sign-in and quota rules.
		return nil, ErrInvalidToken
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, ErrInvalidToken
	}
	return &token, nil
}

// ConsumeToken enforces and records the token's daily request limit.
func (s *LLMService) ConsumeToken(tokenID int64) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var token model.APIToken
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&token, tokenID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidToken
			}
			return err
		}
		today := time.Now().UTC().Format("2006-01-02")
		used := 0
		if token.DailyUsedDate == today {
			used = token.DailyUsedCount
		}
		if token.DailyLimit > 0 && used >= token.DailyLimit {
			return ErrTokenQuota
		}
		now := time.Now()
		return tx.Model(&token).Updates(map[string]any{
			"daily_used_date":  today,
			"daily_used_count": used + 1,
			"last_used_at":     now,
		}).Error
	})
}

// ResolveUserToken returns an active personal token owned by the caller. The
// console trial uses its identifier so the raw key never has to be stored in
// the browser.
func (s *LLMService) ResolveUserToken(userID, tokenID int64) (*model.APIToken, error) {
	if userID == 0 || tokenID == 0 {
		return nil, ErrInvalidToken
	}
	var token model.APIToken
	err := applyTokenScope(s.db.Model(&model.APIToken{}), model.TokenScopeUser, userID).
		Where("id = ? AND status = ?", tokenID, model.TokenStatusActive).
		First(&token).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, ErrInvalidToken
	}
	return &token, nil
}

// ResolveTokenModel finds a platform model this token may call. Channels and
// models are administrator-managed platform resources, so every token scope
// resolves against the same catalog. A model served by several channels uses
// the highest-priority active channel.
func (s *LLMService) ResolveTokenModel(token *model.APIToken, name string) (*model.Model, *model.Channel, error) {
	nameKey := strings.ToLower(strings.TrimSpace(name))
	if nameKey == "" {
		return nil, nil, ErrModelUnavailable
	}
	var item model.Model
	err := s.db.Where("name_key = ? AND scope = ? AND status = ?",
		nameKey, model.ResourceScopePlatform, model.ResourceStatusActive).First(&item).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrModelUnavailable
		}
		return nil, nil, err
	}
	allowed := decodeAllowedModels(token.AllowedModels)
	if len(allowed) > 0 {
		permitted := false
		for _, name := range allowed {
			if strings.EqualFold(name, item.NameKey) {
				permitted = true
				break
			}
		}
		if !permitted {
			return nil, nil, ErrModelUnavailable
		}
	}
	channel, err := s.SelectChannelForModel(item.ID)
	if err != nil {
		return nil, nil, err
	}
	return &item, channel, nil
}
