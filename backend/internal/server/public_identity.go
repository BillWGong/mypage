package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
)

// ---- Cookies ----------------------------------------------------------------

func (s *Server) setVisitorCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     visitorCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.Cfg.IsProduction(),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func (s *Server) visitorToken(r *http.Request) string {
	c, err := r.Cookie(visitorCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) ownerToken(r *http.Request) string {
	c, err := r.Cookie(ownerCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// currentVisitor resolves the visitor session cookie; invalid/expired cookies
// are treated as anonymous.
func (s *Server) currentVisitor(r *http.Request) (*identity.Visitor, error) {
	token := s.visitorToken(r)
	if token == "" {
		return nil, nil
	}
	v, err := s.Identity.SessionVisitor(r.Context(), token)
	if err != nil {
		if !errors.Is(err, identity.ErrNoSession) && !errors.Is(err, identity.ErrDisabled) {
			return nil, err
		}
		return nil, nil
	}
	return v, nil
}

// ---- Public profile ---------------------------------------------------------

type publicVisitor struct {
	ID              string         `json:"id"`
	DisplayName     string         `json:"displayName"`
	AvatarURL       string         `json:"avatarUrl"`
	Locale          string         `json:"locale"`
	EmailVerified   bool           `json:"emailVerified"`
	Verified        bool           `json:"verified"`
	GravatarEnabled bool           `json:"gravatarEnabled"`
	Prefs           identity.Prefs `json:"prefs"`
	CreatedAt       int64          `json:"createdAt"`
}

func publicProfile(v *identity.Visitor) publicVisitor {
	return publicVisitor{
		ID:              v.ID,
		DisplayName:     v.DisplayName,
		AvatarURL:       identity.PublicAvatarPath(v.ID),
		Locale:          v.Locale,
		EmailVerified:   v.EmailVerifiedAt != 0,
		Verified:        v.VerifiedAt != 0 && v.DisabledAt == 0,
		GravatarEnabled: v.GravatarEnabled,
		Prefs:           v.Prefs,
		CreatedAt:       v.CreatedAt,
	}
}

// ---- Email verification flow ------------------------------------------------

type verificationRequestBody struct {
	Email       string                `json:"email"`
	DisplayName string                `json:"displayName"`
	Locale      string                `json:"locale"`
	Notify      *commentNotifyRequest `json:"notify"`
}

// handleRequestVerification sends a one-time verification link to the supplied
// email. The response is always the same for valid addresses so the endpoint
// cannot be used to enumerate registered emails.
func (s *Server) handleRequestVerification(w http.ResponseWriter, r *http.Request) {
	if !s.verifyIP.Allow(s.ipKey(r)) {
		// Still answer generically to avoid probing, just do not send.
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	var in verificationRequestBody
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	email, ok := identity.NormalizeEmail(in.Email)
	if !ok {
		httpx.WriteError(w, httpx.BadRequest("A valid email address is required."))
		return
	}
	displayName, _ := identity.NormalizeDisplayName(in.DisplayName)
	locale := "en"
	if in.Locale == "zh" {
		locale = "zh"
	}
	prefs := identity.Prefs{}
	if in.Notify != nil {
		prefs = identity.Prefs{Replies: in.Notify.Replies, Likes: in.Notify.Likes, Moderation: in.Notify.Moderation, Account: in.Notify.Account}
	}
	if !s.verifyEmail.Allow(identity.HashEmail(email)) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	tx, err := s.Store.W.BeginTx(r.Context(), nil)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not start verification."))
		return
	}
	defer tx.Rollback()
	if _, _, err := s.Identity.RequestVerification(r.Context(), tx, email, displayName, locale, prefs, nil); err != nil {
		slog.Error("request verification failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not start verification."))
		return
	}
	if err := tx.Commit(); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not start verification."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleVerifyPreview lets the verification page show what will happen before
// the single-use token is consumed. It never modifies state.
func (s *Server) handleVerifyPreview(w http.ResponseWriter, r *http.Request) {
	if !s.identityIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many requests."))
		return
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	preview, err := s.Identity.PreviewToken(r.Context(), token)
	if errors.Is(err, identity.ErrInvalidToken) {
		httpx.WriteError(w, httpx.Err(400, "invalid_token", "This verification link is invalid or has expired."))
		return
	}
	if errors.Is(err, identity.ErrDisabled) {
		httpx.WriteError(w, httpx.Err(403, "visitor_disabled", "This visitor account has been disabled."))
		return
	}
	if err != nil {
		slog.Error("verify preview failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not verify the link."))
		return
	}
	resp := map[string]any{
		"valid": true, "email": preview.Email, "displayName": preview.DisplayName,
		"locale": preview.Locale, "expiresAt": preview.ExpiresAt,
	}
	if preview.Pending != nil {
		resp["pendingComment"] = map[string]any{
			"id": preview.Pending.ID, "scope": preview.Pending.Scope,
			"articleId": preview.Pending.ArticleID, "bodyPreview": preview.Pending.BodyPreview,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

type verifyRequest struct {
	Token string `json:"token"`
}

// handleVerifyToken consumes a one-time token, marks the email verified and
// establishes the persistent visitor session cookie.
func (s *Server) handleVerifyToken(w http.ResponseWriter, r *http.Request) {
	if !s.identityIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many requests."))
		return
	}
	var in verifyRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, 2048); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	result, err := s.Identity.ConsumeToken(r.Context(), strings.TrimSpace(in.Token))
	if errors.Is(err, identity.ErrInvalidToken) {
		httpx.WriteError(w, httpx.Err(400, "invalid_token", "This verification link is invalid or has expired."))
		return
	}
	if errors.Is(err, identity.ErrDisabled) {
		httpx.WriteError(w, httpx.Err(403, "visitor_disabled", "This visitor account has been disabled."))
		return
	}
	if err != nil {
		slog.Error("verify token failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not verify your email."))
		return
	}
	s.setVisitorCookie(w, result.SessionToken, int(s.Cfg.VisitorSessionTTL.Seconds()))
	if result.Pending != nil {
		s.Engagement.SendSubmissionReceipt(r.Context(), result.Visitor.ID, result.Pending.ID)
	}
	resp := map[string]any{
		"visitor":          publicProfile(result.Visitor),
		"sessionExpiresAt": result.SessionExpires,
	}
	if result.Pending != nil {
		resp["pendingComment"] = map[string]any{
			"id": result.Pending.ID, "scope": result.Pending.Scope,
			"articleId": result.Pending.ArticleID, "bodyPreview": result.Pending.BodyPreview,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (s *Server) handleVisitorMe(w http.ResponseWriter, r *http.Request) {
	v, err := s.currentVisitor(r)
	if err != nil {
		slog.Error("visitor session lookup failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load visitor session."))
		return
	}
	if v == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"visitor": nil})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"visitor": publicProfile(v)})
}

type visitorUpdateRequest struct {
	DisplayName     *string               `json:"displayName"`
	Locale          *string               `json:"locale"`
	GravatarEnabled *bool                 `json:"gravatarEnabled"`
	Notify          *commentNotifyRequest `json:"notify"`
}

func (s *Server) handleVisitorUpdate(w http.ResponseWriter, r *http.Request) {
	v, err := s.currentVisitor(r)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load visitor session."))
		return
	}
	if v == nil {
		httpx.WriteError(w, httpx.Err(401, "login_required", "Verify your email to manage your visitor profile."))
		return
	}
	var in visitorUpdateRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if in.DisplayName != nil {
		if _, err := s.Identity.UpdateDisplayName(r.Context(), v.ID, *in.DisplayName); err != nil {
			var apiErr *httpx.APIError
			if errors.As(err, &apiErr) {
				httpx.WriteError(w, apiErr)
			} else {
				httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update profile."))
			}
			return
		}
	}
	prefs := v.Prefs
	locale := v.Locale
	if in.Notify != nil {
		prefs = identity.Prefs{
			Replies: in.Notify.Replies, Likes: in.Notify.Likes,
			Moderation: in.Notify.Moderation, Account: in.Notify.Account, AllPaused: in.Notify.AllPaused,
		}
	}
	if in.Locale != nil && (*in.Locale == "en" || *in.Locale == "zh") {
		locale = *in.Locale
	}
	if in.Notify != nil || in.Locale != nil || in.GravatarEnabled != nil {
		if err := s.Identity.UpdatePrefs(r.Context(), v.ID, prefs, locale, in.GravatarEnabled); err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update preferences."))
			return
		}
		if in.Notify != nil && (prefs.AllPaused || (!prefs.Replies && !prefs.Likes && !prefs.Moderation && !prefs.Account)) {
			if s.Identity.Mailer != nil {
				tx, err := s.Store.W.BeginTx(r.Context(), nil)
				if err == nil {
					_ = s.Mail.CancelOptional(r.Context(), tx, v.ID, identity.UnsubAll, "")
					_ = tx.Commit()
				}
			}
		}
	}
	updated, err := s.Identity.GetByID(r.Context(), v.ID)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load profile."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"visitor": publicProfile(updated)})
}

func (s *Server) handleVisitorLogout(w http.ResponseWriter, r *http.Request) {
	if token := s.visitorToken(r); token != "" {
		if err := s.Identity.DeleteSession(r.Context(), token); err != nil {
			slog.Warn("visitor logout failed", "error", err.Error())
		}
	}
	s.setVisitorCookie(w, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleVisitorExport(w http.ResponseWriter, r *http.Request) {
	v, err := s.currentVisitor(r)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load visitor session."))
		return
	}
	if v == nil {
		httpx.WriteError(w, httpx.Err(401, "login_required", "Verify your email to export your data."))
		return
	}
	data, err := s.Identity.ExportVisitor(r.Context(), v.ID)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not export your data."))
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="billw-visitor-data.json"`)
	httpx.WriteJSON(w, http.StatusOK, data)
}

func (s *Server) handleVisitorDelete(w http.ResponseWriter, r *http.Request) {
	v, err := s.currentVisitor(r)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load visitor session."))
		return
	}
	if v == nil {
		httpx.WriteError(w, httpx.Err(401, "login_required", "Verify your email to delete your account."))
		return
	}
	if err := s.Identity.DeleteAccount(r.Context(), v.ID); err != nil {
		slog.Error("visitor self delete failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not delete your account."))
		return
	}
	s.auditLog(r.Context(), "visitor:"+v.ID, "visitor.self_delete", "visitor:"+v.ID, "")
	s.setVisitorCookie(w, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- Comment likes ----------------------------------------------------------

func parseCommentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, httpx.BadRequest("Invalid comment id."))
		return 0, false
	}
	return id, true
}

func (s *Server) handleCommentLikeState(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCommentID(w, r)
	if !ok {
		return
	}
	liked, count, err := s.Engagement.CommentLikeState(r.Context(), id, s.viewerID(r))
	if err != nil {
		slog.Error("comment like state failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load like state."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"liked": liked, "likes": count})
}

func (s *Server) handleCommentLike(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCommentID(w, r)
	if !ok {
		return
	}
	v, err := s.currentVisitor(r)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load visitor session."))
		return
	}
	if v == nil {
		httpx.WriteError(w, httpx.Err(401, "login_required", "Verify your email to like comments."))
		return
	}
	if v.EmailVerifiedAt == 0 {
		httpx.WriteError(w, httpx.Err(403, "verification_required", "Please verify your email first."))
		return
	}
	if !s.commentLikeIP.Allow(s.ipKey(r)) || !s.commentLikeVisitor.Allow(v.ID) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many like actions. Try again later."))
		return
	}
	var in likeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, apiBodyLike); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	liked, count, apiErr := s.Engagement.SetCommentLike(r.Context(), id, v.ID, in.Action)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"liked": liked, "likes": count})
}

// ---- Avatars ----------------------------------------------------------------

func (s *Server) handleAvatarDefault(w http.ResponseWriter, r *http.Request) {
	writeSVGAvatar(w, gravatarDefaultSVG(""), 86400)
}

func (s *Server) handleAvatarOwner(w http.ResponseWriter, r *http.Request) {
	data := ownerAvatarBytes(r.URL.Query().Get("size"))
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleAvatarVisitor(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("visitorId")
	if !validVisitorAccountID(id) {
		writeSVGAvatar(w, gravatarDefaultSVG(""), 600)
		return
	}
	v, err := s.Identity.GetByID(r.Context(), id)
	if err != nil || v == nil {
		writeSVGAvatar(w, gravatarDefaultSVG(""), 600)
		return
	}
	if v.DisabledAt == 0 && v.GravatarEnabled && v.Email != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		data, ctype, gerr := s.Avatars.Resolve(ctx, v.Email)
		cancel()
		if gerr == nil && len(data) > 0 {
			w.Header().Set("Content-Type", ctype)
			w.Header().Set("Cache-Control", "public, max-age=3600")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	writeSVGAvatar(w, gravatarDefaultSVG(v.DisplayName), 600)
}
