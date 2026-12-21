package server

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BillWGong/mypage/backend/internal/analytics"
	"github.com/BillWGong/mypage/backend/internal/engagement"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.Cfg.Version,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAdminHealth(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": s.Cfg.Version,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Engagement.PublicConfig(r.Context())
	if err != nil {
		slog.Error("public config failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load configuration."))
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=15")
	httpx.WriteJSON(w, http.StatusOK, cfg)
}

func (s *Server) visitorKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("X-Visitor-Id"))
	if !httpx.ValidVisitorID(raw) {
		httpx.WriteError(w, httpx.BadRequest("A valid X-Visitor-Id header is required."))
		return "", false
	}
	return s.Analytics.HashVisitor(raw), true
}

func (s *Server) articleID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("articleId")
	if !httpx.ValidArticleID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid articleId."))
		return "", false
	}
	return id, true
}

func (s *Server) ipKey(r *http.Request) string {
	return s.IPHash.Hash(httpx.ClientIP(r))
}

func (s *Server) handlePageView(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-BillW-Client") != "1" {
		httpx.WriteError(w, httpx.BadRequest("Missing client header."))
		return
	}
	visitorKey, ok := s.visitorKey(w, r)
	if !ok {
		return
	}
	ipKey := s.ipKey(r)
	if !s.pvIP.Allow(ipKey) || !s.pvVisitor.Allow(visitorKey) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many requests."))
		return
	}
	var in analytics.PageViewInput
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyPV); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	count, err := s.Analytics.CountVisitorDay(r.Context(), visitorKey, time.Now())
	if err != nil {
		slog.Error("visitor daily count failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not record view."))
		return
	}
	if count >= 300 {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "daily_limit", "Daily view limit reached."))
		return
	}
	result, apiErr := s.Analytics.Ingest(r.Context(), visitorKey, in, r.UserAgent())
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	resp := map[string]any{"ok": true}
	if result.Duplicate {
		resp["duplicate"] = true
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSiteStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.Analytics.SiteStats(r.Context())
	if err != nil {
		slog.Error("site stats failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load stats."))
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	httpx.WriteJSON(w, http.StatusOK, stats)
}

func (s *Server) handleArticleStats(w http.ResponseWriter, r *http.Request) {
	articleID, ok := s.articleID(w, r)
	if !ok {
		return
	}
	stats, err := s.Analytics.ArticleStats(r.Context(), articleID)
	if err != nil {
		slog.Error("article stats failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load stats."))
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=30")
	httpx.WriteJSON(w, http.StatusOK, stats)
}

func (s *Server) handleLikeState(w http.ResponseWriter, r *http.Request) {
	articleID, ok := s.articleID(w, r)
	if !ok {
		return
	}
	visitorKey, ok := s.visitorKey(w, r)
	if !ok {
		return
	}
	liked, err := s.Engagement.LikeState(r.Context(), articleID, visitorKey)
	if err != nil {
		slog.Error("like state failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load like state."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"liked": liked})
}

type likeRequest struct {
	Action string `json:"action"`
}

func (s *Server) handleLike(w http.ResponseWriter, r *http.Request) {
	articleID, ok := s.articleID(w, r)
	if !ok {
		return
	}
	visitorKey, ok := s.visitorKey(w, r)
	if !ok {
		return
	}
	if !s.likeIP.Allow(s.ipKey(r)) || !s.likeVisitor.Allow(visitorKey) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many like actions. Try again later."))
		return
	}
	var in likeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyLike); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	liked, count, apiErr := s.Engagement.SetLike(r.Context(), articleID, visitorKey, in.Action)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"liked": liked, "likes": count})
}

func parseCursorLimit(r *http.Request) (int64, int) {
	cursor, _ := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	if cursor < 0 {
		cursor = 0
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	return cursor, limit
}

func (s *Server) viewerID(r *http.Request) string {
	v, err := s.currentVisitor(r)
	if err != nil || v == nil {
		return ""
	}
	return v.ID
}

func (s *Server) handleArticleComments(w http.ResponseWriter, r *http.Request) {
	articleID, ok := s.articleID(w, r)
	if !ok {
		return
	}
	cursor, limit := parseCursorLimit(r)
	page, err := s.Engagement.ListArticleComments(r.Context(), articleID, cursor, limit, s.viewerID(r))
	if err != nil {
		slog.Error("list comments failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load comments."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (s *Server) handleGuestbook(w http.ResponseWriter, r *http.Request) {
	cursor, limit := parseCursorLimit(r)
	page, err := s.Engagement.ListGuestbook(r.Context(), cursor, limit, s.viewerID(r))
	if err != nil {
		slog.Error("list guestbook failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load guestbook."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	httpx.WriteJSON(w, http.StatusOK, page)
}

type commentNotifyRequest struct {
	Replies    bool `json:"replies"`
	Likes      bool `json:"likes"`
	Moderation bool `json:"moderation"`
	Account    bool `json:"account"`
	AllPaused  bool `json:"allPaused"`
}

type commentRequest struct {
	ClientToken    string                `json:"clientToken"`
	Nickname       string                `json:"nickname"`
	Body           string                `json:"body"`
	Language       string                `json:"language"`
	ParentID       *int64                `json:"parentId"`
	TurnstileToken string                `json:"turnstileToken"`
	Email          string                `json:"email"`
	DisplayName    string                `json:"displayName"`
	Notify         *commentNotifyRequest `json:"notify"`
}

func (s *Server) createComment(w http.ResponseWriter, r *http.Request, scope, articleID string) {
	visitorKey, ok := s.visitorKey(w, r)
	if !ok {
		return
	}
	if !s.commentIP.Allow(s.ipKey(r)) || !s.commentVisitor.Allow(visitorKey) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "You are posting too quickly. Please wait a moment."))
		return
	}
	var in commentRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyText); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	var viewer *identity.Visitor
	if v, err := s.currentVisitor(r); err == nil && v != nil {
		viewer = v
	}
	prefs := identity.Prefs{}
	if in.Notify != nil {
		prefs = identity.Prefs{Replies: in.Notify.Replies, Likes: in.Notify.Likes, Moderation: in.Notify.Moderation, Account: in.Notify.Account}
	}
	result, apiErr := s.Engagement.CreateComment(r.Context(), engagement.CreateInput{
		Scope:          scope,
		ArticleID:      articleID,
		Language:       in.Language,
		VisitorKey:     visitorKey,
		ClientToken:    in.ClientToken,
		Nickname:       in.Nickname,
		Body:           in.Body,
		ParentID:       in.ParentID,
		TurnstileToken: in.TurnstileToken,
		RemoteIP:       httpx.ClientIP(r),
		Email:          in.Email,
		DisplayName:    in.DisplayName,
		Prefs:          prefs,
		Viewer:         viewer,
	})
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, result)
}

func (s *Server) handleCreateArticleComment(w http.ResponseWriter, r *http.Request) {
	articleID, ok := s.articleID(w, r)
	if !ok {
		return
	}
	s.createComment(w, r, "article", articleID)
}

func (s *Server) handleCreateGuestbook(w http.ResponseWriter, r *http.Request) {
	s.createComment(w, r, "guestbook", "")
}

type reportRequest struct {
	CommentID int64  `json:"commentId"`
	Reason    string `json:"reason"`
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	visitorKey, ok := s.visitorKey(w, r)
	if !ok {
		return
	}
	if !s.reportIP.Allow(s.ipKey(r)) || !s.reportVisitor.Allow(visitorKey) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many reports. Try again later."))
		return
	}
	var in reportRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyReport); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.CreateReport(r.Context(), visitorKey, in.CommentID, in.Reason); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"ok": true})
}
