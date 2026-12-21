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

	// Public endpoints used in emails and links.
	PublicBaseURL string // e.g. https://api.billw.top
	SiteURL       string // e.g. https://www.billw.top
	UnsubSecret   string

	// Visitor identity and owner mode lifetimes.
	VisitorSessionTTL time.Duration
	VerifyTokenTTL    time.Duration
	OwnerSessionTTL   time.Duration
	OwnerGrantTTL     time.Duration

	// Outbound mail submission (local MTA injection or authenticated relay).
	SMTPAddr          string
	SMTPUsername      string
	SMTPPassword      string
	SMTPTLS           string // none | starttls | tls
	SMTPTLSServer     string
	SMTPTLSInsecure   bool
	MailWorker        bool
	SMTPSenderName    string
	SMTPSenderAddress string

	// Global and per-recipient sending limits.
	MailHourlyLimit        int
	MailDailyLimit         int
	MailRecipientHourlyMax int
	MailRecipientDailyMax  int

	// JMAP endpoint of the self-hosted mail server for the BillW Mail module.
	JMAPURL            string
	JMAPUser           string
	JMAPPassword       string
	JMAPNotifyUser     string
	JMAPNotifyPassword string
	MailDomain         string

	// LegacyInteractions temporarily restores anonymous nickname + Turnstile
	// comments while visitor email identity is unavailable.
	LegacyInteractions bool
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

	cfg.PublicBaseURL = strings.TrimRight(envOr("INSIGHTS_PUBLIC_BASE_URL", "https://api.billw.top"), "/")
	cfg.SiteURL = strings.TrimRight(envOr("INSIGHTS_SITE_URL", "https://www.billw.top"), "/")
	cfg.UnsubSecret = envOr("INSIGHTS_UNSUB_SECRET", "")

	visitorTTLHours, err := envInt("INSIGHTS_VISITOR_SESSION_TTL_HOURS", 4320)
	if err != nil {
		return nil, err
	}
	verifyTTLMinutes, err := envInt("INSIGHTS_VERIFY_TOKEN_TTL_MINUTES", 30)
	if err != nil {
		return nil, err
	}
	ownerTTLHours, err := envInt("INSIGHTS_OWNER_SESSION_TTL_HOURS", 12)
	if err != nil {
		return nil, err
	}
	grantTTLMinutes, err := envInt("INSIGHTS_OWNER_GRANT_TTL_MINUTES", 5)
	if err != nil {
		return nil, err
	}
	cfg.VisitorSessionTTL = time.Duration(visitorTTLHours) * time.Hour
	cfg.VerifyTokenTTL = time.Duration(verifyTTLMinutes) * time.Minute
	cfg.OwnerSessionTTL = time.Duration(ownerTTLHours) * time.Hour
	cfg.OwnerGrantTTL = time.Duration(grantTTLMinutes) * time.Minute

	if rawAddr, ok := os.LookupEnv("INSIGHTS_SMTP_ADDR"); ok {
		cfg.SMTPAddr = strings.TrimSpace(rawAddr)
	} else {
		cfg.SMTPAddr = "127.0.0.1:10025"
	}
	cfg.SMTPUsername = envOr("INSIGHTS_SMTP_USERNAME", "")
	cfg.SMTPPassword = envOr("INSIGHTS_SMTP_PASSWORD", "")
	cfg.SMTPTLS = strings.ToLower(envOr("INSIGHTS_SMTP_TLS", "none"))
	cfg.SMTPTLSServer = envOr("INSIGHTS_SMTP_TLS_SERVER_NAME", "")
	cfg.SMTPTLSInsecure = envOr("INSIGHTS_SMTP_TLS_INSECURE", "") == "1"
	cfg.MailWorker = envOr("INSIGHTS_MAIL_WORKER", "1") == "1"
	cfg.SMTPSenderName = envOr("INSIGHTS_MAIL_FROM_NAME", "BillW Gong")
	cfg.SMTPSenderAddress = envOr("INSIGHTS_MAIL_FROM_ADDRESS", "notifications@billw.top")
	hourly, err := envInt("INSIGHTS_MAIL_HOURLY_LIMIT", 40)
	if err != nil {
		return nil, err
	}
	daily, err := envInt("INSIGHTS_MAIL_DAILY_LIMIT", 200)
	if err != nil {
		return nil, err
	}
	recipHourly, err := envInt("INSIGHTS_MAIL_RECIPIENT_HOURLY_LIMIT", 5)
	if err != nil {
		return nil, err
	}
	recipDaily, err := envInt("INSIGHTS_MAIL_RECIPIENT_DAILY_LIMIT", 15)
	if err != nil {
		return nil, err
	}
	cfg.MailHourlyLimit = hourly
	cfg.MailDailyLimit = daily
	cfg.MailRecipientHourlyMax = recipHourly
	cfg.MailRecipientDailyMax = recipDaily

	cfg.JMAPURL = strings.TrimRight(envOr("INSIGHTS_JMAP_URL", "http://127.0.0.1:8080/jmap"), "/")
	cfg.JMAPUser = envOr("INSIGHTS_JMAP_USER", "me@billw.top")
	cfg.JMAPPassword = envOr("INSIGHTS_JMAP_PASSWORD", "")
	cfg.JMAPNotifyUser = envOr("INSIGHTS_JMAP_NOTIFY_USER", "notifications@billw.top")
	cfg.JMAPNotifyPassword = envOr("INSIGHTS_JMAP_NOTIFY_PASSWORD", "")
	cfg.MailDomain = envOr("INSIGHTS_MAIL_DOMAIN", "billw.top")
	cfg.LegacyInteractions = envOr("INSIGHTS_LEGACY_INTERACTIONS", "0") == "1"

	if cfg.SMTPTLS != "none" && cfg.SMTPTLS != "starttls" && cfg.SMTPTLS != "tls" {
		return nil, fmt.Errorf("INSIGHTS_SMTP_TLS must be none, starttls or tls")
	}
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

func (c *Config) SiteBase() string {
	if strings.TrimSpace(c.SiteURL) != "" {
		return strings.TrimRight(c.SiteURL, "/")
	}
	return "https://www.billw.top"
}

func (c *Config) PublicBase() string {
	if strings.TrimSpace(c.PublicBaseURL) != "" {
		return strings.TrimRight(c.PublicBaseURL, "/")
	}
	return "https://api.billw.top"
}

// UnsubscribeKey returns the HMAC key used to sign unsubscribe links.
func (c *Config) UnsubscribeKey() []byte {
	if c.UnsubSecret != "" {
		return []byte(c.UnsubSecret)
	}
	return []byte(c.VisitorPepper)
}

func (c *Config) MailFromName() string {
	if strings.TrimSpace(c.SMTPSenderName) != "" {
		return c.SMTPSenderName
	}
	return "BillW Gong"
}

func (c *Config) MailFromAddress() string {
	if strings.TrimSpace(c.SMTPSenderAddress) != "" {
		return c.SMTPSenderAddress
	}
	return "notifications@billw.top"
}
