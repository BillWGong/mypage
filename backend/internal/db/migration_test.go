package db

import (
	"context"
	"strings"
	"testing"
)

// TestMigration0002PreservesLegacyData applies the v1 schema with legacy
// anonymous comments, admin replies and likes, then upgrades to v2 and checks
// that nothing is lost or wrongly attributed.
func TestMigration0002PreservesLegacyData(t *testing.T) {
	store, err := Open(t.TempDir() + "/legacy.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	ctx := context.Background()

	if _, err := store.W.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	raw, err := migrationFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.W.ExecContext(ctx, string(raw)); err != nil {
		t.Fatalf("apply v1: %v", err)
	}
	if _, err := store.W.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (1, unixepoch())`); err != nil {
		t.Fatal(err)
	}
	// Legacy data: anonymous comment, reply, admin reply ("BillW"), likes.
	if _, err := store.W.ExecContext(ctx, `
		INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, created_at, updated_at)
		VALUES ('article', 'legacy-article', 'en', 'vk1', 'Old Visitor', 'legacy body', '<p>legacy body</p>', '11111111-1111-4111-8111-111111111111', 'published', 0, 100, 100),
		       ('article', 'legacy-article', 'en', 'vk2', NULL, 'old reply', '<p>old reply</p>', '22222222-2222-4222-8222-222222222222', 'published', 0, 110, 110),
		       ('guestbook', NULL, 'en', 'admin', 'BillW', 'old admin reply', '<p>old admin reply</p>', '33333333-3333-4333-8333-333333333333', 'published', 1, 120, 120)`); err != nil {
		t.Fatalf("seed legacy comments: %v", err)
	}
	if _, err := store.W.ExecContext(ctx, `UPDATE comments SET parent_id = 1, reply_to_id = 1 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.W.ExecContext(ctx, `INSERT INTO likes (article_id, visitor_key, created_at) VALUES ('legacy-article', 'vk1', 100)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.W.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('owner_display_name', 'Should Not Overwrite')`); err != nil {
		t.Fatal(err)
	}

	applied, err := Migrate(ctx, store)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied = %d, want 1", applied)
	}
	version, err := SchemaVersion(ctx, store)
	if err != nil || version != 2 {
		t.Fatalf("version = %d err=%v", version, err)
	}

	rows, err := store.R.QueryContext(ctx, `SELECT id, visitor_id, author_role, pinned_at, is_admin FROM comments ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	roles := map[int64]string{}
	for rows.Next() {
		var id int64
		var visitorID *string
		var role string
		var pinnedAt *int64
		var isAdmin int
		if err := rows.Scan(&id, &visitorID, &role, &pinnedAt, &isAdmin); err != nil {
			t.Fatal(err)
		}
		if visitorID != nil {
			t.Fatalf("legacy comment %d was bound to a visitor account", id)
		}
		if pinnedAt != nil {
			t.Fatalf("legacy comment %d unexpectedly pinned", id)
		}
		roles[id] = role
	}
	if roles[1] != "legacy" || roles[2] != "legacy" || roles[3] != "owner" {
		t.Fatalf("roles = %v", roles)
	}
	var body, nickname string
	if err := store.R.QueryRowContext(ctx, `SELECT body, nickname FROM comments WHERE id = 3`).Scan(&body, &nickname); err != nil {
		t.Fatal(err)
	}
	if body != "old admin reply" || nickname != "BillW" {
		t.Fatalf("legacy admin reply altered: %q %q", body, nickname)
	}
	var likeCount int
	if err := store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes`).Scan(&likeCount); err != nil || likeCount != 1 {
		t.Fatalf("legacy likes lost: %d %v", likeCount, err)
	}
	var ownerName string
	if err := store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'owner_display_name'`).Scan(&ownerName); err != nil {
		t.Fatal(err)
	}
	if ownerName != "Should Not Overwrite" {
		t.Fatalf("existing setting overwritten: %q", ownerName)
	}
	// New tables exist.
	for _, table := range []string{"visitor_accounts", "visitor_sessions", "visitor_email_tokens", "comment_likes", "email_jobs", "mail_templates", "owner_sessions", "mail_contacts"} {
		var name string
		if err := store.R.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, table).Scan(&name); err != nil {
			t.Fatalf("missing table %s: %v", table, err)
		}
	}
	// Only one pinned comment per section is enforced by the partial unique index.
	if _, err := store.W.ExecContext(ctx, `UPDATE comments SET pinned_at = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.W.ExecContext(ctx, `UPDATE comments SET pinned_at = 2 WHERE id = 3`); err != nil {
		t.Fatalf("different section pin should be allowed: %v", err)
	}
	if _, err := store.W.ExecContext(ctx, `INSERT INTO comments (scope, article_id, language, visitor_key, body, body_html, client_token, status, created_at, updated_at, pinned_at)
		VALUES ('article', 'legacy-article', 'en', 'vk', 'x', '<p>x</p>', '44444444-4444-4444-8444-444444444444', 'published', 1, 1, 5)`); err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("second pinned comment in same section should violate unique index, got %v", err)
	}
}
