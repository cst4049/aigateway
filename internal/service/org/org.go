package org

import (
	"errors"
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

var (
	ErrNotMember     = common.NewError(403, "not_org_member", "You are not a member of this organization")
	ErrAlreadyMember = common.NewError(409, "already_org_member", "You are already a member of this organization")
	ErrInviteInvalid = common.NewError(400, "invite_invalid", "This invite code is invalid or has expired")
	ErrUnitNotFound  = common.NewError(404, "unit_not_found", "Department not found")
	ErrUnitNotEmpty  = common.NewError(400, "unit_has_children", "Remove child departments first")
	ErrUnitHasAdmin  = common.NewError(400, "unit_has_admin", "Reassign or demote the department administrator first")
	ErrUnitCodeLimit = common.NewError(400, "unit_code_exhausted", "This department cannot hold more sub-departments")
	ErrOwnerRequired = common.NewError(403, "owner_required", "Only the organization owner can perform this action")
)

const (
	// maxUnitDepth is the deepest zero-based level. The code has at most
	// UnitCodeMaxDepth segments, so the deepest root-to-leaf chain is 8 levels.
	maxUnitDepth = model.UnitCodeMaxDepth - 1
	maxInviteUse = 1000
)

type Service struct {
	db        *gorm.DB
	audit     *common.AuditService
	settings  *settingspkg.Service
	unitCache *cache.MemberUnitCache
}

func New(db *gorm.DB, audit *common.AuditService, settings *settingspkg.Service) *Service {
	return &Service{db: db, audit: audit, settings: settings}
}

// SetUnitCache injects the shared member-department cache. Mutations invalidate
// affected members so the next read reloads their current department.
func (s *Service) SetUnitCache(unitCache *cache.MemberUnitCache) {
	s.unitCache = unitCache
}

// Access returns the organization and the caller's active membership.
// Platform administrators are not organization members and cannot use the
// organization console.
func (s *Service) Access(userID, orgID int64) (*model.Organization, *model.OrganizationMember, error) {
	if err := ensurePersonalUser(s.db, userID); err != nil {
		return nil, nil, err
	}
	var org model.Organization
	if err := s.db.First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, common.ErrNotFound
		}
		return nil, nil, err
	}
	var member model.OrganizationMember
	err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", orgID, userID, model.MemberStatusActive).First(&member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrNotMember
		}
		return nil, nil, err
	}
	if org.Status != model.OrgStatusActive {
		return nil, nil, common.ErrOrgUnavailable
	}
	return &org, &member, nil
}

// AccessMember is Access without the organization status gate, useful for
// rendering membership state while an organization is suspended.
func (s *Service) AccessMember(userID, orgID int64) (*model.Organization, *model.OrganizationMember, error) {
	if err := ensurePersonalUser(s.db, userID); err != nil {
		return nil, nil, err
	}
	var org model.Organization
	if err := s.db.First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, common.ErrNotFound
		}
		return nil, nil, err
	}
	var member model.OrganizationMember
	err := s.db.Where("organization_id = ? AND user_id = ? AND status = ?", orgID, userID, model.MemberStatusActive).First(&member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrNotMember
		}
		return nil, nil, err
	}
	return &org, &member, nil
}

// ensurePersonalUser rejects platform administrators from the personal and
// organization workspace. Only regular accounts join organizations, hold a
// wallet and use personal API keys.
func ensurePersonalUser(db *gorm.DB, userID int64) error {
	var user model.User
	if err := db.Select("id", "role").First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotMember
		}
		return err
	}
	if user.IsStaff() {
		return common.ErrAdminPersonal
	}
	return nil
}

func (s *Service) View(userID, orgID int64) (*OrgView, error) {
	org, member, err := s.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	if common.QuotaResetDue(org) {
		if err := common.ResetMemberUsageIfDue(s.db, orgID); err != nil {
			return nil, err
		}
		// Reload the caller's allowance after the monthly reset was applied.
		org, member, err = s.Access(userID, orgID)
		if err != nil {
			return nil, err
		}
	}
	return s.buildView(s.db, org, member)
}

func (s *Service) buildView(tx *gorm.DB, org *model.Organization, member *model.OrganizationMember) (*OrgView, error) {
	var memberCount, unitCount int64
	if err := tx.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND status = ?", org.ID, model.MemberStatusActive).
		Count(&memberCount).Error; err != nil {
		return nil, err
	}
	if err := tx.Model(&model.OrganizationUnit{}).Where("organization_id = ?", org.ID).Count(&unitCount).Error; err != nil {
		return nil, err
	}
	myUnitCode := ""
	myUnitName := ""
	if member.UnitID != nil && *member.UnitID > 0 {
		var unit model.OrganizationUnit
		if err := tx.Select("id", "code", "name").First(&unit, *member.UnitID).Error; err == nil {
			myUnitCode = unit.Code
			myUnitName = unit.Name
		}
	}
	return &OrgView{
		ID:                     org.ID,
		Name:                   org.Name,
		Description:            org.Description,
		Status:                 org.Status,
		OwnerUserID:            org.OwnerUserID,
		MyRole:                 member.Role,
		MyUnitID:               member.UnitID,
		MyUnitCode:             myUnitCode,
		MyUnitName:             myUnitName,
		UnitAdminManageSubtree: org.UnitAdminManageSubtree,
		MemberCount:            memberCount,
		UnitCount:              unitCount,
		QuotaMicros:            member.QuotaMicros,
		UsedMicros:             member.UsedMicros,
		RemainingMicros:        member.RemainingMicros(),
		CreatedAt:              org.CreatedAt,
		UpdatedAt:              org.UpdatedAt,
	}, nil
}

func (s *Service) UpdateOrg(actor *model.User, orgID int64, name, description string, unitAdminManageSubtree *bool, meta common.RequestMeta) (*OrgView, error) {
	org, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	if name = common.NormalizeOrgName(name); name != "" {
		if err := common.ValidateOrgName(name); err != nil {
			return nil, err
		}
	}
	description = strings.TrimSpace(description)
	if err := common.ValidateDescription(description, 500); err != nil {
		return nil, err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{}
		if name != "" && name != org.Name {
			key := common.OrgNameKey(name)
			var count int64
			if err := tx.Model(&model.Organization{}).Where("name_key = ? AND id <> ?", key, org.ID).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return common.NewFieldError(409, "org_name_taken", "Organization name is already in use", map[string]string{"name": "This name is already taken"})
			}
			updates["name"] = name
			updates["name_key"] = key
		}
		updates["description"] = description
		if unitAdminManageSubtree != nil {
			updates["unit_admin_manage_subtree"] = *unitAdminManageSubtree
			org.UnitAdminManageSubtree = *unitAdminManageSubtree
		}
		return tx.Model(org).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &org.ID, "org.update", "organization", common.Itoa(org.ID), map[string]any{"name": name}, meta)
	return s.buildView(s.db, org, member)
}

func (s *Service) ListMembers(userID, orgID int64) ([]OrgMemberView, error) {
	org, member, err := s.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	unitIDs, _, scoped, err := UnitAdminScope(s.db, org, member)
	if err != nil {
		return nil, err
	}
	if scoped && len(unitIDs) == 0 {
		return []OrgMemberView{}, nil
	}
	type row struct {
		UserID      int64
		Username    string
		DisplayName string
		Email       *string
		Role        string
		UnitID      *int64
		UnitCode    *string
		Status      string
		JoinedAt    time.Time
		InvitedBy   *int64
	}
	var rows []row
	query := s.db.Table("organization_members AS m").
		Select("m.user_id, u.username, u.display_name, u.email, m.role, m.unit_id, ou.code AS unit_code, m.status, m.joined_at, m.invited_by").
		Joins("JOIN users AS u ON u.id = m.user_id").
		Joins("LEFT JOIN organization_units AS ou ON ou.id = m.unit_id").
		Where("m.organization_id = ? AND m.status = ?", orgID, model.MemberStatusActive)
	if scoped {
		query = query.Where("m.unit_id IN ?", unitIDs)
	}
	err = query.Order("CASE m.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'unit_admin' THEN 2 ELSE 3 END, m.joined_at ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	views := make([]OrgMemberView, 0, len(rows))
	for _, item := range rows {
		view := OrgMemberView{
			UserID:      item.UserID,
			Username:    item.Username,
			DisplayName: item.DisplayName,
			Email:       item.Email,
			Role:        item.Role,
			UnitID:      item.UnitID,
			Status:      item.Status,
			JoinedAt:    item.JoinedAt,
			InvitedBy:   item.InvitedBy,
		}
		if item.UnitCode != nil {
			view.UnitCode = *item.UnitCode
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *Service) SetMemberRole(actor *model.User, orgID, targetUserID int64, role string, meta common.RequestMeta) error {
	if !model.ValidOrgMemberRole(role) {
		return common.NewFieldError(400, "invalid_role", "Role must be admin, unit_admin or member", map[string]string{"role": "Choose admin, unit_admin or member"})
	}
	_, actorMember, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	actorRank := model.OrgRoleRank(actorMember.Role)
	if actorRank < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		target, err := ActiveMembership(tx, orgID, targetUserID, true)
		if err != nil {
			return err
		}
		if target.Role == model.OrgRoleOwner {
			return common.NewError(400, "cannot_change_owner", "Transfer ownership instead of changing the owner role")
		}
		if model.OrgRoleRank(target.Role) >= actorRank {
			return common.ErrForbidden
		}
		if model.OrgRoleRank(role) > actorRank {
			return common.ErrForbidden
		}
		if role == model.OrgRoleUnitAdmin && (target.UnitID == nil || *target.UnitID == 0) {
			return common.NewFieldError(400, "unit_required", "Choose a department before assigning the department administrator role", map[string]string{"role": "Assign a department first"})
		}
		if err := tx.Model(target).Update("role", role).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.member_role", "user", common.Itoa(targetUserID), map[string]any{"role": role}, meta)
		return nil
	})
}

func (s *Service) SetMemberUnit(actor *model.User, orgID, targetUserID int64, unitID *int64, meta common.RequestMeta) error {
	_, actorMember, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	if model.OrgRoleRank(actorMember.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		target, err := ActiveMembership(tx, orgID, targetUserID, true)
		if err != nil {
			return err
		}
		if model.OrgRoleRank(target.Role) >= model.OrgRoleRank(actorMember.Role) && target.UserID != actor.ID {
			return common.ErrForbidden
		}
		if unitID != nil {
			if err := EnsureUnitInOrg(tx, orgID, *unitID); err != nil {
				return err
			}
		}
		if target.Role == model.OrgRoleUnitAdmin && (unitID == nil || *unitID == 0) {
			return common.NewFieldError(400, "unit_required", "A department administrator must belong to a department", map[string]string{"unit_id": "Choose a department"})
		}
		if err := tx.Model(target).Update("unit_id", unitID).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.member_unit", "user", common.Itoa(targetUserID), map[string]any{"unit_id": unitID}, meta)
		return nil
	})
	if err != nil {
		return err
	}
	s.unitCache.InvalidateMember(orgID, targetUserID)
	return nil
}

func (s *Service) RemoveMember(actor *model.User, orgID, targetUserID int64, meta common.RequestMeta) error {
	_, actorMember, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	actorRank := model.OrgRoleRank(actorMember.Role)
	if actorRank < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		// Lock the organization before the member so this path uses the same
		// lock order as quota assignment and settlement.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&org, orgID).Error; err != nil {
			return err
		}
		target, err := ActiveMembership(tx, orgID, targetUserID, true)
		if err != nil {
			return err
		}
		if target.Role == model.OrgRoleOwner {
			return common.ErrLastOwner
		}
		if model.OrgRoleRank(target.Role) >= actorRank {
			return common.ErrForbidden
		}
		// The membership is cleared below, so snapshot its department first.
		details := map[string]any{}
		if target.UnitID != nil {
			details["unit_id"] = *target.UnitID
		}
		if err := tx.Model(target).Updates(map[string]any{
			"status":       model.MemberStatusRemoved,
			"unit_id":      nil,
			"quota_micros": 0,
			"used_micros":  0,
		}).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.member_remove", "user", common.Itoa(targetUserID), details, meta)
		return nil
	})
	if err != nil {
		return err
	}
	s.unitCache.InvalidateMember(orgID, targetUserID)
	return nil
}

func (s *Service) Leave(actor *model.User, orgID int64, meta common.RequestMeta) error {
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	if member.Role == model.OrgRoleOwner {
		return common.ErrLastOwner
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&org, orgID).Error; err != nil {
			return err
		}
		target, err := ActiveMembership(tx, orgID, actor.ID, true)
		if err != nil {
			return err
		}
		if target.Role == model.OrgRoleOwner {
			return common.ErrLastOwner
		}
		// The membership is cleared below, so snapshot its department first.
		details := map[string]any{}
		if target.UnitID != nil {
			details["unit_id"] = *target.UnitID
		}
		if err := tx.Model(target).Updates(map[string]any{
			"status":       model.MemberStatusRemoved,
			"unit_id":      nil,
			"quota_micros": 0,
			"used_micros":  0,
		}).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.member_leave", "user", common.Itoa(actor.ID), details, meta)
		return nil
	})
	if err != nil {
		return err
	}
	s.unitCache.InvalidateMember(orgID, actor.ID)
	return nil
}

func (s *Service) TransferOwner(actor *model.User, orgID, newOwnerUserID int64, meta common.RequestMeta) error {
	if actor.ID == newOwnerUserID {
		return common.NewFieldError(400, "invalid_owner", "Choose another member", map[string]string{"user_id": "Choose another member"})
	}
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	if member.Role != model.OrgRoleOwner {
		return ErrOwnerRequired
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var lockedOrg model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedOrg, orgID).Error; err != nil {
			return err
		}
		target, err := ActiveMembership(tx, orgID, newOwnerUserID, true)
		if err != nil {
			return err
		}
		var targetUser model.User
		if err := tx.Select("id", "role").First(&targetUser, newOwnerUserID).Error; err != nil {
			return err
		}
		if targetUser.IsStaff() {
			return common.ErrAdminPersonal
		}
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND user_id = ?", orgID, actor.ID).
			Update("role", model.OrgRoleAdmin).Error; err != nil {
			return err
		}
		if err := tx.Model(target).Update("role", model.OrgRoleOwner).Error; err != nil {
			return err
		}
		if err := tx.Model(&lockedOrg).Updates(map[string]any{
			"owner_user_id": newOwnerUserID,
		}).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.transfer_owner", "user", common.Itoa(newOwnerUserID), nil, meta)
		return nil
	})
}

func (s *Service) ListUnits(userID, orgID int64) ([]UnitView, error) {
	if _, _, err := s.Access(userID, orgID); err != nil {
		return nil, err
	}
	var units []model.OrganizationUnit
	if err := s.db.Where("organization_id = ?", orgID).Order("path ASC").Find(&units).Error; err != nil {
		return nil, err
	}
	views := make([]UnitView, 0, len(units))
	for _, unit := range units {
		views = append(views, UnitView{
			ID:        unit.ID,
			ParentID:  unit.ParentID,
			Code:      unit.Code,
			Name:      unit.Name,
			Path:      unit.Path,
			Depth:     unit.Depth,
			CreatedAt: unit.CreatedAt,
		})
	}
	return views, nil
}

func (s *Service) CreateUnit(actor *model.User, orgID, parentID int64, name string, meta common.RequestMeta) (*UnitView, error) {
	org, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	name, err = validUnitName(name)
	if err != nil {
		return nil, err
	}
	unit := model.OrganizationUnit{
		OrganizationID: org.ID,
		ParentID:       parentID,
		Name:           name,
		NameKey:        strings.ToLower(name),
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		parentPath := ""
		depth := 0
		if parentID == 0 {
			var lockedOrg model.Organization
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id", "next_unit_root_seq").First(&lockedOrg, org.ID).Error; err != nil {
				return err
			}
			lockedOrg.NextUnitRootSeq++
			segment, codeErr := model.FormatUnitCodeSegment(lockedOrg.NextUnitRootSeq)
			if codeErr != nil {
				return ErrUnitCodeLimit
			}
			if err := tx.Model(&lockedOrg).Update("next_unit_root_seq", lockedOrg.NextUnitRootSeq).Error; err != nil {
				return err
			}
			unit.Code = segment
		} else {
			var parent model.OrganizationUnit
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND organization_id = ?", parentID, org.ID).First(&parent).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrUnitNotFound
				}
				return err
			}
			parentPath = parent.Path
			depth = parent.Depth + 1
			if depth > maxUnitDepth {
				return common.NewError(400, "unit_too_deep", "Department nesting is limited to 8 levels")
			}
			if !model.ValidUnitCode(parent.Code) {
				return common.NewError(400, "unit_code_missing", "This department has no code and cannot be extended")
			}
			parent.NextChildSeq++
			segment, codeErr := model.FormatUnitCodeSegment(parent.NextChildSeq)
			if codeErr != nil {
				return ErrUnitCodeLimit
			}
			if err := tx.Model(&parent).Update("next_child_seq", parent.NextChildSeq).Error; err != nil {
				return err
			}
			unit.Code = parent.Code + segment
		}
		var count int64
		if err := tx.Model(&model.OrganizationUnit{}).
			Where("organization_id = ? AND parent_id = ? AND name_key = ?", org.ID, parentID, unit.NameKey).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return common.NewFieldError(409, "unit_exists", "A department with this name already exists here", map[string]string{"name": "Name already used at this level"})
		}
		unit.Path = joinPath(parentPath, name)
		unit.Depth = depth
		if len(unit.Path) > 255 {
			return common.NewError(400, "unit_path_too_long", "Department path is too long")
		}
		return tx.Create(&unit).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &org.ID, "org.unit_create", "unit", common.Itoa(unit.ID), map[string]any{"path": unit.Path}, meta)
	return &UnitView{ID: unit.ID, ParentID: unit.ParentID, Code: unit.Code, Name: unit.Name, Path: unit.Path, Depth: unit.Depth, CreatedAt: unit.CreatedAt}, nil
}

func (s *Service) RenameUnit(actor *model.User, orgID, unitID int64, name string, meta common.RequestMeta) (*UnitView, error) {
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	name, err = validUnitName(name)
	if err != nil {
		return nil, err
	}
	var updated model.OrganizationUnit
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var unit model.OrganizationUnit
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND organization_id = ?", unitID, orgID).First(&unit).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUnitNotFound
			}
			return err
		}
		nameKey := strings.ToLower(name)
		if nameKey != unit.NameKey {
			var count int64
			if err := tx.Model(&model.OrganizationUnit{}).
				Where("organization_id = ? AND parent_id = ? AND name_key = ? AND id <> ?", orgID, unit.ParentID, nameKey, unit.ID).
				Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return common.NewFieldError(409, "unit_exists", "A department with this name already exists here", map[string]string{"name": "Name already used at this level"})
			}
		}
		oldPath := unit.Path
		baseParent := ""
		if slash := strings.LastIndex(oldPath, "/"); slash >= 0 {
			baseParent = oldPath[:slash]
		}
		newPath := joinPath(baseParent, name)
		if len(newPath) > 255 {
			return common.NewError(400, "unit_path_too_long", "Department path is too long")
		}
		if oldPath != newPath {
			var descendants []model.OrganizationUnit
			if err := tx.Where("organization_id = ? AND path LIKE ?", orgID, common.EscapeLike(oldPath)+"/%").Find(&descendants).Error; err != nil {
				return err
			}
			for _, descendant := range descendants {
				nextPath := newPath + strings.TrimPrefix(descendant.Path, oldPath)
				if len(nextPath) > 255 {
					return common.NewError(400, "unit_path_too_long", "Department path is too long")
				}
				if err := tx.Model(&descendant).Update("path", nextPath).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Model(&unit).Updates(map[string]any{
			"name":     name,
			"name_key": nameKey,
			"path":     newPath,
		}).Error; err != nil {
			return err
		}
		unit.Name = name
		unit.NameKey = nameKey
		unit.Path = newPath
		updated = unit
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The cache stores the department name, so renaming it makes every active
	// member's cached entry stale.
	var affectedUserIDs []int64
	if err := s.db.Model(&model.OrganizationMember{}).
		Where("organization_id = ? AND unit_id = ? AND status = ?", orgID, unitID, model.MemberStatusActive).
		Pluck("user_id", &affectedUserIDs).Error; err == nil {
		s.unitCache.InvalidateMembers(orgID, affectedUserIDs)
	}
	s.audit.Record(actor, &orgID, "org.unit_rename", "unit", common.Itoa(unitID), map[string]any{"path": updated.Path}, meta)
	return &UnitView{ID: updated.ID, ParentID: updated.ParentID, Code: updated.Code, Name: updated.Name, Path: updated.Path, Depth: updated.Depth, CreatedAt: updated.CreatedAt}, nil
}

func (s *Service) DeleteUnit(actor *model.User, orgID, unitID int64, meta common.RequestMeta) error {
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	var affectedUserIDs []int64
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var unit model.OrganizationUnit
		if err := tx.Where("id = ? AND organization_id = ?", unitID, orgID).First(&unit).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrUnitNotFound
			}
			return err
		}
		var children int64
		if err := tx.Model(&model.OrganizationUnit{}).Where("organization_id = ? AND parent_id = ?", orgID, unitID).Count(&children).Error; err != nil {
			return err
		}
		if children > 0 {
			return ErrUnitNotEmpty
		}
		// A department administrator is bound to this department. Moving them
		// to the parent would silently widen their scope, so block instead.
		var administrators int64
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND unit_id = ? AND status = ? AND role = ?", orgID, unitID, model.MemberStatusActive, model.OrgRoleUnitAdmin).
			Count(&administrators).Error; err != nil {
			return err
		}
		if administrators > 0 {
			return ErrUnitHasAdmin
		}
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND unit_id = ?", orgID, unitID).
			Pluck("user_id", &affectedUserIDs).Error; err != nil {
			return err
		}
		var parentID *int64
		if unit.ParentID != 0 {
			parent := unit.ParentID
			parentID = &parent
		}
		if err := tx.Model(&model.OrganizationMember{}).
			Where("organization_id = ? AND unit_id = ?", orgID, unitID).
			Update("unit_id", parentID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.OrganizationUnit{}, unitID).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "org.unit_delete", "unit", common.Itoa(unitID), map[string]any{"path": unit.Path}, meta)
		return nil
	})
	if err != nil {
		return err
	}
	s.unitCache.InvalidateMembers(orgID, affectedUserIDs)
	return nil
}

func (s *Service) CreateInvite(actor *model.User, orgID int64, unitID *int64, maxUses, expiresHours int, meta common.RequestMeta) (*InviteView, string, error) {
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return nil, "", err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, "", common.ErrForbidden
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	if maxUses > maxInviteUse {
		return nil, "", common.NewFieldError(400, "invalid_max_uses", "Maximum uses is 1000", map[string]string{"max_uses": "Use 1-1000"})
	}
	if expiresHours <= 0 {
		expiresHours = 168
	}
	if expiresHours > 24*90 {
		return nil, "", common.NewFieldError(400, "invalid_expiry", "Expiry is limited to 90 days", map[string]string{"expires_hours": "Use at most 2160 hours"})
	}
	if unitID != nil {
		if err := EnsureUnitInOrg(s.db, orgID, *unitID); err != nil {
			return nil, "", err
		}
	}
	code, hash, prefix, err := security.GenerateInviteCode()
	if err != nil {
		return nil, "", err
	}
	invite := model.OrganizationInvite{
		OrganizationID: orgID,
		CodeHash:       hash,
		CodePrefix:     prefix,
		CreatedBy:      actor.ID,
		UnitID:         unitID,
		MaxUses:        maxUses,
		ExpiresAt:      time.Now().Add(time.Duration(expiresHours) * time.Hour),
		Status:         model.InviteStatusActive,
	}
	if err := s.db.Create(&invite).Error; err != nil {
		return nil, "", err
	}
	s.audit.Record(actor, &orgID, "org.invite_create", "invite", common.Itoa(invite.ID), map[string]any{"max_uses": maxUses}, meta)
	return &InviteView{
		ID:         invite.ID,
		CodePrefix: invite.CodePrefix,
		UnitID:     invite.UnitID,
		MaxUses:    invite.MaxUses,
		UsedCount:  invite.UsedCount,
		ExpiresAt:  invite.ExpiresAt,
		Status:     invite.Status,
		CreatedBy:  invite.CreatedBy,
		CreatedAt:  invite.CreatedAt,
	}, code, nil
}

func (s *Service) ListInvites(userID, orgID int64) ([]InviteView, error) {
	_, member, err := s.Access(userID, orgID)
	if err != nil {
		return nil, err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return nil, common.ErrForbidden
	}
	var invites []model.OrganizationInvite
	if err := s.db.Where("organization_id = ?", orgID).Order("created_at DESC").Limit(200).Find(&invites).Error; err != nil {
		return nil, err
	}
	views := make([]InviteView, 0, len(invites))
	now := time.Now()
	for _, invite := range invites {
		status := invite.Status
		if status == model.InviteStatusActive && (now.After(invite.ExpiresAt) || invite.UsedCount >= invite.MaxUses) {
			status = "expired"
		}
		views = append(views, InviteView{
			ID:         invite.ID,
			CodePrefix: invite.CodePrefix,
			UnitID:     invite.UnitID,
			MaxUses:    invite.MaxUses,
			UsedCount:  invite.UsedCount,
			ExpiresAt:  invite.ExpiresAt,
			Status:     status,
			CreatedBy:  invite.CreatedBy,
			CreatedAt:  invite.CreatedAt,
		})
	}
	return views, nil
}

func (s *Service) RevokeInvite(actor *model.User, orgID, inviteID int64, meta common.RequestMeta) error {
	_, member, err := s.Access(actor.ID, orgID)
	if err != nil {
		return err
	}
	if model.OrgRoleRank(member.Role) < model.OrgRoleRank(model.OrgRoleAdmin) {
		return common.ErrForbidden
	}
	result := s.db.Model(&model.OrganizationInvite{}).
		Where("id = ? AND organization_id = ? AND status = ?", inviteID, orgID, model.InviteStatusActive).
		Update("status", model.InviteStatusRevoked)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return common.ErrNotFound
	}
	s.audit.Record(actor, &orgID, "org.invite_revoke", "invite", common.Itoa(inviteID), nil, meta)
	return nil
}

func (s *Service) JoinByCode(user *model.User, code string, meta common.RequestMeta) (*common.MembershipView, error) {
	if user == nil {
		return nil, common.ErrForbidden
	}
	if user.IsStaff() {
		return nil, common.ErrAdminPersonal
	}
	normalized := security.NormalizeInviteCode(code)
	if len(normalized) < 8 {
		return nil, ErrInviteInvalid
	}
	hash := security.SHA256Hex(normalized)
	var result common.MembershipView
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var invite model.OrganizationInvite
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code_hash = ?", hash).First(&invite).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInviteInvalid
			}
			return err
		}
		now := time.Now()
		if invite.Status != model.InviteStatusActive || now.After(invite.ExpiresAt) || invite.UsedCount >= invite.MaxUses {
			return ErrInviteInvalid
		}
		var org model.Organization
		if err := tx.First(&org, invite.OrganizationID).Error; err != nil {
			return ErrInviteInvalid
		}
		if org.Status != model.OrgStatusActive {
			return common.ErrOrgUnavailable
		}
		if err := common.LockUser(tx, user.ID); err != nil {
			return err
		}
		var existing model.OrganizationMember
		err := tx.Where("organization_id = ? AND user_id = ?", org.ID, user.ID).First(&existing).Error
		switch {
		case err == nil:
			if existing.Status == model.MemberStatusActive {
				return ErrAlreadyMember
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
		default:
			return err
		}
		count, err := ActiveOrgCount(tx, user.ID)
		if err != nil {
			return err
		}
		if count >= s.settings.MaxOrgs() {
			return common.ErrMaxOrgsReached
		}
		if invite.UnitID != nil {
			if err := EnsureUnitInOrg(tx, org.ID, *invite.UnitID); err != nil {
				return ErrInviteInvalid
			}
		}
		if existing.ID == 0 {
			existing = model.OrganizationMember{
				OrganizationID: org.ID,
				UserID:         user.ID,
				Role:           model.OrgRoleMember,
				UnitID:         invite.UnitID,
				Status:         model.MemberStatusActive,
				InvitedBy:      &invite.CreatedBy,
				JoinedAt:       now,
			}
			if err := tx.Create(&existing).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&existing).Updates(map[string]any{
				"role":       model.OrgRoleMember,
				"unit_id":    invite.UnitID,
				"status":     model.MemberStatusActive,
				"invited_by": invite.CreatedBy,
				"joined_at":  now,
			}).Error; err != nil {
				return err
			}
		}
		invite.UsedCount++
		updates := map[string]any{"used_count": invite.UsedCount}
		if invite.UsedCount >= invite.MaxUses {
			updates["status"] = model.InviteStatusRevoked
		}
		if err := tx.Model(&invite).Updates(updates).Error; err != nil {
			return err
		}
		result = common.MembershipView{
			OrganizationID: org.ID,
			Name:           org.Name,
			Role:           model.OrgRoleMember,
			Status:         model.MemberStatusActive,
			UnitID:         invite.UnitID,
			JoinedAt:       now,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.unitCache.InvalidateMember(result.OrganizationID, user.ID)
	s.audit.Record(user, &result.OrganizationID, "org.join", "organization", common.Itoa(result.OrganizationID), nil, meta)
	return &result, nil
}

func ActiveMembership(tx *gorm.DB, orgID, userID int64, lock bool) (*model.OrganizationMember, error) {
	var member model.OrganizationMember
	query := tx
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.Where("organization_id = ? AND user_id = ? AND status = ?", orgID, userID, model.MemberStatusActive).First(&member).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.NewError(404, "member_not_found", "Member not found")
		}
		return nil, err
	}
	return &member, nil
}

// unitAdminScope describes the departments a department administrator may
// read. scoped is false for organization managers and regular members.
func UnitAdminScope(tx *gorm.DB, org *model.Organization, member *model.OrganizationMember) (unitIDs []int64, unitCode string, scoped bool, err error) {
	if member == nil || member.Role != model.OrgRoleUnitAdmin {
		return nil, "", false, nil
	}
	if member.UnitID == nil || *member.UnitID == 0 {
		return []int64{}, "", true, nil
	}
	var unit model.OrganizationUnit
	if err := tx.Select("id", "code").Where("id = ? AND organization_id = ?", *member.UnitID, org.ID).First(&unit).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []int64{}, "", true, nil
		}
		return nil, "", true, err
	}
	if org.UnitAdminManageSubtree {
		if err := tx.Model(&model.OrganizationUnit{}).
			Where("organization_id = ? AND code LIKE ?", org.ID, model.UnitCodeSubtreePattern(unit.Code)).
			Pluck("id", &unitIDs).Error; err != nil {
			return nil, "", true, err
		}
		return unitIDs, unit.Code, true, nil
	}
	return []int64{unit.ID}, unit.Code, true, nil
}

func EnsureUnitInOrg(tx *gorm.DB, orgID, unitID int64) error {
	var count int64
	if err := tx.Model(&model.OrganizationUnit{}).Where("id = ? AND organization_id = ?", unitID, orgID).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrUnitNotFound
	}
	return nil
}

func validUnitName(value string) (string, error) {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" || len([]rune(value)) > 64 || strings.Contains(value, "/") {
		return "", common.NewFieldError(400, "invalid_unit_name", "Department name must be 1-64 characters and cannot contain /", map[string]string{"name": "Use 1-64 characters without /"})
	}
	return value, nil
}

func joinPath(parentPath, name string) string {
	if parentPath == "" {
		return name
	}
	return parentPath + "/" + name
}

func ActiveOrgCount(tx *gorm.DB, userID int64) (int64, error) {
	var count int64
	err := tx.Model(&model.OrganizationMember{}).
		Where("user_id = ? AND status = ?", userID, model.MemberStatusActive).
		Count(&count).Error
	return count, err
}
