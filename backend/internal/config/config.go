package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr             string
	DBPath           string
	Env              string // production | development
	VisitorPepper    string
	TurnstileSiteKey string
	TurnstileSecret  string
	AllowedOrigins   []string
	EssaysIndexURL   string
	BackupDir        string
	SessionTTL       time.Duration
	RawRetentionDays int
	BackupKeep       int
	Version          string
	Commit           string
}

// Turnstile test keys documented by Cloudflare. They must never enable public
// writes in production.
const (
	TestSiteKeyPass  = "1x00000000000000000000AA"
	TestSiteKeyBlock = "2x00000000000000000000AB"
	TestSecretPass   = "1x0000000000000000000000000000000AA"
	TestSecretFail   = "2x0000000000000000000000000000000AA"
	TestSecretSpent  = "3x0000000000000000000000000000000AA"
)

func IsTestSiteKey(key string) bool {
	return key == TestSiteKeyPass || key == TestSiteKeyBlock || key == "3x00000000000000000000FF"
}

func IsTestSecret(secret string) bool {
	return secret == TestSecretPass || secret == TestSecretFail || secret == TestSecretSpent
}

func envOr(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return value, nil
}

// Load reads configuration from the environment and validates it.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:             envOr("INSIGHTS_ADDR", "127.0.0.1:8790"),
		DBPath:           envOr("INSIGHTS_DB_PATH", "/var/lib/billw-insights/insights.db"),
		Env:              envOr("INSIGHTS_ENV", "production"),
		VisitorPepper:    envOr("INSIGHTS_VISITOR_PEPPER", ""),
		TurnstileSiteKey: envOr("INSIGHTS_TURNSTILE_SITE_KEY", ""),
		TurnstileSecret:  envOr("INSIGHTS_TURNSTILE_SECRET", ""),
		EssaysIndexURL:   envOr("INSIGHTS_ESSAYS_INDEX_URL", "https://www.billw.top/essays/index.json"),
		BackupDir:        envOr("INSIGHTS_BACKUP_DIR", "/var/backups/billw-insights"),
	}
	origins := envOr("INSIGHTS_ALLOWED_ORIGINS", "https://www.billw.top,https://billw.top")
	for _, origin := range strings.Split(origins, ",") {
		origin = strings.TrimRight(strings.TrimSpace(origin), "/")
		if origin != "" {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, origin)
		}
	}
	if len(cfg.AllowedOrigins) == 0 {
		return nil, fmt.Errorf("INSIGHTS_ALLOWED_ORIGINS must list at least one origin")
	}
	ttlHours, err := envInt("INSIGHTS_SESSION_TTL_HOURS", 168)
	if err != nil {
		return nil, err
	}
	cfg.SessionTTL = time.Duration(ttlHours) * time.Hour
	rawDays, err := envInt("INSIGHTS_RAW_RETENTION_DAYS", 90)
	if err != nil {
		return nil, err
	}
	cfg.RawRetentionDays = rawDays
	keep, err := envInt("INSIGHTS_BACKUP_KEEP", 30)
	if err != nil {
		return nil, err
	}
	cfg.BackupKeep = keep
	if cfg.Env != "production" && cfg.Env != "development" {
		return nil, fmt.Errorf("INSIGHTS_ENV must be production or development")
	}
	if cfg.Env == "production" && len(cfg.VisitorPepper) < 32 {
		return nil, fmt.Errorf("INSIGHTS_VISITOR_PEPPER must be at least 32 characters in production")
	}
	if len(cfg.VisitorPepper) < 16 {
		return nil, fmt.Errorf("INSIGHTS_VISITOR_PEPPER must be at least 16 characters")
	}
	if cfg.RawRetentionDays < 1 {
		return nil, fmt.Errorf("INSIGHTS_RAW_RETENTION_DAYS must be positive")
	}
	if cfg.BackupKeep < 1 {
		return nil, fmt.Errorf("INSIGHTS_BACKUP_KEEP must be positive")
	}
	return cfg, nil
}

// TurnstileReady reports whether public comment/guestbook writes can be enabled.
// Production requires non-test keys; development accepts Cloudflare test keys.
func (c *Config) TurnstileReady() bool {
	if c.TurnstileSiteKey == "" || c.TurnstileSecret == "" {
		return false
	}
	testKeys := IsTestSiteKey(c.TurnstileSiteKey) || IsTestSecret(c.TurnstileSecret)
	if c.Env == "production" {
		return !testKeys
	}
	return true
}

func (c *Config) IsProduction() bool { return c.Env == "production" }
