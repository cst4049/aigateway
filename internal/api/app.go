package api

import (
	"context"
	"log"

	"org-portal/internal/cache"
	"org-portal/internal/config"
	"org-portal/internal/logstore"
	"org-portal/internal/service"
	"org-portal/internal/service/common"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type App struct {
	cfg           config.Config
	auth          *service.AuthService
	orgs          *service.OrgService
	applications  *service.ApplicationService
	admin         *service.AdminService
	audit         *service.AuditService
	settings      *service.SettingsService
	notify        *service.NotificationService
	license       *service.LicenseService
	llm           *service.LLMService
	payment       *service.PaymentService
	systemMonitor *service.SystemMonitorService
	systemAlerts  *service.SystemAlertService
	announcements *service.AnnouncementService
	alerts        *service.AlertService
	limiter       common.RateLimiter
	engine        *gin.Engine
}

// New builds the HTTP application. An optional log store selects the call-log
// backend; without it usage_logs stays in the main PostgreSQL database.
func New(cfg config.Config, db *gorm.DB, logStores ...*logstore.Store) *App {
	logstore.SetSnowflakeNodeID(cfg.SnowflakeNodeID)
	var logStore *logstore.Store
	if len(logStores) > 0 && logStores[0] != nil {
		logStore = logStores[0]
	} else {
		logStore = logstore.NewPostgres(db)
	}
	audit := service.NewAuditService(db)
	notify := service.NewNotificationService(db, audit, cfg.EncryptionKey)
	settings := service.NewSettingsService(db, audit, cfg.MaxOrgsPerUser, cfg.TrialDailyLimit, cfg.ChatRPM, cfg.StoreRequestPayloads, cfg.SessionIdleTTL, cfg.SessionAbsoluteTTL, cfg.ModelProbeInterval)
	license := service.NewLicenseService(db, audit, cfg.EncryptionKey, cfg.LicensePublicKey, cfg.LicensePrivateKey)
	orgs := service.NewOrgService(db, audit, settings)
	admin := service.NewAdminService(db, audit, settings, notify)
	llm := service.NewLLMService(db, audit, orgs, settings, cfg.EncryptionKey, cfg.ChatTimeout, cfg.USDToCNYRate)
	llm.SetLogStore(logStore)
	// One cache instance is shared by every service that reads or invalidates
	// derived member departments.
	unitCache := cache.NewMemberUnitCache(cfg.RedisAddr)
	orgs.SetUnitCache(unitCache)
	admin.SetUnitCache(unitCache)
	llm.SetUnitCache(unitCache)
	llm.SetTrafficLimitCache(cache.NewTrafficLimitCache(cfg.RedisAddr))
	// Overview chart buckets are cut in the configured display timezone so a
	// UTC database still groups calls by the days the users live in.
	llm.SetTimezone(cfg.Timezone)
	var limiter common.RateLimiter = NewRateLimiter()
	if redisLimiter := cache.NewRedisRateLimiter(cfg.RedisAddr); redisLimiter != nil {
		limiter = redisLimiter
	}
	systemAlerts := service.NewSystemAlertService(db, settings)
	// Probe history lives with the call logs; alert and channel tables stay in
	// the main database.
	if logStore.Dialect() == logstore.DialectClickHouse {
		systemAlerts.SetProbeDB(logStore.DB())
	}
	app := &App{
		cfg:           cfg,
		auth:          service.NewAuthService(db, cfg, audit, settings, notify),
		orgs:          orgs,
		applications:  service.NewApplicationService(db, audit, settings),
		admin:         admin,
		audit:         audit,
		settings:      settings,
		notify:        notify,
		license:       license,
		llm:           llm,
		payment:       service.NewPaymentService(db, audit, orgs),
		systemMonitor: service.NewSystemMonitorService(db, settings, cfg.DiskPath, systemAlerts),
		systemAlerts:  systemAlerts,
		announcements: service.NewAnnouncementService(db, audit),
		alerts:        service.NewAlertService(db),
		limiter:       limiter,
	}
	// Share one limiter between the HTTP layer and the model-call path so all
	// session, trial, token, member, tenant and channel-model counters use the
	// same store.
	app.llm.SetLimiter(app.limiter)
	if !cfg.Production() {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}
	engine := gin.New()
	engine.Use(gin.Logger(), gin.CustomRecovery(func(c *gin.Context, recovered any) {
		log.Printf("panic on %s %s: %v", c.Request.Method, c.Request.URL.Path, recovered)
		c.AbortWithStatusJSON(500, gin.H{"error": errorBody{Code: "internal_error", Message: "Something went wrong. Please try again."}})
	}))
	engine.MaxMultipartMemory = 4 << 20
	if len(cfg.TrustedProxies) > 0 {
		_ = engine.SetTrustedProxies(cfg.TrustedProxies)
	} else {
		_ = engine.SetTrustedProxies(nil)
	}
	engine.Use(app.securityHeaders(), app.cors(), app.bodyLimit())
	app.engine = engine
	app.routes()
	return app
}

func (a *App) Handler() *gin.Engine {
	return a.engine
}

// StartProbes starts the periodic health and resource monitors. Channel probes
// and their alert evaluation follow ORG_PORTAL_MODEL_PROBE_ENABLED; the system
// resource sampler always runs so the monitoring page always has current disk,
// database and network numbers, and its samples feed the disk and memory
// alerts. All intervals are read from the runtime settings.
func (a *App) StartProbes(ctx context.Context) {
	if a.cfg.ModelProbeEnabled {
		a.llm.StartMonitor(ctx)
		a.systemAlerts.Start(ctx)
	}
	a.systemMonitor.Start(ctx)
}
