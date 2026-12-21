package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/BillWGong/mypage/backend/internal/httpx"
)

// AdminVisitor is the admin-facing projection of a visitor account. Email is
// only ever exposed through authenticated admin endpoints.
type AdminVisitor struct {
	ID              string `json:"id"`
	Email           string `json:"email"`
	DisplayName     string `json:"displayName"`
	AvatarURL       string `json:"avatarUrl"`
	Locale          string `json:"locale"`
	EmailVerifiedAt *int64 `json:"emailVerifiedAt"`
	VerifiedAt      *int64 `json:"verifiedAt"`
	VerifiedBy      string `json:"verifiedBy"`
	DisabledAt      *int64 `json:"disabledAt"`
	DisabledReason  string `json:"disabledReason"`
	AdminNote       string `json:"adminNote"`
	GravatarEnabled bool   `json:"gravatarEnabled"`
	Prefs           Prefs  `json:"prefs"`
	CreatedAt       int64  `json:"createdAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	LastSeenAt      *int64 `json:"lastSeenAt"`
	CommentCount    int64  `json:"commentCount"`
	GuestbookCount  int64  `json:"guestbookCount"`
	LikeCount       int64  `json:"likeCount"`
	ReceivedLikes   int64  `json:"receivedLikes"`
}

type VisitorInteraction struct {
	ID        int64  `json:"id"`
	Scope     string `json:"scope"`
	ArticleID string `json:"articleId"`
	Language  string `json:"language"`
	Body      string `json:"body"`
	BodyHTML  string `json:"bodyHtml"`
	Status    string `json:"status"`
	Pinned    bool   `json:"pinned"`
	CreatedAt int64  `json:"createdAt"`
}

type VerificationRecord struct {
	ID          int64  `json:"id"`
	VisitorID   string `json:"visitorId"`
	Action      string `json:"action"`
	AdminUser   string `json:"adminUser"`
	Note        string `json:"note"`
	CreatedAt   int64  `json:"createdAt"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

type VisitorDetail struct {
	AdminVisitor
	Interactions []VisitorInteraction `json:"interactions"`
	History      []VerificationRecord `json:"history"`
	RecentEmails []map[string]any     `json:"recentEmails"`
}

func nullUnix(v sql.NullInt64) *int64 {
	if !v.Valid || v.Int64 == 0 {
		return nil
	}
	n := v.Int64
	return &n
}

func (s *Service) ListVisitors(ctx context.Context, q, filter string, limit int) ([]AdminVisitor, *httpx.APIError) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	where := []string{"1=1"}
	args := []any{}
	switch filter {
	case "", "all":
	case "verified":
		where = append(where, "v.verified_at IS NOT NULL")
	case "unverified":
		where = append(where, "v.verified_at IS NULL AND v.email_verified_at IS NOT NULL")
	case "email_unverified":
		where = append(where, "v.email_verified_at IS NULL")
	case "disabled":
		where = append(where, "v.disabled_at IS NOT NULL")
	default:
		return nil, httpx.BadRequest("Unknown filter.")
	}
	q = strings.TrimSpace(q)
	if q != "" {
		if len(q) > 100 {
			return nil, httpx.BadRequest("Query is too long.")
		}
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		like := "%" + escaped + "%"
		where = append(where, `(v.display_name LIKE ? ESCAPE '\' OR v.email LIKE ? ESCAPE '\')`)
		args = append(args, like, like)
	}
	query := `
		SELECT ` + adminVisitorSelect + `,
			(SELECT COUNT(*) FROM comments c WHERE c.visitor_id = v.id AND c.scope = 'article' AND c.status <> 'deleted'),
			(SELECT COUNT(*) FROM comments c WHERE c.visitor_id = v.id AND c.scope = 'guestbook' AND c.status <> 'deleted'),
			(SELECT COUNT(*) FROM comment_likes l WHERE l.visitor_id = v.id),
			(SELECT COUNT(*) FROM comment_likes l JOIN comments c ON c.id = l.comment_id WHERE c.visitor_id = v.id)
		FROM visitor_accounts v
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY v.created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load visitors.")
	}
	defer rows.Close()
	out := []AdminVisitor{}
	for rows.Next() {
		item, err := scanAdminVisitor(rows)
		if err != nil {
			return nil, httpx.Err(500, "internal_error", "Could not load visitors.")
		}
		out = append(out, *item)
	}
	return out, nil
}

// adminVisitorSelect selects raw nullable columns so the admin projection can
// report exact timestamps (NULL when unset).
const adminVisitorSelect = `v.id, v.email, v.email_hash, v.display_name, v.locale,
	v.email_verified_at, v.verified_at, v.verified_by, v.disabled_at, v.disabled_reason,
	v.admin_note, v.gravatar_enabled, v.notify_replies, v.notify_likes, v.notify_moderation,
	v.notify_account, v.notify_all_paused, v.created_at, v.updated_at, v.last_seen_at`

func scanAdminVisitor(row rowScanner) (*AdminVisitor, error) {
	var v AdminVisitor
	var emailVerified, verifiedAt, disabledAt, lastSeen sql.NullInt64
	var verifiedBy, disabledReason sql.NullString
	var gravatar, replies, likes, moderation, account, paused int
	err := row.Scan(&v.ID, &v.Email, new(string), &v.DisplayName, &v.Locale,
		&emailVerified, &verifiedAt, &verifiedBy,
		&disabledAt, &disabledReason, &v.AdminNote, &gravatar,
		&replies, &likes, &moderation, &account, &paused,
		&v.CreatedAt, &v.UpdatedAt, &lastSeen,
		&v.CommentCount, &v.GuestbookCount, &v.LikeCount, &v.ReceivedLikes)
	if err != nil {
		return nil, err
	}
	v.EmailVerifiedAt = nullUnix(emailVerified)
	v.VerifiedAt = nullUnix(verifiedAt)
	v.VerifiedBy = verifiedBy.String
	v.DisabledAt = nullUnix(disabledAt)
	v.DisabledReason = disabledReason.String
	v.LastSeenAt = nullUnix(lastSeen)
	v.GravatarEnabled = gravatar == 1
	v.Prefs = Prefs{Replies: replies == 1, Likes: likes == 1, Moderation: moderation == 1, Account: account == 1, AllPaused: paused == 1}
	v.AvatarURL = PublicAvatarPath(v.ID)
	return &v, nil
}

func (s *Service) GetAdminVisitor(ctx context.Context, visitorID string) (*VisitorDetail, *httpx.APIError) {
	row := s.Store.R.QueryRowContext(ctx, `
		SELECT `+adminVisitorSelect+`,
			(SELECT COUNT(*) FROM comments c WHERE c.visitor_id = v.id AND c.scope = 'article' AND c.status <> 'deleted'),
			(SELECT COUNT(*) FROM comments c WHERE c.visitor_id = v.id AND c.scope = 'guestbook' AND c.status <> 'deleted'),
			(SELECT COUNT(*) FROM comment_likes l WHERE l.visitor_id = v.id),
			(SELECT COUNT(*) FROM comment_likes l JOIN comments c ON c.id = l.comment_id WHERE c.visitor_id = v.id)
		FROM visitor_accounts v WHERE v.id = ?`, visitorID)
	item, err := scanAdminVisitor(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.Err(404, "not_found", "Visitor not found.")
	}
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load visitor.")
	}
	detail := &VisitorDetail{AdminVisitor: *item, Interactions: []VisitorInteraction{}, History: []VerificationRecord{}, RecentEmails: []map[string]any{}}
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, scope, COALESCE(article_id, ''), language, body, body_html, status, pinned_at IS NOT NULL, created_at
		FROM comments WHERE visitor_id = ? ORDER BY id DESC LIMIT 50`, visitorID)
	if err == nil {
		for rows.Next() {
			var it VisitorInteraction
			var status string
			var pinned int
			if err := rows.Scan(&it.ID, &it.Scope, &it.ArticleID, &it.Language, &it.Body, &it.BodyHTML, &status, &pinned, &it.CreatedAt); err == nil {
				it.Status = status
				it.Pinned = pinned == 1
				detail.Interactions = append(detail.Interactions, it)
			}
		}
		rows.Close()
	}
	histRows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, visitor_id, action, admin_user, note, created_at FROM visitor_verifications
		WHERE visitor_id = ? ORDER BY id DESC LIMIT 50`, visitorID)
	if err == nil {
		for histRows.Next() {
			var h VerificationRecord
			if err := histRows.Scan(&h.ID, &h.VisitorID, &h.Action, &h.AdminUser, &h.Note, &h.CreatedAt); err == nil {
				detail.History = append(detail.History, h)
			}
		}
		histRows.Close()
	}
	emailRows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, kind, status, attempts, created_at, sent_at, COALESCE(last_error, '')
		FROM email_jobs WHERE visitor_id = ? ORDER BY id DESC LIMIT 20`, visitorID)
	if err == nil {
		for emailRows.Next() {
			var id, attempts, created int64
			var kind, status, lastErr string
			var sentAt sql.NullInt64
			if err := emailRows.Scan(&id, &kind, &status, &attempts, &created, &sentAt, &lastErr); err == nil {
				detail.RecentEmails = append(detail.RecentEmails, map[string]any{
					"id": id, "kind": kind, "status": status, "attempts": attempts,
					"createdAt": created, "sentAt": nullUnix(sentAt), "lastError": lastErr,
				})
			}
		}
		emailRows.Close()
	}
	return detail, nil
}

func (s *Service) ListVerifications(ctx context.Context, limit int) ([]VerificationRecord, *httpx.APIError) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT vv.id, vv.visitor_id, vv.action, vv.admin_user, vv.note, vv.created_at,
		       COALESCE(v.email, ''), COALESCE(v.display_name, '')
		FROM visitor_verifications vv
		LEFT JOIN visitor_accounts v ON v.id = vv.visitor_id
		ORDER BY vv.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, httpx.Err(500, "internal_error", "Could not load verification history.")
	}
	defer rows.Close()
	out := []VerificationRecord{}
	for rows.Next() {
		var r VerificationRecord
		if err := rows.Scan(&r.ID, &r.VisitorID, &r.Action, &r.AdminUser, &r.Note, &r.CreatedAt, &r.Email, &r.DisplayName); err != nil {
			return nil, httpx.Err(500, "internal_error", "Could not load verification history.")
		}
		out = append(out, r)
	}
	return out, nil
}

// ExportVisitor returns all personal data held for a visitor account.
func (s *Service) ExportVisitor(ctx context.Context, visitorID string) (map[string]any, error) {
	v, err := s.GetByID(ctx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"id": v.ID, "email": v.Email, "displayName": v.DisplayName, "locale": v.Locale,
		"emailVerifiedAt": v.EmailVerifiedAt, "verifiedAt": v.VerifiedAt,
		"gravatarEnabled": v.GravatarEnabled, "preferences": v.Prefs,
		"createdAt": v.CreatedAt, "updatedAt": v.UpdatedAt, "lastSeenAt": v.LastSeenAt,
	}
	var comments []map[string]any
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT id, scope, COALESCE(article_id, ''), language, body, status, created_at
		FROM comments WHERE visitor_id = ? ORDER BY id`, visitorID)
	if err == nil {
		for rows.Next() {
			var id, created int64
			var scope, article, lang, body, status string
			if err := rows.Scan(&id, &scope, &article, &lang, &body, &status, &created); err == nil {
				comments = append(comments, map[string]any{
					"id": id, "scope": scope, "articleId": article, "language": lang,
					"body": body, "status": status, "createdAt": created,
				})
			}
		}
		rows.Close()
	}
	if comments == nil {
		comments = []map[string]any{}
	}
	out["interactions"] = comments
	var mutes []string
	mrows, err := s.Store.R.QueryContext(ctx, `SELECT thread_key FROM thread_mutes WHERE visitor_id = ?`, visitorID)
	if err == nil {
		for mrows.Next() {
			var k string
			if err := mrows.Scan(&k); err == nil {
				mutes = append(mutes, k)
			}
		}
		mrows.Close()
	}
	if mutes == nil {
		mutes = []string{}
	}
	out["mutedThreads"] = mutes
	return out, nil
}
