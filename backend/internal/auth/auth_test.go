package auth

import (
	"context"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
)

func newStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(hash, "correct horse battery") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong password") {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword("not-a-hash", "anything") {
		t.Fatal("malformed hash accepted")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	hash2, _ := HashPassword("correct horse battery")
	if hash == hash2 {
		t.Fatal("hashes must use random salts")
	}
}

func TestSessionsAndPasswordReset(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	now := time.Unix(1_800_000_000, 0)
	svc := New(store, time.Hour)
	svc.Now = func() time.Time { return now }
	if err := svc.SetPassword(ctx, "admin", "initial-password-1"); err != nil {
		t.Fatal(err)
	}
	user, err := svc.Authenticate(ctx, "admin", "initial-password-1")
	if err != nil || user.Username != "admin" {
		t.Fatalf("authenticate: %v %v", user, err)
	}
	if _, err := svc.Authenticate(ctx, "admin", "wrong-password"); err != ErrInvalidCredentials {
		t.Fatalf("expected invalid credentials, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, "missing", "whatever"); err != ErrInvalidCredentials {
		t.Fatalf("expected invalid credentials for missing user, got %v", err)
	}
	token, csrf, _, err := svc.CreateSession(ctx, user.ID)
	if err != nil || token == "" || csrf == "" {
		t.Fatalf("create session: %v", err)
	}
	sess, err := svc.GetSession(ctx, token)
	if err != nil || sess.User.Username != "admin" || sess.CSRF != csrf {
		t.Fatalf("get session: %+v %v", sess, err)
	}
	// Expired sessions are rejected.
	now = now.Add(2 * time.Hour)
	if _, err := svc.GetSession(ctx, token); err != ErrNoSession {
		t.Fatalf("expected expired session rejection, got %v", err)
	}
}

func TestShortPasswordAndRename(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	svc := New(store, time.Hour)
	if err := svc.SetPassword(ctx, "admin", "initial-password-1"); err != nil {
		t.Fatal(err)
	}
	user, _ := svc.Authenticate(ctx, "admin", "initial-password-1")
	token, _, _, _ := svc.CreateSession(ctx, user.ID)
	if err := svc.SetCredentials(ctx, "admin", "114514", "1919180"); err != nil {
		t.Fatalf("set credentials: %v", err)
	}
	if _, err := svc.GetSession(ctx, token); err != ErrNoSession {
		t.Fatalf("sessions should be invalidated after rename, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, "admin", "initial-password-1"); err != ErrInvalidCredentials {
		t.Fatalf("old username should fail, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, "114514", "1919180"); err != nil {
		t.Fatalf("new short password should authenticate: %v", err)
	}
	if _, err := HashPassword("1919"); err == nil {
		t.Fatal("passwords shorter than 6 characters should be rejected")
	}
	if err := svc.SetCredentials(ctx, "missing", "someone", "123456"); err == nil {
		t.Fatal("renaming a missing user should fail")
	}
}

func TestPasswordChangeInvalidatesSessions(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	svc := New(store, time.Hour)
	if err := svc.SetPassword(ctx, "admin", "initial-password-1"); err != nil {
		t.Fatal(err)
	}
	user, _ := svc.Authenticate(ctx, "admin", "initial-password-1")
	token, _, _, _ := svc.CreateSession(ctx, user.ID)
	if err := svc.SetPassword(ctx, "admin", "new-password-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetSession(ctx, token); err != ErrNoSession {
		t.Fatalf("sessions should be invalidated after password change, got %v", err)
	}
	if _, err := svc.Authenticate(ctx, "admin", "initial-password-1"); err != ErrInvalidCredentials {
		t.Fatalf("old password should fail")
	}
}
