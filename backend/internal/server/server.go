package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	_ "time/tzdata"

	"github.com/BillWGong/mypage/backend/internal/analytics"
	"github.com/BillWGong/mypage/backend/internal/articles"
	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/config"
	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/engagement"
	"github.com/BillWGong/mypage/backend/internal/gravatar"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
	"github.com/BillWGong/mypage/backend/internal/mailer"
	"github.com/BillWGong/mypage/backend/internal/seclog"
	"github.com/BillWGong/mypage/backend/internal/web"
)

const (
	adminCSP      = "default-src 'self'; img-src 'self' data:; style-src 'self'; font-src 'self'; connect-src 'self'; frame-src blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	apiBodyPV     = 2048
	apiBodyLike   = 1024
	apiBodyReport = 1024
	apiBodyText   = 16384
	adminBody     = 65536
	adminBodyMail = 12 << 20
)

const (
	visitorCookieName = "billw_visitor"
	ownerCookieName   = "billw_owner"
)

type Server struct {
	Cfg        *config.Config
	Store      *db.Store
	Loc        *time.Location
	Analytics  *analytics.Service
	Engagement *engagement.Service
	Auth       *auth.Service
	Identity   *identity.Service
	Mail       *mailer.Service
	JMAP       *mailer.JMAP
	Avatars    *gravatar.Service
	Syncer     *articles.Syncer
	Sec        *seclog.Logger
	IPHash     *httpx.IPHasher

	pvIP, pvVisitor           *httpx.Limiter
	likeIP, likeVisitor       *httpx.Limiter
	commentIP, commentVisitor *httpx.Limiter
	reportIP, reportVisitor   *httpx.Limiter
	loginIP                   *httpx.Limiter
	verifyIP, verifyEmail     *httpx.Limiter
	identityIP                *httpx.Limiter
	ownerIP                   *httpx.Limiter
	ownerWriteIP              *httpx.Limiter
	commentLikeIP             *httpx.Limiter
	commentLikeVisitor        *httpx.Limiter
	unsubIP                   *httpx.Limiter
	adminMailIP               *httpx.Limiter

	startedAt time.Time
	http5xx   atomic.Int64
	http4xx   atomic.Int64
	handler   http.Handler
}

func New(cfg *config.Config, store *db.Store) (*Server, error) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	dataDir := filepath.Dir(cfg.DBPath)
	sec := seclog.New(store, loc)
	analyticsSvc := analytics.New(store, []byte(cfg.VisitorPepper), loc)
	turnstile := engagement.NewTurnstile(cfg.TurnstileSiteKey, cfg.TurnstileSecret)
	engagementSvc := engagement.New(store, loc, turnstile, cfg.TurnstileReady(), sec)
	engagementSvc.OnChange = analyticsSvc.InvalidateArticle
	engagementSvc.LegacyInteractions = cfg.LegacyInteractions

	mailSvc := mailer.New(store, loc, mailer.Options{
		SMTP: mailer.SMTPConfig{
			Addr: cfg.SMTPAddr, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword,
			TLSMode: cfg.SMTPTLS, TLSServerName: cfg.SMTPTLSServer, TLSInsecure: cfg.SMTPTLSInsecure,
			FromName: cfg.MailFromName(), FromAddress: cfg.MailFromAddress(),
		},
		SiteBase: cfg.SiteBase(), PublicBase: cfg.PublicBase(),
		DataDir:       filepath.Join(dataDir, "mailatt"),
		WorkerEnabled: cfg.MailWorker && strings.TrimSpace(cfg.SMTPAddr) != "",
		HourlyLimit:   cfg.MailHourlyLimit, DailyLimit: cfg.MailDailyLimit,
		RecipientHourlyMax: cfg.MailRecipientHourlyMax, RecipientDailyMax: cfg.MailRecipientDailyMax,
	})
	identitySvc := identity.New(store, loc, identity.Options{
		SessionTTL: cfg.VisitorSessionTTL, VerifyTTL: cfg.VerifyTokenTTL,
		OwnerTTL: cfg.OwnerSessionTTL, OwnerGrantTTL: cfg.OwnerGrantTTL,
		SiteBase: cfg.SiteBase(), PublicBase: cfg.PublicBase(), UnsubKey: cfg.UnsubscribeKey(),
	})
	identitySvc.Mailer = mailSvc
	mailSvc.Identity = identitySvc
	engagementSvc.Identity = identitySvc
	engagementSvc.Mail = mailSvc

	jmapClient := mailer.NewJMAP(cfg.JMAPURL, cfg.JMAPUser, cfg.JMAPPassword)
	if cfg.JMAPNotifyPassword != "" {
		mailSvc.SetJMAP(mailer.NewJMAP(cfg.JMAPURL, cfg.JMAPNotifyUser, cfg.JMAPNotifyPassword))
	}
	if err := mailSvc.EnsureTemplates(context.Background()); err != nil {
		slog.Warn("ensure mail templates failed", "error", err.Error())
	}

	s := &Server{
		Cfg:        cfg,
		Store:      store,
		Loc:        loc,
		Analytics:  analyticsSvc,
		Engagement: engagementSvc,
		Auth:       auth.New(store, cfg.SessionTTL),
		Identity:   identitySvc,
		Mail:       mailSvc,
		JMAP:       jmapClient,
		Avatars:    gravatar.New(filepath.Join(dataDir, "avatars")),
		Syncer:     articles.New(store, cfg.EssaysIndexURL),
		Sec:        sec,
		IPHash:     httpx.NewIPHasher(),
		startedAt:  time.Now(),

		pvIP:               httpx.NewLimiter(120.0/60, 30),
		pvVisitor:          httpx.NewLimiter(60.0/60, 20),
		likeIP:             httpx.NewLimiter(120.0/60, 30),
		likeVisitor:        httpx.NewLimiter(30.0/60, 10),
		commentIP:          httpx.NewLimiter(20.0/600, 10),
		commentVisitor:     httpx.NewLimiter(5.0/600, 5),
		reportIP:           httpx.NewLimiter(20.0/600, 10),
		reportVisitor:      httpx.NewLimiter(10.0/86400, 5),
		loginIP:            httpx.NewLimiter(5.0/900, 5),
		verifyIP:           httpx.NewLimiter(6.0/600, 6),
		verifyEmail:        httpx.NewLimiter(3.0/3600, 3),
		identityIP:         httpx.NewLimiter(30.0/600, 20),
		ownerIP:            httpx.NewLimiter(10.0/600, 10),
		ownerWriteIP:       httpx.NewLimiter(30.0/60, 15),
		commentLikeIP:      httpx.NewLimiter(60.0/60, 20),
		commentLikeVisitor: httpx.NewLimiter(30.0/60, 10),
		unsubIP:            httpx.NewLimiter(30.0/60, 20),
		adminMailIP:        httpx.NewLimiter(60.0/60, 30),
	}
	s.handler = s.routes()
	return s, nil
}

func (s *Server) Handler() http.Handler { return s.handler }

// Run starts background workers and serves HTTP until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	bgCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go s.Syncer.Run(bgCtx, 10*time.Minute)
	go s.Mail.Run(bgCtx)
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				s.Identity.PruneExpired(bgCtx)
				s.Avatars.Prune()
			}
		}
	}()

	httpServer := &http.Server{
		Addr:              s.Cfg.Addr,
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", s.Cfg.Addr, "env", s.Cfg.Env, "version", s.Cfg.Version)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Warn("graceful shutdown incomplete", "error", err.Error())
	}
	slog.Info("server stopped")
	return nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	// Public API
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("GET /v1/config", s.handlePublicConfig)
	mux.HandleFunc("POST /v1/events/pageview", s.handlePageView)
	mux.HandleFunc("GET /v1/stats/site", s.handleSiteStats)
	mux.HandleFunc("GET /v1/articles/{articleId}/stats", s.handleArticleStats)
	mux.HandleFunc("GET /v1/articles/{articleId}/like", s.handleLikeState)
	mux.HandleFunc("POST /v1/articles/{articleId}/like", s.handleLike)
	mux.HandleFunc("GET /v1/articles/{articleId}/comments", s.handleArticleComments)
	mux.HandleFunc("POST /v1/articles/{articleId}/comments", s.handleCreateArticleComment)
	mux.HandleFunc("GET /v1/guestbook", s.handleGuestbook)
	mux.HandleFunc("POST /v1/guestbook", s.handleCreateGuestbook)
	mux.HandleFunc("POST /v1/reports", s.handleReport)

	// Avatar proxy and fallbacks
	mux.HandleFunc("GET /v1/avatars/default", s.handleAvatarDefault)
	mux.HandleFunc("GET /v1/avatars/owner", s.handleAvatarOwner)
	mux.HandleFunc("GET /v1/avatars/{visitorId}", s.handleAvatarVisitor)

	// Visitor identity
	mux.HandleFunc("POST /v1/visitors/request-verification", s.handleRequestVerification)
	mux.HandleFunc("GET /v1/visitors/verify-preview", s.handleVerifyPreview)
	mux.HandleFunc("POST /v1/visitors/verify", s.handleVerifyToken)
	mux.HandleFunc("GET /v1/visitor/me", s.handleVisitorMe)
	mux.HandleFunc("PATCH /v1/visitor/me", s.handleVisitorUpdate)
	mux.HandleFunc("POST /v1/visitor/logout", s.handleVisitorLogout)
	mux.HandleFunc("GET /v1/visitor/export", s.handleVisitorExport)
	mux.HandleFunc("DELETE /v1/visitor/me", s.handleVisitorDelete)

	// Comment / guestbook likes
	mux.HandleFunc("GET /v1/comments/{id}/like", s.handleCommentLikeState)
	mux.HandleFunc("POST /v1/comments/{id}/like", s.handleCommentLike)

	// Site owner mode and front-end posting
	mux.HandleFunc("POST /v1/owner/exchange", s.handleOwnerExchange)
	mux.HandleFunc("GET /v1/owner/session", s.handleOwnerSession)
	mux.HandleFunc("POST /v1/owner/logout", s.handleOwnerLogout)
	mux.HandleFunc("POST /v1/owner/comments", s.handleOwnerCreateComment)
	mux.HandleFunc("PATCH /v1/owner/comments/{id}", s.handleOwnerEditComment)
	mux.HandleFunc("DELETE /v1/owner/comments/{id}", s.handleOwnerDeleteComment)
	mux.HandleFunc("POST /v1/owner/comments/{id}/pin", s.handleOwnerPinComment)

	// Token-based unsubscribe and notification preferences (HTML pages)
	mux.HandleFunc("GET /v1/unsubscribe", s.handleUnsubscribePage)
	mux.HandleFunc("POST /v1/unsubscribe", s.handleUnsubscribePost)

	// Admin API
	mux.HandleFunc("GET /api/health", s.handleAdminHealth)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.admin(s.handleLogout, true))
	mux.HandleFunc("GET /api/auth/me", s.admin(s.handleMe, false))
	mux.HandleFunc("POST /api/auth/password", s.admin(s.handlePassword, true))
	mux.HandleFunc("POST /api/auth/logout-all", s.admin(s.handleLogoutAll, true))
	mux.HandleFunc("GET /api/overview", s.admin(s.handleOverview, false))
	mux.HandleFunc("GET /api/analytics", s.admin(s.handleAnalytics, false))
	mux.HandleFunc("GET /api/analytics/article", s.admin(s.handleArticleAnalytics, false))
	mux.HandleFunc("GET /api/analytics/export", s.admin(s.handleExport, false))
	mux.HandleFunc("GET /api/engagement/likes", s.admin(s.handleAdminLikes, false))
	mux.HandleFunc("GET /api/engagement/comment-likes", s.admin(s.handleAdminCommentLikes, false))
	mux.HandleFunc("GET /api/comments", s.admin(s.handleAdminComments, false))
	mux.HandleFunc("POST /api/comments/{id}/approve", s.admin(s.moderateHandler("approve"), true))
	mux.HandleFunc("POST /api/comments/{id}/reject", s.admin(s.moderateHandler("reject"), true))
	mux.HandleFunc("POST /api/comments/{id}/delete", s.admin(s.moderateHandler("delete"), true))
	mux.HandleFunc("POST /api/comments/{id}/reply", s.admin(s.handleAdminReply, true))
	mux.HandleFunc("POST /api/comments/{id}/pin", s.admin(s.handleAdminPin, true))
	mux.HandleFunc("PATCH /api/comments/{id}", s.admin(s.handleAdminEditComment, true))
	mux.HandleFunc("GET /api/reports", s.admin(s.handleAdminReports, false))
	mux.HandleFunc("POST /api/reports/{id}/resolve", s.admin(s.handleResolveReport, true))
	mux.HandleFunc("PATCH /api/settings", s.admin(s.handleUpdateSettings, true))
	mux.HandleFunc("GET /api/settings", s.admin(s.handleGetSettings, false))
	mux.HandleFunc("POST /api/owner/grant", s.admin(s.handleAdminOwnerGrant, true))
	mux.HandleFunc("GET /api/system", s.admin(s.handleSystem, false))

	// Admin visitor identity & verification
	mux.HandleFunc("GET /api/visitors", s.admin(s.handleAdminVisitors, false))
	mux.HandleFunc("GET /api/visitors/{id}", s.admin(s.handleAdminVisitorDetail, false))
	mux.HandleFunc("PATCH /api/visitors/{id}", s.admin(s.handleAdminVisitorUpdate, true))
	mux.HandleFunc("POST /api/visitors/{id}/verification", s.admin(s.handleAdminVisitorVerification, true))
	mux.HandleFunc("POST /api/visitors/{id}/disabled", s.admin(s.handleAdminVisitorDisabled, true))
	mux.HandleFunc("POST /api/visitors/{id}/delete", s.admin(s.handleAdminVisitorDelete, true))
	mux.HandleFunc("GET /api/visitors/{id}/export", s.admin(s.handleAdminVisitorExport, false))
	mux.HandleFunc("GET /api/verifications", s.admin(s.handleAdminVerifications, false))

	// Admin email queue, templates and compose
	mux.HandleFunc("GET /api/email/status", s.admin(s.handleEmailStatus, false))
	mux.HandleFunc("GET /api/email/jobs", s.admin(s.handleEmailJobs, false))
	mux.HandleFunc("POST /api/email/jobs/{id}/retry", s.admin(s.handleEmailJobRetry, true))
	mux.HandleFunc("POST /api/email/jobs/{id}/cancel", s.admin(s.handleEmailJobCancel, true))
	mux.HandleFunc("GET /api/email/templates", s.admin(s.handleEmailTemplates, false))
	mux.HandleFunc("POST /api/email/templates", s.admin(s.handleEmailTemplateCreate, true))
	mux.HandleFunc("POST /api/email/templates/preview", s.admin(s.handleEmailTemplatePreview, true))
	mux.HandleFunc("GET /api/email/templates/{id}", s.admin(s.handleEmailTemplateGet, false))
	mux.HandleFunc("PATCH /api/email/templates/{id}", s.admin(s.handleEmailTemplateUpdate, true))
	mux.HandleFunc("DELETE /api/email/templates/{id}", s.admin(s.handleEmailTemplateDelete, true))
	mux.HandleFunc("POST /api/email/templates/{id}/duplicate", s.admin(s.handleEmailTemplateDuplicate, true))
	mux.HandleFunc("POST /api/email/templates/{id}/restore", s.admin(s.handleEmailTemplateRestore, true))
	mux.HandleFunc("GET /api/email/templates/{id}/versions", s.admin(s.handleEmailTemplateVersions, false))
	mux.HandleFunc("POST /api/email/templates/{id}/test", s.admin(s.handleEmailTemplateTest, true))
	mux.HandleFunc("POST /api/email/send", s.admin(s.handleEmailSend, true))
	mux.HandleFunc("GET /api/email/outbox", s.admin(s.handleEmailOutbox, false))
	mux.HandleFunc("POST /api/email/attachments", s.admin(s.handleEmailAttachmentUpload, true))
	mux.HandleFunc("GET /api/email/attachments/{id}", s.admin(s.handleEmailAttachmentDownload, false))
	mux.HandleFunc("POST /api/email/suppressions", s.admin(s.handleEmailSuppressionAdd, true))
	mux.HandleFunc("DELETE /api/email/suppressions", s.admin(s.handleEmailSuppressionRemove, true))

	// Admin BillW Mail (JMAP)
	mux.HandleFunc("GET /api/mail/status", s.admin(s.handleMailStatus, false))
	mux.HandleFunc("GET /api/mail/mailboxes", s.admin(s.handleMailMailboxes, false))
	mux.HandleFunc("GET /api/mail/emails", s.admin(s.handleMailEmails, false))
	mux.HandleFunc("GET /api/mail/emails/{id}", s.admin(s.handleMailEmailGet, false))
	mux.HandleFunc("POST /api/mail/emails/{id}/action", s.admin(s.handleMailEmailAction, true))
	mux.HandleFunc("GET /api/mail/identities", s.admin(s.handleMailIdentities, false))
	mux.HandleFunc("POST /api/mail/send", s.admin(s.handleMailSend, true))
	mux.HandleFunc("POST /api/mail/drafts", s.admin(s.handleMailDraftCreate, true))
	mux.HandleFunc("PATCH /api/mail/drafts/{id}", s.admin(s.handleMailDraftUpdate, true))
	mux.HandleFunc("GET /api/mail/attachments", s.admin(s.handleMailAttachmentDownload, false))
	mux.HandleFunc("GET /api/mail/contacts", s.admin(s.handleMailContacts, false))
	mux.HandleFunc("POST /api/mail/contacts", s.admin(s.handleMailContactCreate, true))
	mux.HandleFunc("PATCH /api/mail/contacts/{id}", s.admin(s.handleMailContactUpdate, true))
	mux.HandleFunc("DELETE /api/mail/contacts/{id}", s.admin(s.handleMailContactDelete, true))

	// Admin SPA static files
	mux.Handle("/", web.Handler())

	return s.outer(mux)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (s *Server) outer(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(s.Cfg.AllowedOrigins))
	for _, origin := range s.Cfg.AllowedOrigins {
		allowed[origin] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic recovered", "path", r.URL.Path, "panic", rec)
				s.http5xx.Add(1)
				if sw.status == 0 {
					httpx.WriteError(sw, httpx.Err(http.StatusInternalServerError, "internal_error", "Something went wrong."))
				}
			}
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			if status >= 500 {
				s.http5xx.Add(1)
			} else if status >= 400 {
				s.http4xx.Add(1)
			}
			if r.URL.Path != "/v1/health" && r.URL.Path != "/api/health" && r.URL.Path != "/api/auth/me" {
				slog.Info("http", "method", r.Method, "path", truncate(r.URL.Path, 160), "status", status, "ms", time.Since(start).Milliseconds())
			}
		}()

		if strings.HasPrefix(r.URL.Path, "/v1/avatars/") {
			// Public, cacheable images. No cookies or origin restrictions needed.
			next.ServeHTTP(sw, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/v1/unsubscribe") {
			// Opened from email clients and mail scanners; GET never mutates.
			s.publicHeaders(sw.Header())
			sw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'")
			next.ServeHTTP(sw, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/v1/") {
			s.publicHeaders(sw.Header())
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" {
				sw.Header().Add("Vary", "Origin")
				if !allowed[origin] {
					httpx.WriteError(sw, httpx.Err(http.StatusForbidden, "origin_not_allowed", "Origin is not allowed."))
					return
				}
				sw.Header().Set("Access-Control-Allow-Origin", origin)
				sw.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			if r.Method == http.MethodOptions {
				if origin == "" || !allowed[origin] {
					httpx.WriteError(sw, httpx.Err(http.StatusForbidden, "origin_not_allowed", "Origin is not allowed."))
					return
				}
				sw.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				sw.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Visitor-Id, X-BillW-Client")
				sw.Header().Set("Access-Control-Max-Age", "86400")
				sw.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				if origin == "" {
					httpx.WriteError(sw, httpx.Err(http.StatusForbidden, "origin_required", "Origin header is required."))
					return
				}
			}
			next.ServeHTTP(sw, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/api/") {
			httpx.SetSecurityHeaders(sw.Header(), adminCSP)
			sw.Header().Set("Cache-Control", "no-store")
			if r.URL.Path == "/api/mail/attachments" || strings.HasPrefix(r.URL.Path, "/api/email/attachments/") {
				// Downloads are always forced attachments, never rendered.
				sw.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			}
		} else {
			httpx.SetSecurityHeaders(sw.Header(), adminCSP)
		}
		next.ServeHTTP(sw, r)
	})
}

func (s *Server) publicHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
