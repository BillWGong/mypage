package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/httpx"
)

type adminHandler func(w http.ResponseWriter, r *http.Request, sess *auth.Session)

func (s *Server) cookieName() string {
	if s.Cfg.IsProduction() {
		return "__Host-billw_session"
	}
	return "billw_session"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.Cfg.IsProduction(),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	})
}

func (s *Server) sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(s.cookieName())
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *Server) sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	if s.Cfg.IsProduction() && parsed.Scheme != "https" {
		return false
	}
	return true
}

// admin wraps a handler with session authentication and optional CSRF checks.
func (s *Server) admin(next adminHandler, csrf bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, err := s.Auth.GetSession(r.Context(), s.sessionToken(r))
		if err != nil {
			if !errors.Is(err, auth.ErrNoSession) {
				slog.Error("session lookup failed", "error", err.Error())
			}
			httpx.WriteError(w, httpx.Err(http.StatusUnauthorized, "unauthorized", "Please sign in."))
			return
		}
		if csrf {
			if !s.sameOrigin(r) {
				httpx.WriteError(w, httpx.Err(http.StatusForbidden, "csrf_failed", "Request origin is not allowed."))
				return
			}
			provided := r.Header.Get("X-CSRF-Token")
			if len(provided) == 0 || subtle.ConstantTimeCompare([]byte(provided), []byte(sess.CSRF)) != 1 {
				httpx.WriteError(w, httpx.Err(http.StatusForbidden, "csrf_failed", "Missing or invalid CSRF token."))
				return
			}
		}
		next(w, r, sess)
	}
}

func (s *Server) auditLog(ctx context.Context, adminUser, action, target, detail string) {
	if _, err := s.Store.W.ExecContext(ctx,
		`INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		adminUser, action, target, detail, s.Auth.Now().Unix()); err != nil {
		slog.Warn("audit log failed", "action", action, "error", err.Error())
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		httpx.WriteError(w, httpx.Err(http.StatusForbidden, "origin_not_allowed", "Request origin is not allowed."))
		return
	}
	if !s.loginIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "too_many_attempts", "Too many sign-in attempts. Try again later."))
		return
	}
	var in loginRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, 2048); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	username := strings.TrimSpace(in.Username)
	if username == "" || in.Password == "" || len(in.Password) > 256 {
		httpx.WriteError(w, httpx.Err(http.StatusUnauthorized, "invalid_credentials", "Incorrect username or password."))
		return
	}
	user, err := s.Auth.Authenticate(r.Context(), username, in.Password)
	if err != nil {
		if !errors.Is(err, auth.ErrInvalidCredentials) {
			slog.Error("authenticate failed", "error", err.Error())
		}
		s.Sec.Record(r.Context(), "login_failed", "")
		httpx.WriteError(w, httpx.Err(http.StatusUnauthorized, "invalid_credentials", "Incorrect username or password."))
		return
	}
	token, csrf, expiresAt, err := s.Auth.CreateSession(r.Context(), user.ID)
	if err != nil {
		slog.Error("create session failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not sign in."))
		return
	}
	s.setSessionCookie(w, token, int(s.Cfg.SessionTTL.Seconds()))
	s.auditLog(r.Context(), user.Username, "auth.login", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user":      map[string]any{"username": user.Username},
		"csrfToken": csrf,
		"expiresAt": expiresAt.Unix(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := s.Auth.DeleteSession(r.Context(), s.sessionToken(r)); err != nil {
		slog.Warn("logout failed", "error", err.Error())
	}
	s.setSessionCookie(w, "", -1)
	s.auditLog(r.Context(), sess.User.Username, "auth.logout", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user":      map[string]any{"username": sess.User.Username},
		"csrfToken": sess.CSRF,
		"expiresAt": sess.ExpiresAt,
	})
}

type passwordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in passwordRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	hash, err := s.Auth.GetPasswordHash(r.Context(), sess.User.ID)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not change password."))
		return
	}
	if !auth.VerifyPassword(hash, in.CurrentPassword) {
		httpx.WriteError(w, httpx.Err(http.StatusUnauthorized, "invalid_credentials", "Current password is incorrect."))
		return
	}
	if len(in.NewPassword) < auth.MinPasswordLength || len(in.NewPassword) > 200 {
		httpx.WriteError(w, httpx.BadRequest("New password must be at least 6 characters."))
		return
	}
	if err := s.Auth.UpdatePassword(r.Context(), sess.User.ID, in.NewPassword); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not change password."))
		return
	}
	if err := s.Auth.DeleteOtherSessions(r.Context(), sess.User.ID, sess.TokenHash); err != nil {
		slog.Warn("delete other sessions failed", "error", err.Error())
	}
	s.auditLog(r.Context(), sess.User.Username, "auth.password", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if err := s.Auth.DeleteAllSessions(r.Context(), sess.User.ID); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not sign out sessions."))
		return
	}
	s.setSessionCookie(w, "", -1)
	s.auditLog(r.Context(), sess.User.Username, "auth.logout_all", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
