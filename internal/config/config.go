package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr        string
	AppEnv      string
	DatabaseURL string
	// LogURL selects the call-log database. Empty keeps usage_logs in
	// PostgreSQL; a clickhouse:// URL moves logs to ClickHouse and enables the
	// asynchronous batch writer. Billing always stays in PostgreSQL.
	LogURL           string
	LogFlushBatch    int
	LogFlushInterval time.Duration
	LogQueueSize     int
	LogRetries       int
	// SnowflakeNodeID distinguishes gateway instances sharing one log database.
	// The 53-bit numeric request id reserves 4 bits for it (0-15).
	SnowflakeNodeID uint8
	// RedisAddr enables the member-department cache, the traffic-limit cache
	// and the shared rate-limit counters. An empty value disables caching and
	// every lookup falls back to PostgreSQL and the in-memory limiter.
	RedisAddr          string
	CookieSecure       bool
	SessionIdleTTL     time.Duration
	SessionAbsoluteTTL time.Duration
	CSRFSecret         []byte
	EncryptionKey      []byte
	MaxOrgsPerUser     int
	AdminUsername      string
	AdminPassword      string
	AllowedOrigins     map[string]struct{}
	WebDist            string
	// DiskPath is the filesystem the system monitor reports. Inside a
	// container, point it at the volume or writable layer that matters.
	DiskPath        string
	TrustedProxies  []string
	ChatTimeout     time.Duration
	ChatRPM         int
	TrialDailyLimit int
	// StoreRequestPayloads is the startup default for storing LLM call input
	// and output. Administrators can change it at runtime from the settings
	// table, which overrides this value.
	StoreRequestPayloads bool
	USDToCNYRate         float64
	ModelProbeEnabled    bool
	ModelProbeInterval   time.Duration
	// License keys are optional base64-encoded Ed25519 keys. When supplied, the
	// public key verifies imported licenses and the private key issues them. When
	// absent, the server generates and stores a keypair in the settings table.
	LicensePublicKey  string
	LicensePrivateKey string
	// Timezone is the display timezone for overview charts and range parsing.
	// Call-log buckets are cut in this zone so a UTC database still shows
	// day boundaries where the users are.
	Timezone *time.Location
}

func Load() (Config, error) {
	cfg := Config{
		Addr:           env("ORG_PORTAL_ADDR", ":8080"),
		AppEnv:         env("ORG_PORTAL_APP_ENV", "development"),
		DatabaseURL:    env("ORG_PORTAL_DATABASE_URL", "postgres://jetty:jettypass@127.0.0.1:5432/org_portal?sslmode=disable"),
		RedisAddr:      env("ORG_PORTAL_REDIS_ADDR", "127.0.0.1:6379"),
		LogURL:         strings.TrimSpace(env("ORG_PORTAL_LOG_URL", "")),
		AdminUsername:  strings.ToLower(strings.TrimSpace(env("ORG_PORTAL_ADMIN_USERNAME", "admin"))),
		AdminPassword:  env("ORG_PORTAL_ADMIN_PASSWORD", "1"),
		WebDist:        env("ORG_PORTAL_WEB_DIST", "web/dist"),
		DiskPath:       env("ORG_PORTAL_DISK_PATH", "/"),
		TrustedProxies: splitList(env("ORG_PORTAL_TRUSTED_PROXIES", "")),
	}

	var err error
	if cfg.CookieSecure, err = strconv.ParseBool(env("ORG_PORTAL_COOKIE_SECURE", "false")); err != nil {
		return Config{}, fmt.Errorf("ORG_PORTAL_COOKIE_SECURE: %w", err)
	}
	if cfg.SessionIdleTTL, err = hoursEnv("ORG_PORTAL_SESSION_IDLE_HOURS", 24); err != nil {
		return Config{}, err
	}
	if cfg.SessionAbsoluteTTL, err = hoursEnv("ORG_PORTAL_SESSION_ABSOLUTE_HOURS", 168); err != nil {
		return Config{}, err
	}
	if cfg.MaxOrgsPerUser, err = strconv.Atoi(env("ORG_PORTAL_MAX_ORGS_PER_USER", "3")); err != nil || cfg.MaxOrgsPerUser < 1 {
		return Config{}, fmt.Errorf("ORG_PORTAL_MAX_ORGS_PER_USER must be a positive integer")
	}
	chatTimeout, err := strconv.Atoi(env("ORG_PORTAL_CHAT_TIMEOUT_SECONDS", "60"))
	if err != nil || chatTimeout < 1 || chatTimeout > 300 {
		return Config{}, fmt.Errorf("ORG_PORTAL_CHAT_TIMEOUT_SECONDS must be between 1 and 300")
	}
	cfg.ChatTimeout = time.Duration(chatTimeout) * time.Second
	if cfg.ChatRPM, err = strconv.Atoi(env("ORG_PORTAL_CHAT_RPM", "30")); err != nil || cfg.ChatRPM < 1 {
		return Config{}, fmt.Errorf("ORG_PORTAL_CHAT_RPM must be a positive integer")
	}
	if cfg.TrialDailyLimit, err = strconv.Atoi(env("ORG_PORTAL_TRIAL_DAILY_LIMIT", "100")); err != nil || cfg.TrialDailyLimit < 1 {
		return Config{}, fmt.Errorf("ORG_PORTAL_TRIAL_DAILY_LIMIT must be a positive integer")
	}
	if cfg.StoreRequestPayloads, err = strconv.ParseBool(env("ORG_PORTAL_STORE_REQUEST_PAYLOADS", "false")); err != nil {
		return Config{}, fmt.Errorf("ORG_PORTAL_STORE_REQUEST_PAYLOADS must be true or false")
	}
	if cfg.USDToCNYRate, err = strconv.ParseFloat(env("ORG_PORTAL_USD_CNY_RATE", "7.2"), 64); err != nil || cfg.USDToCNYRate < 0.1 || cfg.USDToCNYRate > 100 {
		return Config{}, fmt.Errorf("ORG_PORTAL_USD_CNY_RATE must be a number between 0.1 and 100")
	}
	if cfg.ModelProbeEnabled, err = strconv.ParseBool(env("ORG_PORTAL_MODEL_PROBE_ENABLED", "true")); err != nil {
		return Config{}, fmt.Errorf("ORG_PORTAL_MODEL_PROBE_ENABLED must be true or false")
	}
	probeSeconds, err := strconv.Atoi(env("ORG_PORTAL_MODEL_PROBE_INTERVAL_SECONDS", "60"))
	if err != nil || probeSeconds < 10 || probeSeconds > 3600 {
		return Config{}, fmt.Errorf("ORG_PORTAL_MODEL_PROBE_INTERVAL_SECONDS must be between 10 and 3600")
	}
	cfg.ModelProbeInterval = time.Duration(probeSeconds) * time.Second
	if cfg.LogFlushBatch, err = strconv.Atoi(env("ORG_PORTAL_LOG_FLUSH_BATCH", "200")); err != nil || cfg.LogFlushBatch < 1 || cfg.LogFlushBatch > 10000 {
		return Config{}, fmt.Errorf("ORG_PORTAL_LOG_FLUSH_BATCH must be between 1 and 10000")
	}
	logFlushSeconds, err := strconv.Atoi(env("ORG_PORTAL_LOG_FLUSH_INTERVAL_SECONDS", "1"))
	if err != nil || logFlushSeconds < 1 || logFlushSeconds > 60 {
		return Config{}, fmt.Errorf("ORG_PORTAL_LOG_FLUSH_INTERVAL_SECONDS must be between 1 and 60")
	}
	cfg.LogFlushInterval = time.Duration(logFlushSeconds) * time.Second
	if cfg.LogQueueSize, err = strconv.Atoi(env("ORG_PORTAL_LOG_QUEUE_SIZE", "10000")); err != nil || cfg.LogQueueSize < 100 || cfg.LogQueueSize > 1000000 {
		return Config{}, fmt.Errorf("ORG_PORTAL_LOG_QUEUE_SIZE must be between 100 and 1000000")
	}
	if cfg.LogRetries, err = strconv.Atoi(env("ORG_PORTAL_LOG_RETRIES", "2")); err != nil || cfg.LogRetries < 0 || cfg.LogRetries > 5 {
		return Config{}, fmt.Errorf("ORG_PORTAL_LOG_RETRIES must be between 0 and 5")
	}
	snowflakeNode, err := strconv.Atoi(env("ORG_PORTAL_SNOWFLAKE_NODE_ID", "0"))
	if err != nil || snowflakeNode < 0 || snowflakeNode > 15 {
		return Config{}, fmt.Errorf("ORG_PORTAL_SNOWFLAKE_NODE_ID must be between 0 and 15")
	}
	cfg.SnowflakeNodeID = uint8(snowflakeNode)

	secret := strings.TrimSpace(os.Getenv("ORG_PORTAL_CSRF_SECRET"))
	if secret == "" {
		log.Printf("ORG_PORTAL_CSRF_SECRET is empty: a random secret is generated on every start, so saved channel API keys become unreadable after a restart; set ORG_PORTAL_CSRF_SECRET or ORG_PORTAL_SECRET_KEY")
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return Config{}, fmt.Errorf("generate csrf secret: %w", err)
		}
		cfg.CSRFSecret = raw
	} else {
		cfg.CSRFSecret = []byte(secret)
	}

	keyMaterial := strings.TrimSpace(os.Getenv("ORG_PORTAL_SECRET_KEY"))
	if keyMaterial == "" {
		keyMaterial = string(cfg.CSRFSecret)
	}
	key := sha256.Sum256([]byte(keyMaterial))
	cfg.EncryptionKey = key[:]

	cfg.AllowedOrigins = make(map[string]struct{})
	for _, origin := range splitList(env("ORG_PORTAL_ALLOWED_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173")) {
		cfg.AllowedOrigins[strings.TrimRight(origin, "/")] = struct{}{}
	}

	cfg.LicensePublicKey = strings.TrimSpace(os.Getenv("ORG_PORTAL_LICENSE_PUBLIC_KEY"))
	cfg.LicensePrivateKey = strings.TrimSpace(os.Getenv("ORG_PORTAL_LICENSE_PRIVATE_KEY"))

	timezone, err := time.LoadLocation(strings.TrimSpace(env("ORG_PORTAL_TIMEZONE", "Asia/Shanghai")))
	if err != nil {
		return Config{}, fmt.Errorf("ORG_PORTAL_TIMEZONE: %w", err)
	}
	cfg.Timezone = timezone

	return cfg, nil
}

func (c Config) Production() bool {
	return strings.EqualFold(c.AppEnv, "production")
}

func env(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func hoursEnv(key string, fallback int) (time.Duration, error) {
	value, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil || value < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return time.Duration(value) * time.Hour, nil
}

func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := make([]string, 0)
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// DevCSRFSecret returns a stable value for tests that need a deterministic secret.
func DevCSRFSecret() []byte {
	return []byte(base64.RawURLEncoding.EncodeToString([]byte("org-portal-dev-secret")))
}
