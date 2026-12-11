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
	if err := gdb.AutoMigrate(
		&model.User{},
		&model.Session{},
		&model.MFAChallenge{},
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
		&model.TokenTraffic{},
		&model.ModelProbe{},
		&model.QuotaAllocation{},
		&model.UsageLog{},
		&model.UsagePayload{},
		&model.WalletTransaction{},
		&model.Announcement{},
		&model.AlertRule{},
		&model.Alert{},
	); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	if err := migrateMemberQuotas(gdb); err != nil {
		return err
	}
	if err := migrateTokenTraffic(gdb); err != nil {
		return err
	}
	statements := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_org_members_single_owner
		 ON organization_members (organization_id) WHERE role = 'owner' AND status = 'active'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_org_applications_one_pending
		 ON organization_applications (applicant_user_id) WHERE status = 'pending'`,
	}
	for _, statement := range statements {
		if err := gdb.Exec(statement).Error; err != nil {
			return fmt.Errorf("migrate index: %w", err)
		}
	}
	return nil
}

// migrateTokenTraffic moves per-key limits out of api_tokens. The limits now
// live in token_traffic, which the traffic-control pages edit directly, so the
// legacy columns are copied once and then removed. A fresh database has no
// legacy columns and skips the migration.
func migrateTokenTraffic(gdb *gorm.DB) error {
	var legacyColumns int64
	if err := gdb.Raw(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'api_tokens'
		  AND column_name IN ('rpm', 'tpm', 'daily_limit')`).Scan(&legacyColumns).Error; err != nil {
		return fmt.Errorf("inspect legacy token traffic schema: %w", err)
	}
	if legacyColumns == 0 {
		return nil
	}
	return gdb.Transaction(func(tx *gorm.DB) error {
		statements := []string{
			`INSERT INTO token_traffic (token_id, rpm, tpm, daily_limit, updated_at)
			 SELECT id, rpm, tpm, daily_limit, NOW() FROM api_tokens
			 WHERE rpm > 0 OR tpm > 0 OR daily_limit > 0
			 ON CONFLICT (token_id) DO NOTHING`,
			`ALTER TABLE api_tokens
			 DROP COLUMN IF EXISTS rpm,
			 DROP COLUMN IF EXISTS tpm,
			 DROP COLUMN IF EXISTS daily_limit`,
		}
		for _, statement := range statements {
			if err := tx.Exec(statement).Error; err != nil {
				return fmt.Errorf("migrate token traffic: %w", err)
			}
		}
		return nil
	})
}

// migrateMemberQuotas moves the legacy allocation ledger into the fixed
// allowance columns on organization_members. Member allocations keep their
// consumed and remaining amounts; unclaimed department allowances return to
// the organization wallet because departments no longer hold quota. Every
// active allocation is then closed so the upgrade is idempotent.
func migrateMemberQuotas(gdb *gorm.DB) error {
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
