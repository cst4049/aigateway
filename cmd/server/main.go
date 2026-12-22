package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"org-portal/internal/api"
	"org-portal/internal/config"
	"org-portal/internal/db"
	"org-portal/internal/logstore"
	"org-portal/internal/service"
)

func main() {
	// Pick up .env for a plain `go run ./cmd/server` without overriding values
	// the process environment already provides. An explicitly exported empty
	// value is treated as missing so an accidental `VAR=` cannot hide .env.
	if values, err := godotenv.Read(".env"); err == nil {
		for key, value := range values {
			if strings.TrimSpace(os.Getenv(key)) == "" {
				_ = os.Setenv(key, value)
			}
		}
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	gdb, err := db.Open(cfg.DatabaseURL, cfg.Production())
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	if err := db.Migrate(gdb); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	audit := service.NewAuditService(gdb)
	notify := service.NewNotificationService(gdb, audit, cfg.EncryptionKey)
	settings := service.NewSettingsService(gdb, audit, cfg.MaxOrgsPerUser, cfg.TrialDailyLimit, cfg.ChatRPM, cfg.StoreRequestPayloads, cfg.SessionIdleTTL, cfg.SessionAbsoluteTTL, cfg.ModelProbeInterval)
	auth := service.NewAuthService(gdb, cfg, audit, settings, notify)
	if err := auth.EnsureBootstrapAdmin(); err != nil {
		log.Fatalf("bootstrap admin: %v", err)
	}
	logStore, err := logstore.Open(cfg.LogURL, gdb, logstore.Options{
		FlushBatch:    cfg.LogFlushBatch,
		FlushInterval: cfg.LogFlushInterval,
		QueueSize:     cfg.LogQueueSize,
		Retries:       cfg.LogRetries,
	})
	if err != nil {
		// Call logs are not part of billing, so a log database outage must not
		// stop the gateway from serving requests. Keep logging to PostgreSQL
		// until the dedicated log store is reachable again.
		log.Printf("log store unavailable, falling back to PostgreSQL: %v", err)
		logStore = logstore.NewPostgres(gdb)
	}
	defer func() {
		if err := logStore.Close(); err != nil {
			log.Printf("close log store: %v", err)
		}
	}()

	app := api.New(cfg, gdb, logStore)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.StartProbes(ctx)
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("org-portal listening on %s (env=%s)", cfg.Addr, cfg.AppEnv)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	if err := logStore.Close(); err != nil {
		log.Printf("close log store: %v", err)
	}
}
