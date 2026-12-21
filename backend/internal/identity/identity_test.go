package identity

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/notify"
)

type captureMailer struct {
	verifications []string
	notices       []bool
	cancelled     []string
}

func (m *captureMailer) QueueVerification(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale, token string, pending *notify.PendingComment) error {
	m.verifications = append(m.verifications, token)
	return nil
}
func (m *captureMailer) QueueAccountNotice(ctx context.Context, tx *sql.Tx, visitorID, email, name, locale string, granted bool, note string) error {
	m.notices = append(m.notices, granted)
	return nil
}
func (m *captureMailer) CancelOptional(ctx context.Context, tx *sql.Tx, visitorID, scope, target string) error {
	m.cancelled = append(m.cancelled, scope+":"+target)
	return nil
}
func (m *captureMailer) QueueSubmissionReceived(context.Context, *sql.Tx, string, notify.CommentMail) error {
	return nil
}
func (m *captureMailer) QueueModerationApproved(context.Context, *sql.Tx, string, notify.CommentMail) error {
	return nil
}
func (m *captureMailer) QueueReply(context.Context, *sql.Tx, string, notify.CommentMail, bool) error {
	return nil
}
func (m *captureMailer) QueueCommentLike(context.Context, *sql.Tx, string, string, string, notify.CommentMail) error {
	return nil
}
func (m *captureMailer) CancelCommentLike(context.Context, *sql.Tx, string, int64, string) error {
	return nil
}

func newTestService(t *testing.T) (*Service, *captureMailer) {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/id.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	svc := New(store, loc, Options{
		SessionTTL: 24 * time.Hour, VerifyTTL: 30 * time.Minute,
		OwnerTTL: 12 * time.Hour, OwnerGrantTTL: 5 * time.Minute,
		SiteBase: "https://www.billw.top", PublicBase: "https://api.billw.top",
		UnsubKey: []byte("test-unsub-secret-0123456789abcdef"),
	})
	mail := &captureMailer{}
	svc.Mailer = mail
	return svc, mail
}

func TestNormalizeEmailAndDisplayName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"  Alice@Example.COM ", "alice@example.com", true},
		{"a.b+tag@sub.example.co", "a.b+tag@sub.example.co", true},
		{"not-an-email", "", false},
		{"a@b", "", false},
		{"a@b..c", "", false},
		{"<script>@x.com", "", false},
		{"a b@example.com", "", false},
		{strings.Repeat("a", 250) + "@x.com", "", false},
	}
	for _, c := range cases {
		got, ok := NormalizeEmail(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("NormalizeEmail(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
	if _, ok := NormalizeDisplayName("   \n "); ok {
		t.Fatal("blank display name accepted")
	}
	if name, ok := NormalizeDisplayName("  Alice\u0000  Smith "); !ok || name != "Alice Smith" {
		t.Fatalf("display name = %q,%v", name, ok)
	}
	if _, ok := NormalizeDisplayName(strings.Repeat("名", 25)); ok {
		t.Fatal("overlong display name accepted")
	}
}

func TestVerificationTokenSingleUseHashedAndExpiring(t *testing.T) {
	svc, mail := newTestService(t)
	ctx := context.Background()
	tx, _ := svc.Store.W.BeginTx(ctx, nil)
	v, req, err := svc.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", Prefs{Likes: true}, &notify.PendingComment{ID: 99, Scope: "guestbook", BodyPreview: "hi"})
	if err != nil || !req.Sent || len(mail.verifications) != 1 {
		t.Fatalf("request verification: err=%v req=%+v mails=%d", err, req, len(mail.verifications))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	raw := mail.verifications[0]
	if len(raw) < 32 {
		t.Fatalf("token too short: %d", len(raw))
	}
	// Database stores only a digest, never the raw token.
	var stored string
	if err := svc.Store.R.QueryRow(`SELECT token_hash FROM visitor_email_tokens WHERE visitor_id = ?`, v.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == raw || strings.Contains(stored, raw) {
		t.Fatal("raw verification token stored in database")
	}
	if stored != hashToken(raw) {
		t.Fatal("token is not stored as sha256 digest")
	}
	// Preview works and does not consume.
	preview, err := svc.PreviewToken(ctx, raw)
	if err != nil || preview.Email != "alice@example.com" || preview.DisplayName != "Alice" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	// First consume succeeds.
	res, err := svc.ConsumeToken(ctx, raw)
	if err != nil || res.Visitor.EmailVerifiedAt == 0 || !res.WasNewlyVerified || res.SessionToken == "" {
		t.Fatalf("consume: %+v %v", res, err)
	}
	// Replay fails.
	if _, err := svc.ConsumeToken(ctx, raw); err != ErrInvalidToken {
		t.Fatalf("replay should fail with invalid token, got %v", err)
	}
	// Session resolves, then logout deletes it.
	got, err := svc.SessionVisitor(ctx, res.SessionToken)
	if err != nil || got.ID != v.ID {
		t.Fatalf("session lookup: %+v %v", got, err)
	}
	if err := svc.DeleteSession(ctx, res.SessionToken); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SessionVisitor(ctx, res.SessionToken); err != ErrNoSession {
		t.Fatalf("session after logout: %v", err)
	}
	// Expired tokens are rejected.
	tx2, _ := svc.Store.W.BeginTx(ctx, nil)
	_, _, err = svc.RequestVerification(ctx, tx2, "bob@example.com", "Bob", "en", Prefs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx2.Commit()
	expiredToken := mail.verifications[len(mail.verifications)-1]
	if _, err := svc.Store.W.Exec(`UPDATE visitor_email_tokens SET expires_at = ? WHERE token_hash = ?`, svc.Now().Add(-time.Minute).Unix(), hashToken(expiredToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConsumeToken(ctx, expiredToken); err != ErrInvalidToken {
		t.Fatalf("expired token accepted: %v", err)
	}
	// Tampered token rejected.
	altered := raw[:len(raw)-1] + "X"
	if _, err := svc.PreviewToken(ctx, altered); err != ErrInvalidToken {
		t.Fatalf("tampered token accepted: %v", err)
	}
}

func TestVerificationThrottlingPreventsEmailBombing(t *testing.T) {
	svc, mail := newTestService(t)
	ctx := context.Background()
	send := func() {
		tx, _ := svc.Store.W.BeginTx(ctx, nil)
		_, _, err := svc.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", Prefs{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit()
	}
	send()
	send()
	send()
	send()
	if len(mail.verifications) != 1 {
		t.Fatalf("rapid requests should only send one email, sent %d", len(mail.verifications))
	}
	// Even after bypassing the in-memory limiter, the DB-backed limit holds.
	svc.verifyLimiter = newVerifyLimiter()
	svc.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	send()
	if len(mail.verifications) != 2 {
		t.Fatalf("expected second email after interval, got %d", len(mail.verifications))
	}
	send()
	if len(mail.verifications) != 2 {
		t.Fatalf("hourly DB limit not enforced, sent %d", len(mail.verifications))
	}
	svc.verifyLimiter = newVerifyLimiter()
	svc.Now = func() time.Time { return time.Now().Add(7 * time.Minute) }
	send()
	send()
	send()
	send()
	if len(mail.verifications) > MaxVerifyPerHour {
		t.Fatalf("hourly cap exceeded: %d", len(mail.verifications))
	}
}

func TestManualVerificationLifecycleAndAudit(t *testing.T) {
	svc, mail := newTestService(t)
	ctx := context.Background()
	tx, _ := svc.Store.W.BeginTx(ctx, nil)
	v, _, err := svc.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", Prefs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit()
	// Notices are only delivered to email-verified addresses.
	if _, err := svc.Store.W.Exec(`UPDATE visitor_accounts SET email_verified_at = ? WHERE id = ?`, svc.Now().Unix(), v.ID); err != nil {
		t.Fatal(err)
	}
	// Grant verification with a note.
	updated, err := svc.SetVerified(ctx, v.ID, true, "admin", "met at meetup")
	if err != nil || updated.VerifiedAt == 0 || updated.VerifiedBy != "admin" {
		t.Fatalf("grant: %+v %v", updated, err)
	}
	if len(mail.notices) != 1 || mail.notices[0] != true {
		t.Fatalf("grant notice not queued: %v", mail.notices)
	}
	// Idempotent grant does not create duplicate audit/notification.
	if _, err := svc.SetVerified(ctx, v.ID, true, "admin", ""); err != nil {
		t.Fatal(err)
	}
	if len(mail.notices) != 1 {
		t.Fatalf("duplicate grant queued another notice: %v", mail.notices)
	}
	// Revoke.
	updated, err = svc.SetVerified(ctx, v.ID, false, "admin", "requested")
	if err != nil || updated.VerifiedAt != 0 {
		t.Fatalf("revoke: %+v %v", updated, err)
	}
	if len(mail.notices) != 2 || mail.notices[1] != false {
		t.Fatalf("revoke notice not queued: %v", mail.notices)
	}
	hist, apiErr := svc.ListVerifications(ctx, 10)
	if apiErr != nil || len(hist) != 2 || hist[0].Action != "revoke" || hist[1].Action != "grant" {
		t.Fatalf("history: %+v %v", hist, apiErr)
	}
}

func TestSignedUnsubscribeTokensAndPrefs(t *testing.T) {
	svc, mail := newTestService(t)
	ctx := context.Background()
	tx, _ := svc.Store.W.BeginTx(ctx, nil)
	v, _, _ := svc.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", Prefs{}, nil)
	_ = tx.Commit()
	if _, err := svc.Store.W.Exec(`UPDATE visitor_accounts SET email_verified_at = ? WHERE id = ?`, svc.Now().Unix(), v.ID); err != nil {
		t.Fatal(err)
	}

	token := svc.UnsubscribeToken(UnsubThread, v.ID, "article:x:1")
	kind, visitorID, target, ok := svc.ParseUnsubscribeToken(token)
	if !ok || kind != UnsubThread || visitorID != v.ID || target != "article:x:1" {
		t.Fatalf("parse token: %s %s %s %v", kind, visitorID, target, ok)
	}
	// Tampered tokens must be rejected.
	if _, _, _, ok := svc.ParseUnsubscribeToken(token[:len(token)-2] + "AA"); ok {
		t.Fatal("tampered token accepted")
	}
	if _, _, _, ok := svc.ParseUnsubscribeToken("garbage"); ok {
		t.Fatal("garbage token accepted")
	}
	if _, _, _, ok := svc.ParseUnsubscribeToken(svc.UnsubscribeToken("evil", v.ID, "")); ok {
		t.Fatal("unknown kind accepted")
	}

	// Mute thread → CanNotify false only for that thread.
	_ = svc.UpdatePrefs(ctx, v.ID, Prefs{Replies: true, Likes: true}, "en", nil)
	if err := svc.ApplyUnsubscribe(ctx, UnsubThread, v.ID, "article:x:1"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := svc.CanNotify(ctx, v.ID, "reply", "article:x:1", "x"); ok {
		t.Fatal("muted thread should not notify")
	}
	if ok, _ := svc.CanNotify(ctx, v.ID, "reply", "article:x:2", "x"); !ok {
		t.Fatal("other thread should still notify")
	}
	if ok, _ := svc.CanNotify(ctx, v.ID, "like", "", ""); !ok {
		t.Fatal("likes should still notify")
	}
	if len(mail.cancelled) != 1 || mail.cancelled[0] != "thread:article:x:1" {
		t.Fatalf("cancel optional not requested: %v", mail.cancelled)
	}

	// Article unsubscribe clears reply/moderation prefs and mutes the article.
	_ = svc.UpdatePrefs(ctx, v.ID, Prefs{Replies: true, Moderation: true, Likes: true}, "en", nil)
	if err := svc.ApplyUnsubscribe(ctx, UnsubArticle, v.ID, "x"); err != nil {
		t.Fatal(err)
	}
	v2, _ := svc.GetByID(ctx, v.ID)
	if v2.Prefs.Replies || v2.Prefs.Moderation || !v2.Prefs.Likes {
		t.Fatalf("article unsubscribe prefs wrong: %+v", v2.Prefs)
	}

	// Unsubscribe all pauses and disables all optional categories.
	if err := svc.ApplyUnsubscribe(ctx, UnsubAll, v.ID, ""); err != nil {
		t.Fatal(err)
	}
	v3, _ := svc.GetByID(ctx, v.ID)
	if !v3.Prefs.AllPaused || v3.Prefs.Likes || v3.Prefs.Replies {
		t.Fatalf("all unsubscribe prefs wrong: %+v", v3.Prefs)
	}
	for _, cat := range []string{"reply", "like", "moderation", "account"} {
		if ok, _ := svc.CanNotify(ctx, v.ID, cat, "", ""); ok {
			t.Fatalf("category %s should be paused", cat)
		}
	}
	// Unsubscribe never deletes identity or verification.
	if _, err := svc.GetByID(ctx, v.ID); err != nil {
		t.Fatalf("visitor deleted by unsubscribe: %v", err)
	}
}

func TestOwnerGrantSingleUseAndSession(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	code, expires, err := svc.CreateOwnerGrant(ctx, "admin")
	if err != nil || code == "" || expires == 0 {
		t.Fatalf("create grant: %s %d %v", code, expires, err)
	}
	token, sessExpires, admin, err := svc.ExchangeOwnerGrant(ctx, code)
	if err != nil || token == "" || admin != "admin" || sessExpires == 0 {
		t.Fatalf("exchange: %v", err)
	}
	if _, _, _, err := svc.ExchangeOwnerGrant(ctx, code); err != ErrInvalidToken {
		t.Fatalf("grant reuse should fail: %v", err)
	}
	user, _, err := svc.OwnerSession(ctx, token)
	if err != nil || user != "admin" {
		t.Fatalf("owner session: %q %v", user, err)
	}
	if err := svc.DeleteOwnerSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.OwnerSession(ctx, token); err != ErrNoSession {
		t.Fatalf("owner session after logout: %v", err)
	}
	if _, _, _, err := svc.ExchangeOwnerGrant(ctx, "not-a-code"); err != ErrInvalidToken {
		t.Fatalf("garbage grant accepted: %v", err)
	}
}

func TestDeleteAccountAnonymizesPublicContent(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	tx, _ := svc.Store.W.BeginTx(ctx, nil)
	v, _, _ := svc.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", Prefs{}, nil)
	now := svc.Now().Unix()
	_, err := tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, visitor_id, author_role, created_at, updated_at)
		VALUES ('article', 'a', 'en', 'vk', 'Alice', 'hi', '<p>hi</p>', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'published', 0, ?, 'visitor', ?, ?)`, v.ID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tx.Exec(`INSERT INTO comment_likes (comment_id, visitor_id, created_at) VALUES (1, ?, ?)`, v.ID, now)
	_ = tx.Commit()
	if err := svc.DeleteAccount(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetByID(ctx, v.ID); err != ErrNotFound {
		t.Fatalf("account still exists: %v", err)
	}
	var role string
	var visitorID *string
	var nickname string
	if err := svc.Store.R.QueryRow(`SELECT author_role, visitor_id, nickname FROM comments WHERE id = 1`).Scan(&role, &visitorID, &nickname); err != nil {
		t.Fatal(err)
	}
	if role != "legacy" || visitorID != nil || nickname != "Alice" {
		t.Fatalf("comment not anonymized: %s %v %s", role, visitorID, nickname)
	}
	var likes int
	_ = svc.Store.R.QueryRow(`SELECT COUNT(*) FROM comment_likes`).Scan(&likes)
	if likes != 0 {
		t.Fatalf("likes not removed: %d", likes)
	}
}
