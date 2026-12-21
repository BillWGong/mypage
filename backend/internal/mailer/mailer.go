// Package mailer implements the persistent notification queue, branded
// bilingual email rendering, SMTP delivery with retries and rate limits, and
// manual mail composition for BillW Mail.
package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
	"github.com/BillWGong/mypage/backend/internal/notify"
)

const (
	maxAttempts          = 5
	maxRecipientsPerMail = 10
	maxSubjectRunes      = 300
	maxManualHTML        = 300_000
	maxAttachmentBytes   = 8 << 20
	manualHourlyLimit    = 30
	likeCooldownSeconds  = 6 * 3600
)

var backoffSchedule = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 8 * time.Hour}

type SMTPConfig struct {
	Addr          string
	Username      string
	Password      string
	TLSMode       string // none | starttls | tls
	TLSServerName string
	TLSInsecure   bool
	FromName      string
	FromAddress   string
}

type Options struct {
	SMTP               SMTPConfig
	SiteBase           string
	PublicBase         string
	DataDir            string
	WorkerEnabled      bool
	HourlyLimit        int
	DailyLimit         int
	RecipientHourlyMax int
	RecipientDailyMax  int
}

type Service struct {
	Store         *db.Store
	Loc           *time.Location
	Now           func() time.Time
	Identity      *identity.Service
	SiteBase      string
	PublicBase    string
	DataDir       string
	SMTP          SMTPConfig
	WorkerEnabled bool
	HourlyLimit   int
	DailyLimit    int
	RecipHourly   int
	RecipDaily    int

	wake chan struct{}
	mu   sync.Mutex

	lastError     string
	lastErrorAt   int64
	lastSendAt    int64
	lastPollAt    int64
	bouncePolling bool
	jmap          JMAPClient
}

// JMAPClient is implemented in jmap.go; kept as an interface so the mailer can
// poll for bounces without hard coupling in tests.
type JMAPClient interface {
	ListInboxBounces(ctx context.Context, limit int) ([]BounceReport, error)
}

type BounceReport struct {
	Recipient  string
	Status     string
	Action     string
	Diagnostic string
	MessageID  string
}

func New(store *db.Store, loc *time.Location, opts Options) *Service {
	if opts.HourlyLimit <= 0 {
		opts.HourlyLimit = 40
	}
	if opts.DailyLimit <= 0 {
		opts.DailyLimit = 200
	}
	if opts.RecipientHourlyMax <= 0 {
		opts.RecipientHourlyMax = 5
	}
	if opts.RecipientDailyMax <= 0 {
		opts.RecipientDailyMax = 15
	}
	s := &Service{
		Store:         store,
		Loc:           loc,
		Now:           time.Now,
		SiteBase:      strings.TrimRight(opts.SiteBase, "/"),
		PublicBase:    strings.TrimRight(opts.PublicBase, "/"),
		DataDir:       opts.DataDir,
		SMTP:          opts.SMTP,
		WorkerEnabled: opts.WorkerEnabled,
		HourlyLimit:   opts.HourlyLimit,
		DailyLimit:    opts.DailyLimit,
		RecipHourly:   opts.RecipientHourlyMax,
		RecipDaily:    opts.RecipientDailyMax,
		wake:          make(chan struct{}, 1),
	}
	if s.SiteBase == "" {
		s.SiteBase = "https://www.billw.top"
	}
	if s.PublicBase == "" {
		s.PublicBase = "https://api.billw.top"
	}
	if s.DataDir == "" && store != nil {
		s.DataDir = filepath.Join(filepath.Dir(store.Path), "mailatt")
	}
	return s
}

// SetJMAP configures the JMAP client used for bounce polling.
func (s *Service) SetJMAP(c JMAPClient) { s.jmap = c }

// Wake nudges the worker to send queued jobs promptly.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) recordError(err error) {
	s.mu.Lock()
	s.lastError = err.Error()
	s.lastErrorAt = s.Now().Unix()
	s.mu.Unlock()
}

// ---- Enqueue helpers --------------------------------------------------------

type jobRow struct {
	Kind        string
	DedupeKey   sql.NullString
	Recipient   string
	Name        string
	VisitorID   sql.NullString
	Locale      string
	TemplateKey sql.NullString
	VarsJSON    string
	ThreadKey   sql.NullString
	ArticleID   sql.NullString
	Optional    int
	MaxAttempts int
	NextAt      int64
	RawSubject  sql.NullString
	RawHTML     sql.NullString
	RawText     sql.NullString
	Envelope    sql.NullString
}

func (s *Service) insertJob(ctx context.Context, tx *sql.Tx, j jobRow) error {
	now := s.Now().Unix()
	if j.MaxAttempts <= 0 {
		j.MaxAttempts = maxAttempts
	}
	if j.NextAt == 0 {
		j.NextAt = now
	}
	if j.Locale != "zh" {
		j.Locale = "en"
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO email_jobs (kind, dedupe_key, recipient_email, recipient_name, visitor_id, locale, template_key, vars_json,
			thread_key, article_id, optional, status, attempts, max_attempts, next_attempt_at,
			raw_subject, raw_html, raw_text, envelope_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', 0, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(dedupe_key) DO NOTHING`,
		j.Kind, j.DedupeKey, j.Recipient, j.Name, j.VisitorID, j.Locale, j.TemplateKey, j.VarsJSON,
		j.ThreadKey, j.ArticleID, j.Optional, j.MaxAttempts, j.NextAt,
		j.RawSubject, j.RawHTML, j.RawText, j.Envelope, now, now)
	if err != nil {
		slog.Warn("email job insert failed", "kind", j.Kind, "error", err.Error())
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		slog.Info("email job deduplicated", "kind", j.Kind, "dedupe", j.DedupeKey.String)
	}
	s.Wake()
	return nil
}

func nullStr(v string) sql.NullString {
	if v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: v, Valid: true}
}

func marshalVars(vars map[string]string) string {
	raw, _ := json.Marshal(vars)
	return string(raw)
}

func (s *Service) isSuppressed(ctx context.Context, email string) bool {
	if s.Store == nil {
		return false
	}
	hash := identity.HashEmail(strings.ToLower(strings.TrimSpace(email)))
	var one int
	err := s.Store.R.QueryRowContext(ctx, `SELECT 1 FROM email_suppressions WHERE email_hash = ?`, hash).Scan(&one)
	return err == nil
}

func (s *Service) visitorInfoTx(ctx context.Context, tx *sql.Tx, visitorID string) (email, name, locale string, ok bool) {
	err := tx.QueryRowContext(ctx, `SELECT email, display_name, locale FROM visitor_accounts WHERE id = ?`, visitorID).Scan(&email, &name, &locale)
	if err != nil {
		return "", "", "en", false
	}
	return email, name, locale, true
}

func (s *Service) visitorInfoR(ctx context.Context, visitorID string) (email, name, locale string, ok bool) {
	err := s.Store.R.QueryRowContext(ctx, `SELECT email, display_name, locale FROM visitor_accounts WHERE id = ?`, visitorID).Scan(&email, &name, &locale)
	if err != nil {
		return "", "", "en", false
	}
	return email, name, locale, true
}

func (s *Service) siteURL() string { return s.SiteBase }

func (s *Service) publicURL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return s.PublicBase + path
}

// contentInfo resolves the public URL and title of a comment target.
func (s *Service) contentInfo(ctx context.Context, tx *sql.Tx, scope, articleID, language string, commentID int64) (url, title string) {
	anchor := ""
	if commentID > 0 {
		anchor = fmt.Sprintf("#comment-%d", commentID)
	}
	if scope == "guestbook" {
		if language == "zh" {
			return s.SiteBase + "/guestbook/zh" + anchor, ""
		}
		return s.SiteBase + "/guestbook" + anchor, ""
	}
	row := tx.QueryRowContext(ctx, `SELECT url, title FROM article_editions WHERE article_id = ? AND language = ?`, articleID, language)
	if err := row.Scan(&url, &title); err != nil {
		row = tx.QueryRowContext(ctx, `SELECT url, title FROM article_editions WHERE article_id = ? ORDER BY CASE WHEN language = 'en' THEN 0 ELSE 1 END LIMIT 1`, articleID)
		if err := row.Scan(&url, &title); err != nil {
			return s.SiteBase + "/essays" + anchor, ""
		}
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return strings.TrimRight(url, "/") + anchor, title
	}
	if !strings.HasPrefix(url, "/") {
		url = "/" + url
	}
	return s.SiteBase + strings.TrimRight(url, "/") + anchor, title
}

func (s *Service) unsubscribeVars(visitorID, threadKey, articleID string) map[string]string {
	vars := map[string]string{}
	if s.Identity != nil && visitorID != "" {
		allURL := s.publicURL("/v1/unsubscribe?token=" + s.Identity.UnsubscribeToken(identity.UnsubAll, visitorID, ""))
		prefsURL := s.publicURL("/v1/unsubscribe?token=" + s.Identity.UnsubscribeToken(identity.UnsubPrefs, visitorID, ""))
		vars["unsubscribe_all_url"] = allURL
		vars["prefs_url"] = prefsURL
		threadURL := allURL
		if threadKey != "" {
			threadURL = s.publicURL("/v1/unsubscribe?token=" + s.Identity.UnsubscribeToken(identity.UnsubThread, visitorID, threadKey))
		} else if articleID != "" {
			threadURL = s.publicURL("/v1/unsubscribe?token=" + s.Identity.UnsubscribeToken(identity.UnsubArticle, visitorID, articleID))
		}
		vars["unsubscribe_url"] = threadURL
	}
	return vars
}

func mergeVars(base map[string]string, extra map[string]string) map[string]string {
	for k, v := range extra {
		base[k] = v
	}
	return base
}

func labelFor(locale, en, zh string) string {
	if locale == "zh" {
		return zh
	}
	return en
}

// QueueVerification implements notify.Mailer.
func (s *Service) QueueVerification(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale, token string, pending *notify.PendingComment) error {
	if email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	vars := s.unsubscribeVars(visitorID, "", "")
	verifyPath := "/verify"
	if locale == "zh" {
		verifyPath = "/verify/zh"
	}
	verifyURL := s.SiteBase + verifyPath + "?token=" + url.QueryEscape(token)
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["verify_url"] = verifyURL
	vars["action_url"] = verifyURL
	vars["action_label"] = labelFor(locale, "Verify email", "验证邮箱")
	if pending != nil {
		vars["message"] = pending.BodyPreview
		contentURL, title := s.contentInfo(ctx, tx, pending.Scope, pending.ArticleID, locale, pending.ID)
		vars["content_url"] = contentURL
		vars["article_title"] = title
	} else {
		vars["message"] = labelFor(locale, "Restore access to your visitor identity on billw.top.", "恢复你在 billw.top 的访客身份。")
		vars["content_url"] = s.SiteBase
	}
	return s.insertJob(ctx, tx, jobRow{
		Kind: "verify_email", Recipient: email, Name: name, VisitorID: nullStr(visitorID), Locale: locale,
		TemplateKey: nullStr(KeyVerifyEmail), VarsJSON: marshalVars(vars), Optional: 0, MaxAttempts: maxAttempts,
	})
}

// QueueAccountNotice implements notify.Mailer.
func (s *Service) QueueAccountNotice(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale string, granted bool, note string) error {
	if email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	if !s.canNotify(ctx, visitorID, "account", "", "") {
		return nil
	}
	key := KeyVerificationRevoked
	kind := "verification_revoked"
	if granted {
		key = KeyVerificationGranted
		kind = "verification_granted"
	}
	vars := s.unsubscribeVars(visitorID, "", "")
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["action_url"] = s.SiteBase
	vars["action_label"] = labelFor(locale, "Visit billw.top", "访问 billw.top")
	vars["message"] = note
	return s.insertJob(ctx, tx, jobRow{
		Kind: kind, Recipient: email, Name: name, VisitorID: nullStr(visitorID), Locale: locale,
		TemplateKey: nullStr(key), VarsJSON: marshalVars(vars), Optional: 1, MaxAttempts: maxAttempts,
	})
}

// CancelOptional implements notify.Mailer: unsubscribing immediately cancels
// matching queued optional notifications.
func (s *Service) CancelOptional(ctx context.Context, tx *sql.Tx, visitorID, scope, target string) error {
	now := s.Now().Unix()
	switch scope {
	case identity.UnsubAll:
		_, err := tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'unsubscribed_all', updated_at = ? WHERE visitor_id = ? AND status = 'queued' AND optional = 1`, now, visitorID)
		return err
	case identity.UnsubThread:
		_, err := tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'unsubscribed_thread', updated_at = ? WHERE visitor_id = ? AND status = 'queued' AND optional = 1 AND thread_key = ?`, now, visitorID, target)
		return err
	case identity.UnsubArticle:
		_, err := tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'unsubscribed_article', updated_at = ? WHERE visitor_id = ? AND status = 'queued' AND optional = 1 AND article_id = ?`, now, visitorID, target)
		return err
	}
	return nil
}

// QueueSubmissionReceived queues the transactional receipt for a submission.
func (s *Service) QueueSubmissionReceived(ctx context.Context, tx *sql.Tx, visitorID string, c notify.CommentMail) error {
	email, name, locale, ok := s.visitorInfoTx(ctx, tx, visitorID)
	if !ok || email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	vars := s.unsubscribeVars(visitorID, "", "")
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["message"] = c.BodyPreview
	contentURL, title := s.contentInfo(ctx, tx, c.Scope, c.ArticleID, c.Language, c.CommentID)
	vars["content_url"] = contentURL
	vars["article_title"] = title
	vars["action_url"] = contentURL
	vars["action_label"] = labelFor(locale, "View the page", "查看页面")
	return s.insertJob(ctx, tx, jobRow{
		Kind: "submission_received", DedupeKey: nullStr(fmt.Sprintf("receipt:%d", c.CommentID)),
		Recipient: email, Name: name, VisitorID: nullStr(visitorID), Locale: locale,
		TemplateKey: nullStr(KeySubmissionReceived), VarsJSON: marshalVars(vars),
		ThreadKey: nullStr(c.ThreadKey), ArticleID: nullStr(c.ArticleID), Optional: 0, MaxAttempts: maxAttempts,
	})
}

func (s *Service) canNotify(ctx context.Context, visitorID, category, threadKey, articleID string) bool {
	if visitorID == "" || s.Identity == nil {
		return false
	}
	ok, err := s.Identity.CanNotify(ctx, visitorID, category, threadKey, articleID)
	if err != nil {
		slog.Warn("notification consent check failed", "error", err.Error())
		return false
	}
	return ok
}

// QueueModerationApproved queues the optional approval notice.
func (s *Service) QueueModerationApproved(ctx context.Context, tx *sql.Tx, visitorID string, c notify.CommentMail) error {
	email, name, locale, ok := s.visitorInfoTx(ctx, tx, visitorID)
	if !ok || email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	if !s.canNotify(ctx, visitorID, "moderation", c.ThreadKey, c.ArticleID) {
		return nil
	}
	vars := s.unsubscribeVars(visitorID, c.ThreadKey, c.ArticleID)
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["message"] = c.BodyPreview
	contentURL, title := s.contentInfo(ctx, tx, c.Scope, c.ArticleID, c.Language, c.CommentID)
	vars["content_url"] = contentURL
	vars["article_title"] = title
	vars["action_url"] = contentURL
	vars["action_label"] = labelFor(locale, "View your comment", "查看内容")
	return s.insertJob(ctx, tx, jobRow{
		Kind: "comment_approved", DedupeKey: nullStr(fmt.Sprintf("approved:%d", c.CommentID)),
		Recipient: email, Name: name, VisitorID: nullStr(visitorID), Locale: locale,
		TemplateKey: nullStr(KeyCommentApproved), VarsJSON: marshalVars(vars),
		ThreadKey: nullStr(c.ThreadKey), ArticleID: nullStr(c.ArticleID), Optional: 1, MaxAttempts: maxAttempts,
	})
}

// QueueReply queues a reply notification to the parent comment author.
func (s *Service) QueueReply(ctx context.Context, tx *sql.Tx, recipientVisitorID string, c notify.CommentMail, fromOwner bool) error {
	email, name, locale, ok := s.visitorInfoTx(ctx, tx, recipientVisitorID)
	if !ok || email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	if !s.canNotify(ctx, recipientVisitorID, "reply", c.ThreadKey, c.ArticleID) {
		return nil
	}
	key := KeyReplyVisitor
	kind := "reply_visitor"
	if fromOwner {
		key = KeyReplyOwner
		kind = "reply_owner"
	}
	vars := s.unsubscribeVars(recipientVisitorID, c.ThreadKey, c.ArticleID)
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["commenter_name"] = c.AuthorName
	vars["message"] = c.BodyPreview
	contentURL, title := s.contentInfo(ctx, tx, c.Scope, c.ArticleID, c.Language, c.CommentID)
	vars["content_url"] = contentURL
	vars["article_title"] = title
	vars["action_url"] = contentURL
	vars["action_label"] = labelFor(locale, "View reply", "查看回复")
	return s.insertJob(ctx, tx, jobRow{
		Kind: kind, DedupeKey: nullStr(fmt.Sprintf("reply:%d:%s", c.CommentID, recipientVisitorID)),
		Recipient: email, Name: name, VisitorID: nullStr(recipientVisitorID), Locale: locale,
		TemplateKey: nullStr(key), VarsJSON: marshalVars(vars),
		ThreadKey: nullStr(c.ThreadKey), ArticleID: nullStr(c.ArticleID), Optional: 1, MaxAttempts: maxAttempts,
	})
}

// QueueCommentLike queues a like notification with a 6-hour cooldown per
// (comment, liker) pair and idempotent dedupe key.
func (s *Service) QueueCommentLike(ctx context.Context, tx *sql.Tx, recipientVisitorID, likerVisitorID, likerName string, c notify.CommentMail) error {
	email, name, locale, ok := s.visitorInfoTx(ctx, tx, recipientVisitorID)
	if !ok || email == "" || s.isSuppressed(ctx, email) {
		return nil
	}
	if recipientVisitorID == likerVisitorID {
		return nil
	}
	if !s.canNotify(ctx, recipientVisitorID, "like", c.ThreadKey, c.ArticleID) {
		return nil
	}
	now := s.Now().Unix()
	// Cooldown: skip when an earlier like notification for this comment/liker
	// was queued or sent within the last 6 hours.
	var recent int
	pattern := fmt.Sprintf("cmlike:%d:%s:%%", c.CommentID, likerVisitorID)
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE dedupe_key LIKE ? AND created_at >= ? AND status IN ('queued','sending','sent')`,
		pattern, now-likeCooldownSeconds).Scan(&recent); err != nil {
		return err
	}
	if recent > 0 {
		return nil
	}
	bucket := now / likeCooldownSeconds
	vars := s.unsubscribeVars(recipientVisitorID, c.ThreadKey, c.ArticleID)
	vars["recipient_name"] = name
	vars["site_url"] = s.SiteBase
	vars["commenter_name"] = likerName
	vars["message"] = c.BodyPreview
	contentURL, title := s.contentInfo(ctx, tx, c.Scope, c.ArticleID, c.Language, c.CommentID)
	vars["content_url"] = contentURL
	vars["article_title"] = title
	vars["action_url"] = contentURL
	vars["action_label"] = labelFor(locale, "View comment", "查看评论")
	return s.insertJob(ctx, tx, jobRow{
		Kind: "comment_liked", DedupeKey: nullStr(fmt.Sprintf("cmlike:%d:%s:%d", c.CommentID, likerVisitorID, bucket)),
		Recipient: email, Name: name, VisitorID: nullStr(recipientVisitorID), Locale: locale,
		TemplateKey: nullStr(KeyCommentLiked), VarsJSON: marshalVars(vars),
		ThreadKey: nullStr(c.ThreadKey), ArticleID: nullStr(c.ArticleID), Optional: 1, MaxAttempts: maxAttempts,
	})
}

// CancelCommentLike cancels a queued like notification when the like is removed.
func (s *Service) CancelCommentLike(ctx context.Context, tx *sql.Tx, recipientVisitorID string, commentID int64, likerVisitorID string) error {
	pattern := fmt.Sprintf("cmlike:%d:%s:%%", commentID, likerVisitorID)
	_, err := tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'like_removed', updated_at = ?
		WHERE visitor_id = ? AND status = 'queued' AND kind = 'comment_liked' AND dedupe_key LIKE ?`, s.Now().Unix(), recipientVisitorID, pattern)
	return err
}

// ---- Worker -----------------------------------------------------------------

// Run starts the background delivery loop until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	if !s.WorkerEnabled {
		<-ctx.Done()
		return
	}
	_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'queued', updated_at = ? WHERE status = 'sending' AND updated_at < ?`, s.Now().Unix(), s.Now().Unix()-120)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	bounceTicker := time.NewTicker(5 * time.Minute)
	defer bounceTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		case <-bounceTicker.C:
			s.PollBounces(ctx)
		}
		for i := 0; i < 12; i++ {
			if !s.processOne(ctx) {
				break
			}
		}
	}
}

type queuedJob struct {
	ID            int64
	Kind          string
	DedupeKey     sql.NullString
	Recipient     string
	RecipientName string
	VisitorID     sql.NullString
	Locale        string
	TemplateKey   sql.NullString
	VarsJSON      string
	ThreadKey     sql.NullString
	ArticleID     sql.NullString
	Optional      int
	Attempts      int
	MaxAttempts   int
	RawSubject    sql.NullString
	RawHTML       sql.NullString
	RawText       sql.NullString
	Envelope      sql.NullString
}

func (s *Service) processOne(ctx context.Context) bool {
	now := s.Now().Unix()
	var j queuedJob
	err := s.Store.W.QueryRowContext(ctx, `
		SELECT id, kind, dedupe_key, recipient_email, recipient_name, visitor_id, locale, template_key, vars_json,
		       thread_key, article_id, optional, attempts, max_attempts, raw_subject, raw_html, raw_text, envelope_json
		FROM email_jobs WHERE status = 'queued' AND next_attempt_at <= ? ORDER BY id LIMIT 1`, now).
		Scan(&j.ID, &j.Kind, &j.DedupeKey, &j.Recipient, &j.RecipientName, &j.VisitorID, &j.Locale, &j.TemplateKey, &j.VarsJSON,
			&j.ThreadKey, &j.ArticleID, &j.Optional, &j.Attempts, &j.MaxAttempts, &j.RawSubject, &j.RawHTML, &j.RawText, &j.Envelope)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		slog.Error("mail queue read failed", "error", err.Error())
		return false
	}

	// 1. Suppression list.
	if s.isSuppressed(ctx, j.Recipient) {
		s.cancelJob(ctx, j.ID, "suppressed")
		return true
	}

	// 2. Live consent check for optional notifications.
	if j.Optional == 1 && j.VisitorID.Valid {
		category := categoryForKind(j.Kind)
		if !s.canNotify(ctx, j.VisitorID.String, category, j.ThreadKey.String, j.ArticleID.String) {
			s.cancelJob(ctx, j.ID, "preference")
			return true
		}
	}

	// 3. Sending limits.
	if !s.withinGlobalLimits(ctx, now) {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET next_attempt_at = ?, updated_at = ? WHERE id = ?`, now+300, now, j.ID)
		return false
	}
	if !s.withinRecipientLimits(ctx, j.Recipient, now) {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET next_attempt_at = ?, updated_at = ? WHERE id = ?`, now+600, now, j.ID)
		return false
	}

	// 4. Render content.
	msg, err := s.buildOutbound(ctx, j)
	if err != nil {
		s.failJob(ctx, j, err, false)
		return true
	}

	// 5. Claim the job atomically.
	res, err := s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'sending', attempts = attempts + 1, updated_at = ? WHERE id = ? AND status = 'queued'`, now, j.ID)
	if err != nil {
		return false
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return true
	}

	messageID := fmt.Sprintf("<%s@%s>", randomHex(16), s.mailDomain())
	raw := buildMIME(msg, s.Now(), messageID, j.Kind != "manual")
	if err := s.sendSMTP(ctx, msg.fromAddress, msg.envelopeRcpts, raw); err != nil {
		s.recordError(err)
		s.failJob(ctx, j, err, isPermanentSMTP(err))
		return true
	}
	sentAt := s.Now().Unix()
	if _, err := s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'sent', sent_at = ?, updated_at = ?, last_error = NULL, message_id = ? WHERE id = ?`,
		sentAt, sentAt, messageID, j.ID); err != nil {
		slog.Error("mail job completion update failed", "job", j.ID, "error", err.Error())
	}
	s.mu.Lock()
	s.lastSendAt = sentAt
	s.mu.Unlock()
	slog.Info("mail sent", "job", j.ID, "kind", j.Kind)
	return true
}

func categoryForKind(kind string) string {
	switch kind {
	case "reply_visitor", "reply_owner":
		return "reply"
	case "comment_liked":
		return "like"
	case "comment_approved":
		return "moderation"
	case "verification_granted", "verification_revoked":
		return "account"
	}
	return ""
}

func (s *Service) cancelJob(ctx context.Context, id int64, reason string) {
	now := s.Now().Unix()
	_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = ?, updated_at = ? WHERE id = ? AND status = 'queued'`, reason, now, id)
}

func (s *Service) failJob(ctx context.Context, j queuedJob, cause error, permanent bool) {
	now := s.Now().Unix()
	attempts := j.Attempts + 1
	safeErr := s.sanitizeError(cause, j.Recipient)
	if permanent || attempts >= j.MaxAttempts {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'failed', last_error = ?, updated_at = ? WHERE id = ?`, safeErr, now, j.ID)
		slog.Warn("mail job failed permanently", "job", j.ID, "kind", j.Kind, "attempts", attempts)
		return
	}
	delay := backoffSchedule[len(backoffSchedule)-1]
	if attempts-1 < len(backoffSchedule) {
		delay = backoffSchedule[attempts-1]
	}
	next := now + int64(delay.Seconds())
	_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'queued', last_error = ?, next_attempt_at = ?, updated_at = ? WHERE id = ?`, safeErr, next, now, j.ID)
	slog.Warn("mail job will retry", "job", j.ID, "kind", j.Kind, "attempts", attempts, "next_in_seconds", int64(delay.Seconds()))
}

func (s *Service) sanitizeError(err error, recipient string) string {
	msg := err.Error()
	if recipient != "" {
		msg = strings.ReplaceAll(msg, recipient, "***")
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

func (s *Service) withinGlobalLimits(ctx context.Context, now int64) bool {
	var hour, day int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE status = 'sent' AND sent_at >= ?`, now-3600).Scan(&hour)
	if hour >= int64(s.HourlyLimit) {
		return false
	}
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE status = 'sent' AND sent_at >= ?`, now-86400).Scan(&day)
	return day < int64(s.DailyLimit)
}

func (s *Service) withinRecipientLimits(ctx context.Context, recipient string, now int64) bool {
	var hour, day int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE lower(recipient_email) = lower(?) AND status = 'sent' AND sent_at >= ?`, recipient, now-3600).Scan(&hour)
	if hour >= int64(s.RecipHourly) {
		return false
	}
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE lower(recipient_email) = lower(?) AND status = 'sent' AND sent_at >= ?`, recipient, now-86400).Scan(&day)
	return day < int64(s.RecipDaily)
}

// ---- Outbound message construction -----------------------------------------

type attachmentData struct {
	Filename    string
	ContentType string
	Data        []byte
}

type envelope struct {
	FromIdentity string   `json:"fromIdentity,omitempty"`
	FromAddress  string   `json:"fromAddress,omitempty"`
	FromName     string   `json:"fromName,omitempty"`
	Cc           []string `json:"cc,omitempty"`
	Bcc          []string `json:"bcc,omitempty"`
	Attachments  []string `json:"attachments,omitempty"`
}

type outboundMessage struct {
	fromName      string
	fromAddress   string
	to            []string
	cc            []string
	bcc           []string
	envelopeRcpts []string
	subject       string
	html          string
	text          string
	listUnsub     string
	attachments   []attachmentData
}

func (s *Service) settingsSender(ctx context.Context) (name, address string) {
	name, address = s.SMTP.FromName, s.SMTP.FromAddress
	if name == "" {
		name = "BillW Gong"
	}
	if address == "" {
		address = "notifications@billw.top"
	}
	var n, a sql.NullString
	_ = s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'email_from_name'`).Scan(&n)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'email_from_address'`).Scan(&a)
	if n.Valid && strings.TrimSpace(n.String) != "" {
		name = n.String
	}
	if a.Valid && strings.TrimSpace(a.String) != "" {
		address = a.String
	}
	return name, address
}

func (s *Service) mailDomain() string {
	_, addr := s.settingsSenderNoCtx()
	if at := strings.LastIndex(addr, "@"); at > 0 && at < len(addr)-1 {
		return addr[at+1:]
	}
	return "billw.top"
}

func (s *Service) settingsSenderNoCtx() (string, string) {
	name := s.SMTP.FromName
	if name == "" {
		name = "BillW Gong"
	}
	addr := s.SMTP.FromAddress
	if addr == "" {
		addr = "notifications@billw.top"
	}
	return name, addr
}

func (s *Service) buildOutbound(ctx context.Context, j queuedJob) (*outboundMessage, error) {
	if j.RawHTML.Valid {
		msg := &outboundMessage{subject: j.RawSubject.String, html: j.RawHTML.String, text: j.RawText.String}
		if msg.text == "" {
			msg.text = stripHTML(msg.html)
		}
		fromName, fromAddr := s.settingsSender(ctx)
		var env envelope
		if j.Envelope.Valid && j.Envelope.String != "" {
			_ = json.Unmarshal([]byte(j.Envelope.String), &env)
		}
		if env.FromName != "" {
			fromName = env.FromName
		}
		if env.FromAddress != "" {
			fromAddr = env.FromAddress
		}
		msg.fromName, msg.fromAddress = fromName, fromAddr
		msg.to = []string{j.Recipient}
		msg.cc = env.Cc
		msg.bcc = env.Bcc
		msg.envelopeRcpts = append([]string{j.Recipient}, env.Cc...)
		msg.envelopeRcpts = append(msg.envelopeRcpts, env.Bcc...)
		if j.Kind == "manual" {
			msg.listUnsub = ""
		}
		for _, id := range env.Attachments {
			att, err := s.readAttachment(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("attachment %s unavailable", id)
			}
			msg.attachments = append(msg.attachments, *att)
		}
		return msg, nil
	}
	key := j.TemplateKey.String
	if key == "" {
		key = KeyManual
	}
	tmpl, err := s.resolveTemplate(ctx, key, j.Locale)
	if err != nil {
		return nil, err
	}
	vars := map[string]string{}
	if j.VarsJSON != "" {
		_ = json.Unmarshal([]byte(j.VarsJSON), &vars)
	}
	if vars["site_url"] == "" {
		vars["site_url"] = s.SiteBase
	}
	res, err := Render(*tmpl, vars)
	if err != nil {
		return nil, err
	}
	fromName, fromAddr := s.settingsSender(ctx)
	msg := &outboundMessage{
		fromName: fromName, fromAddress: fromAddr,
		to: []string{j.Recipient}, envelopeRcpts: []string{j.Recipient},
		subject: res.Subject, html: res.HTML, text: res.Text,
	}
	if j.Optional == 1 {
		msg.listUnsub = s.unsubscribeOneClickURL(vars)
	}
	return msg, nil
}

// unsubscribeOneClickURL prefers the all-scope token embedded in vars.
func (s *Service) unsubscribeOneClickURL(vars map[string]string) string {
	if u := vars["unsubscribe_url"]; u != "" && strings.HasPrefix(u, "https://") {
		return u
	}
	if u := vars["unsubscribe_all_url"]; u != "" && strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}

var htmlTagRe = regexp.MustCompile(`(?s)<[^>]*>`)

func stripHTML(s string) string {
	return strings.TrimSpace(html.UnescapeString(htmlTagRe.ReplaceAllString(s, "")))
}

func sanitizeHeaderValue(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return strings.TrimSpace(v)
}

func encodeAddress(name, addr string) string {
	name = sanitizeHeaderValue(name)
	if name == "" {
		return "<" + addr + ">"
	}
	return mime.QEncoding.Encode("utf-8", name) + " <" + addr + ">"
}

func wrapBase64(data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		b.WriteString(encoded[i:end])
		b.WriteString("\r\n")
	}
	return b.String()
}

func buildMIME(msg *outboundMessage, now time.Time, messageID string, autoGenerated bool) []byte {
	var b bytes.Buffer
	writeHeader := func(k, v string) {
		b.WriteString(k + ": " + sanitizeHeaderValue(v) + "\r\n")
	}
	writeHeader("From", encodeAddress(msg.fromName, msg.fromAddress))
	if len(msg.to) > 0 {
		writeHeader("To", formatAddressList(msg.to))
	}
	if len(msg.cc) > 0 {
		writeHeader("Cc", formatAddressList(msg.cc))
	}
	writeHeader("Subject", mime.QEncoding.Encode("utf-8", sanitizeHeaderValue(msg.subject)))
	writeHeader("Date", now.Format(time.RFC1123Z))
	writeHeader("Message-ID", messageID)
	writeHeader("MIME-Version", "1.0")
	if autoGenerated {
		writeHeader("Auto-Submitted", "auto-generated")
	}
	if msg.listUnsub != "" {
		writeHeader("List-Unsubscribe", "<"+msg.listUnsub+">")
		writeHeader("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}

	altBoundary := "bw-alt-" + randomHex(12)
	var alt bytes.Buffer
	alt.WriteString("--" + altBoundary + "\r\n")
	alt.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	alt.WriteString(wrapBase64([]byte(msg.text)))
	alt.WriteString("\r\n--" + altBoundary + "\r\n")
	alt.WriteString("Content-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	alt.WriteString(wrapBase64([]byte(msg.html)))
	alt.WriteString("\r\n--" + altBoundary + "--\r\n")

	if len(msg.attachments) == 0 {
		writeHeader("Content-Type", `multipart/alternative; boundary="`+altBoundary+`"`)
		b.WriteString("\r\n")
		b.Write(alt.Bytes())
		return b.Bytes()
	}
	mixBoundary := "bw-mix-" + randomHex(12)
	writeHeader("Content-Type", `multipart/mixed; boundary="`+mixBoundary+`"`)
	b.WriteString("\r\n")
	b.WriteString("--" + mixBoundary + "\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + altBoundary + "\"\r\n\r\n")
	b.Write(alt.Bytes())
	for _, att := range msg.attachments {
		ctype := att.ContentType
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		filename := strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == '"' || r == '\\' || r == 0 {
				return -1
			}
			return r
		}, att.Filename)
		if filename == "" {
			filename = "attachment.bin"
		}
		b.WriteString("\r\n--" + mixBoundary + "\r\n")
		b.WriteString("Content-Type: " + ctype + `; name="` + filename + "\"\r\n")
		b.WriteString("Content-Transfer-Encoding: base64\r\n")
		b.WriteString(`Content-Disposition: attachment; filename="` + filename + "\"; filename*=UTF-8''" + url.PathEscape(filename) + "\r\n\r\n")
		b.WriteString(wrapBase64(att.Data))
	}
	b.WriteString("\r\n--" + mixBoundary + "--\r\n")
	return b.Bytes()
}

func formatAddressList(list []string) string {
	parts := make([]string, 0, len(list))
	for _, addr := range list {
		parts = append(parts, "<"+sanitizeHeaderValue(addr)+">")
	}
	return strings.Join(parts, ", ")
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// ---- SMTP -------------------------------------------------------------------

type smtpError struct {
	code int
	msg  string
	err  error
}

func (e *smtpError) Error() string {
	if e.msg != "" {
		return fmt.Sprintf("smtp %d: %s", e.code, e.msg)
	}
	return "smtp: " + e.err.Error()
}

func (e *smtpError) Unwrap() error { return e.err }

func isPermanentSMTP(err error) bool {
	var se *smtpError
	if errors.As(err, &se) {
		return se.code >= 500 && se.code < 600
	}
	return false
}

func (s *Service) sendSMTP(ctx context.Context, from string, rcpts []string, raw []byte) error {
	cfg := s.SMTP
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		return errors.New("smtp_not_configured")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return &smtpError{err: err}
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(25 * time.Second))
	var c *smtp.Client
	if strings.EqualFold(cfg.TLSMode, "tls") {
		serverName := cfg.TLSServerName
		if serverName == "" {
			serverName = host
		}
		tlsConn := tls.Client(conn, &tls.Config{ServerName: serverName, InsecureSkipVerify: cfg.TLSInsecure, MinVersion: tls.VersionTLS12})
		if err := tlsConn.Handshake(); err != nil {
			return &smtpError{err: err}
		}
		c, err = smtp.NewClient(tlsConn, host)
		if err != nil {
			return &smtpError{err: err}
		}
	} else {
		c, err = smtp.NewClient(conn, host)
		if err != nil {
			return &smtpError{err: err}
		}
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && strings.EqualFold(cfg.TLSMode, "starttls") {
		serverName := cfg.TLSServerName
		if serverName == "" {
			serverName = host
		}
		if err := c.StartTLS(&tls.Config{ServerName: serverName, InsecureSkipVerify: cfg.TLSInsecure, MinVersion: tls.VersionTLS12}); err != nil {
			return &smtpError{err: err}
		}
	}
	if cfg.Username != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return &smtpError{err: errors.New("server does not support AUTH")}
		}
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, host)); err != nil {
			return &smtpError{err: err}
		}
	}
	if err := c.Mail(from); err != nil {
		return convertSMTPError(err)
	}
	for _, rcpt := range rcpts {
		if err := c.Rcpt(rcpt); err != nil {
			return convertSMTPError(err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return convertSMTPError(err)
	}
	if _, err := w.Write(raw); err != nil {
		return &smtpError{err: err}
	}
	if err := w.Close(); err != nil {
		return convertSMTPError(err)
	}
	_ = c.Quit()
	return nil
}

func convertSMTPError(err error) error {
	var tp *textproto.Error
	if errors.As(err, &tp) {
		return &smtpError{code: tp.Code, msg: tp.Msg}
	}
	return &smtpError{err: err}
}

// ---- Admin queue operations -------------------------------------------------

type JobView struct {
	ID            int64  `json:"id"`
	Kind          string `json:"kind"`
	Recipient     string `json:"recipient"`
	RecipientName string `json:"recipientName"`
	Locale        string `json:"locale"`
	Subject       string `json:"subject,omitempty"`
	Status        string `json:"status"`
	Attempts      int    `json:"attempts"`
	MaxAttempts   int    `json:"maxAttempts"`
	NextAttemptAt int64  `json:"nextAttemptAt"`
	LastError     string `json:"lastError"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
	SentAt        *int64 `json:"sentAt"`
}

func (s *Service) ListJobs(ctx context.Context, status, kind, q string, cursor int64, limit int) ([]JobView, bool, *httpx.APIError) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	where := []string{"1=1"}
	args := []any{}
	switch status {
	case "", "all":
	case "queued", "sending", "sent", "failed", "cancelled":
		where = append(where, "status = ?")
		args = append(args, status)
	default:
		return nil, false, httpx.BadRequest("Invalid status.")
	}
	if kind != "" {
		where = append(where, "kind = ?")
		args = append(args, kind)
	}
	if q = strings.TrimSpace(q); q != "" {
		if len(q) > 100 {
			return nil, false, httpx.BadRequest("Query is too long.")
		}
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		like := "%" + escaped + "%"
		where = append(where, `(recipient_email LIKE ? ESCAPE '\' OR recipient_name LIKE ? ESCAPE '\' OR COALESCE(raw_subject, '') LIKE ? ESCAPE '\' OR kind LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like)
	}
	if cursor > 0 {
		where = append(where, "id < ?")
		args = append(args, cursor)
	}
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, kind, recipient_email, recipient_name, locale, COALESCE(raw_subject, ''), status, attempts, max_attempts,
		       next_attempt_at, COALESCE(last_error, ''), created_at, updated_at, sent_at
		FROM email_jobs WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, false, httpx.Err(500, "internal_error", "Could not load mail queue.")
	}
	defer rows.Close()
	out := []JobView{}
	for rows.Next() {
		var v JobView
		var sent sql.NullInt64
		if err := rows.Scan(&v.ID, &v.Kind, &v.Recipient, &v.RecipientName, &v.Locale, &v.Subject, &v.Status, &v.Attempts, &v.MaxAttempts,
			&v.NextAttemptAt, &v.LastError, &v.CreatedAt, &v.UpdatedAt, &sent); err != nil {
			return nil, false, httpx.Err(500, "internal_error", "Could not load mail queue.")
		}
		if sent.Valid {
			n := sent.Int64
			v.SentAt = &n
		}
		out = append(out, v)
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	return out, hasMore, nil
}

func (s *Service) RetryJob(ctx context.Context, id int64) *httpx.APIError {
	now := s.Now().Unix()
	res, err := s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'queued', attempts = 0, next_attempt_at = ?, last_error = NULL, updated_at = ? WHERE id = ? AND status IN ('failed', 'cancelled')`, now, now, id)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not retry mail job.")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.Err(409, "not_retryable", "Only failed or cancelled jobs can be retried.")
	}
	s.Wake()
	return nil
}

func (s *Service) CancelJob(ctx context.Context, id int64) *httpx.APIError {
	now := s.Now().Unix()
	res, err := s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'cancelled_by_admin', updated_at = ? WHERE id = ? AND status = 'queued'`, now, id)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not cancel mail job.")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.Err(409, "not_cancellable", "Only queued jobs can be cancelled.")
	}
	return nil
}

// ---- Status -----------------------------------------------------------------

type Status struct {
	SMTPConfigured     bool             `json:"smtpConfigured"`
	SMTPAddr           string           `json:"smtpAddr"`
	SMTPTLS            string           `json:"smtpTls"`
	FromAddress        string           `json:"fromAddress"`
	FromName           string           `json:"fromName"`
	WorkerEnabled      bool             `json:"workerEnabled"`
	Limits             map[string]int   `json:"limits"`
	Counts             map[string]int64 `json:"counts"`
	Last24h            map[string]int64 `json:"last24h"`
	LastError          string           `json:"lastError"`
	LastErrorAt        int64            `json:"lastErrorAt"`
	LastSendAt         int64            `json:"lastSendAt"`
	Suppressions       int64            `json:"suppressions"`
	RecentSuppressions []map[string]any `json:"recentSuppressions"`
	Templates          int64            `json:"templates"`
	QueueHealthy       bool             `json:"queueHealthy"`
	JMAPConfigured     bool             `json:"jmapConfigured"`
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	now := s.Now().Unix()
	fromName, fromAddr := s.settingsSender(ctx)
	st := Status{
		SMTPConfigured: strings.TrimSpace(s.SMTP.Addr) != "",
		SMTPAddr:       s.SMTP.Addr,
		SMTPTLS:        s.SMTP.TLSMode,
		FromAddress:    fromAddr,
		FromName:       fromName,
		WorkerEnabled:  s.WorkerEnabled,
		Limits: map[string]int{
			"hourly": s.HourlyLimit, "daily": s.DailyLimit,
			"recipientHourly": s.RecipHourly, "recipientDaily": s.RecipDaily,
		},
		Counts:         map[string]int64{},
		Last24h:        map[string]int64{},
		JMAPConfigured: s.jmap != nil,
	}
	rows, err := s.Store.R.QueryContext(ctx, `SELECT status, COUNT(*) FROM email_jobs GROUP BY status`)
	if err == nil {
		for rows.Next() {
			var status string
			var n int64
			if err := rows.Scan(&status, &n); err == nil {
				st.Counts[status] = n
			}
		}
		rows.Close()
	}
	var sent24, failed24, created24 int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE status = 'sent' AND sent_at >= ?`, now-86400).Scan(&sent24)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE status = 'failed' AND updated_at >= ?`, now-86400).Scan(&failed24)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE created_at >= ?`, now-86400).Scan(&created24)
	st.Last24h["sent"] = sent24
	st.Last24h["failed"] = failed24
	st.Last24h["created"] = created24
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_suppressions`).Scan(&st.Suppressions)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_templates`).Scan(&st.Templates)
	if rows, err := s.Store.R.QueryContext(ctx, `SELECT email, reason, COALESCE(detail, ''), created_at FROM email_suppressions ORDER BY created_at DESC LIMIT 20`); err == nil {
		st.RecentSuppressions = []map[string]any{}
		for rows.Next() {
			var email, reason, detail string
			var created int64
			if err := rows.Scan(&email, &reason, &detail, &created); err == nil {
				st.RecentSuppressions = append(st.RecentSuppressions, map[string]any{"email": email, "reason": reason, "detail": detail, "createdAt": created})
			}
		}
		rows.Close()
	}
	s.mu.Lock()
	st.LastError = s.lastError
	st.LastErrorAt = s.lastErrorAt
	st.LastSendAt = s.lastSendAt
	s.mu.Unlock()
	st.QueueHealthy = st.SMTPConfigured
	return st, nil
}

// AddSuppression records a bounce, complaint or manual suppression.
func (s *Service) AddSuppression(ctx context.Context, email, reason, detail string) error {
	norm, ok := identity.NormalizeEmail(email)
	if !ok {
		return errors.New("invalid email")
	}
	switch reason {
	case "bounce", "complaint", "manual", "unsubscribe_all":
	default:
		return errors.New("invalid reason")
	}
	if len(detail) > 300 {
		detail = detail[:300]
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO email_suppressions (email_hash, email, reason, detail, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(email_hash) DO UPDATE SET reason = excluded.reason, detail = excluded.detail, created_at = excluded.created_at`,
		identity.HashEmail(norm), norm, reason, detail, now); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'suppressed', updated_at = ? WHERE lower(recipient_email) = lower(?) AND status = 'queued'`, now, norm)
	return tx.Commit()
}

func (s *Service) RemoveSuppression(ctx context.Context, email string) error {
	norm, ok := identity.NormalizeEmail(email)
	if !ok {
		return errors.New("invalid email")
	}
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM email_suppressions WHERE email_hash = ?`, identity.HashEmail(norm))
	return err
}

// ---- Manual sending ---------------------------------------------------------

type ManualInput struct {
	To            []string `json:"to"`
	Cc            []string `json:"cc"`
	Bcc           []string `json:"bcc"`
	Subject       string   `json:"subject"`
	HTML          string   `json:"html"`
	Text          string   `json:"text"`
	FromIdentity  string   `json:"fromIdentity"` // me | notifications
	Attachments   []string `json:"attachments"`
	Kind          string   `json:"-"` // manual (default) | test
	RecipientName string   `json:"-"`
}

func normalizeRecipients(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		email, ok := identity.NormalizeEmail(raw)
		if !ok {
			return nil, fmt.Errorf("invalid email address: %s", raw)
		}
		if !seen[email] {
			seen[email] = true
			out = append(out, email)
		}
	}
	if len(out) > maxRecipientsPerMail {
		return nil, fmt.Errorf("too many recipients (max %d per field)", maxRecipientsPerMail)
	}
	return out, nil
}

// EnqueueManual validates and queues a manually composed email.
func (s *Service) EnqueueManual(ctx context.Context, in ManualInput, adminUser string) (int64, *httpx.APIError) {
	to, err := normalizeRecipients(in.To)
	if err != nil {
		return 0, httpx.BadRequest(err.Error())
	}
	if len(to) == 0 {
		return 0, httpx.BadRequest("At least one recipient is required.")
	}
	cc, err := normalizeRecipients(in.Cc)
	if err != nil {
		return 0, httpx.BadRequest(err.Error())
	}
	bcc, err := normalizeRecipients(in.Bcc)
	if err != nil {
		return 0, httpx.BadRequest(err.Error())
	}
	subject := sanitizeHeaderValue(in.Subject)
	if subject == "" || utf8.RuneCountInString(subject) > maxSubjectRunes {
		return 0, httpx.BadRequest("Subject is required and must be at most 300 characters.")
	}
	htmlBody := in.HTML
	textBody := in.Text
	if len(htmlBody) > maxManualHTML || len(textBody) > maxManualHTML {
		return 0, httpx.Err(413, "payload_too_large", "Message body is too large.")
	}
	if strings.TrimSpace(htmlBody) == "" && strings.TrimSpace(textBody) == "" {
		return 0, httpx.BadRequest("Message body is required.")
	}
	if strings.TrimSpace(htmlBody) == "" {
		htmlBody = wrapEmail("en", subject, textBody, `<div style="white-space:pre-line;">`+html.EscapeString(textBody)+`</div>`, footerTransactional("en"))
	}
	if strings.TrimSpace(textBody) == "" {
		textBody = stripHTML(htmlBody)
	}
	fromIdentity := in.FromIdentity
	if fromIdentity != "me" {
		fromIdentity = "notifications"
	}
	domain := "billw.top"
	if s.Identity != nil {
		// domain derived from configured notification sender below
	}
	fromName, notifAddr := s.settingsSender(ctx)
	fromAddr := notifAddr
	if at := strings.LastIndex(notifAddr, "@"); at > 0 {
		domain = notifAddr[at+1:]
	}
	if fromIdentity == "me" {
		fromAddr = "me@" + domain
	}
	kind := in.Kind
	if kind == "" {
		kind = "manual"
	}
	// Rate limit manual sending.
	if kind == "manual" {
		var recent int
		_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_jobs WHERE kind = 'manual' AND created_at >= ?`, s.Now().Unix()-3600).Scan(&recent)
		if recent >= manualHourlyLimit {
			return 0, httpx.Err(429, "rate_limited", "Manual sending limit reached. Please try again later.")
		}
	}
	// Validate attachments belong to us and exist.
	attIDs := make([]string, 0, len(in.Attachments))
	if len(in.Attachments) > 10 {
		return 0, httpx.BadRequest("Too many attachments (max 10).")
	}
	var totalAtt int64
	for _, id := range in.Attachments {
		var size int64
		err := s.Store.R.QueryRowContext(ctx, `SELECT size FROM email_attachments WHERE id = ?`, id).Scan(&size)
		if err != nil {
			return 0, httpx.BadRequest("Unknown attachment.")
		}
		totalAtt += size
		attIDs = append(attIDs, id)
	}
	if totalAtt > 24<<20 {
		return 0, httpx.Err(413, "payload_too_large", "Attachments exceed the 24 MB limit.")
	}
	env := envelope{FromIdentity: fromIdentity, FromAddress: fromAddr, FromName: fromName, Cc: cc, Bcc: bcc, Attachments: attIDs}
	envJSON, _ := json.Marshal(env)
	// One job per To recipient so each delivery is tracked individually.
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not queue email.")
	}
	defer tx.Rollback()
	var firstID int64
	for _, rcpt := range to {
		dedupe := ""
		if kind == "test" {
			dedupe = fmt.Sprintf("test:%d:%s", s.Now().UnixNano(), rcpt)
		}
		var dedupeArg sql.NullString
		if dedupe != "" {
			dedupeArg = sql.NullString{String: dedupe, Valid: true}
		}
		now := s.Now().Unix()
		maxAtt := maxAttempts
		if kind == "test" {
			maxAtt = 2
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO email_jobs (kind, dedupe_key, recipient_email, recipient_name, locale, raw_subject, raw_html, raw_text, envelope_json,
				optional, status, attempts, max_attempts, next_attempt_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'en', ?, ?, ?, ?, 0, 'queued', 0, ?, ?, ?, ?)`,
			kind, dedupeArg, rcpt, in.RecipientName, subject, htmlBody, textBody, string(envJSON), maxAtt, now, now, now)
		if err != nil {
			return 0, httpx.Err(500, "internal_error", "Could not queue email.")
		}
		id, _ := res.LastInsertId()
		if firstID == 0 {
			firstID = id
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		adminUser, "mail.send."+kind, fmt.Sprintf("job:%d", firstID), "to="+strings.Join(to, ","), s.Now().Unix()); err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not queue email.")
	}
	if err := tx.Commit(); err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not queue email.")
	}
	s.Wake()
	return firstID, nil
}

// ListOutbox returns manually sent emails.
func (s *Service) ListOutbox(ctx context.Context, limit int) ([]JobView, *httpx.APIError) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, kind, recipient_email, recipient_name, locale, COALESCE(raw_subject, ''), status, attempts, max_attempts,
		       next_attempt_at, COALESCE(last_error, ''), created_at, updated_at, sent_at
		FROM email_jobs WHERE kind IN ('manual', 'test') ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load outbox.")
	}
	defer rows.Close()
	out := []JobView{}
	for rows.Next() {
		var v JobView
		var sent sql.NullInt64
		if err := rows.Scan(&v.ID, &v.Kind, &v.Recipient, &v.RecipientName, &v.Locale, &v.Subject, &v.Status, &v.Attempts, &v.MaxAttempts,
			&v.NextAttemptAt, &v.LastError, &v.CreatedAt, &v.UpdatedAt, &sent); err != nil {
			return nil, httpx.Err(500, "internal_error", "Could not load outbox.")
		}
		if sent.Valid {
			n := sent.Int64
			v.SentAt = &n
		}
		out = append(out, v)
	}
	return out, nil
}

// ---- Attachments ------------------------------------------------------------

type Attachment struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

func (s *Service) attachmentDir() string {
	return filepath.Join(s.DataDir, "attachments")
}

// CreateAttachment stores an uploaded attachment with size limits.
func (s *Service) CreateAttachment(ctx context.Context, filename, contentType string, r io.Reader) (*Attachment, *httpx.APIError) {
	data, err := io.ReadAll(io.LimitReader(r, maxAttachmentBytes+1))
	if err != nil {
		return nil, httpx.Err(400, "upload_failed", "Could not read attachment.")
	}
	if len(data) == 0 {
		return nil, httpx.BadRequest("Attachment is empty.")
	}
	if len(data) > maxAttachmentBytes {
		return nil, httpx.Err(413, "payload_too_large", "Attachment exceeds 8 MB.")
	}
	clean := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	clean = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' || r == '\'' {
			return -1
		}
		return r
	}, strings.TrimSpace(clean))
	if clean == "" || clean == "." || clean == ".." {
		clean = "attachment.bin"
	}
	runes := []rune(clean)
	if len(runes) > 120 {
		clean = string(runes[:120])
	}
	ctype := strings.TrimSpace(strings.Split(contentType, ";")[0])
	if ctype == "" || !strings.Contains(ctype, "/") || len(ctype) > 100 {
		ctype = "application/octet-stream"
	}
	if err := os.MkdirAll(s.attachmentDir(), 0o750); err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not store attachment.")
	}
	id := "att_" + randomHex(12)
	path := filepath.Join(s.attachmentDir(), id)
	if err := os.WriteFile(path, data, 0o640); err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not store attachment.")
	}
	now := s.Now().Unix()
	if _, err := s.Store.W.ExecContext(ctx, `INSERT INTO email_attachments (id, filename, content_type, size, stored_path, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, clean, ctype, len(data), path, now); err != nil {
		_ = os.Remove(path)
		return nil, httpx.Err(500, "internal_error", "Could not store attachment.")
	}
	return &Attachment{ID: id, Filename: clean, ContentType: ctype, Size: int64(len(data))}, nil
}

func (s *Service) readAttachment(ctx context.Context, id string) (*attachmentData, error) {
	var filename, ctype, path string
	if err := s.Store.R.QueryRowContext(ctx, `SELECT filename, content_type, stored_path FROM email_attachments WHERE id = ?`, id).Scan(&filename, &ctype, &path); err != nil {
		return nil, err
	}
	// Only read files inside our own attachment directory.
	cleanDir := filepath.Clean(s.attachmentDir()) + string(os.PathSeparator)
	if !strings.HasPrefix(filepath.Clean(path), cleanDir) {
		return nil, errors.New("invalid attachment path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) > maxAttachmentBytes+1024 {
		return nil, errors.New("attachment too large")
	}
	return &attachmentData{Filename: filename, ContentType: ctype, Data: data}, nil
}

// GetAttachment returns metadata and file path for download.
func (s *Service) GetAttachment(ctx context.Context, id string) (*Attachment, string, error) {
	var a Attachment
	var path string
	err := s.Store.R.QueryRowContext(ctx, `SELECT id, filename, content_type, size, stored_path FROM email_attachments WHERE id = ?`, id).
		Scan(&a.ID, &a.Filename, &a.ContentType, &a.Size, &path)
	if err != nil {
		return nil, "", err
	}
	return &a, path, nil
}

// ---- Bounce polling ---------------------------------------------------------

// PollBounces reads delivery status notifications from the notifications
// mailbox (when JMAP is configured), records suppressions and marks the
// matching jobs failed.
func (s *Service) PollBounces(ctx context.Context) {
	if s.jmap == nil {
		return
	}
	s.mu.Lock()
	if s.bouncePolling {
		s.mu.Unlock()
		return
	}
	s.bouncePolling = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.bouncePolling = false
		s.lastPollAt = s.Now().Unix()
		s.mu.Unlock()
	}()
	reports, err := s.jmap.ListInboxBounces(ctx, 20)
	if err != nil {
		slog.Warn("bounce poll failed", "error", err.Error())
		return
	}
	for _, r := range reports {
		if r.Recipient == "" {
			continue
		}
		reason := "bounce"
		if r.Action == "complaint" || strings.Contains(strings.ToLower(r.Status), "5.7.1") {
			reason = "complaint"
		}
		if err := s.AddSuppression(ctx, r.Recipient, reason, r.Status+" "+r.Diagnostic); err != nil {
			continue
		}
		if r.MessageID != "" {
			_, _ = s.Store.W.ExecContext(ctx, `UPDATE email_jobs SET status = 'failed', last_error = ?, updated_at = ? WHERE message_id = ? AND status <> 'failed'`,
				"bounce "+r.Status, s.Now().Unix(), r.MessageID)
		}
	}
}

// LastBouncePollAt returns the unix timestamp of the last bounce poll.
func (s *Service) LastBouncePollAt() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPollAt
}

var _ = httpx.Err
var _ = mail.Address{}
