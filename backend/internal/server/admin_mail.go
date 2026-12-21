package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
	"github.com/BillWGong/mypage/backend/internal/mailer"
)

func (s *Server) handleMailStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	configured := s.JMAP != nil && s.Cfg.JMAPURL != "" && s.Cfg.JMAPPassword != ""
	if !configured {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"configured": false, "connected": false,
			"account": s.Cfg.JMAPUser, "server": s.Cfg.JMAPURL,
			"domain": s.Cfg.MailDomain,
		})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	boxes, err := s.JMAP.Mailboxes(ctx)
	resp := map[string]any{
		"configured": true, "connected": err == nil,
		"account": s.Cfg.JMAPUser, "server": s.Cfg.JMAPURL, "domain": s.Cfg.MailDomain,
	}
	if err != nil {
		resp["error"] = "Mail server is not reachable right now."
	} else {
		var unread int
		for _, b := range boxes {
			unread += b.UnreadEmails
		}
		resp["mailboxes"] = len(boxes)
		resp["unread"] = unread
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (s *Server) mailAvailable(w http.ResponseWriter) bool {
	if s.JMAP == nil || s.Cfg.JMAPPassword == "" {
		httpx.WriteError(w, httpx.Err(503, "mail_unavailable", "BillW Mail is not configured yet."))
		return false
	}
	return true
}

func (s *Server) handleMailMailboxes(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	boxes, err := s.JMAP.Mailboxes(r.Context())
	if err != nil {
		slog.Warn("mail mailboxes failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(503, "mail_unavailable", "Could not reach the mail server."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": boxes})
}

func (s *Server) handleMailEmails(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	q := r.URL.Query()
	mailboxID := strings.TrimSpace(q.Get("mailboxId"))
	if mailboxID == "" || len(mailboxID) > 128 {
		httpx.WriteError(w, httpx.BadRequest("mailboxId is required."))
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	position, _ := strconv.Atoi(q.Get("position"))
	page, err := s.JMAP.ListEmails(r.Context(), mailboxID, q.Get("q"), limit, position)
	if err != nil {
		slog.Warn("mail list failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(503, "mail_unavailable", "Could not load emails."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func (s *Server) handleMailEmailGet(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 || strings.ContainsAny(id, " \t\r\n/") {
		httpx.WriteError(w, httpx.BadRequest("Invalid email id."))
		return
	}
	detail, err := s.JMAP.GetEmail(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Email not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (s *Server) handleMailEmailAction(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 || strings.ContainsAny(id, " \t\r\n/") {
		httpx.WriteError(w, httpx.BadRequest("Invalid email id."))
		return
	}
	var in struct {
		Action    string `json:"action"`
		MailboxID string `json:"mailboxId"`
		FromTrash bool   `json:"fromTrash"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 2048); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	ctx := r.Context()
	var err error
	switch in.Action {
	case "read":
		err = s.JMAP.MarkEmail(ctx, id, true)
	case "unread":
		err = s.JMAP.MarkEmail(ctx, id, false)
	case "move":
		if in.MailboxID == "" || len(in.MailboxID) > 128 {
			httpx.WriteError(w, httpx.BadRequest("mailboxId is required."))
			return
		}
		err = s.JMAP.MoveEmail(ctx, id, in.MailboxID)
	case "trash":
		if in.FromTrash {
			err = s.JMAP.DestroyEmail(ctx, id)
		} else {
			var boxes []mailer.Mailbox
			boxes, err = s.JMAP.Mailboxes(ctx)
			if err == nil {
				var trash string
				for _, b := range boxes {
					if b.Role == "trash" {
						trash = b.ID
					}
				}
				if trash == "" {
					httpx.WriteError(w, httpx.Err(409, "no_trash", "Trash folder is not available."))
					return
				}
				err = s.JMAP.MoveEmail(ctx, id, trash)
			}
		}
	case "spam":
		var boxes []mailer.Mailbox
		boxes, err = s.JMAP.Mailboxes(ctx)
		if err == nil {
			var junk string
			for _, b := range boxes {
				if b.Role == "junk" {
					junk = b.ID
				}
			}
			if junk == "" {
				httpx.WriteError(w, httpx.Err(409, "no_spam", "Spam folder is not available."))
				return
			}
			err = s.JMAP.MoveEmail(ctx, id, junk)
		}
	case "delete":
		err = s.JMAP.DestroyEmail(ctx, id)
	default:
		httpx.WriteError(w, httpx.BadRequest("Unknown mail action."))
		return
	}
	if err != nil {
		slog.Warn("mail action failed", "action", in.Action, "error", err.Error())
		httpx.WriteError(w, httpx.Err(502, "mail_action_failed", "The mail server rejected the action."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMailIdentities(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	ids, err := s.JMAP.Identities(r.Context())
	if err != nil {
		httpx.WriteError(w, httpx.Err(503, "mail_unavailable", "Could not load mail identities."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": ids})
}

type mailAttachmentRequest struct {
	Filename      string `json:"filename"`
	ContentType   string `json:"contentType"`
	ContentBase64 string `json:"contentBase64"`
}

type mailComposeRequest struct {
	FromEmail   string                  `json:"fromEmail"`
	FromName    string                  `json:"fromName"`
	To          []string                `json:"to"`
	Cc          []string                `json:"cc"`
	Bcc         []string                `json:"bcc"`
	Subject     string                  `json:"subject"`
	Text        string                  `json:"text"`
	HTML        string                  `json:"html"`
	InReplyTo   string                  `json:"inReplyTo"`
	References  []string                `json:"references"`
	IdentityID  string                  `json:"identityId"`
	DraftID     string                  `json:"draftId"`
	Attachments []mailAttachmentRequest `json:"attachments"`
}

func normalizeMailAddresses(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		email, ok := identity.NormalizeEmail(raw)
		if !ok {
			return nil, errors.New("invalid email address: " + raw)
		}
		if !seen[email] {
			seen[email] = true
			out = append(out, email)
		}
	}
	if len(out) > 10 {
		return nil, errors.New("too many recipients (max 10 per field)")
	}
	return out, nil
}

func (s *Server) composeToOutgoing(in mailComposeRequest, settingsOwner string) (mailer.OutgoingEmail, *httpx.APIError) {
	to, err := normalizeMailAddresses(in.To)
	if err != nil {
		return mailer.OutgoingEmail{}, httpx.BadRequest(err.Error())
	}
	cc, err := normalizeMailAddresses(in.Cc)
	if err != nil {
		return mailer.OutgoingEmail{}, httpx.BadRequest(err.Error())
	}
	bcc, err := normalizeMailAddresses(in.Bcc)
	if err != nil {
		return mailer.OutgoingEmail{}, httpx.BadRequest(err.Error())
	}
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(in.Subject))
	if len([]rune(subject)) > 300 {
		return mailer.OutgoingEmail{}, httpx.BadRequest("Subject must be at most 300 characters.")
	}
	if len(in.HTML) > 300_000 || len(in.Text) > 300_000 {
		return mailer.OutgoingEmail{}, httpx.Err(413, "payload_too_large", "Message body is too large.")
	}
	out := mailer.OutgoingEmail{
		Subject: subject, Text: in.Text, HTML: in.HTML,
		InReplyTo: strings.TrimSpace(in.InReplyTo), References: in.References,
		IdentityID: strings.TrimSpace(in.IdentityID), DraftID: strings.TrimSpace(in.DraftID),
	}
	fromEmail := strings.TrimSpace(in.FromEmail)
	if fromEmail != "" {
		norm, ok := identity.NormalizeEmail(fromEmail)
		if !ok {
			return out, httpx.BadRequest("Invalid sender address.")
		}
		out.FromEmail = norm
	}
	out.FromName = strings.TrimSpace(in.FromName)
	if out.FromName == "" {
		out.FromName = settingsOwner
	}
	for _, addr := range to {
		out.To = append(out.To, mailer.Address{Email: addr})
	}
	for _, addr := range cc {
		out.Cc = append(out.Cc, mailer.Address{Email: addr})
	}
	for _, addr := range bcc {
		out.Bcc = append(out.Bcc, mailer.Address{Email: addr})
	}
	var total int
	for _, att := range in.Attachments {
		data, err := base64.StdEncoding.DecodeString(att.ContentBase64)
		if err != nil {
			return out, httpx.BadRequest("Attachment is not valid base64.")
		}
		if len(data) == 0 {
			continue
		}
		if len(data) > 8<<20 {
			return out, httpx.Err(413, "payload_too_large", "Each attachment must be at most 8 MB.")
		}
		total += len(data)
		if total > 16<<20 {
			return out, httpx.Err(413, "payload_too_large", "Attachments exceed 16 MB in total.")
		}
		ctype := strings.TrimSpace(att.ContentType)
		if ctype == "" || !strings.Contains(ctype, "/") {
			ctype = "application/octet-stream"
		}
		filename := att.Filename
		if filename == "" {
			filename = "attachment.bin"
		}
		out.Attachments = append(out.Attachments, mailer.OutgoingAttachment{Filename: filename, ContentType: ctype, Data: data})
	}
	return out, nil
}

func (s *Server) handleMailSend(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	if !s.adminMailIP.Allow(s.ipKey(r)) {
		httpx.WriteError(w, httpx.Err(http.StatusTooManyRequests, "rate_limited", "Too many mail actions. Please slow down."))
		return
	}
	var in mailComposeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, adminBodyMail); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	settings, _ := s.Engagement.Settings(r.Context())
	out, apiErr := s.composeToOutgoing(in, settings.OwnerDisplayName)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if len(out.To) == 0 {
		httpx.WriteError(w, httpx.BadRequest("At least one recipient is required."))
		return
	}
	if strings.TrimSpace(out.Subject) == "" {
		httpx.WriteError(w, httpx.BadRequest("Subject is required."))
		return
	}
	if strings.TrimSpace(out.HTML) == "" && strings.TrimSpace(out.Text) == "" {
		httpx.WriteError(w, httpx.BadRequest("Message body is required."))
		return
	}
	if strings.TrimSpace(out.HTML) == "" {
		escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(out.Text)
		out.HTML = "<div style=\"white-space:pre-wrap;\">" + escaped + "</div>"
	}
	submissionID, err := s.JMAP.SendEmail(r.Context(), out)
	if err != nil {
		slog.Warn("mail send failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(502, "mail_send_failed", "The mail server could not accept this message."))
		return
	}
	s.auditLog(r.Context(), sess.User.Username, "mail.jmap.send", "submission:"+submissionID, "recipients="+strconv.Itoa(len(out.To)+len(out.Cc)+len(out.Bcc)))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "submissionId": submissionID})
}

func (s *Server) handleMailDraftCreate(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	var in mailComposeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, adminBodyMail); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	settings, _ := s.Engagement.Settings(r.Context())
	out, apiErr := s.composeToOutgoing(in, settings.OwnerDisplayName)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	id, err := s.JMAP.SaveDraft(r.Context(), out)
	if err != nil {
		slog.Warn("mail draft save failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(502, "mail_draft_failed", "The mail server could not save this draft."))
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Server) handleMailDraftUpdate(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 || strings.ContainsAny(id, " \t\r\n/") {
		httpx.WriteError(w, httpx.BadRequest("Invalid draft id."))
		return
	}
	var in mailComposeRequest
	if apiErr := httpx.DecodeJSON(w, r, &in, adminBodyMail); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	settings, _ := s.Engagement.Settings(r.Context())
	out, apiErr := s.composeToOutgoing(in, settings.OwnerDisplayName)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if err := s.JMAP.UpdateDraft(r.Context(), id, out); err != nil {
		slog.Warn("mail draft update failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(502, "mail_draft_failed", "The mail server could not update this draft."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMailAttachmentDownload(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if !s.mailAvailable(w) {
		return
	}
	q := r.URL.Query()
	blobID := strings.TrimSpace(q.Get("blobId"))
	name := strings.TrimSpace(q.Get("name"))
	ctype := strings.TrimSpace(q.Get("type"))
	if blobID == "" || len(blobID) > 256 || strings.ContainsAny(blobID, " \t\r\n/") {
		httpx.WriteError(w, httpx.BadRequest("blobId is required."))
		return
	}
	if name == "" {
		name = "attachment"
	}
	if len(name) > 150 {
		name = name[:150]
	}
	data, _, err := s.JMAP.DownloadBlob(r.Context(), blobID, name, ctype)
	if err != nil {
		slog.Warn("mail attachment download failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(502, "mail_attachment_failed", "Could not download the attachment."))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// ---- Contacts ---------------------------------------------------------------

type mailContact struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Note      string `json:"note"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

func (s *Server) handleMailContacts(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	args := []any{}
	query := `SELECT id, name, email, note, created_at, updated_at FROM mail_contacts`
	if q != "" {
		if len(q) > 100 {
			httpx.WriteError(w, httpx.BadRequest("Query is too long."))
			return
		}
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		like := "%" + escaped + "%"
		query += ` WHERE name LIKE ? ESCAPE '\' OR email LIKE ? ESCAPE '\'`
		args = append(args, like, like)
	}
	query += ` ORDER BY name COLLATE NOCASE ASC, email ASC LIMIT 300`
	rows, err := s.Store.R.QueryContext(r.Context(), query, args...)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load contacts."))
		return
	}
	defer rows.Close()
	out := []mailContact{}
	for rows.Next() {
		var c mailContact
		if err := rows.Scan(&c.ID, &c.Name, &c.Email, &c.Note, &c.CreatedAt, &c.UpdatedAt); err == nil {
			out = append(out, c)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleMailContactCreate(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	var in struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Note  string `json:"note"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	email, ok := identity.NormalizeEmail(in.Email)
	if !ok {
		httpx.WriteError(w, httpx.BadRequest("A valid email address is required."))
		return
	}
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) > 100 {
		httpx.WriteError(w, httpx.BadRequest("Name is too long."))
		return
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 300 {
		httpx.WriteError(w, httpx.BadRequest("Note is too long."))
		return
	}
	now := time.Now().Unix()
	if _, err := s.Store.W.ExecContext(r.Context(), `
		INSERT INTO mail_contacts (name, email, note, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET name = excluded.name, note = excluded.note, updated_at = excluded.updated_at`,
		name, email, note, now, now); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not save contact."))
		return
	}
	var c mailContact
	_ = s.Store.R.QueryRowContext(r.Context(), `SELECT id, name, email, note, created_at, updated_at FROM mail_contacts WHERE email = ?`, email).
		Scan(&c.ID, &c.Name, &c.Email, &c.Note, &c.CreatedAt, &c.UpdatedAt)
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (s *Server) handleMailContactUpdate(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	res, err := s.Store.W.ExecContext(r.Context(), `UPDATE mail_contacts SET name = ?, note = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(in.Name), strings.TrimSpace(in.Note), time.Now().Unix(), id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update contact."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Contact not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMailContactDelete(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	res, err := s.Store.W.ExecContext(r.Context(), `DELETE FROM mail_contacts WHERE id = ?`, id)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not delete contact."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.WriteError(w, httpx.Err(404, "not_found", "Contact not found."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var _ = sql.ErrNoRows
