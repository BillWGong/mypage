// Package identity implements the email-based visitor identity system:
// stable visitor accounts keyed by email, one-time email verification tokens,
// persistent visitor sessions, notification preferences, manual (site owner)
// verification and signed unsubscribe tokens. It is deliberately isolated from
// the anonymous analytics `visitors` table so emails can never be linked to
// browsing history.
package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
	"github.com/BillWGong/mypage/backend/internal/notify"
)

const (
	MaxDisplayNameRunes = 24
	MaxEmailLength      = 254
	MaxAdminNoteRunes   = 1000
	MaxVerifyPerHour    = 5
	MaxVerifyPerDay     = 12
	MinVerifyInterval   = 60 * time.Second

	RoleVisitor = "visitor"
	RoleLegacy  = "legacy"
	RoleOwner   = "owner"

	UnsubThread  = "thread"
	UnsubArticle = "article"
	UnsubAll     = "all"
	UnsubPrefs   = "prefs"
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrNotFound     = errors.New("not found")
	ErrDisabled     = errors.New("visitor disabled")
	ErrNoSession    = errors.New("no session")
)

type Prefs struct {
	Replies    bool `json:"replies"`
	Likes      bool `json:"likes"`
	Moderation bool `json:"moderation"`
	Account    bool `json:"account"`
	AllPaused  bool `json:"allPaused"`
}

// Visitor is the internal account record. Email is never serialized in public
// responses.
type Visitor struct {
	ID              string
	Email           string
	EmailHash       string
	DisplayName     string
	Locale          string
	EmailVerifiedAt int64
	VerifiedAt      int64
	VerifiedBy      string
	DisabledAt      int64
	DisabledReason  string
	AdminNote       string
	GravatarEnabled bool
	Prefs           Prefs
	CreatedAt       int64
	UpdatedAt       int64
	LastSeenAt      int64
}

type Service struct {
	Store         *db.Store
	Loc           *time.Location
	Now           func() time.Time
	SessionTTL    time.Duration
	VerifyTTL     time.Duration
	OwnerTTL      time.Duration
	OwnerGrantTTL time.Duration
	SiteBase      string
	PublicBase    string
	unsubKey      []byte
	verifyLimiter *verifyLimiter
	Mailer        notify.Mailer
}

type Options struct {
	SessionTTL    time.Duration
	VerifyTTL     time.Duration
	OwnerTTL      time.Duration
	OwnerGrantTTL time.Duration
	SiteBase      string
	PublicBase    string
	UnsubKey      []byte
}

func New(store *db.Store, loc *time.Location, opts Options) *Service {
	if opts.SessionTTL <= 0 {
		opts.SessionTTL = 180 * 24 * time.Hour
	}
	if opts.VerifyTTL <= 0 {
		opts.VerifyTTL = 30 * time.Minute
	}
	if opts.OwnerTTL <= 0 {
		opts.OwnerTTL = 12 * time.Hour
	}
	if opts.OwnerGrantTTL <= 0 {
		opts.OwnerGrantTTL = 5 * time.Minute
	}
	key := opts.UnsubKey
	if len(key) == 0 {
		key = []byte("billw-unsubscribe-dev-key")
	}
	return &Service{
		Store:         store,
		Loc:           loc,
		Now:           time.Now,
		SessionTTL:    opts.SessionTTL,
		VerifyTTL:     opts.VerifyTTL,
		OwnerTTL:      opts.OwnerTTL,
		OwnerGrantTTL: opts.OwnerGrantTTL,
		SiteBase:      strings.TrimRight(opts.SiteBase, "/"),
		PublicBase:    strings.TrimRight(opts.PublicBase, "/"),
		unsubKey:      append([]byte(nil), key...),
		verifyLimiter: newVerifyLimiter(),
	}
}

// ---- Normalization and identifiers -----------------------------------------

// NormalizeEmail validates an address and returns its lowercase canonical form.
func NormalizeEmail(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > MaxEmailLength {
		return "", false
	}
	if strings.ContainsAny(value, "\r\n\t<>\"'`\\,;:()[]") {
		return "", false
	}
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value {
		return "", false
	}
	at := strings.LastIndex(value, "@")
	if at <= 0 || at == len(value)-1 {
		return "", false
	}
	domain := value[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", false
	}
	return strings.ToLower(value), true
}

// NormalizeDisplayName trims whitespace/control characters and enforces limits.
func NormalizeDisplayName(raw string) (string, bool) {
	var b strings.Builder
	for _, r := range raw {
		if r == '\n' || r == '\t' || r == '\r' {
			b.WriteRune(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.Join(strings.Fields(b.String()), " ")
	if cleaned == "" || utf8.RuneCountInString(cleaned) > MaxDisplayNameRunes {
		return "", false
	}
	return cleaned, true
}

func NormalizeNote(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	if utf8.RuneCountInString(cleaned) > MaxAdminNoteRunes {
		return "", false
	}
	if strings.ContainsRune(cleaned, 0) {
		return "", false
	}
	return cleaned, true
}

// HashEmail returns the SHA-256 lookup digest for a normalized email.
func HashEmail(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newVisitorID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "v_" + hex.EncodeToString(buf), nil
}

// PublicAvatarPath is the API path for a visitor's avatar.
func PublicAvatarPath(visitorID string) string {
	if visitorID == "" {
		return "/v1/avatars/default"
	}
	return "/v1/avatars/" + visitorID
}

// ---- Account lookups --------------------------------------------------------

type rowScanner interface {
	Scan(dest ...any) error
}

const visitorColumns = `id, email, email_hash, display_name, locale,
	COALESCE(email_verified_at, 0), COALESCE(verified_at, 0), COALESCE(verified_by, ''),
	COALESCE(disabled_at, 0), COALESCE(disabled_reason, ''), admin_note, gravatar_enabled,
	notify_replies, notify_likes, notify_moderation, notify_account, notify_all_paused,
	created_at, updated_at, COALESCE(last_seen_at, 0)`

func scanVisitor(row rowScanner) (*Visitor, error) {
	var v Visitor
	var gravatar, replies, likes, moderation, account, paused int
	err := row.Scan(&v.ID, &v.Email, &v.EmailHash, &v.DisplayName, &v.Locale,
		&v.EmailVerifiedAt, &v.VerifiedAt, &v.VerifiedBy,
		&v.DisabledAt, &v.DisabledReason, &v.AdminNote, &gravatar,
		&replies, &likes, &moderation, &account, &paused,
		&v.CreatedAt, &v.UpdatedAt, &v.LastSeenAt)
	if err != nil {
		return nil, err
	}
	v.GravatarEnabled = gravatar == 1
	v.Prefs = Prefs{
		Replies: replies == 1, Likes: likes == 1, Moderation: moderation == 1,
		Account: account == 1, AllPaused: paused == 1,
	}
	return &v, nil
}

func (s *Service) GetByID(ctx context.Context, id string) (*Visitor, error) {
	v, err := scanVisitor(s.Store.R.QueryRowContext(ctx,
		`SELECT `+visitorColumns+` FROM visitor_accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

func getByIDTx(ctx context.Context, tx *sql.Tx, id string) (*Visitor, error) {
	v, err := scanVisitor(tx.QueryRowContext(ctx,
		`SELECT `+visitorColumns+` FROM visitor_accounts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

func (s *Service) GetByEmail(ctx context.Context, email string) (*Visitor, error) {
	v, err := scanVisitor(s.Store.R.QueryRowContext(ctx,
		`SELECT `+visitorColumns+` FROM visitor_accounts WHERE email_hash = ?`, HashEmail(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

func getByEmailTx(ctx context.Context, tx *sql.Tx, email string) (*Visitor, error) {
	v, err := scanVisitor(tx.QueryRowContext(ctx,
		`SELECT `+visitorColumns+` FROM visitor_accounts WHERE email_hash = ?`, HashEmail(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return v, err
}

// EnsureAccountTx returns the existing account for email or creates a new
// unverified one. Existing accounts are never modified by unauthenticated input.
func EnsureAccountTx(ctx context.Context, tx *sql.Tx, email, displayName, locale string, prefs Prefs, now int64) (*Visitor, bool, error) {
	if v, err := getByEmailTx(ctx, tx, email); err == nil {
		return v, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	if locale != "zh" {
		locale = "en"
	}
	id, err := newVisitorID()
	if err != nil {
		return nil, false, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO visitor_accounts (id, email, email_hash, display_name, locale, gravatar_enabled,
			notify_replies, notify_likes, notify_moderation, notify_account, notify_all_paused,
			created_at, updated_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, 0, ?, ?, ?)`,
		id, email, HashEmail(email), displayName, locale,
		boolInt(prefs.Replies), boolInt(prefs.Likes), boolInt(prefs.Moderation), boolInt(prefs.Account),
		now, now, now)
	if err != nil {
		return nil, false, err
	}
	v := &Visitor{
		ID: id, Email: email, EmailHash: HashEmail(email), DisplayName: displayName, Locale: locale,
		GravatarEnabled: true, Prefs: Prefs{Replies: prefs.Replies, Likes: prefs.Likes, Moderation: prefs.Moderation, Account: prefs.Account},
		CreatedAt: now, UpdatedAt: now, LastSeenAt: now,
	}
	return v, true, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// ---- Sessions ---------------------------------------------------------------

func (s *Service) createSessionTx(ctx context.Context, tx *sql.Tx, visitorID string) (string, int64, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", 0, err
	}
	now := s.Now()
	expires := now.Add(s.SessionTTL).Unix()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO visitor_sessions (token_hash, visitor_id, created_at, expires_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?)`, hashToken(token), visitorID, now.Unix(), expires, now.Unix())
	if err != nil {
		return "", 0, err
	}
	return token, expires, nil
}

// SessionVisitor resolves a visitor session token.
func (s *Service) SessionVisitor(ctx context.Context, token string) (*Visitor, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrNoSession
	}
	hash := hashToken(token)
	var visitorID string
	var expiresAt, lastSeen int64
	err := s.Store.R.QueryRowContext(ctx, `SELECT visitor_id, expires_at, last_seen_at FROM visitor_sessions WHERE token_hash = ?`, hash).
		Scan(&visitorID, &expiresAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	now := s.Now().Unix()
	if now >= expiresAt {
		_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM visitor_sessions WHERE token_hash = ?`, hash)
		return nil, ErrNoSession
	}
	v, err := s.GetByID(ctx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	if v.DisabledAt != 0 {
		return nil, ErrDisabled
	}
	if now-lastSeen > 300 {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE visitor_sessions SET last_seen_at = ? WHERE token_hash = ?`, now, hash)
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE visitor_accounts SET last_seen_at = ? WHERE id = ?`, now, visitorID)
		v.LastSeenAt = now
	}
	return v, nil
}

func (s *Service) DeleteSession(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM visitor_sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Service) DeleteAllSessions(ctx context.Context, visitorID string) error {
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM visitor_sessions WHERE visitor_id = ?`, visitorID)
	return err
}

// ---- Email verification -----------------------------------------------------

// VerificationRequest describes the outcome of a verification request. The
// caller always returns a generic success response to prevent enumeration.
type VerificationRequest struct {
	Sent       bool
	AccountNew bool
	Pending    *notify.PendingComment
}

// CountRecentTokens returns how many tokens were created for a visitor since a
// given unix time.
func (s *Service) countTokensSince(ctx context.Context, visitorID string, since int64) (int64, error) {
	var n int64
	err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitor_email_tokens WHERE visitor_id = ? AND created_at >= ?`, visitorID, since).Scan(&n)
	return n, err
}

// RequestVerification creates (or reuses) an unverified account for the email,
// issues a one-time token and queues the verification email. Repeated requests
// are throttled silently so the endpoint never reveals whether an account exists
// and cannot be used for email bombing.
func (s *Service) RequestVerification(ctx context.Context, tx *sql.Tx, email, displayName, locale string, prefs Prefs, pending *notify.PendingComment) (*Visitor, VerificationRequest, error) {
	now := s.Now()
	nowUnix := now.Unix()
	req := VerificationRequest{Pending: pending}
	existing, err := getByEmailTx(ctx, tx, email)
	var v *Visitor
	if errors.Is(err, ErrNotFound) {
		name := displayName
		if name == "" {
			name = strings.SplitN(email, "@", 2)[0]
			if n, ok := NormalizeDisplayName(name); ok {
				name = n
			} else {
				name = "Visitor"
			}
		}
		v, _, err = EnsureAccountTx(ctx, tx, email, name, locale, prefs, nowUnix)
		if err != nil {
			return nil, req, err
		}
		req.AccountNew = true
	} else if err != nil {
		return nil, req, err
	} else {
		v = existing
	}
	if v.DisabledAt != 0 {
		// Disabled visitors cannot be re-activated through verification; behave
		// like a throttled request so the response stays generic.
		return v, req, nil
	}

	// Database-backed throttling survives restarts and applies per email.
	if recent, err := s.countTokensSince(ctx, v.ID, nowUnix-int64((24*time.Hour).Seconds())); err == nil && recent >= MaxVerifyPerDay {
		return v, req, nil
	}
	if recent, err := s.countTokensSince(ctx, v.ID, nowUnix-int64((time.Hour).Seconds())); err == nil && recent >= MaxVerifyPerHour {
		return v, req, nil
	}
	var lastAt sql.NullInt64
	_ = tx.QueryRowContext(ctx, `SELECT MAX(created_at) FROM visitor_email_tokens WHERE visitor_id = ?`, v.ID).Scan(&lastAt)
	if lastAt.Valid && nowUnix-lastAt.Int64 < int64(MinVerifyInterval.Seconds()) {
		return v, req, nil
	}
	// Additional in-memory guard against rapid bursts across accounts.
	if !s.verifyLimiter.allow(v.EmailHash, now) {
		return v, req, nil
	}

	token, err := randomToken(32)
	if err != nil {
		return nil, req, err
	}
	var pendingID sql.NullInt64
	if pending != nil && pending.ID > 0 {
		pendingID = sql.NullInt64{Int64: pending.ID, Valid: true}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO visitor_email_tokens (token_hash, visitor_id, purpose, pending_comment_id, expires_at, created_at)
		VALUES (?, ?, 'verify', ?, ?, ?)`,
		hashToken(token), v.ID, pendingID, now.Add(s.VerifyTTL).Unix(), nowUnix)
	if err != nil {
		return nil, req, err
	}
	if s.Mailer != nil {
		if err := s.Mailer.QueueVerification(ctx, tx, v.ID, v.Email, v.DisplayName, localeOr(locale, v.Locale), token, pending); err != nil {
			return nil, req, err
		}
	}
	req.Sent = true
	return v, req, nil
}

func localeOr(value, fallback string) string {
	if value == "zh" || value == "en" {
		return value
	}
	if fallback == "zh" {
		return "zh"
	}
	return "en"
}

// TokenPreview is non-consuming information shown on the confirmation page.
type TokenPreview struct {
	Email       string
	DisplayName string
	Locale      string
	Pending     *notify.PendingComment
	AlreadyUsed bool
	ExpiresAt   int64
}

func (s *Service) PreviewToken(ctx context.Context, rawToken string) (*TokenPreview, error) {
	if strings.TrimSpace(rawToken) == "" || len(rawToken) > 200 {
		return nil, ErrInvalidToken
	}
	var visitorID string
	var pendingID sql.NullInt64
	var expiresAt int64
	var usedAt sql.NullInt64
	err := s.Store.R.QueryRowContext(ctx, `
		SELECT visitor_id, pending_comment_id, expires_at, used_at
		FROM visitor_email_tokens WHERE token_hash = ?`, hashToken(rawToken)).Scan(&visitorID, &pendingID, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if usedAt.Valid || s.Now().Unix() >= expiresAt {
		return nil, ErrInvalidToken
	}
	v, err := s.GetByID(ctx, visitorID)
	if err != nil {
		return nil, ErrInvalidToken
	}
	if v.DisabledAt != 0 {
		return nil, ErrDisabled
	}
	preview := &TokenPreview{Email: v.Email, DisplayName: v.DisplayName, Locale: v.Locale, ExpiresAt: expiresAt}
	if pendingID.Valid {
		preview.Pending = s.commentPreview(ctx, pendingID.Int64)
	}
	return preview, nil
}

func (s *Service) commentPreview(ctx context.Context, commentID int64) *notify.PendingComment {
	var scope string
	var article sql.NullString
	var body string
	err := s.Store.R.QueryRowContext(ctx, `SELECT scope, article_id, body FROM comments WHERE id = ?`, commentID).Scan(&scope, &article, &body)
	if err != nil {
		return nil
	}
	runes := []rune(body)
	if len(runes) > 280 {
		body = string(runes[:280]) + "…"
	}
	return &notify.PendingComment{ID: commentID, Scope: scope, ArticleID: article.String, BodyPreview: body}
}

// VerifyResult is returned after a token is consumed successfully.
type VerifyResult struct {
	Visitor          *Visitor
	Pending          *notify.PendingComment
	SessionToken     string
	SessionExpires   int64
	WasNewlyVerified bool
}

// ConsumeToken validates and consumes a one-time token, marks the email
// verified and creates a persistent visitor session in the same transaction.
func (s *Service) ConsumeToken(ctx context.Context, rawToken string) (*VerifyResult, error) {
	if strings.TrimSpace(rawToken) == "" || len(rawToken) > 200 {
		return nil, ErrInvalidToken
	}
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var tokenID int64
	var visitorID string
	var pendingID sql.NullInt64
	var expiresAt int64
	var usedAt sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT id, visitor_id, COALESCE(pending_comment_id, 0), expires_at, used_at
		FROM visitor_email_tokens WHERE token_hash = ?`, hashToken(rawToken)).
		Scan(&tokenID, &visitorID, &pendingID, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	now := s.Now().Unix()
	if usedAt.Valid || now >= expiresAt {
		return nil, ErrInvalidToken
	}
	v, err := getByIDTx(ctx, tx, visitorID)
	if err != nil {
		return nil, ErrInvalidToken
	}
	if v.DisabledAt != 0 {
		return nil, ErrDisabled
	}
	// Single-use: the conditional update guarantees only one caller can win.
	res, err := tx.ExecContext(ctx, `UPDATE visitor_email_tokens SET used_at = ? WHERE id = ? AND used_at IS NULL`, now, tokenID)
	if err != nil {
		return nil, err
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return nil, ErrInvalidToken
	}
	newly := v.EmailVerifiedAt == 0
	if newly {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET email_verified_at = ?, updated_at = ?, last_seen_at = ? WHERE id = ?`, now, now, now, v.ID); err != nil {
			return nil, err
		}
		v.EmailVerifiedAt = now
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET last_seen_at = ? WHERE id = ?`, now, v.ID); err != nil {
			return nil, err
		}
	}
	// Invalidate other outstanding tokens for this visitor.
	if _, err := tx.ExecContext(ctx, `UPDATE visitor_email_tokens SET used_at = ? WHERE visitor_id = ? AND used_at IS NULL AND id <> ?`, now, v.ID, tokenID); err != nil {
		return nil, err
	}
	sessionToken, sessionExpires, err := s.createSessionTx(ctx, tx, v.ID)
	if err != nil {
		return nil, err
	}
	result := &VerifyResult{Visitor: v, SessionToken: sessionToken, SessionExpires: sessionExpires, WasNewlyVerified: newly}
	if pendingID.Valid {
		result.Pending = s.commentPreviewWith(tx, ctx, pendingID.Int64)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) commentPreviewWith(tx *sql.Tx, ctx context.Context, commentID int64) *notify.PendingComment {
	var scope string
	var article sql.NullString
	var body string
	err := tx.QueryRowContext(ctx, `SELECT scope, article_id, body FROM comments WHERE id = ?`, commentID).Scan(&scope, &article, &body)
	if err != nil {
		return nil
	}
	runes := []rune(body)
	if len(runes) > 280 {
		body = string(runes[:280]) + "…"
	}
	return &notify.PendingComment{ID: commentID, Scope: scope, ArticleID: article.String, BodyPreview: body}
}

// ---- Profile updates --------------------------------------------------------

func (s *Service) UpdateDisplayName(ctx context.Context, visitorID, rawName string) (string, error) {
	name, ok := NormalizeDisplayName(rawName)
	if !ok {
		return "", httpx.BadRequest("Display name must be between 1 and 24 characters.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET display_name = ?, updated_at = ? WHERE id = ?`, name, now, visitorID); err != nil {
		return "", err
	}
	// Keep the stored snapshot on comments in sync for admin listings and
	// legacy fallbacks. Verification state itself is always resolved live.
	if _, err := tx.ExecContext(ctx, `UPDATE comments SET nickname = ? WHERE visitor_id = ?`, name, visitorID); err != nil {
		return "", err
	}
	return name, tx.Commit()
}

func (s *Service) UpdatePrefs(ctx context.Context, visitorID string, prefs Prefs, locale string, gravatarEnabled *bool) error {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		UPDATE visitor_accounts SET notify_replies = ?, notify_likes = ?, notify_moderation = ?,
			notify_account = ?, notify_all_paused = ?, updated_at = ? WHERE id = ?`,
		boolInt(prefs.Replies), boolInt(prefs.Likes), boolInt(prefs.Moderation), boolInt(prefs.Account), boolInt(prefs.AllPaused), now, visitorID); err != nil {
		return err
	}
	if locale == "en" || locale == "zh" {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET locale = ? WHERE id = ?`, locale, visitorID); err != nil {
			return err
		}
	}
	if gravatarEnabled != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET gravatar_enabled = ? WHERE id = ?`, boolInt(*gravatarEnabled), visitorID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- Manual verification (site owner granted) -------------------------------

func (s *Service) SetVerified(ctx context.Context, visitorID string, granted bool, adminUser, note string) (*Visitor, error) {
	note, ok := NormalizeNote(note)
	if !ok {
		return nil, httpx.BadRequest("Note is too long.")
	}
	now := s.Now()
	nowUnix := now.Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	v, err := getByIDTx(ctx, tx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	changed := false
	if granted {
		if v.VerifiedAt == 0 {
			changed = true
			if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET verified_at = ?, verified_by = ?, updated_at = ? WHERE id = ?`, nowUnix, adminUser, nowUnix, visitorID); err != nil {
				return nil, err
			}
			v.VerifiedAt = nowUnix
			v.VerifiedBy = adminUser
		}
	} else {
		if v.VerifiedAt != 0 {
			changed = true
			if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET verified_at = NULL, verified_by = NULL, updated_at = ? WHERE id = ?`, nowUnix, visitorID); err != nil {
				return nil, err
			}
			v.VerifiedAt = 0
			v.VerifiedBy = ""
		}
	}
	if note != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET admin_note = ?, updated_at = ? WHERE id = ?`, note, nowUnix, visitorID); err != nil {
			return nil, err
		}
		v.AdminNote = note
	}
	if changed {
		action := "revoke"
		if granted {
			action = "grant"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO visitor_verifications (visitor_id, action, admin_user, note, created_at) VALUES (?, ?, ?, ?, ?)`,
			visitorID, action, adminUser, note, nowUnix); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
			adminUser, "visitor.verify."+action, "visitor:"+visitorID, note, nowUnix); err != nil {
			return nil, err
		}
		if v.EmailVerifiedAt != 0 && s.Mailer != nil {
			if err := s.Mailer.QueueAccountNotice(ctx, tx, v.ID, v.Email, v.DisplayName, v.Locale, granted, note); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *Service) SetDisabled(ctx context.Context, visitorID string, disabled bool, reason, adminUser string) (*Visitor, error) {
	reason, ok := NormalizeNote(reason)
	if !ok {
		return nil, httpx.BadRequest("Reason is too long.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	v, err := getByIDTx(ctx, tx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if disabled {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET disabled_at = ?, disabled_reason = ?, updated_at = ? WHERE id = ?`, now, reason, now, visitorID); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM visitor_sessions WHERE visitor_id = ?`, visitorID); err != nil {
			return nil, err
		}
		v.DisabledAt = now
		v.DisabledReason = reason
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET disabled_at = NULL, disabled_reason = NULL, updated_at = ? WHERE id = ?`, now, visitorID); err != nil {
			return nil, err
		}
		v.DisabledAt = 0
		v.DisabledReason = ""
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, ?, ?, ?, ?)`,
		adminUser, map[bool]string{true: "visitor.disable", false: "visitor.enable"}[disabled], "visitor:"+visitorID, reason, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *Service) SetAdminNote(ctx context.Context, visitorID, note, adminUser string) (*Visitor, error) {
	note, ok := NormalizeNote(note)
	if !ok {
		return nil, httpx.BadRequest("Note is too long.")
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET admin_note = ?, updated_at = ? WHERE id = ?`, note, now, visitorID)
	if err != nil {
		return nil, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return nil, ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log (admin_user, action, target, detail, created_at) VALUES (?, 'visitor.note', ?, '', ?)`, adminUser, "visitor:"+visitorID, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, visitorID)
}

// ---- Data deletion ----------------------------------------------------------

// DeleteAccount removes personal identity data. Public comments are kept but
// detached from the identity (treated like legacy anonymous content) so reply
// threads stay intact; the caller decides whether this is a self-service or
// admin action and logs it.
func (s *Service) DeleteAccount(ctx context.Context, visitorID string) error {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	v, err := getByIDTx(ctx, tx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE comments SET visitor_id = NULL, author_role = 'legacy',
			nickname = COALESCE(NULLIF(nickname, ''), ?)
		WHERE visitor_id = ?`, v.DisplayName, visitorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM comment_likes WHERE visitor_id = ?`, visitorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE email_jobs SET status = 'cancelled', last_error = 'visitor_deleted', updated_at = ? WHERE visitor_id = ? AND status = 'queued'`, now, visitorID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM visitor_accounts WHERE id = ?`, visitorID); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- Signed unsubscribe tokens ----------------------------------------------

func (s *Service) sign(payload string) string {
	mac := hmac.New(sha256.New, s.unsubKey)
	mac.Write([]byte("billw-unsub-v1|" + payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:18])
}

// UnsubscribeToken builds an unforgeable token for a preference scope.
// kind is one of thread, article, all, prefs.
func (s *Service) UnsubscribeToken(kind, visitorID, target string) string {
	payload := kind + "|" + visitorID + "|" + target
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))
	return encoded + "." + s.sign(payload)
}

// ParseUnsubscribeToken verifies the signature and returns its claims.
func (s *Service) ParseUnsubscribeToken(token string) (kind, visitorID, target string, ok bool) {
	if len(token) > 600 {
		return "", "", "", false
	}
	encoded, sig, found := strings.Cut(token, ".")
	if !found || encoded == "" || sig == "" {
		return "", "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) > 400 {
		return "", "", "", false
	}
	payload := string(raw)
	expected := s.sign(payload)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return "", "", "", false
	}
	parts := strings.SplitN(payload, "|", 3)
	if len(parts) != 3 {
		return "", "", "", false
	}
	switch parts[0] {
	case UnsubThread, UnsubArticle, UnsubAll, UnsubPrefs:
	default:
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// UnsubscribeLink returns an absolute API URL that shows a confirmation page.
func (s *Service) UnsubscribeLink(kind, visitorID, target string) string {
	return s.PublicBase + "/v1/unsubscribe?token=" + s.UnsubscribeToken(kind, visitorID, target)
}

// ApplyUnsubscribe persists the requested preference change and cancels any
// queued optional notifications that are no longer wanted. It never deletes
// identity, comments or verification status.
func (s *Service) ApplyUnsubscribe(ctx context.Context, kind, visitorID, target string) error {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM visitor_accounts WHERE id = ?`, visitorID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	switch kind {
	case UnsubThread:
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO thread_mutes (visitor_id, thread_key, created_at) VALUES (?, ?, ?)`, visitorID, target, now); err != nil {
			return err
		}
	case UnsubArticle:
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET notify_replies = 0, notify_moderation = 0, updated_at = ? WHERE id = ?`, now, visitorID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO article_mutes (visitor_id, article_id, created_at) VALUES (?, ?, ?)`, visitorID, target, now); err != nil {
			return err
		}
	case UnsubAll:
		if _, err := tx.ExecContext(ctx, `UPDATE visitor_accounts SET notify_replies = 0, notify_likes = 0, notify_moderation = 0, notify_account = 0, notify_all_paused = 1, updated_at = ? WHERE id = ?`, now, visitorID); err != nil {
			return err
		}
	case UnsubPrefs:
		// The preferences form posts explicit flags handled by UpdatePrefs; no-op here.
		return tx.Commit()
	default:
		return ErrInvalidToken
	}
	if s.Mailer != nil {
		if err := s.Mailer.CancelOptional(ctx, tx, visitorID, kind, target); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) UnmuteThread(ctx context.Context, visitorID, threadKey string) error {
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM thread_mutes WHERE visitor_id = ? AND thread_key = ?`, visitorID, threadKey)
	return err
}

func (s *Service) UnmuteArticle(ctx context.Context, visitorID, articleID string) error {
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM article_mutes WHERE visitor_id = ? AND article_id = ?`, visitorID, articleID)
	return err
}

// CanNotify checks live preferences, thread/article mutes and the suppression
// list. It is evaluated again right before an optional notification is sent.
func (s *Service) CanNotify(ctx context.Context, visitorID, category, threadKey, articleID string) (bool, error) {
	if visitorID == "" {
		return false, nil
	}
	v, err := s.GetByID(ctx, visitorID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if v.DisabledAt != 0 || v.EmailVerifiedAt == 0 {
		return false, nil
	}
	if v.Prefs.AllPaused {
		return false, nil
	}
	switch category {
	case "reply":
		if !v.Prefs.Replies {
			return false, nil
		}
	case "like":
		if !v.Prefs.Likes {
			return false, nil
		}
	case "moderation":
		if !v.Prefs.Moderation {
			return false, nil
		}
	case "account":
		if !v.Prefs.Account {
			return false, nil
		}
	default:
		return false, nil
	}
	if threadKey != "" {
		var muted int
		err := s.Store.R.QueryRowContext(ctx, `SELECT 1 FROM thread_mutes WHERE visitor_id = ? AND thread_key = ?`, visitorID, threadKey).Scan(&muted)
		if err == nil {
			return false, nil
		}
	}
	if articleID != "" && (category == "reply" || category == "moderation") {
		var muted int
		err := s.Store.R.QueryRowContext(ctx, `SELECT 1 FROM article_mutes WHERE visitor_id = ? AND article_id = ?`, visitorID, articleID).Scan(&muted)
		if err == nil {
			return false, nil
		}
	}
	return true, nil
}
