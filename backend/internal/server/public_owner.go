package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/engagement"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
)

func (s *Server) setOwnerCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     ownerCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.Cfg.IsProduction(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

// handleAdminOwnerGrant creates a one-time code that lets the authenticated
// admin activate owner mode on the public site. The admin session cookie is
// never shared with other subdomains.
func (s *Server) handleAdminOwnerGrant(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	code, expiresAt, err := s.Identity.CreateOwnerGrant(r.Context(), sess.User.Username)
	if err != nil {
		slog.Error("owner grant failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not create owner mode code."))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "owner.grant", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"code":        code,
		"expiresAt":   expiresAt,
		"activateUrl": s.Cfg.SiteBase() + "/owner?code=" + code,
	})
}

type ownerExchangeRequest struct {
	Code string `json:"code"`
}

func (s *Server) handleOwnerExchange(w http.ResponseWriter, r *http.Request) {
	if !s.ownerIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many attempts. Try again later."))
		return
	}
	var in ownerExchangeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, 2048); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	token, expiresAt, adminUser, err := s.Identity.ExchangeOwnerGrant(r.Context(), in.Code)
	if errors.Is(err, identity.ErrInvalidToken) {
		httpx.WriteError(w, httpx.Err(400, "invalid_grant", "This owner mode link is invalid or has expired."))
		return
	}
	if err != nil {
		slog.Error("owner exchange failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not activate owner mode."))
		return
	}
	settings, _ := s.Engagement.Settings(r.Context())
	s.setOwnerCookie(w, token, int(s.Cfg.OwnerSessionTTL.Seconds()))
	s.auditLog(r.Context(), adminUser, "owner.activate", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"expiresAt": expiresAt,
		"owner": map[string]any{
			"displayName": settings.OwnerDisplayName,
			"avatarUrl":   settings.OwnerAvatarURL,
		},
	})
}

func (s *Server) ownerSession(r *http.Request) (string, int64, bool) {
	token := s.ownerToken(r)
	if token == "" {
		return "", 0, false
	}
	adminUser, expiresAt, err := s.Identity.OwnerSession(r.Context(), token)
	if err != nil {
		return "", 0, false
	}
	return adminUser, expiresAt, true
}

func (s *Server) handleOwnerSession(w http.ResponseWriter, r *http.Request) {
	adminUser, expiresAt, ok := s.ownerSession(r)
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"owner": false})
		return
	}
	settings, _ := s.Engagement.Settings(r.Context())
	_ = adminUser
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"owner": true,
		"ownerProfile": map[string]any{
			"displayName": settings.OwnerDisplayName,
			"avatarUrl":   settings.OwnerAvatarURL,
		},
		"expiresAt": expiresAt,
	})
}

func (s *Server) handleOwnerLogout(w http.ResponseWriter, r *http.Request) {
	adminUser, _, ok := s.ownerSession(r)
	if token := s.ownerToken(r); token != "" {
		_ = s.Identity.DeleteOwnerSession(r.Context(), token)
	}
	if ok {
		s.auditLog(r.Context(), adminUser, "owner.exit", "", "")
	}
	s.setOwnerCookie(w, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) requireOwner(w http.ResponseWriter, r *http.Request) (string, bool) {
	adminUser, _, ok := s.ownerSession(r)
	if !ok {
		httpx.WriteError(w, httpx.Err(401, "owner_required", "Owner mode is not active on this browser."))
		return "", false
	}
	return adminUser, true
}

type ownerCommentRequest struct {
	Scope       string `json:"scope"`
	ArticleID   string `json:"articleId"`
	Language    string `json:"language"`
	Body        string `json:"body"`
	ParentID    *int64 `json:"parentId"`
	ClientToken string `json:"clientToken"`
}

func (s *Server) handleOwnerCreateComment(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireOwner(w, r)
	if !ok {
		return
	}
	if !s.ownerWriteIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "You are posting too quickly."))
		return
	}
	var in ownerCommentRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyText); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	id, apiErr := s.Engagement.CreateOwnerComment(r.Context(), engagement.OwnerInput{
		Scope: in.Scope, ArticleID: in.ArticleID, Language: in.Language, Body: in.Body,
		ParentID: in.ParentID, ClientToken: in.ClientToken, AdminUser: adminUser,
	})
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "published"})
}

func parseOwnerCommentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, httpx.BadRequest("Invalid comment id."))
		return 0, false
	}
	return id, true
}

func (s *Server) handleOwnerEditComment(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireOwner(w, r)
	if !ok {
		return
	}
	id, ok := parseOwnerCommentID(w, r)
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyText); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.EditComment(r.Context(), id, in.Body, adminUser); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleOwnerDeleteComment(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireOwner(w, r)
	if !ok {
		return
	}
	id, ok := parseOwnerCommentID(w, r)
	if !ok {
		return
	}
	if apiErr := s.Engagement.DeleteOwnerComment(r.Context(), id, adminUser); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleOwnerPinComment(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := s.requireOwner(w, r)
	if !ok {
		return
	}
	id, ok := parseOwnerCommentID(w, r)
	if !ok {
		return
	}
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 512); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.SetPinned(r.Context(), id, in.Pinned, adminUser); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pinned": in.Pinned})
}
