package server

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/mailer"
)

func (s *Server) handleEmailStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	status, err := s.Mail.Status(r.Context())
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load mail status."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"mail":            status,
		"bouncesPolledAt": s.Mail.LastBouncePollAt(),
		"variables":       mailer.TemplateVariables,
	})
}

func (s *Server) handleEmailJobs(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q := r.URL.Query()
	cursor, _ := strconv.ParseInt(q.Get("cursor"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, hasMore, apiErr := s.Mail.ListJobs(r.Context(), q.Get("status"), q.Get("kind"), q.Get("q"), cursor, limit)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	var next *int64
	if hasMore && len(items) > 0 {
		n := items[len(items)-1].ID
		next = &n
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "hasMore": hasMore, "nextCursor": next})
}

func (s *Server) handleEmailJobRetry(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	if apiErr := s.Mail.RetryJob(r.Context(), id); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.job.retry", fmt.Sprintf("job:%d", id), "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleEmailJobCancel(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	if apiErr := s.Mail.CancelJob(r.Context(), id); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.job.cancel", fmt.Sprintf("job:%d", id), "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleEmailTemplates(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q := r.URL.Query()
	items, err := s.Mail.ListTemplates(r.Context(), q.Get("category"), q.Get("locale"))
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load templates."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "variables": mailer.TemplateVariables})
}

func (s *Server) handleEmailTemplateGet(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	t, err := s.Mail.GetTemplate(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load template."))
		return
	}
	if t == nil {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"template": t, "variables": mailer.TemplateVariables})
}

func (s *Server) handleEmailTemplateCreate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in mailer.TemplateInput
	if apiErr := httpx.DecodeJSON(w, r, &in, 600*1024); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	t, err := s.Mail.CreateTemplate(r.Context(), in, sess.User.Username)
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.template.create", fmt.Sprintf("template:%d", t.ID), t.Key)
	httpx.WriteJSON(w, http.StatusCreated, t)
}

func (s *Server) handleEmailTemplateUpdate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in mailer.TemplateInput
	if apiErr := httpx.DecodeJSON(w, r, &in, 600*1024); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	t, err := s.Mail.UpdateTemplate(r.Context(), id, in, sess.User.Username)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.template.update", fmt.Sprintf("template:%d", id), fmt.Sprintf("v%d", t.Version))
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (s *Server) handleEmailTemplateDelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	err := s.Mail.DeleteTemplate(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.Err(409, "not_deletable", err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.template.delete", fmt.Sprintf("template:%d", id), "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleEmailTemplateDuplicate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	t, err := s.Mail.DuplicateTemplate(r.Context(), id, sess.User.Username)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.template.duplicate", fmt.Sprintf("template:%d", id), fmt.Sprintf("new:%d", t.ID))
	httpx.WriteJSON(w, http.StatusCreated, t)
}

func (s *Server) handleEmailTemplateRestore(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	t, err := s.Mail.RestoreTemplate(r.Context(), id, sess.User.Username)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.Err(409, "not_restorable", err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.template.restore", fmt.Sprintf("template:%d", id), fmt.Sprintf("v%d", t.Version))
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (s *Server) handleEmailTemplateVersions(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	versions, err := s.Mail.TemplateVersions(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load versions."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": versions})
}

func (s *Server) handleEmailTemplatePreview(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var in struct {
		mailer.TemplateInput
		Vars map[string]string `json:"vars"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 600*1024); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	var res mailer.RenderResult
	var err error
	if len(in.Vars) > 0 {
		vars := mailer.SampleVars(in.Locale)
		for k, v := range in.Vars {
			if _, known := vars[k]; known || k == "site_name" {
				vars[k] = v
			}
		}
		res, err = mailer.Render(mailer.Template{Subject: in.Subject, HTML: in.HTML, Text: in.Text}, vars)
	} else {
		res, err = mailer.PreviewTemplate(in.TemplateInput)
	}
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (s *Server) handleEmailTemplateTest(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	t, err := s.Mail.GetTemplate(r.Context(), id)
	if err != nil || t == nil {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Template not found."))
		return
	}
	var in struct {
		To string `json:"to"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 1024); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	rendered, err := mailer.Render(*t, mailer.SampleVars(t.Locale))
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	rname, _ := identityDisplayName(in.To)
	jobID, apiErr := s.Mail.EnqueueManual(r.Context(), mailer.ManualInput{
		To: []string{in.To}, Subject: rendered.Subject, HTML: rendered.HTML, Text: rendered.Text,
		FromIdentity: "notifications", Kind: "test", RecipientName: rname,
	}, sess.User.Username)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"jobId": jobID})
}

func identityDisplayName(email string) (string, bool) {
	at := strings.Index(email, "@")
	if at <= 0 {
		return "", false
	}
	return email[:at], true
}

func (s *Server) handleEmailSend(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in mailer.ManualInput
	if apiErr := httpx.DecodeJSON(w, r, &in, adminBodyMail); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	jobID, apiErr := s.Mail.EnqueueManual(r.Context(), in, sess.User.Username)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"jobId": jobID})
}

func (s *Server) handleEmailOutbox(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, apiErr := s.Mail.ListOutbox(r.Context(), limit)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleEmailAttachmentUpload(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, adminBodyMail)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		httpx.WriteError(w, httpx.Err(413, "payload_too_large", "Upload is too large."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, httpx.BadRequest("A file field is required."))
		return
	}
	defer file.Close()
	att, apiErr := s.Mail.CreateAttachment(r.Context(), header.Filename, header.Header.Get("Content-Type"), file)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, att)
}

func (s *Server) handleEmailAttachmentDownload(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id := r.PathValue("id")
	if !strings.HasPrefix(id, "att_") || len(id) > 64 {
		httpx.WriteError(w, httpx.BadRequest("Invalid attachment id."))
		return
	}
	att, path, err := s.Mail.GetAttachment(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Attachment not found."))
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Attachment not found."))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(att.Filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleEmailSuppressionAdd(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in struct {
		Email  string `json:"email"`
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 2048); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if in.Reason == "" {
		in.Reason = "manual"
	}
	if err := s.Mail.AddSuppression(r.Context(), in.Email, in.Reason, in.Detail); err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.suppression.add", "", in.Reason)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleEmailSuppressionRemove(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	if email == "" {
		httpx.WriteError(w, httpx.BadRequest("email is required."))
		return
	}
	if err := s.Mail.RemoveSuppression(r.Context(), email); err != nil {
		httpx.WriteError(w, httpx.BadRequest(err.Error()))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.suppression.remove", "", "")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var _ = io.EOF
var _ = slog.Info
