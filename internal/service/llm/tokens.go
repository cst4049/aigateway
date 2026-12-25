package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"org-portal/internal/cache"
	"org-portal/internal/model"
	"org-portal/internal/security"
	"org-portal/internal/service/common"
	settingspkg "org-portal/internal/service/settings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxTokenNameLen       = 64
	maxTokenRPM           = settingspkg.MaxTrafficRPM
	maxTokenTPM           = settingspkg.MaxTrafficTPM
	maxAllowedModels      = 50
	maxTokenExpiryDays    = 365
	tokenKeyPrefix        = "sk-"
	tokenKeyBytes         = 32
	tokenDisplayKeyPrefix = 11
)

// ListOrgTokens lists organization API keys. Managers see every key unless
// mineOnly is set; members always see only the keys they created, because the
// member view is isolated to the caller's own resources.
func (s *Service) ListOrgTokens(actor *model.User, orgID int64, mineOnly bool) ([]TokenView, error) {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return nil, err
	}
	query := applyTokenScope(s.db.Model(&model.APIToken{}), model.ResourceScopeOrg, orgID)
	if mineOnly || !manager {
		query = query.Where("user_id = ?", actor.ID)
	}
	return s.listTokensQuery(query)
}

// orgTokenAccess checks an organization membership for API-key operations.
// Managers may manage every key in the organization; members manage only their
// own keys, which bill to their own allowance.
func (s *Service) orgTokenAccess(actor *model.User, orgID int64) (bool, error) {
	if actor == nil || orgID <= 0 {
		return false, common.ErrForbidden
	}
	_, member, err := s.orgs.Access(actor.ID, orgID)
	if err != nil {
		return false, err
	}
	return model.OrgRoleRank(member.Role) >= model.OrgRoleRank(model.OrgRoleAdmin), nil
}

func (s *Service) ListUserTokens(actor *model.User) ([]TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.listTokens(scope, owner)
}

// applyTokenScope limits a token query to one API token space. Organization
// keys carry their organization id; keys without one belong to a user's
// personal account.
func applyTokenScope(query *gorm.DB, scope string, owner int64) *gorm.DB {
	switch scope {
	case model.ResourceScopeUser:
		return query.Where("organization_id = 0 AND user_id = ?", owner)
	case model.ResourceScopeOrg:
		return query.Where("organization_id = ?", owner)
	default:
		return query.Where("1 = 0")
	}
}

func (s *Service) listTokens(scope string, owner int64) ([]TokenView, error) {
	return s.listTokensQuery(applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner))
}

func (s *Service) listTokensQuery(query *gorm.DB) ([]TokenView, error) {
	var tokens []model.APIToken
	if err := query.Order("created_at DESC").Find(&tokens).Error; err != nil {
		return nil, err
	}
	views := s.tokenViews(tokens)
	for i := range tokens {
		views[i].Key = s.openTokenKey(tokens[i].KeyEncrypted)
	}
	return views, nil
}

// openTokenKey decrypts a stored API key for list display. Rows created before
// encrypted storage was introduced, or rows encrypted under a previous
// deployment secret, have no recoverable raw value and yield an empty string.
func (s *Service) openTokenKey(encrypted string) string {
	if encrypted == "" || s.box == nil {
		return ""
	}
	raw, err := s.box.Open(encrypted)
	if err != nil {
		return ""
	}
	return raw
}

// tokenViews expands stored tokens into their API shape and attaches the
// creator and current department names. Names are looked up in batches so
// listing a whole page of tokens stays at a constant number of queries.
func (s *Service) tokenViews(tokens []model.APIToken) []TokenView {
	userIDs := make([]int64, 0, len(tokens))
	seenUsers := make(map[int64]struct{}, len(tokens))
	for _, token := range tokens {
		if token.UserID > 0 {
			if _, ok := seenUsers[token.UserID]; !ok {
				seenUsers[token.UserID] = struct{}{}
				userIDs = append(userIDs, token.UserID)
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
	units := s.currentMemberUnits(memberPairs(tokens))
	views := make([]TokenView, 0, len(tokens))
	tokenIDs := make([]int64, 0, len(tokens))
	for i := range tokens {
		tokenIDs = append(tokenIDs, tokens[i].ID)
	}
	limits := s.tokenTrafficMap(tokenIDs)
	caps := s.tokenParentCaps(tokens)
	for i := range tokens {
		view := tokenView(&tokens[i])
		limit := limits[tokens[i].ID]
		view.RPM = limit.RPM
		view.TPM = limit.TPM
		view.EffectiveRPM, view.EffectiveTPM = effectiveTokenLimits(limit, caps[tokens[i].ID][0], caps[tokens[i].ID][1])
		if user, ok := users[view.UserID]; ok {
			view.UserName = user.Username
			view.UserDisplayName = user.DisplayName
		}
		if tokens[i].OrganizationID > 0 {
			if unit, ok := units[[2]int64{tokens[i].OrganizationID, tokens[i].UserID}]; ok {
				view.UnitID = unit.ID
				view.UnitCode = unit.Code
				view.UnitName = unit.Name
			}
		}
		views = append(views, view)
	}
	return views
}

// memberUnit is the current department of an active organization member.
type memberUnit struct {
	ID   int64
	Code string
	Name string
}

// memberPairs returns the distinct (organization_id, user_id) pairs whose
// current department organization tokens need.
func memberPairs(tokens []model.APIToken) [][2]int64 {
	pairs := make([][2]int64, 0, len(tokens))
	seen := make(map[[2]int64]struct{}, len(tokens))
	for _, token := range tokens {
		if token.OrganizationID <= 0 || token.UserID <= 0 {
			continue
		}
		pair := [2]int64{token.OrganizationID, token.UserID}
		if _, ok := seen[pair]; ok {
			continue
		}
		seen[pair] = struct{}{}
		pairs = append(pairs, pair)
	}
	return pairs
}

// currentMemberUnits resolves the current department of active organization
// members keyed by (organization_id, user_id). Departments are never stored on
// API keys, so a member moving departments is reflected immediately. Redis is
// consulted first and PostgreSQL fills any misses, then warms the cache.
func (s *Service) currentMemberUnits(pairs [][2]int64) map[[2]int64]memberUnit {
	units := make(map[[2]int64]memberUnit, len(pairs))
	requested := make(map[[2]int64]struct{}, len(pairs))
	unique := make([][2]int64, 0, len(pairs))
	for _, pair := range pairs {
		if pair[0] <= 0 || pair[1] <= 0 {
			continue
		}
		if _, ok := requested[pair]; ok {
			continue
		}
		requested[pair] = struct{}{}
		unique = append(unique, pair)
	}
	if len(unique) == 0 {
		return units
	}
	cached := s.unitCache.GetMany(unique)
	missing := make([][2]int64, 0, len(unique))
	for _, pair := range unique {
		if unit, ok := cached[pair]; ok && unit.ID > 0 {
			units[pair] = memberUnit{ID: unit.ID, Code: unit.Code, Name: unit.Name}
			continue
		}
		missing = append(missing, pair)
	}
	if len(missing) == 0 {
		return units
	}
	orgIDs := make([]int64, 0, len(missing))
	userIDs := make([]int64, 0, len(missing))
	seenOrgs := make(map[int64]struct{}, len(missing))
	seenUsers := make(map[int64]struct{}, len(missing))
	for _, pair := range missing {
		if _, ok := seenOrgs[pair[0]]; !ok {
			seenOrgs[pair[0]] = struct{}{}
			orgIDs = append(orgIDs, pair[0])
		}
		if _, ok := seenUsers[pair[1]]; !ok {
			seenUsers[pair[1]] = struct{}{}
			userIDs = append(userIDs, pair[1])
		}
	}
	var rows []struct {
		OrganizationID int64
		UserID         int64
		UnitID         int64
		UnitCode       string
		UnitName       string
	}
	if err := s.db.Table("organization_members AS m").
		Select("m.organization_id, m.user_id, m.unit_id, ou.code AS unit_code, ou.name AS unit_name").
		Joins("JOIN organization_units AS ou ON ou.id = m.unit_id AND ou.organization_id = m.organization_id").
		Where("m.status = ? AND m.organization_id IN ? AND m.user_id IN ?", model.MemberStatusActive, orgIDs, userIDs).
		Scan(&rows).Error; err != nil {
		return units
	}
	toCache := make(map[[2]int64]cache.MemberUnit, len(rows))
	for _, row := range rows {
		pair := [2]int64{row.OrganizationID, row.UserID}
		if _, ok := requested[pair]; !ok {
			continue
		}
		units[pair] = memberUnit{ID: row.UnitID, Code: row.UnitCode, Name: row.UnitName}
		toCache[pair] = cache.MemberUnit{ID: row.UnitID, Code: row.UnitCode, Name: row.UnitName}
	}
	s.unitCache.SetMany(toCache)
	return units
}

// tokenParentCaps resolves the highest limit each listed token may use. A
// personal key follows its owner's personal account limit (an explicit user
// limit or the global personal default); an organization key is capped by both
// the tenant limit and its creator's member limit, so the smaller value wins.
func (s *Service) tokenParentCaps(tokens []model.APIToken) map[int64][2]int {
	caps := make(map[int64][2]int, len(tokens))
	seenUsers := make(map[int64]struct{})
	userIDs := make([]int64, 0)
	seenOrgs := make(map[int64]struct{})
	orgIDs := make([]int64, 0)
	for _, token := range tokens {
		if token.OrganizationID > 0 {
			if _, ok := seenOrgs[token.OrganizationID]; !ok {
				seenOrgs[token.OrganizationID] = struct{}{}
				orgIDs = append(orgIDs, token.OrganizationID)
			}
			continue
		}
		if token.UserID > 0 {
			if _, ok := seenUsers[token.UserID]; !ok {
				seenUsers[token.UserID] = struct{}{}
				userIDs = append(userIDs, token.UserID)
			}
		}
	}
	if len(userIDs) > 0 {
		var limits []model.TrafficUser
		if err := s.db.Where("org_id = 0 AND enabled = ? AND user_id IN ?", true, userIDs).
			Find(&limits).Error; err == nil {
			limitByUser := make(map[int64]model.TrafficUser, len(limits))
			for _, limit := range limits {
				limitByUser[limit.UserID] = limit
			}
			for _, token := range tokens {
				if token.OrganizationID > 0 {
					continue
				}
				limit := limitByUser[token.UserID]
				rpm, tpm := s.resolvePersonalLimits(limit.RPM, limit.TPM)
				caps[token.ID] = [2]int{rpm, tpm}
			}
		}
	}
	if len(orgIDs) == 0 {
		return caps
	}
	var orgLimits []model.TrafficOrg
	if err := s.db.Where("org_id IN ? AND enabled = ?", orgIDs, true).Find(&orgLimits).Error; err != nil {
		orgLimits = nil
	}
	orgByID := make(map[int64]model.TrafficOrg, len(orgLimits))
	for _, org := range orgLimits {
		orgByID[org.OrganizationID] = org
	}
	var memberLimits []model.TrafficUser
	if err := s.db.Table("traffic_users AS t").
		Select("t.*").
		Joins("JOIN organization_members AS m ON m.organization_id = t.org_id AND m.user_id = t.user_id").
		Where("t.org_id IN ? AND t.enabled = ? AND m.status = ?", orgIDs, true, model.MemberStatusActive).
		Find(&memberLimits).Error; err != nil {
		memberLimits = nil
	}
	memberByKey := make(map[[2]int64]model.TrafficUser, len(memberLimits))
	for _, member := range memberLimits {
		memberByKey[[2]int64{member.OrganizationID, member.UserID}] = member
	}
	for _, token := range tokens {
		if token.OrganizationID == 0 {
			continue
		}
		org := orgByID[token.OrganizationID]
		orgRPM, orgTPM := s.resolveTenantLimits(org.RPM, org.TPM)
		rpm, tpm := orgRPM, orgTPM
		if member, ok := memberByKey[[2]int64{token.OrganizationID, token.UserID}]; ok {
			rpm, tpm = memberEffectiveLimits(member.RPM, member.TPM, orgRPM, orgTPM)
		}
		caps[token.ID] = [2]int{rpm, tpm}
	}
	return caps
}

// tokenTrafficMap loads the traffic-control limits for a set of keys. A key
// without an enabled row has no limit of its own and inherits its parent's.
func (s *Service) tokenTrafficMap(tokenIDs []int64) map[int64]model.TrafficToken {
	limits := make(map[int64]model.TrafficToken, len(tokenIDs))
	if len(tokenIDs) == 0 {
		return limits
	}
	var rows []model.TrafficToken
	if err := s.db.Where("token_id IN ? AND enabled = ?", tokenIDs, true).Find(&rows).Error; err != nil {
		return limits
	}
	for _, row := range rows {
		limits[row.TokenID] = row
	}
	return limits
}

// TokenTrafficLimits returns the limits traffic control configured for one
// key. A missing or disabled row means the key has no limit of its own.
func (s *Service) TokenTrafficLimits(tokenID int64) model.TrafficToken {
	if limit, ok := s.limitCache.GetToken(tokenID); ok {
		return model.TrafficToken{TokenID: tokenID, RPM: limit.RPM, TPM: limit.TPM, Enabled: true}
	}
	var limit model.TrafficToken
	if err := s.db.Where("token_id = ? AND enabled = ?", tokenID, true).First(&limit).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			s.limitCache.SetToken(tokenID, cache.TrafficLimit{})
		}
		return model.TrafficToken{TokenID: tokenID}
	}
	s.limitCache.SetToken(tokenID, cache.TrafficLimit{RPM: limit.RPM, TPM: limit.TPM})
	return limit
}

// effectiveTokenLimits returns the limit a token actually uses: the smaller of
// its configured value and the parent cap. A nil configured value inherits the
// cap; an explicit zero blocks the token; a zero cap means the parent already
// blocks it.
func effectiveTokenLimits(limit model.TrafficToken, capRPM, capTPM int) (int, int) {
	return minLimit(limit.RPM, capRPM), minLimit(limit.TPM, capTPM)
}

// minLimit combines one child limit with its parent cap: a nil child inherits
// the cap, an explicit zero blocks, and a positive value is capped by the
// parent.
func minLimit(limit *int, cap int) int {
	if cap <= 0 || limit == nil {
		return cap
	}
	if *limit < cap {
		return *limit
	}
	return cap
}

func (s *Service) tokenView(token *model.APIToken) TokenView {
	return s.tokenViews([]model.APIToken{*token})[0]
}

func (s *Service) CreateToken(actor *model.User, orgID int64, input TokenInput, meta common.RequestMeta) (*TokenCreatedView, error) {
	if _, err := s.orgTokenAccess(actor, orgID); err != nil {
		return nil, err
	}
	return s.createToken(actor, model.ResourceScopeOrg, orgID, input, meta)
}

func (s *Service) CreateUserToken(actor *model.User, input TokenInput, meta common.RequestMeta) (*TokenCreatedView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.createToken(actor, scope, owner, input, meta)
}

func (s *Service) createToken(actor *model.User, scope string, owner int64, input TokenInput, meta common.RequestMeta) (*TokenCreatedView, error) {
	input, err := normalizeTokenInput(input)
	if err != nil {
		return nil, err
	}
	if err := s.validateTokenTraffic(scope, owner, actor.ID, input.RPM, input.TPM); err != nil {
		return nil, err
	}
	organizationID := int64(0)
	if scope == model.ResourceScopeOrg {
		organizationID = owner
		// Ensure the creator is an active member. The department is derived on
		// read from the current membership so department moves take effect
		// without rewriting tokens.
		var member model.OrganizationMember
		if err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", owner, actor.ID, model.MemberStatusActive).
			First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, common.ErrInvalidBillingUser
			}
			return nil, err
		}
	}
	raw := tokenKeyPrefix + mustRandomToken(tokenKeyBytes)
	if s.box == nil {
		return nil, fmt.Errorf("token key encryption is unavailable")
	}
	sealedKey, err := s.box.Seal(raw)
	if err != nil {
		return nil, err
	}
	token := model.APIToken{
		OrganizationID: organizationID,
		UserID:         actor.ID,
		Name:           input.Name,
		KeyHash:        security.SHA256Hex(raw),
		KeyPrefix:      raw[:tokenDisplayKeyPrefix],
		KeyEncrypted:   sealedKey,
		AllowedModels:  encodeAllowedModels(input.AllowedModels),
		Status:         model.TokenStatusActive,
	}
	if input.ExpiresDays > 0 {
		expires := time.Now().Add(time.Duration(input.ExpiresDays) * 24 * time.Hour)
		token.ExpiresAt = &expires
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&token).Error; err != nil {
			return err
		}
		// Limits configured while creating the key live in traffic control, not
		// on the key itself. Any configured value (including an explicit zero
		// that blocks) creates the rule.
		if input.RPM != nil || input.TPM != nil {
			return tx.Create(&model.TrafficToken{
				OrganizationID: token.OrganizationID,
				UserID:         token.UserID,
				TokenID:        token.ID,
				RPM:            input.RPM,
				TPM:            input.TPM,
				Enabled:        true,
			}).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.limitCache.InvalidateToken(token.ID)
	view := s.tokenView(&token)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.create", map[string]any{
		"name": token.Name, "rpm": input.RPM, "tpm": input.TPM,
		"unit_id": view.UnitID,
	}, meta)
	return &TokenCreatedView{Token: view, Key: raw}, nil
}

func (s *Service) UpdateToken(actor *model.User, orgID, tokenID int64, input TokenInput, meta common.RequestMeta) (*TokenView, error) {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return nil, err
	}
	ownerUserID := int64(0)
	if !manager {
		ownerUserID = actor.ID
	}
	return s.updateToken(actor, model.ResourceScopeOrg, orgID, tokenID, ownerUserID, input, meta)
}

func (s *Service) UpdateUserToken(actor *model.User, tokenID int64, input TokenInput, meta common.RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.updateToken(actor, scope, owner, tokenID, 0, input, meta)
}

// SetTokenTraffic replaces the traffic-control limits of an organization key.
// Members may change only their own organization keys.
func (s *Service) SetTokenTraffic(actor *model.User, orgID, tokenID int64, rpm, tpm *int, meta common.RequestMeta) (*TokenView, error) {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return nil, err
	}
	ownerUserID := int64(0)
	if !manager {
		ownerUserID = actor.ID
	}
	return s.setTokenTraffic(actor, model.ResourceScopeOrg, orgID, tokenID, ownerUserID, rpm, tpm, meta)
}

// SetUserTokenTraffic replaces the traffic-control limits of one of the
// caller's personal keys.
func (s *Service) SetUserTokenTraffic(actor *model.User, tokenID int64, rpm, tpm *int, meta common.RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.setTokenTraffic(actor, scope, owner, tokenID, 0, rpm, tpm, meta)
}

func (s *Service) setTokenTraffic(actor *model.User, scope string, owner, tokenID, ownerUserID int64, rpm, tpm *int, meta common.RequestMeta) (*TokenView, error) {
	if rpm != nil && (*rpm < 0 || *rpm > maxTokenRPM) {
		return nil, common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; empty inherits the limit above, zero blocks calls"})
	}
	if tpm != nil && (*tpm < 0 || *tpm > maxTokenTPM) {
		return nil, common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; empty inherits the limit above, zero blocks calls"})
	}
	var token model.APIToken
	query := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID)
	if ownerUserID > 0 {
		query = query.Where("user_id = ?", ownerUserID)
	}
	if err := query.First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if err := s.validateTokenTraffic(scope, owner, token.UserID, rpm, tpm); err != nil {
		return nil, err
	}
	// A rule with every limit unset is the same as no rule: the key inherits
	// the limit above. Removing the row keeps the traffic-control list equal to
	// the rules a user explicitly created.
	if rpm == nil && tpm == nil {
		return s.deleteTokenTraffic(actor, scope, owner, token, meta)
	}
	limit := model.TrafficToken{
		OrganizationID: token.OrganizationID,
		UserID:         token.UserID,
		TokenID:        token.ID,
		RPM:            rpm,
		TPM:            tpm,
		Enabled:        true,
	}
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"org_id", "user_id", "rpm", "tpm", "enabled", "updated_at"}),
	}).Create(&limit).Error; err != nil {
		return nil, err
	}
	s.limitCache.InvalidateToken(token.ID)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.traffic", map[string]any{
		"rpm": rpm, "tpm": tpm,
	}, meta)
	view := s.tokenView(&token)
	return &view, nil
}

// DeleteTokenTraffic removes the explicit limits of one organization key.
func (s *Service) DeleteTokenTraffic(actor *model.User, orgID, tokenID int64, meta common.RequestMeta) (*TokenView, error) {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return nil, err
	}
	ownerUserID := int64(0)
	if !manager {
		ownerUserID = actor.ID
	}
	return s.deleteTokenTrafficByID(actor, model.ResourceScopeOrg, orgID, tokenID, ownerUserID, meta)
}

// DeleteUserTokenTraffic removes the explicit limits of one personal key.
func (s *Service) DeleteUserTokenTraffic(actor *model.User, tokenID int64, meta common.RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.deleteTokenTrafficByID(actor, scope, owner, tokenID, 0, meta)
}

func (s *Service) deleteTokenTrafficByID(actor *model.User, scope string, owner, tokenID, ownerUserID int64, meta common.RequestMeta) (*TokenView, error) {
	var token model.APIToken
	query := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID)
	if ownerUserID > 0 {
		query = query.Where("user_id = ?", ownerUserID)
	}
	if err := query.First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	return s.deleteTokenTraffic(actor, scope, owner, token, meta)
}

func (s *Service) deleteTokenTraffic(actor *model.User, scope string, owner int64, token model.APIToken, meta common.RequestMeta) (*TokenView, error) {
	var previous model.TrafficToken
	_ = s.db.Where("token_id = ?", token.ID).First(&previous).Error
	if err := s.db.Where("token_id = ?", token.ID).Delete(&model.TrafficToken{}).Error; err != nil {
		return nil, err
	}
	s.limitCache.InvalidateToken(token.ID)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.traffic_cleared", map[string]any{
		"rpm": previous.RPM, "tpm": previous.TPM,
	}, meta)
	view := s.tokenView(&token)
	return &view, nil
}

func (s *Service) updateToken(actor *model.User, scope string, owner, tokenID, ownerUserID int64, input TokenInput, meta common.RequestMeta) (*TokenView, error) {
	input, err := normalizeTokenInput(input)
	if err != nil {
		return nil, err
	}
	var token model.APIToken
	query := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID)
	if ownerUserID > 0 {
		query = query.Where("user_id = ?", ownerUserID)
	}
	if err := query.First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if scope == model.ResourceScopeOrg {
		var count int64
		if err := s.db.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND user_id = ? AND status = ?", owner, token.UserID, model.MemberStatusActive).
			Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, common.ErrInvalidBillingUser
		}
	}
	// Rate limits are owned by traffic control, so a key update never changes
	// them.
	err = s.db.Model(&token).Updates(map[string]any{
		"name":           input.Name,
		"allowed_models": encodeAllowedModels(input.AllowedModels),
	}).Error
	if err != nil {
		return nil, err
	}
	token.Name = input.Name
	token.AllowedModels = encodeAllowedModels(input.AllowedModels)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.update", map[string]any{
		"name": token.Name,
	}, meta)
	view := s.tokenView(&token)
	return &view, nil
}

// DeleteToken permanently removes an organization token. Members may delete
// only their own organization keys.
func (s *Service) DeleteToken(actor *model.User, orgID, tokenID int64, meta common.RequestMeta) error {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return err
	}
	ownerUserID := int64(0)
	if !manager {
		ownerUserID = actor.ID
	}
	return s.deleteToken(actor, model.ResourceScopeOrg, orgID, tokenID, ownerUserID, meta)
}

// DeleteUserToken permanently removes one of the caller's personal tokens.
func (s *Service) DeleteUserToken(actor *model.User, tokenID int64, meta common.RequestMeta) error {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return err
	}
	return s.deleteToken(actor, scope, owner, tokenID, 0, meta)
}

func (s *Service) deleteToken(actor *model.User, scope string, owner, tokenID, ownerUserID int64, meta common.RequestMeta) error {
	var token model.APIToken
	query := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID)
	if ownerUserID > 0 {
		query = query.Where("user_id = ?", ownerUserID)
	}
	if err := query.First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.ErrNotFound
		}
		return err
	}
	if err := s.db.Delete(&token).Error; err != nil {
		return err
	}
	if err := s.db.Where("token_id = ?", token.ID).Delete(&model.TrafficToken{}).Error; err != nil {
		return err
	}
	s.limitCache.InvalidateToken(token.ID)
	s.audit.Record(actor, s.orgPtr(scope, owner), "token.delete", map[string]any{
		"name": token.Name,
	}, meta)
	return nil
}

// SetTokenStatus disables or re-enables an organization token. Members may
// change only their own organization keys.
func (s *Service) SetTokenStatus(actor *model.User, orgID, tokenID int64, disabled bool, meta common.RequestMeta) (*TokenView, error) {
	manager, err := s.orgTokenAccess(actor, orgID)
	if err != nil {
		return nil, err
	}
	ownerUserID := int64(0)
	if !manager {
		ownerUserID = actor.ID
	}
	return s.setTokenStatus(actor, model.ResourceScopeOrg, orgID, tokenID, ownerUserID, disabled, meta)
}

// SetUserTokenStatus disables or re-enables one of the caller's personal tokens.
func (s *Service) SetUserTokenStatus(actor *model.User, tokenID int64, disabled bool, meta common.RequestMeta) (*TokenView, error) {
	scope, owner, err := personalScope(actor)
	if err != nil {
		return nil, err
	}
	return s.setTokenStatus(actor, scope, owner, tokenID, 0, disabled, meta)
}

func (s *Service) setTokenStatus(actor *model.User, scope string, owner, tokenID, ownerUserID int64, disabled bool, meta common.RequestMeta) (*TokenView, error) {
	var token model.APIToken
	query := applyTokenScope(s.db.Model(&model.APIToken{}), scope, owner).Where("id = ?", tokenID)
	if ownerUserID > 0 {
		query = query.Where("user_id = ?", ownerUserID)
	}
	if err := query.First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrNotFound
		}
		return nil, err
	}
	if token.Status == model.TokenStatusRevoked {
		return nil, common.NewFieldError(409, "token_revoked", "A revoked token cannot be enabled", map[string]string{"status": "This token has been revoked"})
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
		s.audit.Record(actor, s.orgPtr(scope, owner), action, map[string]any{
			"name": token.Name,
		}, meta)
	}
	view := s.tokenView(&token)
	return &view, nil
}

func normalizeTokenInput(input TokenInput) (TokenInput, error) {
	input.Name = normalizeName(input.Name, maxTokenNameLen)
	if length := len([]rune(input.Name)); length < 1 || length > maxTokenNameLen {
		return input, common.NewFieldError(400, "invalid_token_name", "Token name must be 1-64 characters", map[string]string{"name": "Use 1-64 characters"})
	}
	if input.RPM != nil && (*input.RPM < 0 || *input.RPM > maxTokenRPM) {
		return input, common.NewFieldError(400, "invalid_rpm", "Rate limit must be between 0 and 1000000", map[string]string{"rpm": "Use 0-1000000 requests per minute; empty inherits the limit above, zero blocks calls"})
	}
	if input.TPM != nil && (*input.TPM < 0 || *input.TPM > maxTokenTPM) {
		return input, common.NewFieldError(400, "invalid_tpm", "Token rate limit must be between 0 and 1000000000", map[string]string{"tpm": "Use 0-1000000000 tokens per minute; empty inherits the limit above, zero blocks calls"})
	}
	if input.ExpiresDays < 0 || input.ExpiresDays > maxTokenExpiryDays {
		return input, common.NewFieldError(400, "invalid_expiry", "Expiry must be between 0 and 365 days", map[string]string{"expires_days": "Use 0-365 days"})
	}
	if len(input.AllowedModels) > maxAllowedModels {
		return input, common.NewFieldError(400, "too_many_models", "At most 50 models can be allowed", map[string]string{"allowed_models": "Select at most 50 models"})
	}
	allowed := make([]string, 0, len(input.AllowedModels))
	seen := make(map[string]struct{}, len(input.AllowedModels))
	for _, name := range input.AllowedModels {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !modelNamePattern.MatchString(name) {
			return input, common.NewFieldError(400, "invalid_allowed_model", "Allowed model name is invalid", map[string]string{"allowed_models": fmt.Sprintf("%q is not a valid model name", name)})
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
	return TokenView{
		ID:             token.ID,
		OrganizationID: token.OrganizationID,
		UserID:         token.UserID,
		Name:           token.Name,
		KeyPrefix:      token.KeyPrefix,
		AllowedModels:  decodeAllowedModels(token.AllowedModels),
		Status:         token.Status,
		ExpiresAt:      token.ExpiresAt,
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
func (s *Service) ResolveToken(raw string) (*model.APIToken, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, tokenKeyPrefix) || len(raw) < 20 {
		return nil, common.ErrInvalidToken
	}
	var token model.APIToken
	if err := s.db.Where("key_hash = ?", security.SHA256Hex(raw)).First(&token).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrInvalidToken
		}
		return nil, err
	}
	if token.Status != model.TokenStatusActive {
		return nil, common.ErrInvalidToken
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, common.ErrInvalidToken
	}
	return &token, nil
}

// tokenScope resolves the token's resource space from its organization.
// Organization keys belong to their organization; keys without one belong to
// the creator's personal account.
func (s *Service) tokenScope(token *model.APIToken) (string, error) {
	if token == nil {
		return "", common.ErrInvalidToken
	}
	if token.OrganizationID > 0 {
		return model.ResourceScopeOrg, nil
	}
	return model.ResourceScopeUser, nil
}

// ResolveUserToken returns an active personal token owned by the caller. The
// console trial uses its identifier so the raw key never has to be stored in
// the browser.
func (s *Service) ResolveUserToken(userID, tokenID int64) (*model.APIToken, error) {
	if userID == 0 || tokenID == 0 {
		return nil, common.ErrInvalidToken
	}
	var token model.APIToken
	err := applyTokenScope(s.db.Model(&model.APIToken{}), model.ResourceScopeUser, userID).
		Where("id = ? AND status = ?", tokenID, model.TokenStatusActive).
		First(&token).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrInvalidToken
		}
		return nil, err
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, common.ErrInvalidToken
	}
	return &token, nil
}

// ResolveMemberToken returns an active organization token created by the
// caller in the given organization. Member chat uses its identifier so the raw
// key never has to be stored in the browser, and one member can never run a
// chat on another member's key.
func (s *Service) ResolveMemberToken(userID, orgID, tokenID int64) (*model.APIToken, error) {
	if userID == 0 || orgID == 0 || tokenID == 0 {
		return nil, common.ErrInvalidToken
	}
	if _, _, err := s.orgs.Access(userID, orgID); err != nil {
		return nil, err
	}
	var token model.APIToken
	err := s.db.Where("id = ? AND organization_id = ? AND user_id = ? AND status = ?",
		tokenID, orgID, userID, model.TokenStatusActive).First(&token).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.ErrInvalidToken
		}
		return nil, err
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, common.ErrInvalidToken
	}
	return &token, nil
}

// ResolveTokenModel finds a platform model this token may call. Channels and
// models are administrator-managed platform resources, so every token scope
// resolves against the same catalog. A model served by several channels uses
// the highest-priority active channel.
func (s *Service) ResolveTokenModel(token *model.APIToken, name string) (*model.Model, *model.Channel, error) {
	nameKey := strings.ToLower(strings.TrimSpace(name))
	if nameKey == "" {
		return nil, nil, common.ErrModelUnavailable
	}
	var item model.Model
	err := s.db.Where("name_key = ? AND scope = ? AND status = ?",
		nameKey, model.ResourceScopePlatform, model.ResourceStatusActive).First(&item).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, common.ErrModelUnavailable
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
			return nil, nil, common.ErrModelUnavailable
		}
	}
	channel, err := s.SelectChannelForModel(item.ID)
	if err != nil {
		return nil, nil, err
	}
	return &item, channel, nil
}
