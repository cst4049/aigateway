package service

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"org-portal/internal/cache"
	"org-portal/internal/model"
	"org-portal/internal/security"
	authpkg "org-portal/internal/service/auth"
	"org-portal/internal/service/common"
	orgpkg "org-portal/internal/service/org"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AdminService struct {
	db        *gorm.DB
	audit     *common.AuditService
	settings  *SettingsService
	mailer    common.Mailer
	unitCache *cache.MemberUnitCache
}

func NewAdminService(db *gorm.DB, audit *common.AuditService, settings *SettingsService, mailer common.Mailer) *AdminService {
	return &AdminService{db: db, audit: audit, settings: settings, mailer: mailer}
}

// SetUnitCache injects the shared member-department cache.
func (s *AdminService) SetUnitCache(unitCache *cache.MemberUnitCache) {
	s.unitCache = unitCache
}

func (s *AdminService) platformName() string {
	if s.settings != nil {
		branding := s.settings.Branding()
		if name := strings.TrimSpace(branding.PlatformNameZh); name != "" {
			return name
		}
		if name := strings.TrimSpace(branding.PlatformNameEn); name != "" {
			return name
		}
	}
	return "Org Portal"
}

func (s *AdminService) ListUsers(actor *model.User, search, role string, page, pageSize int) ([]AdminUserView, int64, error) {
	if !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	if role != "" && !model.ValidPlatformRole(role) {
		return nil, 0, common.NewFieldError(400, "invalid_role", "Role must be normal, ops_admin or admin", map[string]string{"role": "Choose normal, ops_admin or admin"})
	}
	base := func() *gorm.DB {
		query := s.db.Model(&model.User{})
		if term := strings.TrimSpace(search); term != "" {
			pattern := "%" + common.EscapeLike(term) + "%"
			query = query.Where("username ILIKE ? OR display_name ILIKE ?", pattern, pattern)
		}
		if role != "" {
			query = query.Where("role = ?", role)
		}
		return query
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []model.User
	if err := base().Order("id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&users).Error; err != nil {
		return nil, 0, err
	}
	counts, err := orgCountsFor(s.db, userIDs(users))
	if err != nil {
		return nil, 0, err
	}
	views := make([]AdminUserView, 0, len(users))
	for _, user := range users {
		views = append(views, AdminUserView{
			ID:                 user.ID,
			Username:           user.Username,
			DisplayName:        user.DisplayName,
			Email:              user.Email,
			Role:               user.Role,
			Status:             user.Status,
			MustChangePassword: user.MustChangePassword,
			OrganizationCount:  counts[user.ID],
			BalanceMicros:      user.BalanceMicros,
			CreatedAt:          user.CreatedAt,
			LastLoginAt:        user.LastLoginAt,
		})
	}
	return views, total, nil
}

func (s *AdminService) CreateUser(actor *model.User, username, displayName, email, password string, role string, meta common.RequestMeta) (*AdminUserView, error) {
	if !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	if role == "" {
		role = model.RoleNormal
	}
	if !model.ValidPlatformRole(role) {
		return nil, common.NewFieldError(400, "invalid_role", "Role must be normal, ops_admin or admin", map[string]string{"role": "Choose normal, ops_admin or admin"})
	}
	if role == model.RoleAdmin && !actor.IsAdmin() {
		return nil, common.ErrForbidden
	}
	username = common.NormalizeUsername(username)
	if err := common.ValidateUsername(username); err != nil {
		return nil, err
	}
	displayName = common.NormalizeDisplayName(displayName)
	if displayName == "" {
		displayName = username
	}
	if err := common.ValidateDisplayName(displayName); err != nil {
		return nil, err
	}
	emailValue := common.NormalizeEmail(email)
	if err := common.ValidateEmail(emailValue); err != nil {
		return nil, err
	}
	if err := security.ValidatePasswordWithPolicy(password, s.policy()); err != nil {
		return nil, common.NewFieldError(400, "invalid_password", err.Error(), map[string]string{"password": err.Error()})
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	user := model.User{
		Username:           username,
		PasswordHash:       hash,
		DisplayName:        displayName,
		Email:              emailValue,
		Role:               role,
		Status:             model.UserStatusActive,
		MustChangePassword: true,
		AuthVersion:        1,
		PasswordChangedAt:  &now,
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := authpkg.UniqueUserCheck(tx, username, emailValue, 0); err != nil {
			return err
		}
		return tx.Create(&user).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, nil, "admin.user_create", map[string]any{
		"username": user.Username,
		"role":     user.Role,
	}, meta)
	return &AdminUserView{
		ID:                 user.ID,
		Username:           user.Username,
		DisplayName:        user.DisplayName,
		Email:              user.Email,
		Role:               user.Role,
		Status:             user.Status,
		MustChangePassword: user.MustChangePassword,
		OrganizationCount:  0,
		BalanceMicros:      user.BalanceMicros,
		CreatedAt:          user.CreatedAt,
		LastLoginAt:        user.LastLoginAt,
	}, nil
}

func (s *AdminService) GetUser(actor *model.User, userID int64) (*AdminUserView, []common.MembershipView, error) {
	if !actor.IsStaff() {
		return nil, nil, common.ErrForbidden
	}
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, common.ErrNotFound
		}
		return nil, nil, err
	}
	counts, err := orgCountsFor(s.db, []int64{user.ID})
	if err != nil {
		return nil, nil, err
	}
	view := &AdminUserView{
		ID:                 user.ID,
		Username:           user.Username,
		DisplayName:        user.DisplayName,
		Email:              user.Email,
		Role:               user.Role,
		Status:             user.Status,
		MustChangePassword: user.MustChangePassword,
		OrganizationCount:  counts[user.ID],
		BalanceMicros:      user.BalanceMicros,
		CreatedAt:          user.CreatedAt,
		LastLoginAt:        user.LastLoginAt,
	}
	var memberships []common.MembershipView
	err = s.db.Table("organization_members AS m").
		Select("m.organization_id, o.name, m.role, o.status, m.unit_id, m.joined_at").
		Joins("JOIN organizations AS o ON o.id = m.organization_id").
		Where("m.user_id = ? AND m.status = ?", user.ID, model.MemberStatusActive).
		Order("o.name ASC").Scan(&memberships).Error
	if err != nil {
		return nil, nil, err
	}
	return view, memberships, nil
}

func (s *AdminService) SetUserStatus(actor *model.User, userID int64, status int, meta common.RequestMeta) error {
	if !actor.IsStaff() {
		return common.ErrForbidden
	}
	if status != model.UserStatusActive && status != model.UserStatusDisabled {
		return common.NewFieldError(400, "invalid_status", "Invalid account status", map[string]string{"status": "Choose active or disabled"})
	}
	if actor.ID == userID {
		return common.NewError(400, "cannot_modify_self", "You cannot change your own account status")
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var target model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if !actor.CanManageUser(&target) {
			return common.ErrForbidden
		}
		if status == model.UserStatusDisabled && target.Status != model.UserStatusDisabled && target.Role == model.RoleAdmin {
			admins, err := activeAdminCount(tx)
			if err != nil {
				return err
			}
			if admins <= 1 {
				return lastAdminError()
			}
		}
		updates := map[string]any{"status": status}
		if status == model.UserStatusDisabled {
			updates["auth_version"] = gorm.Expr("auth_version + 1")
		}
		if err := tx.Model(&target).Updates(updates).Error; err != nil {
			return err
		}
		if status == model.UserStatusDisabled {
			if err := tx.Model(&model.Session{}).
				Where("user_id = ? AND revoked_at IS NULL", userID).
				Update("revoked_at", time.Now()).Error; err != nil {
				return err
			}
		}
		s.audit.Record(actor, nil, "admin.user_status", map[string]any{"status": status}, meta)
		return nil
	})
}

func (s *AdminService) SetUserRole(actor *model.User, userID int64, role string, meta common.RequestMeta) error {
	if !actor.IsAdmin() {
		return common.ErrForbidden
	}
	if !model.ValidPlatformRole(role) {
		return common.NewFieldError(400, "invalid_role", "Role must be normal, ops_admin or admin", map[string]string{"role": "Choose normal, ops_admin or admin"})
	}
	if actor.ID == userID {
		return common.NewError(400, "cannot_modify_self", "You cannot change your own role")
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var target model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if !actor.CanManageUser(&target) {
			return common.ErrForbidden
		}
		if target.Status == model.UserStatusActive && target.Role == model.RoleAdmin && role != model.RoleAdmin {
			admins, err := activeAdminCount(tx)
			if err != nil {
				return err
			}
			if admins <= 1 {
				return lastAdminError()
			}
		}
		if model.IsStaffRole(role) && target.Role == model.RoleNormal {
			var memberships int64
			if err := tx.Model(&model.OrganizationMember{}).
				Where("user_id = ? AND status = ?", userID, model.MemberStatusActive).
				Count(&memberships).Error; err != nil {
				return err
			}
			if memberships > 0 {
				return common.NewFieldError(400, "staff_has_organizations", "Remove the account from its organizations before making it platform staff", map[string]string{"role": "The account still belongs to organizations"})
			}
		}
		if err := tx.Model(&target).Updates(map[string]any{
			"role":         role,
			"auth_version": gorm.Expr("auth_version + 1"),
		}).Error; err != nil {
			return err
		}
		s.audit.Record(actor, nil, "admin.user_role", map[string]any{"role": role}, meta)
		return nil
	})
}

func (s *AdminService) policy() security.PasswordPolicy {
	if s.settings != nil {
		return s.settings.PasswordPolicy()
	}
	return security.DefaultPasswordPolicy()
}

// ResetPassword generates a random temporary password, forces a change at the
// next sign-in, revokes existing sessions and sends the temporary password to
// the account's email when SMTP is configured. The plaintext password is
// returned exactly once to the administrator and is never stored or audited.
func (s *AdminService) ResetPassword(actor *model.User, userID int64, meta common.RequestMeta) (string, bool, error) {
	if !actor.IsStaff() {
		return "", false, common.ErrForbidden
	}
	if actor.ID == userID {
		return "", false, common.NewError(400, "cannot_modify_self", "Use the change password page for your own account")
	}
	length := s.policy().MinLength
	if length < 16 {
		length = 16
	}
	temporary, err := security.GenerateTemporaryPassword(length)
	if err != nil {
		return "", false, err
	}
	hash, err := security.HashPassword(temporary)
	if err != nil {
		return "", false, err
	}
	var target model.User
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&target, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if !actor.CanManageUser(&target) {
			return common.ErrForbidden
		}
		now := time.Now()
		if err := tx.Model(&target).Updates(map[string]any{
			"password_hash":        hash,
			"must_change_password": true,
			"password_changed_at":  now,
			"auth_version":         gorm.Expr("auth_version + 1"),
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.Session{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).
			Update("revoked_at", now).Error
	})
	if err != nil {
		return "", false, err
	}
	emailSent := false
	if target.Email != nil && strings.TrimSpace(*target.Email) != "" && s.mailer != nil && s.mailer.SMTPConfigured() {
		platform := s.platformName()
		subject := platform + " 密码重置"
		body := fmt.Sprintf("您好 %s，\n\n管理员已重置您的账号密码。\n\n临时密码：%s\n\n请在下次登录后立即修改密码。此邮件请勿转发。\n\n-- %s", target.DisplayName, temporary, platform)
		if err := s.mailer.SendMail(strings.TrimSpace(*target.Email), subject, body); err != nil {
			log.Printf("send password reset email for user %d: %v", target.ID, err)
		} else {
			emailSent = true
		}
	}
	s.audit.Record(actor, nil, "admin.user_reset_password", map[string]any{"email_sent": emailSent}, meta)
	return temporary, emailSent, nil
}

func (s *AdminService) ListOrganizations(actor *model.User, search, status string, page, pageSize int) ([]AdminOrgView, int64, error) {
	if !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	base := func() *gorm.DB {
		query := s.db.Table("organizations AS o")
		if term := strings.TrimSpace(search); term != "" {
			query = query.Where("o.name ILIKE ?", "%"+common.EscapeLike(term)+"%")
		}
		if status != "" && status != "all" {
			query = query.Where("o.status = ?", status)
		}
		return query
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	type row struct {
		ID            int64
		Name          string
		Description   string
		Status        string
		BalanceMicros int64
		OwnerUserID   int64
		CreatedBy     int64
		CreatedAt     time.Time
		UpdatedAt     time.Time
		OwnerName     string
		OwnerUsername string
	}
	var rows []row
	err := base().
		Select("o.id, o.name, o.description, o.status, o.balance_micros, o.owner_user_id, o.created_by, o.created_at, o.updated_at, u.display_name AS owner_name, u.username AS owner_username").
		Joins("LEFT JOIN users AS u ON u.id = o.owner_user_id").
		Order("o.created_at DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(rows))
	for _, item := range rows {
		ids = append(ids, item.ID)
	}
	memberCounts, err := orgMemberCounts(s.db, ids)
	if err != nil {
		return nil, 0, err
	}
	views := make([]AdminOrgView, 0, len(rows))
	for _, item := range rows {
		views = append(views, AdminOrgView{
			OrgView: OrgView{
				ID:          item.ID,
				Name:        item.Name,
				Description: item.Description,
				Status:      item.Status,
				OwnerUserID: item.OwnerUserID,
				MemberCount: memberCounts[item.ID],
				CreatedAt:   item.CreatedAt,
				UpdatedAt:   item.UpdatedAt,
			},
			BalanceMicros: item.BalanceMicros,
			CreatedBy:     item.CreatedBy,
			OwnerName:     item.OwnerName,
			OwnerUsername: item.OwnerUsername,
		})
	}
	return views, total, nil
}

func (s *AdminService) CreateOrganization(actor *model.User, name, description string, ownerUserID int64, meta common.RequestMeta) (*AdminOrgView, error) {
	if !actor.IsStaff() {
		return nil, common.ErrForbidden
	}
	name = common.NormalizeOrgName(name)
	if err := common.ValidateOrgName(name); err != nil {
		return nil, err
	}
	description = strings.TrimSpace(description)
	if err := common.ValidateDescription(description, 500); err != nil {
		return nil, err
	}
	var org model.Organization
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var owner model.User
		if err := tx.First(&owner, ownerUserID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewFieldError(400, "owner_not_found", "Owner account not found", map[string]string{"owner_user_id": "Select a valid account"})
			}
			return err
		}
		if owner.Status != model.UserStatusActive {
			return common.NewFieldError(400, "owner_disabled", "Owner account is disabled", map[string]string{"owner_user_id": "Select an active account"})
		}
		if owner.IsStaff() {
			return common.NewFieldError(400, "owner_admin", "Platform administrators cannot own organizations", map[string]string{"owner_user_id": "Select a regular user account"})
		}
		if err := common.LockUser(tx, owner.ID); err != nil {
			return err
		}
		count, err := orgpkg.ActiveOrgCount(tx, owner.ID)
		if err != nil {
			return err
		}
		if count >= s.settings.MaxOrgs() {
			return common.NewError(400, "owner_max_orgs", "The selected owner has reached the maximum number of organizations")
		}
		key := common.OrgNameKey(name)
		var duplicates int64
		if err := tx.Model(&model.Organization{}).Where("name_key = ?", key).Count(&duplicates).Error; err != nil {
			return err
		}
		if duplicates > 0 {
			return common.NewFieldError(409, "org_name_taken", "Organization name is already in use", map[string]string{"name": "This name is already taken"})
		}
		org = model.Organization{
			Name:        name,
			NameKey:     key,
			Description: description,
			Status:      model.OrgStatusActive,
			OwnerUserID: owner.ID,
			CreatedBy:   actor.ID,
		}
		if err := tx.Create(&org).Error; err != nil {
			return err
		}
		member := model.OrganizationMember{
			OrganizationID: org.ID,
			UserID:         owner.ID,
			Role:           model.OrgRoleOwner,
			Status:         model.MemberStatusActive,
			JoinedAt:       time.Now(),
		}
		return tx.Create(&member).Error
	})
	if err != nil {
		return nil, err
	}
	s.audit.Record(actor, &org.ID, "admin.org_create", map[string]any{"owner_user_id": ownerUserID}, meta)
	return &AdminOrgView{
		OrgView: OrgView{
			ID:          org.ID,
			Name:        org.Name,
			Description: org.Description,
			Status:      org.Status,
			OwnerUserID: org.OwnerUserID,
			MemberCount: 1,
			CreatedAt:   org.CreatedAt,
			UpdatedAt:   org.UpdatedAt,
		},
		BalanceMicros: org.BalanceMicros,
		CreatedBy:     org.CreatedBy,
	}, nil
}

func (s *AdminService) SetOrganizationStatus(actor *model.User, orgID int64, status string, meta common.RequestMeta) error {
	if !actor.IsStaff() {
		return common.ErrForbidden
	}
	switch status {
	case model.OrgStatusActive, model.OrgStatusSuspended:
	default:
		return common.NewFieldError(400, "invalid_status", "Invalid organization status", map[string]string{"status": "Choose enabled or disabled"})
	}
	result := s.db.Model(&model.Organization{}).Where("id = ?", orgID).Update("status", status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return common.ErrNotFound
	}
	s.audit.Record(actor, &orgID, "admin.org_status", map[string]any{"status": status}, meta)
	return nil
}

func (s *AdminService) AddMember(actor *model.User, orgID, userID int64, role string, unitID *int64, meta common.RequestMeta) error {
	if !actor.IsStaff() {
		return common.ErrForbidden
	}
	if role == "" {
		role = model.OrgRoleMember
	}
	if !model.ValidOrgMemberRole(role) {
		return common.NewFieldError(400, "invalid_role", "Role must be admin, unit_admin or member", map[string]string{"role": "Choose admin, unit_admin or member"})
	}
	if role == model.OrgRoleUnitAdmin && (unitID == nil || *unitID == 0) {
		return common.NewFieldError(400, "unit_required", "Choose a department for the department administrator", map[string]string{"unit_id": "Choose a department"})
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		var user model.User
		if err := tx.First(&user, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.NewFieldError(400, "user_not_found", "User not found", map[string]string{"user_id": "Select a valid user"})
			}
			return err
		}
		if user.Status != model.UserStatusActive {
			return common.NewFieldError(400, "user_disabled", "User account is disabled", map[string]string{"user_id": "Select an active user"})
		}
		if user.IsStaff() {
			return common.NewFieldError(400, "user_admin", "Platform administrators cannot join organizations", map[string]string{"user_id": "Select a regular user account"})
		}
		if unitID != nil {
			if err := orgpkg.EnsureUnitInOrg(tx, org.ID, *unitID); err != nil {
				return err
			}
		}
		if err := common.LockUser(tx, user.ID); err != nil {
			return err
		}
		var existing model.OrganizationMember
		err := tx.Where("organization_id = ? AND user_id = ?", org.ID, user.ID).First(&existing).Error
		switch {
		case err == nil:
			if existing.Status == model.MemberStatusActive {
				return orgpkg.ErrAlreadyMember
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
		default:
			return err
		}
		count, err := orgpkg.ActiveOrgCount(tx, user.ID)
		if err != nil {
			return err
		}
		if count >= s.settings.MaxOrgs() {
			return common.ErrMaxOrgsReached
		}
		now := time.Now()
		if existing.ID == 0 {
			member := model.OrganizationMember{
				OrganizationID: org.ID,
				UserID:         user.ID,
				Role:           role,
				UnitID:         unitID,
				Status:         model.MemberStatusActive,
				JoinedAt:       now,
			}
			if err := tx.Create(&member).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Model(&existing).Updates(map[string]any{
				"role":       role,
				"unit_id":    unitID,
				"status":     model.MemberStatusActive,
				"joined_at":  now,
				"invited_by": nil,
			}).Error; err != nil {
				return err
			}
		}
		s.audit.Record(actor, &orgID, "admin.member_add", map[string]any{"role": role}, meta)
		return nil
	})
	if err != nil {
		return err
	}
	s.unitCache.InvalidateMember(orgID, userID)
	return nil
}

func (s *AdminService) TransferOwner(actor *model.User, orgID, newOwnerUserID int64, meta common.RequestMeta) error {
	if !actor.IsStaff() {
		return common.ErrForbidden
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var org model.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&org, orgID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return common.ErrNotFound
			}
			return err
		}
		if org.OwnerUserID == newOwnerUserID {
			return common.NewError(400, "already_owner", "This user already owns the organization")
		}
		target, err := orgpkg.ActiveMembership(tx, orgID, newOwnerUserID, true)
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
			Where("organization_id = ? AND user_id = ?", orgID, org.OwnerUserID).
			Update("role", model.OrgRoleAdmin).Error; err != nil {
			return err
		}
		if err := tx.Model(target).Update("role", model.OrgRoleOwner).Error; err != nil {
			return err
		}
		if err := tx.Model(&org).Update("owner_user_id", newOwnerUserID).Error; err != nil {
			return err
		}
		s.audit.Record(actor, &orgID, "admin.org_transfer_owner", nil, meta)
		return nil
	})
}

func (s *AdminService) ListAudit(actor *model.User, organizationID *int64, search string, page, pageSize int) ([]AuditView, int64, error) {
	if !actor.IsStaff() {
		return nil, 0, common.ErrForbidden
	}
	base := func() *gorm.DB {
		query := s.db.Model(&model.AuditLog{})
		if organizationID != nil {
			query = query.Where("organization_id = ?", *organizationID)
		}
		if term := strings.TrimSpace(search); term != "" {
			pattern := "%" + common.EscapeLike(term) + "%"
			conditions := []string{
				"action ILIKE ?",
				"actor_username ILIKE ?",
				"actor_display_name ILIKE ?",
				"organization_name ILIKE ?",
				"unit_name ILIKE ?",
			}
			args := []any{pattern, pattern, pattern, pattern, pattern}
			// A numeric term also matches the stored identities directly, so an
			// administrator can search by user, organization or department ID.
			if id, err := strconv.ParseInt(term, 10, 64); err == nil {
				conditions = append(conditions, "actor_user_id = ?", "organization_id = ?", "unit_id = ?")
				args = append(args, id, id, id)
			}
			query = query.Where("("+strings.Join(conditions, " OR ")+")", args...)
		}
		return query
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []model.AuditLog
	if err := base().Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	// Entries written before the denormalized names existed fall back to the
	// current records, so even old rows display names instead of bare IDs.
	s.fillAuditNames(logs)
	views := make([]AuditView, 0, len(logs))
	for _, entry := range logs {
		views = append(views, AuditView{
			ID:               entry.ID,
			ActorUserID:      entry.ActorUserID,
			ActorUsername:    entry.ActorUsername,
			ActorDisplayName: entry.ActorDisplayName,
			ActorRole:        entry.ActorRole,
			OrganizationID:   entry.OrganizationID,
			OrganizationName: entry.OrganizationName,
			UnitID:           entry.UnitID,
			UnitName:         entry.UnitName,
			Action:           entry.Action,
			IP:               entry.IP,
			UserAgent:        entry.UserAgent,
			Metadata:         entry.Metadata,
			CreatedAt:        entry.CreatedAt,
		})
	}
	return views, total, nil
}

// fillAuditNames resolves the names that older entries did not store. It only
// reads; new entries carry their own snapshots so a rename never rewrites
// history.
func (s *AdminService) fillAuditNames(logs []model.AuditLog) {
	var userIDs, orgIDs, unitIDs []int64
	for i := range logs {
		entry := &logs[i]
		if entry.ActorDisplayName == "" && entry.ActorUserID != nil {
			userIDs = append(userIDs, *entry.ActorUserID)
		}
		if entry.OrganizationName == "" && entry.OrganizationID != nil {
			orgIDs = append(orgIDs, *entry.OrganizationID)
		}
		if entry.UnitName == "" && entry.UnitID != nil {
			unitIDs = append(unitIDs, *entry.UnitID)
		}
	}

	users := make(map[int64]string, len(userIDs))
	if len(userIDs) > 0 {
		var rows []model.User
		if err := s.db.Select("id", "username", "display_name").Where("id IN ?", userIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				name := row.DisplayName
				if name == "" {
					name = row.Username
				}
				users[row.ID] = name
			}
		}
	}
	orgs := make(map[int64]string, len(orgIDs))
	if len(orgIDs) > 0 {
		var rows []model.Organization
		if err := s.db.Select("id", "name").Where("id IN ?", orgIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				orgs[row.ID] = row.Name
			}
		}
	}
	units := make(map[int64]string, len(unitIDs))
	if len(unitIDs) > 0 {
		var rows []model.OrganizationUnit
		if err := s.db.Select("id", "path").Where("id IN ?", unitIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				units[row.ID] = row.Path
			}
		}
	}

	for i := range logs {
		entry := &logs[i]
		if entry.ActorDisplayName == "" && entry.ActorUserID != nil {
			entry.ActorDisplayName = users[*entry.ActorUserID]
		}
		if entry.OrganizationName == "" && entry.OrganizationID != nil {
			entry.OrganizationName = orgs[*entry.OrganizationID]
		}
		if entry.UnitName == "" && entry.UnitID != nil {
			entry.UnitName = units[*entry.UnitID]
		}
	}
}

func activeAdminCount(tx *gorm.DB) (int64, error) {
	var count int64
	err := tx.Model(&model.User{}).
		Where("role = ? AND status = ?", model.RoleAdmin, model.UserStatusActive).
		Count(&count).Error
	return count, err
}

func lastAdminError() error {
	return common.NewError(400, "last_admin", "The platform must keep at least one active administrator")
}

func orgCountsFor(tx *gorm.DB, ids []int64) (map[int64]int64, error) {
	counts := map[int64]int64{}
	if len(ids) == 0 {
		return counts, nil
	}
	type row struct {
		UserID int64
		Total  int64
	}
	var rows []row
	err := tx.Table("organization_members").
		Select("user_id, count(*) AS total").
		Where("user_id IN ? AND status = ?", ids, model.MemberStatusActive).
		Group("user_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		counts[item.UserID] = item.Total
	}
	return counts, nil
}

func orgMemberCounts(tx *gorm.DB, ids []int64) (map[int64]int64, error) {
	counts := map[int64]int64{}
	if len(ids) == 0 {
		return counts, nil
	}
	type row struct {
		OrganizationID int64
		Total          int64
	}
	var rows []row
	err := tx.Table("organization_members").
		Select("organization_id, count(*) AS total").
		Where("organization_id IN ? AND status = ?", ids, model.MemberStatusActive).
		Group("organization_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		counts[item.OrganizationID] = item.Total
	}
	return counts, nil
}

func userIDs(users []model.User) []int64 {
	ids := make([]int64, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	return ids
}
