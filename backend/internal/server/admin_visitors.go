package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
)

func (s *Server) handleAdminVisitors(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, apiErr := s.Identity.ListVisitors(r.Context(), q.Get("q"), q.Get("filter"), limit)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminVisitorDetail(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	detail, apiErr := s.Identity.GetAdminVisitor(r.Context(), id)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminVisitorUpdate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	var in struct {
		AdminNote   *string `json:"adminNote"`
		DisplayName *string `json:"displayName"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 8192); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if in.AdminNote == nil && in.DisplayName == nil {
		httpx.WriteError(w, httpx.BadRequest("No changes provided."))
		return
	}
	if in.DisplayName != nil {
		if _, err := s.Identity.UpdateDisplayName(r.Context(), id, *in.DisplayName); err != nil {
			var apiErr *httpx.APIError
			if errors.As(err, &apiErr) {
				httpx.WriteError(w, apiErr)
				return
			}
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update visitor."))
			return
		}
		s.auditLog(r.Context(), sess.User.Username, "visitor.rename", "visitor:"+id, "")
	}
	if in.AdminNote != nil {
		if _, err := s.Identity.SetAdminNote(r.Context(), id, *in.AdminNote, sess.User.Username); err != nil {
			var apiErr *httpx.APIError
			if errors.As(err, &apiErr) {
				httpx.WriteError(w, apiErr)
				return
			}
			if errors.Is(err, identity.ErrNotFound) {
				httpx.WriteError(w, httpx.Err(404, "not_found", "Visitor not found."))
				return
			}
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update visitor."))
			return
		}
	}
	detail, apiErr := s.Identity.GetAdminVisitor(r.Context(), id)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminVisitorVerification(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	var in struct {
		Verified bool   `json:"verified"`
		Note     string `json:"note"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if _, err := s.Identity.SetVerified(r.Context(), id, in.Verified, sess.User.Username, in.Note); err != nil {
		var apiErr *httpx.APIError
		if errors.As(err, &apiErr) {
			httpx.WriteError(w, apiErr)
			return
		}
		if errors.Is(err, identity.ErrNotFound) {
			httpx.WriteError(w, httpx.Err(404, "not_found", "Visitor not found."))
			return
		}
		slog.Error("visitor verification failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update verification."))
		return
	}
	detail, apiErr := s.Identity.GetAdminVisitor(r.Context(), id)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminVisitorDisabled(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	var in struct {
		Disabled bool   `json:"disabled"`
		Reason   string `json:"reason"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if _, err := s.Identity.SetDisabled(r.Context(), id, in.Disabled, in.Reason, sess.User.Username); err != nil {
		var apiErr *httpx.APIError
		if errors.As(err, &apiErr) {
			httpx.WriteError(w, apiErr)
			return
		}
		if errors.Is(err, identity.ErrNotFound) {
			httpx.WriteError(w, httpx.Err(404, "not_found", "Visitor not found."))
			return
		}
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update visitor."))
		return
	}
	detail, apiErr := s.Identity.GetAdminVisitor(r.Context(), id)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (s *Server) handleAdminVisitorDelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	var in struct {
		Confirm bool `json:"confirm"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 512); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if !in.Confirm {
		httpx.WriteError(w, httpx.BadRequest("Deletion must be confirmed."))
		return
	}
	if err := s.Identity.DeleteAccount(r.Context(), id); err != nil {
		if errors.Is(err, identity.ErrNotFound) {
			httpx.WriteError(w, httpx.Err(404, "not_found", "Visitor not found."))
			return
		}
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not delete visitor."))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "visitor.delete", "visitor:"+id, "data anonymized")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminVisitorExport(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id := r.PathValue("id")
	if !validVisitorAccountID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid visitor id."))
		return
	}
	data, err := s.Identity.ExportVisitor(r.Context(), id)
	if errors.Is(err, identity.ErrNotFound) {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Visitor not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not export visitor."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, data)
}

func (s *Server) handleAdminVerifications(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, apiErr := s.Identity.ListVerifications(r.Context(), limit)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGetSettings returns all configurable settings plus read-only identity
// and mail configuration state (never credentials).
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	settings, err := s.Engagement.Settings(ctx)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load settings."))
		return
	}
	counts := map[string]int64{}
	var nVisitors, nEmailVerified, nVerified, nQueued int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitor_accounts`).Scan(&nVisitors)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitor_accounts WHERE email_verified_at IS NOT NULL`).Scan(&nEmailVerified)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitor_accounts WHERE verified_at IS NOT NULL`).Scan(&nVerified)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE status = 'queued'`).Scan(&nQueued)
	counts["visitors"] = nVisitors
	counts["emailVerified"] = nEmailVerified
	counts["manuallyVerified"] = nVerified
	counts["mailQueued"] = nQueued
	mailStatus, _ := s.Mail.Status(ctx)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"settings": settings,
		"counts":   counts,
		"mail": map[string]any{
			"smtpConfigured": mailStatus.SMTPConfigured,
			"workerEnabled":  mailStatus.WorkerEnabled,
			"fromName":       mailStatus.FromName,
			"fromAddress":    mailStatus.FromAddress,
			"jmapConfigured": mailStatus.JMAPConfigured,
		},
		"turnstile": map[string]any{
			"writesReady": s.Cfg.TurnstileReady(),
		},
		"site": map[string]any{
			"siteUrl":   s.Cfg.SiteBase(),
			"publicUrl": s.Cfg.PublicBase(),
			"env":       s.Cfg.Env,
		},
	})
}

func settingsQueryString(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("q"))
}
