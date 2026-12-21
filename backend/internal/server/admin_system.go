package server

import (
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/backup"
	"github.com/BillWGong/mypage/backend/internal/config"
	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
)

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	now := time.Now()

	schemaVersion, err := db.SchemaVersion(ctx, s.Store)
	if err != nil {
		schemaVersion = 0
	}
	var journalMode string
	_ = s.Store.R.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode)
	var pageCount, pageSize int64
	_ = s.Store.R.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pageCount)
	_ = s.Store.R.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize)
	quickCheck := "ok"
	var checkLine string
	if err := s.Store.R.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&checkLine); err != nil {
		quickCheck = "error"
	} else if checkLine != "" {
		quickCheck = checkLine
	}

	dbSize, walSize := int64(0), int64(0)
	if info, err := os.Stat(s.Cfg.DBPath); err == nil {
		dbSize = info.Size()
	}
	if info, err := os.Stat(s.Cfg.DBPath + "-wal"); err == nil {
		walSize = info.Size()
	}

	counts := map[string]int64{}
	countQueries := map[string]string{
		"visitors":         `SELECT COUNT(*) FROM visitors`,
		"pageViews":        `SELECT COUNT(*) FROM page_views`,
		"likes":            `SELECT COUNT(*) FROM likes`,
		"comments":         `SELECT COUNT(*) FROM comments WHERE scope = 'article'`,
		"guestbook":        `SELECT COUNT(*) FROM comments WHERE scope = 'guestbook'`,
		"pending":          `SELECT COUNT(*) FROM comments WHERE status = 'pending'`,
		"openReports":      `SELECT COUNT(*) FROM reports WHERE status = 'open'`,
		"articles":         `SELECT COUNT(*) FROM articles`,
		"visitorAccounts":  `SELECT COUNT(*) FROM visitor_accounts`,
		"verifiedVisitors": `SELECT COUNT(*) FROM visitor_accounts WHERE verified_at IS NOT NULL`,
		"commentLikes":     `SELECT COUNT(*) FROM comment_likes`,
		"pinned":           `SELECT COUNT(*) FROM comments WHERE pinned_at IS NOT NULL`,
		"mailQueued":       `SELECT COUNT(*) FROM email_jobs WHERE status = 'queued'`,
		"mailFailed":       `SELECT COUNT(*) FROM email_jobs WHERE status = 'failed'`,
	}
	for key, query := range countQueries {
		var n int64
		if err := s.Store.R.QueryRowContext(ctx, query).Scan(&n); err == nil {
			counts[key] = n
		}
	}

	backupInfo := map[string]any{"count": 0, "latest": nil}
	if list, err := backup.List(s.Cfg.BackupDir); err == nil {
		backupInfo["count"] = len(list)
		if len(list) > 0 {
			backupInfo["latest"] = map[string]any{
				"name": list[0].Name, "size": list[0].Size, "modTime": list[0].ModTime.Unix(),
			}
		}
	}

	securityCounts := func(since time.Time) map[string]int64 {
		out := map[string]int64{}
		rows, err := s.Store.R.QueryContext(ctx,
			`SELECT kind, COUNT(*) FROM security_events WHERE created_at >= ? GROUP BY kind`, since.Unix())
		if err != nil {
			return out
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var n int64
			if err := rows.Scan(&kind, &n); err == nil {
				out[kind] = n
			}
		}
		return out
	}

	settings, _ := s.Engagement.Settings(ctx)
	turnstileMode := "disabled"
	if s.Cfg.TurnstileReady() {
		turnstileMode = "live"
		if config.IsTestSecret(s.Cfg.TurnstileSecret) || config.IsTestSiteKey(s.Cfg.TurnstileSiteKey) {
			turnstileMode = "test"
		}
	}
	lastSync, lastSyncErr := s.Syncer.Status()
	syncAt := int64(0)
	if !lastSync.IsZero() {
		syncAt = lastSync.Unix()
	}
	mailStatus, _ := s.Mail.Status(ctx)

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"service": map[string]any{
			"version":   s.Cfg.Version,
			"commit":    s.Cfg.Commit,
			"goVersion": runtime.Version(),
			"env":       s.Cfg.Env,
			"startedAt": s.startedAt.Unix(),
			"uptime":    int64(now.Sub(s.startedAt).Seconds()),
		},
		"database": map[string]any{
			"schemaVersion": schemaVersion,
			"journalMode":   journalMode,
			"pageCount":     pageCount,
			"pageSize":      pageSize,
			"sizeBytes":     dbSize,
			"walBytes":      walSize,
			"quickCheck":    quickCheck,
			"counts":        counts,
		},
		"backup": map[string]any{
			"dir":     s.Cfg.BackupDir,
			"keep":    s.Cfg.BackupKeep,
			"count":   backupInfo["count"],
			"latest":  backupInfo["latest"],
			"rawDays": s.Cfg.RawRetentionDays,
		},
		"security": map[string]any{
			"last24h": securityCounts(now.Add(-24 * time.Hour)),
			"last7d":  securityCounts(now.Add(-7 * 24 * time.Hour)),
		},
		"http": map[string]any{
			"clientErrors": s.http4xx.Load(),
			"serverErrors": s.http5xx.Load(),
		},
		"turnstile": map[string]any{
			"mode":        turnstileMode,
			"writesReady": s.Cfg.TurnstileReady(),
		},
		"settings": settings,
		"mail": map[string]any{
			"smtpConfigured": mailStatus.SMTPConfigured,
			"workerEnabled":  mailStatus.WorkerEnabled,
			"counts":         mailStatus.Counts,
			"lastSendAt":     mailStatus.LastSendAt,
			"lastError":      mailStatus.LastError,
			"jmapConfigured": mailStatus.JMAPConfigured,
		},
		"articlesSync": map[string]any{
			"lastAt":  syncAt,
			"lastErr": lastSyncErr,
		},
	})
}
