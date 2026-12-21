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

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/seclog"
)

const (
	MaxCommentRunes  = 2000
	MaxNicknameRunes = 24
	MaxLinks         = 2
	AdminNickname    = "BillW"
	MinCommentGap    = 30 * time.Second
)

type Service struct {
	Store     *db.Store
	Loc       *time.Location
	Now       func() time.Time
	Turnstile *Turnstile
	Ready     bool
	Sec       *seclog.Logger
	OnChange  func(articleID string)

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

// Settings are the admin-controlled feature flags.
type Settings struct {
	CommentsEnabled  bool `json:"commentsEnabled"`
	GuestbookEnabled bool `json:"guestbookEnabled"`
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	out := Settings{CommentsEnabled: true, GuestbookEnabled: true}
	rows, err := s.Store.R.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN ('comments_enabled', 'guestbook_enabled')`)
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
		}
	}
	return out, rows.Err()
}

func (s *Service) SetSettings(ctx context.Context, adminUser string, comments, guestbook *bool) error {
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if comments != nil {
		value := "0"
		if *comments {
			value = "1"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('comments_enabled', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, value); err != nil {
			return err
		}
	}
	if guestbook != nil {
		value := "0"
		if *guestbook {
			value = "1"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('guestbook_enabled', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, value); err != nil {
			return err
		}
	}
	detail := fmt.Sprintf("comments=%v guestbook=%v", boolPtr(comments), boolPtr(guestbook))
	s.audit(ctx, tx, adminUser, "settings.update", "settings", detail)
	return tx.Commit()
}

func boolPtr(v *bool) string {
	if v == nil {
		return "unchanged"
	}
	if *v {
		return "on"
	}
	return "off"
}

// PublicConfig is consumed by the public site to decide whether forms are
// available and which Turnstile site key to use.
type PublicConfig struct {
	CommentsEnabled  bool   `json:"commentsEnabled"`
	GuestbookEnabled bool   `json:"guestbookEnabled"`
	TurnstileSiteKey string `json:"turnstileSiteKey"`
}

func (s *Service) PublicConfig(ctx context.Context) (PublicConfig, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return PublicConfig{}, err
	}
	cfg := PublicConfig{}
	if s.Ready {
		cfg.TurnstileSiteKey = s.Turnstile.SiteKey
		cfg.CommentsEnabled = settings.CommentsEnabled
		cfg.GuestbookEnabled = settings.GuestbookEnabled
	}
	return cfg, nil
}

// ---- Likes -----------------------------------------------------------------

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
	const window = int64(60)
	const threshold = 30
	s.likeMu.Lock()
	cutoff := now - window
	seen := s.likeSeen[articleID]
	kept := seen[:0]
	for _, ts := range seen {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	s.likeSeen[articleID] = kept
	shouldRecord := len(kept) > threshold && now-s.likeAlert[articleID] > 60
	if shouldRecord {
		s.likeAlert[articleID] = now
	}
	s.likeMu.Unlock()
	if shouldRecord && s.Sec != nil {
		s.Sec.Record(ctx, "like_anomaly", articleID)
	}
}

// ---- Comments --------------------------------------------------------------

type CommentItem struct {
	ID          int64         `json:"id"`
	ParentID    *int64        `json:"parentId"`
	ReplyToID   *int64        `json:"replyToId"`
	ReplyToName string        `json:"replyToName,omitempty"`
	Nickname    string        `json:"nickname"`
	IsAdmin     bool          `json:"isAdmin"`
	Language    string        `json:"language"`
	BodyHTML    string        `json:"bodyHtml"`
	CreatedAt   int64         `json:"createdAt"`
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
}

func (s *Service) writesAllowed(ctx context.Context, scope string) *httpx.APIError {
	if !s.Ready {
		return httpx.Err(403, "writes_unavailable", "Submissions are temporarily unavailable.")
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not check settings.")
	}
	if scope == "article" && !settings.CommentsEnabled {
		return httpx.Err(403, "comments_disabled", "Comments are currently closed.")
	}
	if scope == "guestbook" && !settings.GuestbookEnabled {
		return httpx.Err(403, "guestbook_disabled", "The guestbook is currently closed.")
	}
	return nil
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

func (s *Service) CreateComment(ctx context.Context, in CreateInput) (int64, string, *httpx.APIError) {
	if in.Scope != "article" && in.Scope != "guestbook" {
		return 0, "", httpx.BadRequest("Unknown comment scope.")
	}
	if apiErr := s.writesAllowed(ctx, in.Scope); apiErr != nil {
		return 0, "", apiErr
	}
	if !httpx.ValidUUID(in.ClientToken) {
		return 0, "", httpx.BadRequest("clientToken must be a UUID.")
	}
	if in.Scope == "article" {
		if !httpx.ValidArticleID(in.ArticleID) {
			return 0, "", httpx.BadRequest("Invalid articleId.")
		}
	} else if in.ArticleID != "" || in.ParentID != nil {
		return 0, "", httpx.BadRequest("Guestbook messages cannot be replies.")
	}
	if in.Language != "en" && in.Language != "zh" {
		return 0, "", httpx.BadRequest("language must be en or zh.")
	}
	nickname, ok := httpx.NormalizeNickname(in.Nickname)
	if !ok {
		return 0, "", httpx.BadRequest("Nickname is too long.")
	}
	body, ok := httpx.NormalizeBody(in.Body, MaxCommentRunes)
	if !ok {
		return 0, "", httpx.BadRequest("Message must be between 1 and 2000 characters.")
	}
	if CountLinks(body) > MaxLinks {
		return 0, "", httpx.BadRequest("Too many links.")
	}
	if s.Turnstile == nil || !s.Turnstile.Verify(ctx, in.TurnstileToken, in.RemoteIP) {
		if s.Sec != nil {
			s.Sec.Record(ctx, "turnstile_failed", in.Scope)
		}
		return 0, "", httpx.Err(400, "verification_failed", "Verification failed. Please try again.")
	}

	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}
	defer tx.Rollback()

	var existingID int64
	var existingStatus string
	err = tx.QueryRowContext(ctx, `SELECT id, status FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&existingID, &existingStatus)
	if err == nil {
		return existingID, existingStatus, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}

	// Minimum gap between submissions from the same visitor (retries with the
	// same clientToken were already answered above).
	var lastAt sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(created_at) FROM comments WHERE visitor_key = ? AND status <> 'deleted'`, in.VisitorKey).Scan(&lastAt); err != nil {
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}
	if lastAt.Valid && now-lastAt.Int64 < int64(MinCommentGap.Seconds()) {
		return 0, "", httpx.Err(429, "rate_limited", "You are posting too quickly. Please wait a moment.")
	}

	var rootID, replyToID sql.NullInt64
	if in.ParentID != nil {
		var targetScope, targetStatus string
		var targetArticle sql.NullString
		var targetParent sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT scope, status, article_id, parent_id FROM comments WHERE id = ?`, *in.ParentID).
			Scan(&targetScope, &targetStatus, &targetArticle, &targetParent)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", httpx.Err(404, "not_found", "The comment being replied to no longer exists.")
		}
		if err != nil {
			return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
		}
		if targetScope != "article" || targetArticle.String != in.ArticleID || targetStatus != "published" {
			return 0, "", httpx.Err(404, "not_found", "The comment being replied to no longer exists.")
		}
		if targetParent.Valid {
			rootID = targetParent
		} else {
			rootID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
		}
		replyToID = sql.NullInt64{Int64: *in.ParentID, Valid: true}
	}

	// Duplicate content from the same visitor within 10 minutes is rejected.
	var dup int
	err = tx.QueryRowContext(ctx, `
		SELECT 1 FROM comments
		WHERE visitor_key = ? AND scope = ? AND COALESCE(article_id, '') = ? AND body = ? AND status <> 'deleted' AND created_at >= ?
		LIMIT 1`, in.VisitorKey, in.Scope, in.ArticleID, body, now-600).Scan(&dup)
	if err == nil {
		return 0, "", httpx.Err(409, "duplicate_content", "You already submitted this message.")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}

	var articleArg sql.NullString
	if in.Scope == "article" {
		articleArg = sql.NullString{String: in.ArticleID, Valid: true}
	}
	var nicknameArg sql.NullString
	if nickname != "" {
		nicknameArg = sql.NullString{String: nickname, Valid: true}
	}
	html := RenderMarkdown(body)
	res, err := tx.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, parent_id, reply_to_id, visitor_key, nickname, body, body_html, client_token, status, is_admin, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', 0, ?, ?)`,
		in.Scope, articleArg, in.Language, rootID, replyToID, in.VisitorKey, nicknameArg, body, html, in.ClientToken, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			var id int64
			var status string
			if e := s.Store.R.QueryRowContext(ctx, `SELECT id, status FROM comments WHERE client_token = ?`, in.ClientToken).Scan(&id, &status); e == nil {
				return id, status, nil
			}
		}
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return 0, "", httpx.Err(500, "internal_error", "Could not save comment.")
	}
	return id, "pending", nil
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

// ListArticleComments returns published top-level comments with their replies.
func (s *Service) ListArticleComments(ctx context.Context, articleID string, cursor int64, limit int) (CommentPage, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	page := CommentPage{Items: []CommentItem{}}
	if err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM comments WHERE scope = 'article' AND article_id = ? AND status = 'published'`, articleID).Scan(&page.Total); err != nil {
		return page, err
	}
	query := `SELECT id, parent_id, reply_to_id, nickname, language, body_html, created_at
		FROM comments WHERE scope = 'article' AND article_id = ? AND status = 'published' AND parent_id IS NULL`
	args := []any{articleID}
	if cursor > 0 {
		query += ` AND id < ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	var roots []CommentItem
	for rows.Next() {
		var item CommentItem
		var parent, replyTo sql.NullInt64
		var nickname sql.NullString
		if err := rows.Scan(&item.ID, &parent, &replyTo, &nickname, &item.Language, &item.BodyHTML, &item.CreatedAt); err != nil {
			rows.Close()
			return page, err
		}
		item.ParentID = nullInt64Ptr(parent)
		item.ReplyToID = nullInt64Ptr(replyTo)
		item.Nickname = nickname.String
		roots = append(roots, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(roots) > limit {
		roots = roots[:limit]
		page.HasMore = true
		next := roots[len(roots)-1].ID
		page.NextCursor = &next
	}
	if len(roots) == 0 {
		return page, nil
	}
	ids := make([]any, 0, len(roots))
	byID := make(map[int64]string, len(roots))
	for _, root := range roots {
		ids = append(ids, root.ID)
		byID[root.ID] = root.Nickname
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	replyRows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, parent_id, reply_to_id, nickname, language, body_html, created_at, is_admin
		FROM comments WHERE status = 'published' AND parent_id IN (`+placeholders+`) ORDER BY id ASC`, ids...)
	if err != nil {
		return page, err
	}
	replyMap := make(map[int64][]CommentItem)
	for replyRows.Next() {
		var item CommentItem
		var parent, replyTo sql.NullInt64
		var nickname sql.NullString
		var isAdmin int
		if err := replyRows.Scan(&item.ID, &parent, &replyTo, &nickname, &item.Language, &item.BodyHTML, &item.CreatedAt, &isAdmin); err != nil {
			replyRows.Close()
			return page, err
		}
		item.ParentID = nullInt64Ptr(parent)
		item.ReplyToID = nullInt64Ptr(replyTo)
		item.Nickname = nickname.String
		item.IsAdmin = isAdmin == 1
		byID[item.ID] = item.Nickname
		replyMap[parent.Int64] = append(replyMap[parent.Int64], item)
	}
	replyRows.Close()
	if err := replyRows.Err(); err != nil {
		return page, err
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

// ListGuestbook returns published guestbook messages with admin replies.
func (s *Service) ListGuestbook(ctx context.Context, cursor int64, limit int) (CommentPage, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	page := CommentPage{Items: []CommentItem{}}
	if err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM comments WHERE scope = 'guestbook' AND status = 'published' AND parent_id IS NULL`).Scan(&page.Total); err != nil {
		return page, err
	}
	query := `SELECT id, nickname, language, body_html, created_at
		FROM comments WHERE scope = 'guestbook' AND status = 'published' AND parent_id IS NULL`
	args := []any{}
	if cursor > 0 {
		query += ` AND id < ?`
		args = append(args, cursor)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	var roots []CommentItem
	for rows.Next() {
		var item CommentItem
		var nickname sql.NullString
		if err := rows.Scan(&item.ID, &nickname, &item.Language, &item.BodyHTML, &item.CreatedAt); err != nil {
			rows.Close()
			return page, err
		}
		item.Nickname = nickname.String
		roots = append(roots, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(roots) > limit {
		roots = roots[:limit]
		page.HasMore = true
		next := roots[len(roots)-1].ID
		page.NextCursor = &next
	}
	if len(roots) == 0 {
		return page, nil
	}
	ids := make([]any, 0, len(roots))
	for _, root := range roots {
		ids = append(ids, root.ID)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	replyRows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, parent_id, reply_to_id, nickname, language, body_html, created_at, is_admin
		FROM comments WHERE status = 'published' AND parent_id IN (`+placeholders+`) ORDER BY id ASC`, ids...)
	if err != nil {
		return page, err
	}
	replyMap := make(map[int64][]CommentItem)
	for replyRows.Next() {
		var item CommentItem
		var parent, replyTo sql.NullInt64
		var nickname sql.NullString
		var isAdmin int
		if err := replyRows.Scan(&item.ID, &parent, &replyTo, &nickname, &item.Language, &item.BodyHTML, &item.CreatedAt, &isAdmin); err != nil {
			replyRows.Close()
			return page, err
		}
		item.ParentID = nullInt64Ptr(parent)
		item.ReplyToID = nullInt64Ptr(replyTo)
		item.Nickname = nickname.String
		item.IsAdmin = isAdmin == 1
		replyMap[parent.Int64] = append(replyMap[parent.Int64], item)
	}
	replyRows.Close()
	if err := replyRows.Err(); err != nil {
		return page, err
	}
	for i := range roots {
		roots[i].Replies = replyMap[roots[i].ID]
	}
	page.Items = roots
	return page, nil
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
	ID           int64  `json:"id"`
	Scope        string `json:"scope"`
	ArticleID    string `json:"articleId"`
	ArticleTitle string `json:"articleTitle"`
	Language     string `json:"language"`
	ParentID     *int64 `json:"parentId"`
	ReplyToID    *int64 `json:"replyToId"`
	Nickname     string `json:"nickname"`
	Body         string `json:"body"`
	BodyHTML     string `json:"bodyHtml"`
	Status       string `json:"status"`
	IsAdmin      bool   `json:"isAdmin"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
	ReviewedAt   *int64 `json:"reviewedAt"`
	ReportCount  int64  `json:"reportCount"`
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
		where = append(where, `(c.body LIKE ? ESCAPE '\' OR COALESCE(c.nickname, '') LIKE ? ESCAPE '\')`)
		like := "%" + escaped + "%"
		args = append(args, like, like)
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
		         '')
		FROM comments c
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY c.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return page, httpx.Err(500, "internal_error", "Could not load comments.")
	}
	defer rows.Close()
	for rows.Next() {
		var item AdminComment
		var parent, replyTo, reviewed sql.NullInt64
		var isAdmin int
		if err := rows.Scan(&item.ID, &item.Scope, &item.ArticleID, &item.Language, &parent, &replyTo,
			&item.Nickname, &item.Body, &item.BodyHTML, &item.Status, &isAdmin, &item.CreatedAt, &item.UpdatedAt, &reviewed,
			&item.ReportCount, &item.ArticleTitle); err != nil {
			return page, httpx.Err(500, "internal_error", "Could not load comments.")
		}
		item.ParentID = nullInt64Ptr(parent)
		item.ReplyToID = nullInt64Ptr(replyTo)
		item.ReviewedAt = nullInt64Ptr(reviewed)
		item.IsAdmin = isAdmin == 1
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
	var scope, status string
	var parent sql.NullInt64
	var article sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT scope, status, parent_id, article_id FROM comments WHERE id = ?`, id).Scan(&scope, &status, &parent, &article)
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return httpx.Err(500, "internal_error", "Could not update comment.")
	}
	now := s.Now().Unix()
	switch action {
	case "approve":
		if parent.Valid {
			var parentStatus string
			if err := tx.QueryRowContext(ctx, `SELECT status FROM comments WHERE id = ?`, parent.Int64).Scan(&parentStatus); err != nil || parentStatus != "published" {
				return httpx.Err(409, "parent_not_published", "Approve the parent comment first.")
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'published', updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	case "reject":
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'rejected', updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	case "delete":
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', updated_at = ? WHERE parent_id = ? AND status <> 'deleted'`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE reports SET status = 'resolved', resolved_at = ? WHERE comment_id = ? AND status = 'open'`, now, id); err != nil {
			return httpx.Err(500, "internal_error", "Could not update comment.")
		}
	default:
		return httpx.BadRequest("Unknown moderation action.")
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

// AdminReply publishes a reply from the site author.
func (s *Service) AdminReply(ctx context.Context, targetID int64, body, adminUser string) (int64, *httpx.APIError) {
	text, ok := httpx.NormalizeBody(body, MaxCommentRunes)
	if !ok {
		return 0, httpx.BadRequest("Reply must be between 1 and 2000 characters.")
	}
	if CountLinks(text) > MaxLinks {
		return 0, httpx.BadRequest("Too many links.")
	}
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	defer tx.Rollback()
	var scope, language, status string
	var article sql.NullString
	var parent sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT scope, language, status, article_id, parent_id FROM comments WHERE id = ?`, targetID).
		Scan(&scope, &language, &status, &article, &parent)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, httpx.Err(404, "not_found", "Comment not found.")
	}
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	if status != "published" {
		return 0, httpx.Err(409, "not_published", "Only published comments can be replied to.")
	}
	var rootID sql.NullInt64
	if parent.Valid {
		rootID = parent
	} else {
		rootID = sql.NullInt64{Int64: targetID, Valid: true}
	}
	now := s.Now().Unix()
	html := RenderMarkdown(text)
	res, err := tx.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, parent_id, reply_to_id, visitor_key, nickname, body, body_html, client_token, status, is_admin, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'admin', ?, ?, ?, ?, 'published', 1, ?, ?)`,
		scope, article, language, rootID, targetID, AdminNickname, text, html, randomUUID(), now, now)
	if err != nil {
		return 0, httpx.Err(500, "internal_error", "Could not save reply.")
	}
	id, _ := res.LastInsertId()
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
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', updated_at = ?, reviewed_at = ? WHERE id = ?`, now, now, commentID); err != nil {
			return httpx.Err(500, "internal_error", "Could not update report.")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'deleted', updated_at = ? WHERE parent_id = ? AND status <> 'deleted'`, now, commentID); err != nil {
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
