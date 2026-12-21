package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/seclog"
	"github.com/BillWGong/mypage/backend/internal/web"
)

const (
	adminCSP      = "default-src 'self'; img-src 'self' data:; style-src 'self'; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	apiBodyPV     = 2048
	apiBodyLike   = 1024
	apiBodyReport = 1024
	apiBodyText   = 16384
	adminBody     = 65536
)

type Server struct {
	Cfg        *config.Config
	Store      *db.Store
	Loc        *time.Location
	Analytics  *analytics.Service
	Engagement *engagement.Service
	Auth       *auth.Service
	Syncer     *articles.Syncer
	Sec        *seclog.Logger
	IPHash     *httpx.IPHasher

	pvIP, pvVisitor           *httpx.Limiter
	likeIP, likeVisitor       *httpx.Limiter
	commentIP, commentVisitor *httpx.Limiter
	reportIP, reportVisitor   *httpx.Limiter
	loginIP                   *httpx.Limiter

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
	sec := seclog.New(store, loc)
	analyticsSvc := analytics.New(store, []byte(cfg.VisitorPepper), loc)
	turnstile := engagement.NewTurnstile(cfg.TurnstileSiteKey, cfg.TurnstileSecret)
	engagementSvc := engagement.New(store, loc, turnstile, cfg.TurnstileReady(), sec)
	engagementSvc.OnChange = analyticsSvc.InvalidateArticle
	s := &Server{
		Cfg:        cfg,
		Store:      store,
		Loc:        loc,
		Analytics:  analyticsSvc,
		Engagement: engagementSvc,
		Auth:       auth.New(store, cfg.SessionTTL),
		Syncer:     articles.New(store, cfg.EssaysIndexURL),
		Sec:        sec,
		IPHash:     httpx.NewIPHasher(),
		startedAt:  time.Now(),

		pvIP:           httpx.NewLimiter(120.0/60, 30),
		pvVisitor:      httpx.NewLimiter(60.0/60, 20),
		likeIP:         httpx.NewLimiter(120.0/60, 30),
		likeVisitor:    httpx.NewLimiter(30.0/60, 10),
		commentIP:      httpx.NewLimiter(20.0/600, 10),
		commentVisitor: httpx.NewLimiter(5.0/600, 5),
		reportIP:       httpx.NewLimiter(20.0/600, 10),
		reportVisitor:  httpx.NewLimiter(10.0/86400, 5),
		loginIP:        httpx.NewLimiter(5.0/900, 5),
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

	httpServer := &http.Server{
		Addr:              s.Cfg.Addr,
		Handler:           s.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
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
	mux.HandleFunc("GET /api/comments", s.admin(s.handleAdminComments, false))
	mux.HandleFunc("POST /api/comments/{id}/approve", s.admin(s.moderateHandler("approve"), true))
	mux.HandleFunc("POST /api/comments/{id}/reject", s.admin(s.moderateHandler("reject"), true))
	mux.HandleFunc("POST /api/comments/{id}/delete", s.admin(s.moderateHandler("delete"), true))
	mux.HandleFunc("POST /api/comments/{id}/reply", s.admin(s.handleAdminReply, true))
	mux.HandleFunc("GET /api/reports", s.admin(s.handleAdminReports, false))
	mux.HandleFunc("POST /api/reports/{id}/resolve", s.admin(s.handleResolveReport, true))
	mux.HandleFunc("PATCH /api/settings", s.admin(s.handleUpdateSettings, true))
	mux.HandleFunc("GET /api/system", s.admin(s.handleSystem, false))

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
			}
			if r.Method == http.MethodOptions {
				if origin == "" || !allowed[origin] {
					httpx.WriteError(sw, httpx.Err(http.StatusForbidden, "origin_not_allowed", "Origin is not allowed."))
					return
				}
				sw.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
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
