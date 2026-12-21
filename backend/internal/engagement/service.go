package engagement

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/identity"
	"github.com/BillWGong/mypage/backend/internal/notify"
	"github.com/BillWGong/mypage/backend/internal/seclog"
)

const (
	MaxCommentRunes    = 2000
	MaxNicknameRunes   = 24
	MaxLinks           = 2
	AdminNickname      = "BillW Gong"
	MinCommentGap      = 30 * time.Second
	DefaultOwnerName   = "BillW Gong"
	DefaultOwnerAvatar = "/v1/avatars/owner"
)

type Service struct {
	Store     *db.Store
	Loc       *time.Location
	Now       func() time.Time
	Turnstile *Turnstile
	Ready     bool
	Sec       *seclog.Logger
	OnChange  func(articleID string)
	Identity  *identity.Service
	Mail      notify.Mailer
	// LegacyInteractions temporarily enables anonymous nickname submissions
	// while email verification / mail delivery is not configured.
	LegacyInteractions bool

	likeMu    sync.Mutex
	likeSeen  map[string][]int64
	likeAlert map[string]int64
}

func New(store *db.Store, loc *time.Location, turnstile *Turnstile, ready bool, sec *seclog.Logger) *Service {
	return &Service{
		Store:     store,
		Loc:       loc,
		Now:       time.Now,
		Turnstile: turnstile,
		Ready:     ready,
		Sec:       sec,
		likeSeen:  make(map[string][]int64),
		likeAlert: make(map[string]int64),
	}
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, adminUser, action, target, detail string) {
	_, _ = tx.ExecContext(ctx, `INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		adminUser, action, target, detail, s.Now().Unix())
}

// Settings are the admin-controlled feature flags and public identity config.
type Settings struct {
	CommentsEnabled   bool   `json:"commentsEnabled"`
	GuestbookEnabled  bool   `json:"guestbookEnabled"`
	RequireModeration bool   `json:"requireModeration"`
	OwnerDisplayName  string `json:"ownerDisplayName"`
	OwnerAvatarURL    string `json:"ownerAvatarUrl"`
	EmailFromName     string `json:"emailFromName"`
	EmailFromAddress  string `json:"emailFromAddress"`
}

func defaultSettings() Settings {
	return Settings{
		CommentsEnabled:   true,
		GuestbookEnabled:  true,
		RequireModeration: true,
		OwnerDisplayName:  DefaultOwnerName,
		OwnerAvatarURL:    DefaultOwnerAvatar,
		EmailFromName:     DefaultOwnerName,
		EmailFromAddress:  "notifications@billw.top",
	}
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	out := defaultSettings()
	rows, err := s.Store.R.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN
		('comments_enabled','guestbook_enabled','comments_require_moderation','owner_display_name','owner_avatar_url','email_from_name','email_from_address')`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return out, err
		}
		switch key {
		case "comments_enabled":
			out.CommentsEnabled = value == "1"
		case "guestbook_enabled":
			out.GuestbookEnabled = value == "1"
		case "comments_require_moderation":
			out.RequireModeration = value != "0"
		case "owner_display_name":
			if strings.TrimSpace(value) != "" {
				out.OwnerDisplayName = value
			}
		case "owner_avatar_url":
			if strings.TrimSpace(value) != "" {
				out.OwnerAvatarURL = value
			}
		case "email_from_name":
			if strings.TrimSpace(value) != "" {
				out.EmailFromName = value
			}
		case "email_from_address":
			if strings.TrimSpace(value) != "" {
				out.EmailFromAddress = value
			}
		}
	}
	return out, rows.Err()
}

func upsertSetting(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// SetSettings is kept for existing callers/tests that only toggle the two
// feature switches.
func (s *Service) SetSettings(ctx context.Context, adminUser string, comments, guestbook *bool) error {
	patch := SettingsPatch{CommentsEnabled: comments, GuestbookEnabled: guestbook}
	_, err := s.UpdateSettings(ctx, adminUser, patch)
	return err
}

type SettingsPatch struct {
	CommentsEnabled   *bool   `json:"commentsEnabled"`
	GuestbookEnabled  *bool   `json:"guestbookEnabled"`
	RequireModeration *bool   `json:"requireModeration"`
	OwnerDisplayName  *string `json:"ownerDisplayName"`
	OwnerAvatarURL    *string `json:"ownerAvatarUrl"`
	EmailFromName     *string `json:"emailFromName"`
	EmailFromAddress  *string `json:"emailFromAddress"`
}

func (s *Service) UpdateSettings(ctx context.Context, adminUser string, p SettingsPatch) (Settings, error) {
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return Settings{}, err
	}
	defer tx.Rollback()
	if p.CommentsEnabled != nil {
		if err := upsertSetting(ctx, tx, "comments_enabled", bit(*p.CommentsEnabled)); err != nil {
			return Settings{}, err
		}
	}
	if p.GuestbookEnabled != nil {
		if err := upsertSetting(ctx, tx, "guestbook_enabled", bit(*p.GuestbookEnabled)); err != nil {
			return Settings{}, err
		}
	}
	if p.RequireModeration != nil {
		if err := upsertSetting(ctx, tx, "comments_require_moderation", bit(*p.RequireModeration)); err != nil {
			return Settings{}, err
		}
	}
	if p.OwnerDisplayName != nil {
		name, ok := identity.NormalizeDisplayName(*p.OwnerDisplayName)
		if !ok {
			return Settings{}, httpx.BadRequest("Owner display name must be between 1 and 24 characters.")
		}
		if err := upsertSetting(ctx, tx, "owner_display_name", name); err != nil {
			return Settings{}, err
		}
	}
	if p.OwnerAvatarURL != nil {
		url := strings.TrimSpace(*p.OwnerAvatarURL)
		if url == "" {
			url = DefaultOwnerAvatar
		}
		if len(url) > 300 || !(strings.HasPrefix(url, "/") || strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://")) {
			return Settings{}, httpx.BadRequest("Owner avatar URL must start with / or https://.")
		}
		if err := upsertSetting(ctx, tx, "owner_avatar_url", url); err != nil {
			return Settings{}, err
		}
	}
	if p.EmailFromName != nil {
		name, ok := identity.NormalizeDisplayName(*p.EmailFromName)
		if !ok {
			return Settings{}, httpx.BadRequest("Sender name must be between 1 and 24 characters.")
		}
		if err := upsertSetting(ctx, tx, "email_from_name", name); err != nil {
			return Settings{}, err
		}
	}
	if p.EmailFromAddress != nil {
		addr, ok := identity.NormalizeEmail(*p.EmailFromAddress)
		if !ok {
			return Settings{}, httpx.BadRequest("Sender address must be a valid email address.")
		}
		if err := upsertSetting(ctx, tx, "email_from_address", addr); err != nil {
			return Settings{}, err
		}
	}
	s.audit(ctx, tx, adminUser, "settings.update", "settings", "updated")
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx)
}

func bit(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// PublicConfig is consumed by the public site to decide whether forms are
// available and which Turnstile site key to use.
type PublicConfig struct {
	CommentsEnabled    bool   `json:"commentsEnabled"`
	GuestbookEnabled   bool   `json:"guestbookEnabled"`
	TurnstileSiteKey   string `json:"turnstileSiteKey"`
	RequireModeration  bool   `json:"requireModeration"`
	VisitorIdentity    bool   `json:"visitorIdentity"`
	LegacyInteractions bool   `json:"legacyInteractions"`
	OwnerDisplayName   string `json:"ownerDisplayName"`
	OwnerAvatarURL     string `json:"ownerAvatarUrl"`
}

func (s *Service) PublicConfig(ctx context.Context) (PublicConfig, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return PublicConfig{}, err
	}
	cfg := PublicConfig{
		RequireModeration:  settings.RequireModeration,
		VisitorIdentity:    !s.LegacyInteractions,
		LegacyInteractions: s.LegacyInteractions,
		OwnerDisplayName:   settings.OwnerDisplayName,
		OwnerAvatarURL:     settings.OwnerAvatarURL,
	}
	if s.Ready {
		cfg.TurnstileSiteKey = s.Turnstile.SiteKey
		cfg.CommentsEnabled = settings.CommentsEnabled
		cfg.GuestbookEnabled = settings.GuestbookEnabled
	}
	return cfg, nil
}

// ---- Article likes ----------------------------------------------------------

func (s *Service) LikeState(ctx context.Context, articleID, visitorKey string) (bool, error) {
	var one int
	err := s.Store.R.QueryRowContext(ctx, `SELECT 1 FROM likes WHERE article_id = ? AND visitor_key = ?`, articleID, visitorKey).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// SetLike applies an explicit target state ("like" or "unlike") atomically and
// idempotently.
func (s *Service) SetLike(ctx context.Context, articleID, visitorKey, action string) (bool, int64, *httpx.APIError) {
	if action != "like" && action != "unlike" {
		return false, 0, httpx.BadRequest("action must be like or unlike.")
	}
	now := s.Now().Unix()
	day := s.Now().In(s.Loc).Format("2006-01-02")
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	defer tx.Rollback()
	var changed int64
	if action == "like" {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO likes (article_id, visitor_key, created_at) VALUES (?, ?, ?)`, articleID, visitorKey, now)
		if err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
		changed, _ = res.RowsAffected()
	} else {
		res, err := tx.ExecContext(ctx, `DELETE FROM likes WHERE article_id = ? AND visitor_key = ?`, articleID, visitorKey)
		if err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
		changed, _ = res.RowsAffected()
	}
	if changed == 1 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO like_events (article_id, visitor_key, action, day, created_at) VALUES (?, ?, ?, ?, ?)`,
			articleID, visitorKey, action, day, now); err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE article_id = ?`, articleID).Scan(&count); err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	if err := tx.Commit(); err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	liked := action == "like"
	if changed == 1 && action == "like" {
		s.detectLikeAnomaly(ctx, articleID, now)
	}
	if s.OnChange != nil {
		s.OnChange(articleID)
	}
	return liked, count, nil
}

// detectLikeAnomaly records a throttled security event when an article receives
// an unusual burst of likes in one minute.
func (s *Service) detectLikeAnomaly(ctx context.Context, articleID string, now int64) {
	s.detectBurst(ctx, "like_anomaly", articleID, now)
}

func (s *Service) detectBurst(ctx context.Context, kind, subject string, now int64) {
	const window = int64(60)
	const threshold = 30
	s.likeMu.Lock()
	cutoff := now - window
	seen := s.likeSeen[subject]
	kept := seen[:0]
	for _, ts := range seen {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	s.likeSeen[subject] = kept
	shouldRecord := len(kept) > threshold && now-s.likeAlert[subject] > 60
	if shouldRecord {
		s.likeAlert[subject] = now
	}
	s.likeMu.Unlock()
	if shouldRecord && s.Sec != nil {
		s.Sec.Record(ctx, kind, subject)
	}
}

// ---- Comments --------------------------------------------------------------

type CommentItem struct {
	ID          int64         `json:"id"`
	ParentID    *int64        `json:"parentId"`
	ReplyToID   *int64        `json:"replyToId"`
	ReplyToName string        `json:"replyToName,omitempty"`
	Nickname    string        `json:"nickname"`
	Role        string        `json:"role"`
	IsAdmin     bool          `json:"isAdmin"`
	Verified    bool          `json:"verified"`
	Owner       bool          `json:"owner"`
	AvatarURL   string        `json:"avatarUrl"`
	Language    string        `json:"language"`
	BodyHTML    string        `json:"bodyHtml"`
	CreatedAt   int64         `json:"createdAt"`
	EditedAt    *int64        `json:"editedAt,omitempty"`
	Pinned      bool          `json:"pinned"`
	LikeCount   int64         `json:"likeCount"`
	LikedByMe   bool          `json:"likedByMe"`
	Replies     []CommentItem `json:"replies,omitempty"`
}

type CommentPage struct {
	Items      []CommentItem `json:"items"`
	NextCursor *int64        `json:"nextCursor"`
	HasMore    bool          `json:"hasMore"`
	Total      int64         `json:"total"`
}

type CreateInput struct {
	Scope          string
	ArticleID      string
	Language       string
	VisitorKey     string
	ClientToken    string
	Nickname       string
	Body           string
	ParentID       *int64
	TurnstileToken string
	RemoteIP       string

	// Visitor identity fields (used when no session is present).
	Email       string
	DisplayName string
	Prefs       identity.Prefs
	Viewer      *identity.Visitor
}

type CreateResult struct {
	ID                   int64  `json:"id"`
	Status               string `json:"status"`
	VerificationRequired bool   `json:"verificationRequired,omitempty"`
	EmailMasked          string `json:"emailMasked,omitempty"`
}

func (s *Service) checkWrites(ctx context.Context, scope string) (Settings, *httpx.APIError) {
	if !s.Ready {
		return Settings{}, httpx.Err(403, "writes_unavailable", "Submissions are temporarily unavailable.")
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return Settings{}, httpx.Err(500, "internal_error", "Could not check settings.")
	}
	if scope == "article" && !settings.CommentsEnabled {
		return settings, httpx.Err(403, "comments_disabled", "Comments are currently closed.")
	}
	if scope == "guestbook" && !settings.GuestbookEnabled {
		return settings, httpx.Err(403, "guestbook_disabled", "The guestbook is currently closed.")
	}
	return settings, nil
}

func (s *Service) writesAllowed(ctx context.Context, scope string) *httpx.APIError {
	_, apiErr := s.checkWrites(ctx, scope)
	return apiErr
}

// LastCommentAt returns the unix timestamp of a visitor's latest comment or
// guestbook message across both scopes.
func (s *Service) LastCommentAt(ctx context.Context, visitorKey string) (int64, error) {
	var ts sql.NullInt64
	err := s.Store.R.QueryRowContext(ctx, `SELECT MAX(created_at) FROM comments WHERE visitor_key = ? AND status <> 'deleted'`, visitorKey).Scan(&ts)
	if err != nil {
		return 0, err
	}
	return ts.Int64, nil
}

func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	local, domain := email[:at], email[at+1:]
	if len(local) <= 1 {
		return "*@" + domain
	}
	return local[:1] + "***@" + domain
}

func previewText(body string) string {
	runes := []rune(body)
	if len(runes) > 280 {
		return string(runes[:280]) + "…"
	}
	return body
}

func threadKeyFor(scope, articleID string, rootID int64) string {
	if scope == "guestbook" {
		return fmt.Sprintf("guestbook:%d", rootID)
	}
	return fmt.Sprintf("article:%s:%d", articleID, rootID)
}

// CreateComment validates and stores a visitor comment or guestbook message.
// When the caller has no verified visitor session, the submission requires
// email verification before it can be published; a one-time verification email
// is queued and the response never reveals whether the email already exists.
func (s *Service) CreateComment(ctx context.Context, in CreateInput) (CreateResult, *httpx.APIError) {
	if in.Scope != "article" && in.Scope != "guestbook" {
		return CreateResult{}, httpx.BadRequest("Unknown comment scope.")
	}
	settings, apiErr := s.checkWrites(ctx, in.Scope)
	if apiErr != nil {
		return CreateResult{}, apiErr
	}
	if !httpx.ValidUUID(in.ClientToken) {
		return CreateResult{}, httpx.BadRequest("clientToken must be a UUID.")
	}
	if in.Scope == "article" {
		if !httpx.ValidArticleID(in.ArticleID) {
			return CreateResult{}, httpx.BadRequest("Invalid articleId.")
		}
	} else if in.ArticleID != "" || in.ParentID != nil {
		return CreateResult{}, httpx.BadRequest("Guestbook messages cannot be replies.")
	}
	if in.Language != "en" && in.Language != "zh" {
		return CreateResult{}, httpx.BadRequest("language must be en or zh.")
	}
	body, ok := httpx.NormalizeBody(in.Body, MaxCommentRunes)
	if !ok {
		return CreateResult{}, httpx.BadRequest("Message must be between 1 and 2000 characters.")
	}
	if CountLinks(body) > MaxLinks {
		return CreateResult{}, httpx.BadRequest("Too many links.")
	}
	if s.Turnstile == nil || !s.Turnstile.Verify(ctx, in.TurnstileToken, in.RemoteIP) {
		if s.Sec != nil {
			s.Sec.Record(ctx, "turnstile_failed", in.Scope)
		}
		return CreateResult{}, httpx.Err(400, "verification_failed", "Verification failed. Please try again.")
	}

	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	defer tx.Rollback()

	var existingID int64
	var existingStatus string
	var existingVisitor sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id, status, visitor_id FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&existingID, &existingStatus, &existingVisitor)
	if err == nil {
		res := CreateResult{ID: existingID, Status: existingStatus}
		if in.Viewer == nil && existingVisitor.Valid {
			var emailVerified sql.NullInt64
			_ = tx.QueryRowContext(ctx, `SELECT email_verified_at FROM visitor_accounts WHERE id = ?`, existingVisitor.String).Scan(&emailVerified)
			if !emailVerified.Valid {
				res.VerificationRequired = true
			}
		}
		return res, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}

	// Minimum gap between submissions from the same browser identifier
	// (retries with the same clientToken were already answered above).
	var lastAt sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(created_at) FROM comments WHERE visitor_key = ? AND status <> 'deleted'`, in.VisitorKey).Scan(&lastAt); err != nil {
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	if lastAt.Valid && now-lastAt.Int64 < int64(MinCommentGap.Seconds()) {
		return CreateResult{}, httpx.Err(429, "rate_limited", "You are posting too quickly. Please wait a moment.")
	}

	var rootID, replyToID sql.NullInt64
	if in.ParentID != nil {
		var targetScope, targetStatus string
		var targetArticle sql.NullString
		var targetParent sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT scope, status, article_id, parent_id FROM comments WHERE id = ?`, *in.ParentID).
			Scan(&targetScope, &targetStatus, &targetArticle, &targetParent)
		if errors.Is(err, sql.ErrNoRows) {
			return CreateResult{}, httpx.Err(404, "not_found", "The comment being replied to no longer exists.")
		}
		if err != nil {
			return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
		}
		if targetScope != "article" || targetArticle.String != in.ArticleID || targetStatus != "published" {
			return CreateResult{}, httpx.Err(404, "not_found", "The comment being replied to no longer exists.")
		}
		if targetParent.Valid {
			rootID = targetParent
		} else {
			rootID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
		}
		replyToID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
	}

	// Duplicate content from the same browser within 10 minutes is rejected.
	var dup int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM comments
		WHERE visitor_key = ? AND scope = ? AND COALESCE(article_id, '') = ? AND body = ? AND status <> 'deleted' AND created_at >= ?
		LIMIT 1`, in.VisitorKey, in.Scope, in.ArticleID, body, now-600).Scan(&dup)
	if err == nil {
		return CreateResult{}, httpx.Err(409, "duplicate_content", "You already submitted this message.")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}

	// Resolve identity.
	var visitor *identity.Visitor
	var prefix identity.Prefs
	verificationRequired := false
	emailMasked := ""
	var email, displayName string
	if in.Viewer != nil {
		if in.Viewer.DisabledAt != 0 {
			return CreateResult{}, httpx.Err(403, "visitor_disabled", "This visitor account has been disabled.")
		}
		if in.Viewer.EmailVerifiedAt == 0 {
			return CreateResult{}, httpx.Err(403, "verification_required", "Please verify your email address first.")
		}
		visitor = in.Viewer
		displayName = visitor.DisplayName
	} else if s.LegacyInteractions {
		var okName bool
		displayName, okName = identity.NormalizeDisplayName(in.Nickname)
		if !okName {
			return CreateResult{}, httpx.Err(400, "nickname_required", "A nickname of 1–24 characters is required.")
		}
	} else {
		var okEmail, okName bool
		email, okEmail = identity.NormalizeEmail(in.Email)
		if !okEmail {
			return CreateResult{}, httpx.Err(400, "email_required", "A valid email address is required to post.")
		}
		displayName, okName = identity.NormalizeDisplayName(in.DisplayName)
		if !okName {
			displayName, okName = identity.NormalizeDisplayName(in.Nickname)
		}
		if !okName {
			return CreateResult{}, httpx.Err(400, "display_name_required", "A display name of 1–24 characters is required.")
		}
		prefix = in.Prefs
		verificationRequired = true
		emailMasked = maskEmail(email)
		if s.Identity == nil {
			return CreateResult{}, httpx.Err(503, "identity_unavailable", "Visitor identity is temporarily unavailable.")
		}
		v, _, err := identity.EnsureAccountTx(ctx, tx, email, displayName, in.Language, prefix, now)
		if err != nil {
			return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
		}
		visitor = v
		if v.EmailVerifiedAt == 0 {
			displayName = v.DisplayName
		}
	}

	status := "pending"
	if in.Viewer != nil && !settings.RequireModeration {
		status = "published"
	}
	var articleArg sql.NullString
	if in.Scope == "article" {
		articleArg = sql.NullString{String: in.ArticleID, Valid: true}
	}
	html := RenderMarkdown(body)
	visitorArg := sql.NullString{}
	authorRole := "legacy"
	if visitor != nil {
		visitorArg = sql.NullString{String: visitor.ID, Valid: true}
		authorRole = "visitor"
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, parent_id, reply_to_id, visitor_key, nickname, body, body_html, client_token, status, is_admin, visitor_id, author_role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		in.Scope, articleArg, in.Language, rootID, replyToID, in.VisitorKey, displayName, body, html, in.ClientToken, status, visitorArg, authorRole, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			var id int64
			var st string
			if e := tx.QueryRowContext(ctx, `SELECT id, status FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&id, &st); e == nil {
				return CreateResult{ID: id, Status: st}, nil
			}
		}
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	id, _ := res.LastInsertId()

	if verificationRequired {
		_, _, err = s.Identity.RequestVerification(ctx, tx, email, displayName, in.Language, prefix, &notify.PendingComment{
			ID: id, Scope: in.Scope, ArticleID: in.ArticleID, BodyPreview: previewText(body),
		})
		if err != nil {
			return CreateResult{}, httpx.Err(500, "internal_error", "Could not send verification email.")
		}
	} else if s.Mail != nil && visitor != nil && visitor.EmailVerifiedAt != 0 {
		rootForThread := id
		if rootID.Valid {
			rootForThread = rootID.Int64
		}
		_ = s.Mail.QueueSubmissionReceived(ctx, tx, visitor.ID, notify.CommentMail{
			CommentID: id, ParentID: idOrZero(rootID), Scope: in.Scope, ArticleID: in.ArticleID, Language: in.Language,
			ThreadKey: threadKeyFor(in.Scope, in.ArticleID, rootForThread), BodyPreview: previewText(body), AuthorName: displayName,
		})
	}
	if err := tx.Commit(); err != nil {
		return CreateResult{}, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	if status == "published" && in.Scope == "article" && s.OnChange != nil {
		s.OnChange(in.ArticleID)
	}
	return CreateResult{ID: id, Status: status, VerificationRequired: verificationRequired, EmailMasked: emailMasked}, nil
}

func idOrZero(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}

// SendSubmissionReceipt queues the transactional confirmation for a comment
// that was submitted before email verification completed.
func (s *Service) SendSubmissionReceipt(ctx context.Context, visitorID string, commentID int64) {
	if s.Mail == nil || visitorID == "" || commentID == 0 {
		return
	}
	var scope, lang string
	var article sql.NullString
	var parent sql.NullInt64
	var body string
	err := s.Store.R.QueryRowContext(ctx, `SELECT scope, COALESCE(article_id,''), language, parent_id, body FROM comments WHERE id = ? AND visitor_id = ?`, commentID, visitorID).
		Scan(&scope, &article, &lang, &parent, &body)
	if err != nil {
		return
	}
	rootForThread := commentID
	if parent.Valid {
		rootForThread = parent.Int64
	}
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if err := s.Mail.QueueSubmissionReceived(ctx, tx, visitorID, notify.CommentMail{
		CommentID: commentID, ParentID: idOrZero(parent), Scope: scope, ArticleID: article.String, Language: lang,
		ThreadKey: threadKeyFor(scope, article.String, rootForThread), BodyPreview: previewText(body),
	}); err != nil {
		return
	}
	_ = tx.Commit()
}

// ---- Public listing ---------------------------------------------------------

type commentRow struct {
	ID          int64
	ParentID    sql.NullInt64
	ReplyToID   sql.NullInt64
	Nickname    string
	Language    string
	BodyHTML    string
	CreatedAt   int64
	IsAdmin     int
	Role        string
	EditedAt    int64
	PinnedAt    int64
	VisitorID   string
	VisitorName string
	Verified    int
	LikeCount   int64
	LikedByMe   int
}

const commentSelect = `
	SELECT c.id, c.parent_id, c.reply_to_id, COALESCE(c.nickname, ''), c.language, c.body_html, c.created_at,
	       c.is_admin, c.author_role, COALESCE(c.edited_at, 0), COALESCE(c.pinned_at, 0),
	       COALESCE(c.visitor_id, ''), COALESCE(v.display_name, ''),
	       CASE WHEN v.verified_at IS NOT NULL AND v.disabled_at IS NULL THEN 1 ELSE 0 END,
	       (SELECT COUNT(*) FROM comment_likes cl WHERE cl.comment_id = c.id),
	       EXISTS(SELECT 1 FROM comment_likes cl WHERE cl.comment_id = c.id AND cl.visitor_id = ?)
	FROM comments c LEFT JOIN visitor_accounts v ON v.id = c.visitor_id`

func scanCommentRows(rows *sql.Rows) ([]commentRow, error) {
	var out []commentRow
	for rows.Next() {
		var r commentRow
		if err := rows.Scan(&r.ID, &r.ParentID, &r.ReplyToID, &r.Nickname, &r.Language, &r.BodyHTML, &r.CreatedAt,
			&r.IsAdmin, &r.Role, &r.EditedAt, &r.PinnedAt, &r.VisitorID, &r.VisitorName, &r.Verified, &r.LikeCount, &r.LikedByMe); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) toCommentItem(r commentRow, settings Settings) CommentItem {
	item := CommentItem{
		ID:        r.ID,
		ParentID:  nullInt64Ptr(r.ParentID),
		ReplyToID: nullInt64Ptr(r.ReplyToID),
		Language:  r.Language,
		BodyHTML:  r.BodyHTML,
		CreatedAt: r.CreatedAt,
		Pinned:    r.PinnedAt != 0,
		LikeCount: r.LikeCount,
		LikedByMe: r.LikedByMe == 1,
		Role:      r.Role,
	}
	if r.EditedAt != 0 {
		v := r.EditedAt
		item.EditedAt = &v
	}
	switch r.Role {
	case identity.RoleOwner:
		item.Nickname = settings.OwnerDisplayName
		item.Owner = true
		item.IsAdmin = true
		item.Verified = true
		item.AvatarURL = settings.OwnerAvatarURL
	default:
		if r.VisitorName != "" {
			item.Nickname = r.VisitorName
		} else {
			item.Nickname = r.Nickname
		}
		item.IsAdmin = r.IsAdmin == 1
		item.Verified = r.VisitorID != "" && r.Verified == 1 && r.Role == identity.RoleVisitor
		if r.VisitorID != "" && r.Role == identity.RoleVisitor {
			item.AvatarURL = identity.PublicAvatarPath(r.VisitorID)
		} else {
			item.AvatarURL = "/v1/avatars/default"
		}
	}
	return item
}

func (s *Service) ListArticleComments(ctx context.Context, articleID string, cursor int64, limit int, viewerID string) (CommentPage, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return CommentPage{}, err
	}
	page := CommentPage{Items: []CommentItem{}}
	if err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM comments WHERE scope = 'article' AND article_id = ? AND status = 'published'`, articleID).Scan(&page.Total); err != nil {
		return page, err
	}
	query := commentSelect + ` WHERE c.scope = 'article' AND c.article_id = ? AND c.status = 'published' AND c.parent_id IS NULL`
	args := []any{viewerID, articleID}
	if cursor > 0 {
		query += ` AND c.id < ? AND c.pinned_at IS NULL`
		args = append(args, cursor)
	}
	query += ` ORDER BY (c.pinned_at IS NOT NULL) DESC, c.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	rootRows, err := scanCommentRows(rows)
	rows.Close()
	if err != nil {
		return page, err
	}
	if len(rootRows) > limit {
		rootRows = rootRows[:limit]
		page.HasMore = true
		next := rootRows[len(rootRows)-1].ID
		page.NextCursor = &next
	}
	if len(rootRows) == 0 {
		return page, nil
	}
	ids := make([]any, 0, len(rootRows))
	byID := make(map[int64]string, len(rootRows))
	roots := make([]CommentItem, 0, len(rootRows))
	for _, r := range rootRows {
		item := s.toCommentItem(r, settings)
		ids = append(ids, item.ID)
		byID[item.ID] = item.Nickname
		roots = append(roots, item)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	replyArgs := append([]any{viewerID}, ids...)
	replyRows, err := s.Store.R.QueryContext(ctx, commentSelect+`
		WHERE c.status = 'published' AND c.parent_id IN (`+placeholders+`) ORDER BY c.id ASC`, replyArgs...)
	if err != nil {
		return page, err
	}
	replyScanned, err := scanCommentRows(replyRows)
	replyRows.Close()
	if err != nil {
		return page, err
	}
	replyMap := make(map[int64][]CommentItem)
	for _, r := range replyScanned {
		item := s.toCommentItem(r, settings)
		byID[item.ID] = item.Nickname
		parentKey := int64(0)
		if r.ParentID.Valid {
			parentKey = r.ParentID.Int64
		}
		replyMap[parentKey] = append(replyMap[parentKey], item)
	}
	for i := range roots {
		replies := replyMap[roots[i].ID]
		for j := range replies {
			if replies[j].ReplyToID != nil {
				replies[j].ReplyToName = byID[*replies[j].ReplyToID]
			}
		}
		roots[i].Replies = replies
	}
	page.Items = roots
	return page, nil
}

func (s *Service) ListGuestbook(ctx context.Context, cursor int64, limit int, viewerID string) (CommentPage, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return CommentPage{}, err
	}
	page := CommentPage{Items: []CommentItem{}}
	if err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM comments WHERE scope = 'guestbook' AND status = 'published' AND parent_id IS NULL`).Scan(&page.Total); err != nil {
		return page, err
	}
	query := commentSelect + ` WHERE c.scope = 'guestbook' AND c.status = 'published' AND c.parent_id IS NULL`
	args := []any{viewerID}
	if cursor > 0 {
		query += ` AND c.id < ? AND c.pinned_at IS NULL`
		args = append(args, cursor)
	}
	query += ` ORDER BY (c.pinned_at IS NOT NULL) DESC, c.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	rootRows, err := scanCommentRows(rows)
	rows.Close()
	if err != nil {
		return page, err
	}
	if len(rootRows) > limit {
		rootRows = rootRows[:limit]
		page.HasMore = true
		next := rootRows[len(rootRows)-1].ID
		page.NextCursor = &next
	}
	if len(rootRows) == 0 {
		return page, nil
	}
	ids := make([]any, 0, len(rootRows))
	roots := make([]CommentItem, 0, len(rootRows))
	for _, r := range rootRows {
		item := s.toCommentItem(r, settings)
		ids = append(ids, item.ID)
		roots = append(roots, item)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	replyArgs := append([]any{viewerID}, ids...)
	replyRows, err := s.Store.R.QueryContext(ctx, commentSelect+`
		WHERE c.status = 'published' AND c.parent_id IN (`+placeholders+`) ORDER BY c.id ASC`, replyArgs...)
	if err != nil {
		return page, err
	}
	replyScanned, err := scanCommentRows(replyRows)
	replyRows.Close()
	if err != nil {
		return page, err
	}
	replyMap := make(map[int64][]CommentItem)
	for _, r := range replyScanned {
		item := s.toCommentItem(r, settings)
		parentKey := int64(0)
		if r.ParentID.Valid {
			parentKey = r.ParentID.Int64
		}
		replyMap[parentKey] = append(replyMap[parentKey], item)
	}
	for i := range roots {
		roots[i].Replies = replyMap[roots[i].ID]
	}
	page.Items = roots
	return page, nil
}

// ---- Owner (site owner) posting --------------------------------------------

type OwnerInput struct {
	Scope       string
	ArticleID   string
	Language    string
	Body        string
	ParentID    *int64
	ClientToken string
	AdminUser   string
}

// CreateOwnerComment publishes an owner comment/message/reply immediately. It
// does not require Turnstile or moderation, but is only reachable through
// authenticated admin or owner-mode sessions.
func (s *Service) CreateOwnerComment(ctx context.Context, in OwnerInput) (int64, *httpx.APIError) {
	if in.Scope != "article" && in.Scope != "guestbook" {
		return 0, httpx.BadRequest("Unknown comment scope.")
	}
	if !httpx.ValidUUID(in.ClientToken) {
		return 0, httpx.BadRequest("clientToken must be a UUID.")
	}
	if in.Scope == "article" {
		if !httpx.ValidArticleID(in.ArticleID) {
			return 0, httpx.BadRequest("Invalid articleId.")
		}
	} else if in.ArticleID != "" {
		return 0, httpx.BadRequest("Invalid guestbook target.")
	}
	if in.Language != "en" && in.Language != "zh" {
		return 0, httpx.BadRequest("language must be en or zh.")
	}
	body, ok := httpx.NormalizeBody(in.Body, MaxCommentRunes)
	if !ok {
		return 0, httpx.BadRequest("Message must be between 1 and 2000 characters.")
	}
	if CountLinks(body) > MaxLinks {
		return 0, httpx.BadRequest("Too many links.")
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not check settings.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	defer tx.Rollback()
	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&existingID)
	if err == nil {
		return existingID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	var rootID, replyToID sql.NullInt64
	var targetVisitorID string
	var targetStatus string
	if in.ParentID != nil {
		var targetScope string
		var targetArticle sql.NullString
		var targetParent sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT scope, status, article_id, parent_id, COALESCE(visitor_id, '') FROM comments WHERE id = ?`, *in.ParentID).
			Scan(&targetScope, &targetStatus, &targetArticle, &targetParent, &targetVisitorID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (targetScope != in.Scope || targetArticle.String != in.ArticleID || targetStatus != "published")) {
			return 0, httpx.Err(404, "not_found", "The comment being replied to no longer exists.")
		}
		if err != nil {
			return 0, httpx.Err(500, "internal_error", "Could not save comment.")
		}
		if targetParent.Valid {
			rootID = targetParent
		} else {
			rootID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
		}
		replyToID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
	} else if in.Scope == "guestbook" {
		// no parent
	}
	var articleArg sql.NullString
	if in.Scope == "article" {
		articleArg = sql.NullString{String: in.ArticleID, Valid: true}
	}
	html := RenderMarkdown(body)
	res, err := tx.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, parent_id, reply_to_id, visitor_key, nickname, body, body_html, client_token, status, is_admin, author_role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'owner', ?, ?, ?, ?, 'published', 1, 'owner', ?, ?)`,
		in.Scope, articleArg, in.Language, rootID, replyToID, settings.OwnerDisplayName, body, html, in.ClientToken, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			var id int64
			if e := tx.QueryRowContext(ctx, `SELECT id FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&id); e == nil {
				return id, nil
			}
		}
		return 0, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	id, _ := res.LastInsertId()
	if in.ParentID != nil && targetVisitorID != "" && s.Mail != nil {
		rootForThread := id
		if rootID.Valid {
			rootForThread = rootID.Int64
		}
		_ = s.Mail.QueueReply(ctx, tx, targetVisitorID, notify.CommentMail{
			CommentID: id, ParentID: *in.ParentID, Scope: in.Scope, ArticleID: in.ArticleID, Language: in.Language,
			ThreadKey: threadKeyFor(in.Scope, in.ArticleID, rootForThread), BodyPreview: previewText(body), AuthorName: settings.OwnerDisplayName,
		}, true)
	}
	if err := tx.Commit(); err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save comment.")
	}
	if in.Scope == "article" && s.OnChange != nil {
		s.OnChange(in.ArticleID)
	}
	return id, nil
}

// EditComment updates the body of an owner-authored comment.
func (s *Service) EditComment(ctx context.Context, id int64, body, adminUser string) *httpx.APIError {
	text, ok := httpx.NormalizeBody(body, MaxCommentRunes)
	if !ok {
		return httpx.BadRequest("Reply must be between 1 and 2000 characters.")
	}
	if CountLinks(text) > MaxLinks {
		return httpx.BadRequest("Too many links.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	defer tx.Rollback()
	var role, status string
	var article sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT author_role, status, article_id FROM comments WHERE id = ?`, id).Scan(&role, &status, &article)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	if role != identity.RoleOwner {
		return httpx.Err(403, "not_owner_comment", "Only site owner comments can be edited.")
	}
	if status == "deleted" {
		return httpx.Err(409, "deleted", "Deleted comments cannot be edited.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE comments SET body = ?, body_html = ?, edited_at = ?, updated_at = ? WHERE id = ?`,
		text, RenderMarkdown(text), now, now, id); err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	s.audit(ctx, tx, adminUser, "comment.edit", fmt.Sprintf("comment:%d", id), "")
	if err := tx.Commit(); err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return nil
}

// DeleteOwnerComment removes an owner-authored comment (soft delete).
func (s *Service) DeleteOwnerComment(ctx context.Context, id int64, adminUser string) *httpx.APIError {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not delete comment.")
	}
	defer tx.Rollback()
	var role, status string
	var article sql.NullString
	var parent sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT author_role, status, article_id, parent_id FROM comments WHERE id = ?`, id).Scan(&role, &status, &article, &parent)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not delete comment.")
	}
	if role != identity.RoleOwner {
		return httpx.Err(403, "not_owner_comment", "Only site owner comments can be deleted here.")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
		return httpx.Err(500, "internal_error", "Could not delete comment.")
	}
	if !parent.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ? WHERE parent_id = ? AND status <> 'deleted'`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not delete comment.")
		}
	}
	s.audit(ctx, tx, adminUser, "comment.owner_delete", fmt.Sprintf("comment:%d", id), "")
	if err := tx.Commit(); err != nil {
		return httpx.Err(500, "internal_error", "Could not delete comment.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return nil
}

// SetPinned pins or unpins a top-level published comment. Each comment section
// (article or guestbook) keeps at most one pinned item; pinning a new item
// replaces the previous pin atomically.
func (s *Service) SetPinned(ctx context.Context, id int64, pinned bool, adminUser string) *httpx.APIError {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update pin.")
	}
	defer tx.Rollback()
	var scope, status string
	var article sql.NullString
	var parent sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, article_id, parent_id FROM comments WHERE id = ?`, id).Scan(&scope, &status, &article, &parent)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update pin.")
	}
	if pinned {
		if status != "published" {
			return httpx.Err(409, "not_published", "Only published content can be pinned.")
		}
		if parent.Valid {
			return httpx.Err(400, "not_top_level", "Only top-level comments or messages can be pinned.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET pinned_at = NULL WHERE scope = ? AND IFNULL(article_id, '') = ? AND pinned_at IS NOT NULL AND id <> ?`,
			scope, article.String, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update pin.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET pinned_at = ?, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update pin.")
		}
		s.audit(ctx, tx, adminUser, "comment.pin", fmt.Sprintf("comment:%d", id), "")
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET pinned_at = NULL, updated_at = ? WHERE id = ?`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update pin.")
		}
		s.audit(ctx, tx, adminUser, "comment.unpin", fmt.Sprintf("comment:%d", id), "")
	}
	if err := tx.Commit(); err != nil {
		return httpx.Err(500, "internal_error", "Could not update pin.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return nil
}

// ---- Comment likes ----------------------------------------------------------

func (s *Service) CommentLikeState(ctx context.Context, commentID int64, visitorID string) (bool, int64, error) {
	var count int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM comment_likes WHERE comment_id = ?`, commentID).Scan(&count); err != nil {
		return false, 0, err
	}
	if visitorID == "" {
		return false, count, nil
	}
	var one int
	err := s.Store.R.QueryRowContext(ctx, `SELECT 1 FROM comment_likes WHERE comment_id = ? AND visitor_id = ?`, commentID, visitorID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, count, nil
	}
	if err != nil {
		return false, 0, err
	}
	return true, count, nil
}

// SetCommentLike applies an explicit idempotent target state for a comment like.
func (s *Service) SetCommentLike(ctx context.Context, commentID int64, visitorID, action string) (bool, int64, *httpx.APIError) {
	if action != "like" && action != "unlike" {
		return false, 0, httpx.BadRequest("action must be like or unlike.")
	}
	if visitorID == "" {
		return false, 0, httpx.Err(401, "login_required", "Verify your email to like comments.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	defer tx.Rollback()
	var scope, status, lang, body, role, authorVisitor, nickname string
	var article sql.NullString
	var parent sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT scope, status, COALESCE(article_id, ''), language, parent_id, body, author_role, COALESCE(visitor_id, ''), COALESCE(nickname, '') FROM comments WHERE id = ?`, commentID).
		Scan(&scope, &status, &article, &lang, &parent, &body, &role, &authorVisitor, &nickname)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && status != "published") {
		return false, 0, httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	if authorVisitor != "" && authorVisitor == visitorID {
		return false, 0, httpx.Err(403, "self_like", "You cannot like your own comment.")
	}
	var changed int64
	if action == "like" {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO comment_likes (comment_id, visitor_id, created_at) VALUES (?, ?, ?)`, commentID, visitorID, now)
		if err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
		changed, _ = res.RowsAffected()
	} else {
		res, err := tx.ExecContext(ctx, `DELETE FROM comment_likes WHERE comment_id = ? AND visitor_id = ?`, commentID, visitorID)
		if err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
		changed, _ = res.RowsAffected()
	}
	if changed == 1 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO comment_like_events (comment_id, visitor_id, action, created_at) VALUES (?, ?, ?, ?)`,
			commentID, visitorID, action, now); err != nil {
			return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
		}
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM comment_likes WHERE comment_id = ?`, commentID).Scan(&count); err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	if changed == 1 && s.Mail != nil && authorVisitor != "" && role == identity.RoleVisitor {
		rootForThread := commentID
		if parent.Valid {
			rootForThread = parent.Int64
		}
		c := notify.CommentMail{
			CommentID: commentID, ParentID: idOrZero(parent), Scope: scope, ArticleID: article.String, Language: lang,
			ThreadKey: threadKeyFor(scope, article.String, rootForThread), BodyPreview: previewText(body),
		}
		if action == "like" {
			var likerName string
			_ = tx.QueryRowContext(ctx, `SELECT display_name FROM visitor_accounts WHERE id = ?`, visitorID).Scan(&likerName)
			c.AuthorName = likerName
			_ = s.Mail.QueueCommentLike(ctx, tx, authorVisitor, visitorID, likerName, c)
		} else {
			_ = s.Mail.CancelCommentLike(ctx, tx, authorVisitor, commentID, visitorID)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, 0, httpx.Err(500, "internal_error", "Could not update like.")
	}
	if changed == 1 && action == "like" {
		s.detectBurst(ctx, "comment_like_anomaly", fmt.Sprintf("comment:%d", commentID), now)
	}
	if scope == "article" && article.String != "" && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return action == "like", count, nil
}

// ---- Reports ---------------------------------------------------------------

func (s *Service) CreateReport(ctx context.Context, visitorKey string, commentID int64, reason string) *httpx.APIError {
	if reason != "spam" && reason != "abuse" && reason != "other" {
		return httpx.BadRequest("reason must be spam, abuse or other.")
	}
	var status string
	err := s.Store.R.QueryRowContext(ctx, `SELECT status FROM comments WHERE id = ?`, commentID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && status != "published") {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not save report.")
	}
	_, err = s.Store.W.ExecContext(ctx,
		`INSERT OR IGNORE INTO reports (comment_id, reporter_key, reason, status, created_at) VALUES (?, ?, ?, 'open', ?)`,
		commentID, visitorKey, reason, s.Now().Unix())
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not save report.")
	}
	return nil
}

// ---- Admin -----------------------------------------------------------------

type AdminFilters struct {
	Scope     string
	Status    string
	ArticleID string
	Query     string
	Cursor    int64
	Limit     int
}

type AdminComment struct {
	ID              int64  `json:"id"`
	Scope           string `json:"scope"`
	ArticleID       string `json:"articleId"`
	ArticleTitle    string `json:"articleTitle"`
	Language        string `json:"language"`
	ParentID        *int64 `json:"parentId"`
	ReplyToID       *int64 `json:"replyToId"`
	Nickname        string `json:"nickname"`
	Body            string `json:"body"`
	BodyHTML        string `json:"bodyHtml"`
	Status          string `json:"status"`
	IsAdmin         bool   `json:"isAdmin"`
	Role            string `json:"role"`
	VisitorID       string `json:"visitorId"`
	VisitorEmail    string `json:"visitorEmail"`
	VisitorVerified bool   `json:"visitorVerified"`
	EmailVerified   bool   `json:"emailVerified"`
	AvatarURL       string `json:"avatarUrl"`
	Pinned          bool   `json:"pinned"`
	EditedAt        *int64 `json:"editedAt"`
	LikeCount       int64  `json:"likeCount"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	ReviewedAt      *int64 `json:"reviewedAt"`
	ReportCount     int64  `json:"reportCount"`
}

type AdminCommentPage struct {
	Items      []AdminComment `json:"items"`
	NextCursor *int64         `json:"nextCursor"`
	HasMore    bool           `json:"hasMore"`
}

func (s *Service) AdminListComments(ctx context.Context, f AdminFilters) (AdminCommentPage, *httpx.APIError) {
	page := AdminCommentPage{Items: []AdminComment{}}
	limit := f.Limit
	if limit < 1 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	where := []string{"1=1"}
	args := []any{}
	if f.Scope == "article" || f.Scope == "guestbook" {
		where = append(where, "c.scope = ?")
		args = append(args, f.Scope)
	}
	if f.Status == "pending" || f.Status == "published" || f.Status == "rejected" || f.Status == "deleted" {
		where = append(where, "c.status = ?")
		args = append(args, f.Status)
	}
	if f.ArticleID != "" {
		if !httpx.ValidArticleID(f.ArticleID) {
			return page, httpx.BadRequest("Invalid articleId.")
		}
		where = append(where, "c.article_id = ?")
		args = append(args, f.ArticleID)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		if len(q) > 100 {
			return page, httpx.BadRequest("Query is too long.")
		}
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		where = append(where, `(c.body LIKE ? ESCAPE '\' OR COALESCE(c.nickname, '') LIKE ? ESCAPE '\' OR COALESCE(v.email, '') LIKE ? ESCAPE '\' OR COALESCE(v.display_name, '') LIKE ? ESCAPE '\')`)
		like := "%" + escaped + "%"
		args = append(args, like, like, like, like)
	}
	if f.Cursor > 0 {
		where = append(where, "c.id < ?")
		args = append(args, f.Cursor)
	}
	query := `
		SELECT c.id, c.scope, COALESCE(c.article_id, ''), c.language, c.parent_id, c.reply_to_id,
		       COALESCE(c.nickname, ''), c.body, c.body_html, c.status, c.is_admin, c.created_at, c.updated_at, c.reviewed_at,
		       (SELECT COUNT(*) FROM reports r WHERE r.comment_id = c.id AND r.status = 'open'),
		       COALESCE(
		         (SELECT e.title FROM article_editions e WHERE e.article_id = c.article_id AND e.language = 'en'),
		         (SELECT e.title FROM article_editions e WHERE e.article_id = c.article_id LIMIT 1),
		         ''),
		       c.author_role, COALESCE(c.visitor_id, ''), COALESCE(v.email, ''), COALESCE(v.display_name, ''),
		       CASE WHEN v.email_verified_at IS NOT NULL THEN 1 ELSE 0 END,
		       CASE WHEN v.verified_at IS NOT NULL AND v.disabled_at IS NULL THEN 1 ELSE 0 END,
		       COALESCE(c.pinned_at, 0), COALESCE(c.edited_at, 0),
		       (SELECT COUNT(*) FROM comment_likes cl WHERE cl.comment_id = c.id)
		FROM comments c LEFT JOIN visitor_accounts v ON v.id = c.visitor_id
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY c.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, httpx.Err(500, "internal_error", "Could not load comments.")
	}
	defer rows.Close()
	settings, _ := s.Settings(ctx)
	for rows.Next() {
		var item AdminComment
		var parent, replyTo, reviewed sql.NullInt64
		var isAdmin, emailVerified, verified, pinned, editedAt int
		if err := rows.Scan(&item.ID, &item.Scope, &item.ArticleID, &item.Language, &parent, &replyTo,
			&item.Nickname, &item.Body, &item.BodyHTML, &item.Status, &isAdmin, &item.CreatedAt, &item.UpdatedAt, &reviewed,
			&item.ReportCount, &item.ArticleTitle,
			&item.Role, &item.VisitorID, &item.VisitorEmail, new(string),
			&emailVerified, &verified, &pinned, &editedAt, &item.LikeCount); err != nil {
			return page, httpx.Err(500, "internal_error", "Could not load comments.")
		}
		item.ParentID = nullInt64Ptr(parent)
		item.ReplyToID = nullInt64Ptr(replyTo)
		item.ReviewedAt = nullInt64Ptr(reviewed)
		item.IsAdmin = isAdmin == 1 || item.Role == identity.RoleOwner
		item.EmailVerified = emailVerified == 1
		item.VisitorVerified = verified == 1
		item.Pinned = pinned != 0
		if editedAt != 0 {
			v := int64(editedAt)
			item.EditedAt = &v
		}
		switch {
		case item.Role == identity.RoleOwner:
			item.Nickname = settings.OwnerDisplayName
			item.AvatarURL = settings.OwnerAvatarURL
		case item.VisitorID != "":
			item.AvatarURL = identity.PublicAvatarPath(item.VisitorID)
		default:
			item.AvatarURL = "/v1/avatars/default"
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return page, httpx.Err(500, "internal_error", "Could not load comments.")
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.HasMore = true
		next := page.Items[len(page.Items)-1].ID
		page.NextCursor = &next
	}
	return page, nil
}

// ModerateComment applies approve/reject/delete transitions and writes an audit entry.
func (s *Service) ModerateComment(ctx context.Context, id int64, action, adminUser string) *httpx.APIError {
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	defer tx.Rollback()
	var scope, status, language, body, role, visitorID string
	var parent sql.NullInt64
	var article sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT scope, status, parent_id, article_id, language, body, author_role, COALESCE(visitor_id, '') FROM comments WHERE id = ?`, id).
		Scan(&scope, &status, &parent, &article, &language, &body, &role, &visitorID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	now := s.Now().Unix()
	approved := false
	switch action {
	case "approve":
		if parent.Valid {
			var parentStatus string
			if err := tx.QueryRowContext(ctx, `SELECT status FROM comments WHERE id = ?`, parent.Int64).Scan(&parentStatus); err != nil || parentStatus != "published" {
				return httpx.Err(409, "parent_not_published", "Approve the parent comment first.")
			}
		}
		if visitorID != "" {
			var emailVerified, disabled sql.NullInt64
			err := tx.QueryRowContext(ctx, `SELECT email_verified_at, disabled_at FROM visitor_accounts WHERE id = ?`, visitorID).Scan(&emailVerified, &disabled)
			if err != nil || !emailVerified.Valid {
				return httpx.Err(409, "email_unverified", "The author has not verified their email address yet.")
			}
			if disabled.Valid {
				return httpx.Err(409, "visitor_disabled", "The author's account is disabled.")
			}
		}
		if status != "published" {
			approved = true
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'published', updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	case "reject":
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'rejected', pinned_at = NULL, updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	case "delete":
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ? WHERE parent_id = ? AND status <> 'deleted'`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET status = 'resolved', resolved_at = ? WHERE comment_id = ? AND status = 'open'`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	default:
		return httpx.BadRequest("Unknown moderation action.")
	}
	if approved && visitorID != "" && role == identity.RoleVisitor && s.Mail != nil {
		rootForThread := id
		if parent.Valid {
			rootForThread = parent.Int64
		}
		_ = s.Mail.QueueModerationApproved(ctx, tx, visitorID, notify.CommentMail{
			CommentID: id, ParentID: idOrZero(parent), Scope: scope, ArticleID: article.String, Language: language,
			ThreadKey: threadKeyFor(scope, article.String, rootForThread), BodyPreview: previewText(body),
		})
	}
	s.audit(ctx, tx, adminUser, "comment."+action, fmt.Sprintf("comment:%d", id), "from="+status+" scope="+scope)
	if err := tx.Commit(); err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return nil
}

func randomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// AdminReply publishes a reply from the site owner (used by the Insights
// moderation panel).
func (s *Service) AdminReply(ctx context.Context, targetID int64, body, adminUser string) (int64, *httpx.APIError) {
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	defer tx.Rollback()
	var scope, language, status, targetVisitor string
	var article sql.NullString
	var parent sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT scope, language, status, article_id, parent_id, COALESCE(visitor_id, '') FROM comments WHERE id = ?`, targetID).
		Scan(&scope, &language, &status, &article, &parent, &targetVisitor)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	if status != "published" {
		return 0, httpx.Err(409, "not_published", "Only published comments can be replied to.")
	}
	settings, settingsErr := s.Settings(ctx)
	if settingsErr != nil {
		return 0, httpx.Err(500, "internal_error", "Could not check settings.")
	}
	var rootID sql.NullInt64
	if parent.Valid {
		rootID = parent
	} else {
		rootID = sql.NullInt64{Int64: targetID, Valid: true}
	}
	now := s.Now().Unix()
	text, ok := httpx.NormalizeBody(body, MaxCommentRunes)
	if !ok {
		return 0, httpx.BadRequest("Reply must be between 1 and 2000 characters.")
	}
	html := RenderMarkdown(text)
	res, err := tx.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, parent_id, reply_to_id, visitor_key, nickname, body, body_html, client_token, status, is_admin, author_role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'owner', ?, ?, ?, ?, 'published', 1, 'owner', ?, ?)`,
		scope, article, language, rootID, targetID, settings.OwnerDisplayName, text, html, randomUUID(), now, now)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	id, _ := res.LastInsertId()
	if targetVisitor != "" && s.Mail != nil {
		rootForThread := rootID.Int64
		_ = s.Mail.QueueReply(ctx, tx, targetVisitor, notify.CommentMail{
			CommentID: id, ParentID: targetID, Scope: scope, ArticleID: article.String, Language: language,
			ThreadKey: threadKeyFor(scope, article.String, rootForThread), BodyPreview: previewText(text), AuthorName: settings.OwnerDisplayName,
		}, true)
	}
	s.audit(ctx, tx, adminUser, "comment.reply", fmt.Sprintf("comment:%d", targetID), fmt.Sprintf("reply:%d", id))
	if err := tx.Commit(); err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return id, nil
}

type AdminReport struct {
	ID            int64  `json:"id"`
	CommentID     int64  `json:"commentId"`
	Reason        string `json:"reason"`
	Status        string `json:"status"`
	CreatedAt     int64  `json:"createdAt"`
	ResolvedAt    *int64 `json:"resolvedAt"`
	Scope         string `json:"scope"`
	ArticleID     string `json:"articleId"`
	ArticleTitle  string `json:"articleTitle"`
	Nickname      string `json:"nickname"`
	Body          string `json:"body"`
	BodyHTML      string `json:"bodyHtml"`
	CommentStatus string `json:"commentStatus"`
}

func (s *Service) AdminListReports(ctx context.Context, status string) ([]AdminReport, *httpx.APIError) {
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" && status != "dismissed" && status != "all" {
		return nil, httpx.BadRequest("Invalid report status.")
	}
	query := `
		SELECT r.id, r.comment_id, r.reason, r.status, r.created_at, r.resolved_at,
		       c.scope, COALESCE(c.article_id, ''), COALESCE(c.nickname, ''), c.body, c.body_html, c.status,
		       COALESCE((SELECT e.title FROM article_editions e WHERE e.article_id = c.article_id AND e.language = 'en'),
		                (SELECT e.title FROM article_editions e WHERE e.article_id = c.article_id LIMIT 1), '')
		FROM reports r JOIN comments c ON c.id = r.comment_id`
	args := []any{}
	if status != "all" {
		query += ` WHERE r.status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY r.id DESC LIMIT 200`
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load reports.")
	}
	defer rows.Close()
	out := []AdminReport{}
	for rows.Next() {
		var r AdminReport
		var resolved sql.NullInt64
		if err := rows.Scan(&r.ID, &r.CommentID, &r.Reason, &r.Status, &r.CreatedAt, &resolved,
			&r.Scope, &r.ArticleID, &r.Nickname, &r.Body, &r.BodyHTML, &r.CommentStatus, &r.ArticleTitle); err != nil {
			return nil, httpx.Err(500, "internal_error", "Could not load reports.")
		}
		r.ResolvedAt = nullInt64Ptr(resolved)
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) AdminResolveReport(ctx context.Context, reportID int64, action, adminUser string) *httpx.APIError {
	if action != "delete" && action != "dismiss" {
		return httpx.BadRequest("action must be delete or dismiss.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update report.")
	}
	defer tx.Rollback()
	var commentID int64
	err = tx.QueryRowContext(ctx, `SELECT comment_id FROM reports WHERE id = ?`, reportID).Scan(&commentID)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Report not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update report.")
	}
	var article sql.NullString
	_ = tx.QueryRowContext(ctx, `SELECT article_id FROM comments WHERE id = ?`, commentID).Scan(&article)
	if action == "delete" {
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, commentID); err != nil {
			return httpx.Err(500, "internal_error", "Could not update report.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', pinned_at = NULL, updated_at = ? WHERE parent_id = ? AND status <> 'deleted'`, now, commentID); err != nil {
			return httpx.Err(500, "internal_error", "Could not update report.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET status = 'resolved', resolved_at = ? WHERE comment_id = ? AND status = 'open'`, now, commentID); err != nil {
			return httpx.Err(500, "internal_error", "Could not update report.")
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET status = 'dismissed', resolved_at = ? WHERE id = ?`, now, reportID); err != nil {
			return httpx.Err(500, "internal_error", "Could not update report.")
		}
	}
	s.audit(ctx, tx, adminUser, "report."+action, fmt.Sprintf("report:%d", reportID), fmt.Sprintf("comment:%d", commentID))
	if err := tx.Commit(); err != nil {
		return httpx.Err(500, "internal_error", "Could not update report.")
	}
	if article.Valid && s.OnChange != nil {
		s.OnChange(article.String)
	}
	return nil
}

// CommentLikesAdmin returns recent comment-like activity for the Engagement
// dashboard.
func (s *Service) CommentLikesAdmin(ctx context.Context, limit int) ([]map[string]any, *httpx.APIError) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	var total int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM comment_likes`).Scan(&total)
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT cl.comment_id, cl.created_at, COALESCE(v.display_name, ''), COALESCE(c.scope, ''), COALESCE(c.article_id, ''),
		       (SELECT COUNT(*) FROM comment_likes x WHERE x.comment_id = cl.comment_id)
		FROM comment_likes cl
		LEFT JOIN visitor_accounts v ON v.id = cl.visitor_id
		LEFT JOIN comments c ON c.id = cl.comment_id
		ORDER BY cl.created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load comment likes.")
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var commentID, created, count int64
		var name, scope, article string
		if err := rows.Scan(&commentID, &created, &name, &scope, &article, &count); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"commentId": commentID, "createdAt": created, "visitorName": name, "scope": scope,
			"articleId": article, "likeCount": count,
		})
	}
	return out, nil
}

// LikeCountsForComments counts comment likes in bulk.
func (s *Service) LikeCountsForComments(ctx context.Context, ids []int64) map[int64]int64 {
	out := map[int64]int64{}
	if len(ids) == 0 {
		return out
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.Store.R.QueryContext(ctx, `SELECT comment_id, COUNT(*) FROM comment_likes WHERE comment_id IN (`+placeholders+`) GROUP BY comment_id`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err == nil {
			out[id] = n
		}
	}
	return out
}

// ---- helpers ----------------------------------------------------------------

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

var _ = utf8.RuneCountInString
