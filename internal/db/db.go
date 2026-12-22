package db

import (
	"fmt"
	"log"
	"os"
	"time"

	"org-portal/internal/model"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(databaseURL string, production bool) (*gorm.DB, error) {
	logLevel := logger.Warn
	if !production {
		logLevel = logger.Info
	}
	gdb, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{
		Logger: logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  logLevel,
			IgnoreRecordNotFoundError: true,
			Colorful:                  !production,
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("database handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return gdb, nil
}

// migratePlatformRoles upgrades the legacy numeric platform role column to the
// named enum values. Fresh databases already use a varchar column and skip it.
func migratePlatformRoles(gdb *gorm.DB) error {
	var dataType string
	if err := gdb.Raw(`SELECT data_type FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'role'`).
		Scan(&dataType).Error; err != nil {
		return fmt.Errorf("inspect legacy user role column: %w", err)
	}
	switch dataType {
	case "":
		return nil
	case "character varying", "text":
		// A database upgraded from an earlier string-role release may still hold
		// the retired names. Normalize them in place; the column already has the
		// final type.
		if err := gdb.Exec(`UPDATE users SET role = CASE
			WHEN role IN ('root', 'super_admin', '100', '10') THEN 'admin'
			WHEN role IN ('operator', 'operator_admin', '5') THEN 'ops_admin'
			ELSE 'normal'
			END
			WHERE role NOT IN ('normal', 'ops_admin', 'admin')`).Error; err != nil {
			return fmt.Errorf("normalize user role values: %w", err)
		}
		return nil
	case "integer", "bigint", "smallint", "numeric":
		return gdb.Transaction(func(tx *gorm.DB) error {
			statements := []string{
				`ALTER TABLE users ALTER COLUMN role DROP DEFAULT`,
				`ALTER TABLE users ALTER COLUMN role TYPE varchar(16) USING (
					CASE role
					WHEN 100 THEN 'admin'
					WHEN 10 THEN 'admin'
					WHEN 5 THEN 'ops_admin'
					ELSE 'normal'
					END
				)`,
				`ALTER TABLE users ALTER COLUMN role SET DEFAULT 'normal'`,
			}
			for _, statement := range statements {
				if err := tx.Exec(statement).Error; err != nil {
					return fmt.Errorf("migrate user role column: %w", err)
				}
			}
			return nil
		})
	default:
		return fmt.Errorf("unsupported users.role column type %q", dataType)
	}
}

func Migrate(gdb *gorm.DB) error {
	if err := migratePlatformRoles(gdb); err != nil {
		return err
	}
	// Older releases scoped channel names by (scope, organization_id). Personal
	// channels need the owner in the key, so replace that index.
	if err := gdb.Exec(`DROP INDEX IF EXISTS idx_channel_scope_name`).Error; err != nil {
		return fmt.Errorf("migrate legacy channel index: %w", err)
	}
	// Channels and models used to be bound one-to-one. Create the link table
	// first, then move every legacy model's channel into it before dropping the
	// old column.
	if err := gdb.AutoMigrate(&model.ChannelModel{}); err != nil {
		return fmt.Errorf("auto migrate channel models: %w", err)
	}
	if err := migrateLegacyModelChannels(gdb); err != nil {
		return err
	}
	// Existing channels inferred their protocol from the provider before the
	// protocol column existed. Backfill those rows after AutoMigrate adds the
	// column, while leaving any explicit protocol on upgraded databases alone.
	hadChannelProtocol := true
	channelsExist, err := tableExists(gdb, "channels")
	if err != nil {
		return fmt.Errorf("inspect channels table: %w", err)
	}
	if channelsExist {
		columns, err := tableColumns(gdb, "channels", "protocol")
		if err != nil {
			return fmt.Errorf("inspect channels protocol column: %w", err)
		}
		hadChannelProtocol = columns > 0
	}
	if err := gdb.AutoMigrate(
		&model.User{},
		&model.Session{},
		&model.CaptchaChallenge{},
		&model.EmailVerificationCode{},
		&model.Organization{},
		&model.OrganizationMember{},
		&model.OrganizationUnit{},
		&model.OrganizationInvite{},
		&model.OrganizationApplication{},
		&model.AuditLog{},
		&model.ModelSeries{},
		&model.SystemSetting{},
		&model.Channel{},
		&model.Model{},
		&model.ChannelModel{},
		&model.SmartRoute{},
		&model.SmartRouteTarget{},
		&model.ModelRoutingPolicy{},
		&model.APIToken{},
		&model.BYOKRoute{},
		&model.BYOKModel{},
		&model.BYOKSetting{},
		&model.BYOKSettingTarget{},
		&model.TrafficOrg{},
		&model.TrafficUser{},
		&model.TrafficToken{},
		&model.ModelProbe{},
		&model.SystemMetric{},
		&model.UsageLog{},
		&model.UsagePayload{},
		&model.WalletTransaction{},
		&model.Announcement{},
		&model.AlertRule{},
		&model.Alert{},
		&model.SystemAlert{},
	); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	if !hadChannelProtocol {
		if err := gdb.Exec(`UPDATE channels SET protocol = CASE
			WHEN LOWER(TRIM(provider)) = 'anthropic' THEN 'anthropic'
			WHEN LOWER(TRIM(provider)) = 'gemini' THEN 'gemini'
			ELSE 'openai'
			END`).Error; err != nil {
			return fmt.Errorf("backfill channel protocols: %w", err)
		}
	}
	if err := migrateMemberQuotas(gdb); err != nil {
		return err
	}
	if err := migrateLegacyBYOK(gdb); err != nil {
		return err
	}
	if err := migrateTrafficTables(gdb); err != nil {
		return err
	}
	if err := migrateRetiredSchema(gdb); err != nil {
		return err
	}
	if err := migrateUnitCodes(gdb); err != nil {
		return err
	}
	statements := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_org_members_single_owner
		 ON organization_members (organization_id) WHERE role = 'owner' AND status = 'active'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_org_applications_one_pending
		 ON organization_applications (applicant_user_id) WHERE status = 'pending'`,
		// The department code is the hierarchical business key. The partial
		// index lets the migration fill existing rows before the constraint
		// applies; every row created from now on has a code.
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_org_unit_code
		 ON organization_units (organization_id, code) WHERE code <> ''`,
		// Prefix aggregation for department statistics, e.g.
		// unit_code LIKE '42%'. text_pattern_ops makes the prefix usable.
		`CREATE INDEX IF NOT EXISTS idx_usage_logs_org_unit_code
		 ON usage_logs (organization_id, unit_code text_pattern_ops, created_at)`,
	}
	for _, statement := range statements {
		if err := gdb.Exec(statement).Error; err != nil {
			return fmt.Errorf("migrate index: %w", err)
		}
	}
	return nil
}

// migrateTrafficTables consolidates every legacy RPM/TPM column into the three
// dedicated traffic tables:
//
//	traffic_orgs   <- organizations.rpm, organizations.tpm
//	traffic_users  <- organization_members.rpm/tpm (org_id > 0) and users.rpm/tpm (org_id = 0)
//	traffic_tokens <- token_traffic and legacy api_tokens.rpm/tpm
//
// Rows are copied only when at least one limit is positive, matching the
// "zero inherits" rule, and all legacy columns/tables are removed after the
// copy. Every step checks the current schema first so restarting the server or
// starting from a fresh database is a no-op.
func migrateTrafficTables(gdb *gorm.DB) error {
	return gdb.Transaction(func(tx *gorm.DB) error {
		if err := migrateLegacyTokenTraffic(tx); err != nil {
			return err
		}
		if err := migrateLegacyOrganizationTraffic(tx); err != nil {
			return err
		}
		if err := migrateLegacyUserTraffic(tx); err != nil {
			return err
		}
		return migrateLegacyMemberTraffic(tx)
	})
}

func tableExists(tx *gorm.DB, table string) (bool, error) {
	var count int64
	if err := tx.Raw(`SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = ?`, table).Scan(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func tableColumns(tx *gorm.DB, table string, columns ...string) (int64, error) {
	var count int64
	err := tx.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = ? AND column_name IN ?`,
		table, columns).Scan(&count).Error
	return count, err
}

func migrateLegacyTokenTraffic(tx *gorm.DB) error {
	hasTokenTraffic, err := tableExists(tx, "token_traffic")
	if err != nil {
		return fmt.Errorf("inspect legacy token traffic table: %w", err)
	}
	if hasTokenTraffic {
		if err := tx.Exec(`INSERT INTO traffic_tokens
			(org_id, user_id, token_id, rpm, tpm, enabled, created_at, updated_at)
			SELECT t.organization_id, t.user_id, tt.token_id, tt.rpm, tt.tpm, TRUE,
			       COALESCE(tt.updated_at, NOW()), COALESCE(tt.updated_at, NOW())
			FROM token_traffic AS tt
			JOIN api_tokens AS t ON t.id = tt.token_id
			WHERE tt.rpm > 0 OR tt.tpm > 0
			ON CONFLICT (token_id) DO NOTHING`).Error; err != nil {
			return fmt.Errorf("migrate token traffic table: %w", err)
		}
		if err := tx.Exec(`DROP TABLE token_traffic`).Error; err != nil {
			return fmt.Errorf("drop legacy token traffic table: %w", err)
		}
	}

	legacyColumns, err := tableColumns(tx, "api_tokens", "rpm", "tpm", "daily_limit")
	if err != nil {
		return fmt.Errorf("inspect legacy token traffic schema: %w", err)
	}
	if legacyColumns > 0 {
		limitColumns, err := tableColumns(tx, "api_tokens", "rpm", "tpm")
		if err != nil {
			return fmt.Errorf("inspect legacy token limit columns: %w", err)
		}
		if limitColumns == 2 {
			if err := tx.Exec(`INSERT INTO traffic_tokens
				(org_id, user_id, token_id, rpm, tpm, enabled, created_at, updated_at)
				SELECT organization_id, user_id, id, rpm, tpm, TRUE, NOW(), NOW()
				FROM api_tokens
				WHERE rpm > 0 OR tpm > 0
				ON CONFLICT (token_id) DO NOTHING`).Error; err != nil {
				return fmt.Errorf("migrate api token traffic columns: %w", err)
			}
		}
		if err := tx.Exec(`ALTER TABLE api_tokens
			DROP COLUMN IF EXISTS rpm,
			DROP COLUMN IF EXISTS tpm,
			DROP COLUMN IF EXISTS daily_limit`).Error; err != nil {
			return fmt.Errorf("drop legacy api token traffic columns: %w", err)
		}
	}
	return nil
}

func migrateLegacyOrganizationTraffic(tx *gorm.DB) error {
	columns, err := tableColumns(tx, "organizations", "rpm", "tpm")
	if err != nil {
		return fmt.Errorf("inspect legacy organization traffic schema: %w", err)
	}
	if columns > 0 {
		if columns == 2 {
			if err := tx.Exec(`INSERT INTO traffic_orgs
				(org_id, rpm, tpm, enabled, created_at, updated_at)
				SELECT id, rpm, tpm, TRUE, NOW(), NOW()
				FROM organizations
				WHERE rpm > 0 OR tpm > 0
				ON CONFLICT (org_id) DO NOTHING`).Error; err != nil {
				return fmt.Errorf("migrate organization traffic columns: %w", err)
			}
		}
		if err := tx.Exec(`ALTER TABLE organizations
			DROP COLUMN IF EXISTS rpm,
			DROP COLUMN IF EXISTS tpm`).Error; err != nil {
			return fmt.Errorf("drop legacy organization traffic columns: %w", err)
		}
	}
	return nil
}

func migrateLegacyUserTraffic(tx *gorm.DB) error {
	columns, err := tableColumns(tx, "users", "rpm", "tpm")
	if err != nil {
		return fmt.Errorf("inspect legacy user traffic schema: %w", err)
	}
	if columns > 0 {
		if columns == 2 {
			if err := tx.Exec(`INSERT INTO traffic_users
				(org_id, user_id, rpm, tpm, enabled, created_at, updated_at)
				SELECT 0, id, rpm, tpm, TRUE, NOW(), NOW()
				FROM users
				WHERE rpm > 0 OR tpm > 0
				ON CONFLICT (org_id, user_id) DO NOTHING`).Error; err != nil {
				return fmt.Errorf("migrate user traffic columns: %w", err)
			}
		}
		if err := tx.Exec(`ALTER TABLE users
			DROP COLUMN IF EXISTS rpm,
			DROP COLUMN IF EXISTS tpm`).Error; err != nil {
			return fmt.Errorf("drop legacy user traffic columns: %w", err)
		}
	}
	return nil
}

func migrateLegacyMemberTraffic(tx *gorm.DB) error {
	columns, err := tableColumns(tx, "organization_members", "rpm", "tpm")
	if err != nil {
		return fmt.Errorf("inspect legacy member traffic schema: %w", err)
	}
	if columns > 0 {
		if columns == 2 {
			if err := tx.Exec(`INSERT INTO traffic_users
				(org_id, user_id, rpm, tpm, enabled, created_at, updated_at)
				SELECT organization_id, user_id, rpm, tpm, TRUE, NOW(), NOW()
				FROM organization_members
				WHERE organization_id > 0 AND (rpm > 0 OR tpm > 0)
				ON CONFLICT (org_id, user_id) DO NOTHING`).Error; err != nil {
				return fmt.Errorf("migrate member traffic columns: %w", err)
			}
		}
		if err := tx.Exec(`ALTER TABLE organization_members
			DROP COLUMN IF EXISTS rpm,
			DROP COLUMN IF EXISTS tpm`).Error; err != nil {
			return fmt.Errorf("drop legacy member traffic columns: %w", err)
		}
	}
	return nil
}

// migrateRetiredSchema removes tables and columns left behind by retired
// features. Legacy trial tokens are revoked before their column is removed so
// an old trial key cannot become usable as a regular token. Every statement is
// idempotent, so fresh databases and restarts are no-ops.
func migrateRetiredSchema(gdb *gorm.DB) error {
	legacyTrialColumns, err := tableColumns(gdb, "api_tokens", "trial")
	if err != nil {
		return fmt.Errorf("inspect legacy trial token column: %w", err)
	}
	if legacyTrialColumns > 0 {
		if err := gdb.Exec(`UPDATE api_tokens SET status = 'revoked'
			WHERE trial = TRUE AND status <> 'revoked'`).Error; err != nil {
			return fmt.Errorf("revoke legacy trial tokens: %w", err)
		}
	}
	statements := []string{
		`DROP TABLE IF EXISTS mfa_challenges`,
		`DROP TABLE IF EXISTS byok_mappings`,
		`DROP TABLE IF EXISTS quota_allocations`,
		`DELETE FROM system_settings WHERE key = 'default_model_routing_strategy'`,
		`ALTER TABLE api_tokens
			DROP COLUMN IF EXISTS scope,
			DROP COLUMN IF EXISTS free,
			DROP COLUMN IF EXISTS billing_user_id,
			DROP COLUMN IF EXISTS last_used_at,
			DROP COLUMN IF EXISTS daily_used_date,
			DROP COLUMN IF EXISTS daily_used_count,
			DROP COLUMN IF EXISTS unit_id,
			DROP COLUMN IF EXISTS unit_code,
			DROP COLUMN IF EXISTS trial,
			DROP COLUMN IF EXISTS routing_strategy`,
		`ALTER TABLE usage_logs
			DROP COLUMN IF EXISTS caller_user_id`,
		`ALTER TABLE channels
			DROP COLUMN IF EXISTS trial_enabled,
			DROP COLUMN IF EXISTS trial_rpm,
			DROP COLUMN IF EXISTS priority,
			DROP COLUMN IF EXISTS weight,
			DROP COLUMN IF EXISTS purchase_discount,
			DROP COLUMN IF EXISTS sale_multiplier`,
		`ALTER TABLE models
			DROP COLUMN IF EXISTS visibility,
			DROP COLUMN IF EXISTS trial_enabled`,
		`ALTER TABLE users
			DROP COLUMN IF EXISTS mfa_enabled,
			DROP COLUMN IF EXISTS mfa_secret,
			DROP COLUMN IF EXISTS mfa_recovery_hashes,
			DROP COLUMN IF EXISTS mfa_last_used_step`,
		`ALTER TABLE announcements
			DROP COLUMN IF EXISTS category,
			DROP COLUMN IF EXISTS starts_at,
			DROP COLUMN IF EXISTS expires_at,
			DROP COLUMN IF EXISTS pinned_until`,
		`ALTER TABLE audit_logs
			DROP COLUMN IF EXISTS target_type,
			DROP COLUMN IF EXISTS target_id,
			DROP COLUMN IF EXISTS module`,
	}
	for _, statement := range statements {
		if err := gdb.Exec(statement).Error; err != nil {
			return fmt.Errorf("drop retired schema: %w", err)
		}
	}
	return nil
}

// migrateUnitCodes assigns hierarchical codes to departments that predate the
// code column. Codes are allocated top-down from the organization and parent
// counters, are immutable, and are never reused. Usage rows that only carry a
// unit id are backfilled from the newly assigned code.
func migrateUnitCodes(gdb *gorm.DB) error {
	return gdb.Transaction(func(tx *gorm.DB) error {
		var orgIDs []int64
		if err := tx.Model(&model.Organization{}).Order("id ASC").Pluck("id", &orgIDs).Error; err != nil {
			return fmt.Errorf("migrate unit codes: list organizations: %w", err)
		}
		for _, orgID := range orgIDs {
			if err := migrateOrgUnitCodes(tx, orgID); err != nil {
				return err
			}
		}
		if err := tx.Exec(`UPDATE usage_logs AS l SET unit_code = u.code
			FROM organization_units AS u
			WHERE l.unit_id = u.id AND l.unit_code = '' AND u.code <> ''`).Error; err != nil {
			return fmt.Errorf("migrate unit codes: backfill snapshots: %w", err)
		}
		return nil
	})
}

func migrateOrgUnitCodes(tx *gorm.DB, orgID int64) error {
	var units []model.OrganizationUnit
	if err := tx.Where("organization_id = ?", orgID).Order("depth ASC, id ASC").Find(&units).Error; err != nil {
		return fmt.Errorf("migrate unit codes: load organization %d: %w", orgID, err)
	}
	if len(units) == 0 {
		return nil
	}
	var org model.Organization
	if err := tx.Select("id", "next_unit_root_seq").First(&org, orgID).Error; err != nil {
		return fmt.Errorf("migrate unit codes: load organization %d: %w", orgID, err)
	}
	byID := make(map[int64]*model.OrganizationUnit, len(units))
	for i := range units {
		byID[units[i].ID] = &units[i]
	}
	// Only rows whose code or child counter actually changes are written, so
	// restarting the server does not rewrite every department row.
	dirty := make(map[int64]bool, len(units))
	// Keep counters at least as high as the sequences already present, so a
	// partially migrated database never hands out a duplicate code.
	rootSeq := org.NextUnitRootSeq
	for i := range units {
		unit := &units[i]
		if unit.Code == "" {
			continue
		}
		seq := model.DecodeUnitCodeSegment(unit.Code[len(unit.Code)-model.UnitCodeSegmentLen:])
		if unit.ParentID == 0 {
			if seq > rootSeq {
				rootSeq = seq
			}
			continue
		}
		if parent := byID[unit.ParentID]; parent != nil && seq > parent.NextChildSeq {
			parent.NextChildSeq = seq
			dirty[parent.ID] = true
		}
	}
	for i := range units {
		unit := &units[i]
		if unit.Code != "" {
			continue
		}
		if unit.ParentID == 0 {
			rootSeq++
			segment, err := model.FormatUnitCodeSegment(rootSeq)
			if err != nil {
				return fmt.Errorf("migrate unit codes: organization %d is out of root codes: %w", orgID, err)
			}
			unit.Code = segment
			dirty[unit.ID] = true
			continue
		}
		parent := byID[unit.ParentID]
		if parent == nil || parent.Code == "" {
			return fmt.Errorf("migrate unit codes: organization %d unit %d has no coded parent", orgID, unit.ID)
		}
		parent.NextChildSeq++
		segment, err := model.FormatUnitCodeSegment(parent.NextChildSeq)
		if err != nil {
			return fmt.Errorf("migrate unit codes: department %d is out of child codes: %w", parent.ID, err)
		}
		unit.Code = parent.Code + segment
		if len(unit.Code) > model.UnitCodeMaxLen {
			return fmt.Errorf("migrate unit codes: department %d exceeds %d levels", unit.ID, model.UnitCodeMaxDepth)
		}
		dirty[unit.ID] = true
		dirty[parent.ID] = true
	}
	// Parents appear before children in depth order, so a parent's code is
	// final before its children are allocated.
	for i := range units {
		unit := &units[i]
		if !dirty[unit.ID] {
			continue
		}
		if err := tx.Model(&model.OrganizationUnit{}).Where("id = ?", unit.ID).
			Updates(map[string]any{"code": unit.Code, "next_child_seq": unit.NextChildSeq}).Error; err != nil {
			return fmt.Errorf("migrate unit codes: store unit %d: %w", unit.ID, err)
		}
	}
	if rootSeq != org.NextUnitRootSeq {
		if err := tx.Model(&model.Organization{}).Where("id = ?", orgID).
			Update("next_unit_root_seq", rootSeq).Error; err != nil {
			return fmt.Errorf("migrate unit codes: store organization %d counter: %w", orgID, err)
		}
	}
	return nil
}

// migrateLegacyBYOK upgrades older BYOK schemas: fallback_mode becomes
// fallback_to_platform, user-level fallback mappings move onto BYOK models,
// and per-relay priority/weight move into the single scheduling record's
// selected targets before the old route columns are dropped.
func migrateLegacyBYOK(gdb *gorm.DB) error {
	return gdb.Transaction(func(tx *gorm.DB) error {
		// The previous schema stored a single fallback_mode on byok_settings.
		// Translate it to the new scheduling record once, then drop the old
		// column so it can no longer block inserts with its NOT NULL constraint.
		hasSetting, err := tableExists(tx, "byok_settings")
		if err != nil {
			return fmt.Errorf("inspect legacy BYOK settings: %w", err)
		}
		if hasSetting {
			count, err := tableColumns(tx, "byok_settings", "fallback_mode")
			if err != nil {
				return fmt.Errorf("inspect legacy BYOK fallback_mode column: %w", err)
			}
			if count > 0 {
				if err := tx.Exec(`UPDATE byok_settings
					SET fallback_to_platform = (fallback_mode = 'platform_fallback')`).Error; err != nil {
					return fmt.Errorf("migrate legacy BYOK fallback mode: %w", err)
				}
				if err := tx.Exec(`ALTER TABLE byok_settings DROP COLUMN fallback_mode`).Error; err != nil {
					return fmt.Errorf("drop legacy BYOK fallback_mode column: %w", err)
				}
			}
		}
		// Copy the old user-level model -> platform model map onto each BYOK
		// model row. New rows always carry an explicit fallback_model_id.
		hasMappings, err := tableExists(tx, "byok_mappings")
		if err != nil {
			return fmt.Errorf("inspect legacy BYOK mappings: %w", err)
		}
		if hasMappings {
			if err := tx.Exec(`UPDATE byok_models AS bm
				SET fallback_model_id = m.fallback_model_id
				FROM byok_mappings AS m
				WHERE bm.fallback_model_id = 0
					AND m.user_id = bm.user_id
					AND m.model_key = bm.model_key`).Error; err != nil {
				return fmt.Errorf("migrate legacy BYOK model mappings: %w", err)
			}
		}
		// Per-relay scheduling fields now live in the scheduling record's
		// selected targets. Copy each legacy relay before removing the columns.
		hasRoutes, err := tableExists(tx, "byok_routes")
		if err != nil {
			return fmt.Errorf("inspect legacy BYOK routes: %w", err)
		}
		if hasRoutes {
			hasPriority, err := tableColumns(tx, "byok_routes", "priority")
			if err != nil {
				return fmt.Errorf("inspect legacy BYOK route priority column: %w", err)
			}
			hasWeight, err := tableColumns(tx, "byok_routes", "weight")
			if err != nil {
				return fmt.Errorf("inspect legacy BYOK route weight column: %w", err)
			}
			if hasPriority > 0 || hasWeight > 0 {
				// Legacy route priority ordered relays from low to high. The
				// scheduling record follows smart scheduling where higher
				// numbers run first, so invert the value to preserve the order.
				priorityExpr := "0"
				if hasPriority > 0 {
					priorityExpr = "10000 - r.priority"
				}
				weightExpr := "100"
				if hasWeight > 0 {
					weightExpr = "r.weight"
				}
				if err := tx.Exec(`INSERT INTO byok_setting_targets
					(user_id, byok_id, priority, weight, created_at, updated_at)
					SELECT r.user_id, r.id, ` + priorityExpr + `, ` + weightExpr + `, NOW(), NOW()
					FROM byok_routes AS r
					WHERE NOT EXISTS (
						SELECT 1 FROM byok_setting_targets AS t
						WHERE t.user_id = r.user_id AND t.byok_id = r.id
					)`).Error; err != nil {
					return fmt.Errorf("migrate legacy BYOK route scheduling: %w", err)
				}
				if err := tx.Exec(`ALTER TABLE byok_routes
					DROP COLUMN IF EXISTS priority,
					DROP COLUMN IF EXISTS weight`).Error; err != nil {
					return fmt.Errorf("drop legacy BYOK route scheduling columns: %w", err)
				}
			}
		}
		return nil
	})
}

// migrateMemberQuotas folds legacy quota_allocation rows into member
// consumed and remaining amounts; unclaimed department allowances return to
// the organization wallet because departments no longer hold quota. Every
// active allocation is then closed so the upgrade is idempotent.
func migrateMemberQuotas(gdb *gorm.DB) error {
	hasAllocations, err := tableExists(gdb, "quota_allocations")
	if err != nil {
		return fmt.Errorf("inspect legacy quota allocations: %w", err)
	}
	if !hasAllocations {
		return nil
	}
	return gdb.Transaction(func(tx *gorm.DB) error {
		statements := []string{
			`WITH totals AS (
				SELECT organization_id, user_id,
				       SUM(amount_micros) AS amount, SUM(used_micros) AS used
				FROM quota_allocations
				WHERE status = 'active' AND user_id IS NOT NULL
				GROUP BY organization_id, user_id
			)
			UPDATE organization_members AS m
			SET quota_micros = m.quota_micros + totals.amount,
			    used_micros = m.used_micros + totals.used,
			    updated_at = NOW()
			FROM totals
			WHERE m.organization_id = totals.organization_id AND m.user_id = totals.user_id`,
			`WITH unclaimed AS (
				SELECT organization_id, SUM(amount_micros - used_micros) AS remaining
				FROM quota_allocations
				WHERE status = 'active' AND unit_id IS NOT NULL
				GROUP BY organization_id
			)
			UPDATE organizations AS o
			SET balance_micros = o.balance_micros + unclaimed.remaining,
			    updated_at = NOW()
			FROM unclaimed
			WHERE o.id = unclaimed.organization_id AND unclaimed.remaining > 0`,
			`UPDATE quota_allocations
			SET status = 'reclaimed', amount_micros = used_micros, updated_at = NOW()
			WHERE status = 'active'`,
		}
		for _, statement := range statements {
			if err := tx.Exec(statement).Error; err != nil {
				return fmt.Errorf("migrate member quotas: %w", err)
			}
		}
		return nil
	})
}

// migrateLegacyModelChannels is a one-time upgrade from the per-channel model
// catalog. Every model is linked to its former channel, duplicate catalog rows
// with the same name are merged into the lowest ID, and the legacy column and
// indexes are removed so a model name is unique per scope.
func migrateLegacyModelChannels(gdb *gorm.DB) error {
	var legacyColumns int64
	if err := gdb.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'models' AND column_name = 'channel_id'`).
		Scan(&legacyColumns).Error; err != nil {
		return fmt.Errorf("inspect legacy model schema: %w", err)
	}
	if legacyColumns == 0 {
		return nil
	}
	return gdb.Transaction(func(tx *gorm.DB) error {
		statements := []string{
			`INSERT INTO channel_models (channel_id, model_id, ratio, status, created_at, updated_at)
			 SELECT channel_id, id, 1, 'active', NOW(), NOW() FROM models WHERE channel_id > 0
			 ON CONFLICT (channel_id, model_id) DO NOTHING`,
			`CREATE TEMP TABLE model_dedupe ON COMMIT DROP AS
			 SELECT id AS duplicate_id, keeper_id FROM (
				SELECT id, MIN(id) OVER (PARTITION BY scope, owner_user_id, organization_id, name_key) AS keeper_id
				FROM models
			 ) duplicates WHERE id <> keeper_id`,
			`UPDATE channel_models cm SET model_id = d.keeper_id
			 FROM model_dedupe d
			 WHERE cm.model_id = d.duplicate_id
			   AND NOT EXISTS (
				SELECT 1 FROM channel_models existing
				WHERE existing.channel_id = cm.channel_id AND existing.model_id = d.keeper_id
			   )`,
			`DELETE FROM channel_models WHERE model_id IN (SELECT duplicate_id FROM model_dedupe)`,
			// The probe key now includes the channel so each channel serving a
			// model records its own measurement. Drop the old unique key before
			// merging duplicate models, whose probes may share a minute.
			`DROP INDEX IF EXISTS idx_model_probe_minute`,
			`UPDATE model_probes p SET model_id = d.keeper_id
			 FROM model_dedupe d WHERE p.model_id = d.duplicate_id`,
			`UPDATE usage_logs u SET model_id = d.keeper_id
			 FROM model_dedupe d WHERE u.model_id = d.duplicate_id`,
			`DELETE FROM models WHERE id IN (SELECT duplicate_id FROM model_dedupe)`,
			`DROP INDEX IF EXISTS idx_model_channel_name`,
			`ALTER TABLE models DROP COLUMN channel_id`,
		}
		for _, statement := range statements {
			if err := tx.Exec(statement).Error; err != nil {
				return fmt.Errorf("migrate legacy model channels: %w", err)
			}
		}
		return nil
	})
}
