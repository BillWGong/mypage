package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/BillWGong/mypage/backend/internal/db"
)

var ErrInvalidCredentials = errors.New("invalid credentials")
var ErrNoSession = errors.New("no session")

const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 2
	argonKeyLen  = 32
	saltLen      = 16
	// MinPasswordLength is deliberately low so the site owner can pick a short
	// password if they want; login rate limiting still applies.
	MinPasswordLength = 6
)

// HashPassword encodes a password using Argon2id with a random salt.
func HashPassword(password string) (string, error) {
	if len(password) < MinPasswordLength {
		return "", errors.New("password must be at least 6 characters")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword performs a constant-time Argon2id verification.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	key := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(key, expected) == 1
}

var (
	dummyOnce sync.Once
	dummyHash string
)

func dummy() string {
	dummyOnce.Do(func() {
		// Fixed salt so verification cost is paid even for unknown usernames.
		key := argon2.IDKey([]byte("dummy-password-for-timing"), make([]byte, saltLen), argonTime, argonMemory, argonThreads, argonKeyLen)
		dummyHash = fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
			base64.RawStdEncoding.EncodeToString(make([]byte, saltLen)),
			base64.RawStdEncoding.EncodeToString(key))
	})
	return dummyHash
}

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

type User struct {
	ID       int64
	Username string
}

type Session struct {
	TokenHash string
	CSRF      string
	User      User
	ExpiresAt int64
	LastSeen  int64
}

type Service struct {
	Store *db.Store
	TTL   time.Duration
	Now   func() time.Time
}

func New(store *db.Store, ttl time.Duration) *Service {
	return &Service{Store: store, TTL: ttl, Now: time.Now}
}

// SetPassword creates or updates an admin account and invalidates its sessions.
func (s *Service) SetPassword(ctx context.Context, username, password string) error {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 64 {
		return errors.New("invalid username")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO admin_users (username, password_hash, created_at, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET password_hash = excluded.password_hash, updated_at = excluded.updated_at`,
		username, hash, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE user_id IN (SELECT id FROM admin_users WHERE username = ?)`, username); err != nil {
		return err
	}
	return tx.Commit()
}

// SetCredentials renames an existing admin account and sets a new password in
// one transaction, invalidating all of its sessions.
func (s *Service) SetCredentials(ctx context.Context, currentUsername, newUsername, password string) error {
	currentUsername = strings.TrimSpace(currentUsername)
	newUsername = strings.TrimSpace(newUsername)
	if newUsername == "" || len(newUsername) > 64 {
		return errors.New("invalid username")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM admin_users WHERE username = ?`, currentUsername).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("admin user %q not found", currentUsername)
		}
		return err
	}
	var conflict int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users WHERE username = ? AND id <> ?`, newUsername, id).Scan(&conflict); err != nil {
		return err
	}
	if conflict > 0 {
		return fmt.Errorf("username %q already exists", newUsername)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE admin_users SET username = ?, password_hash = ?, updated_at = ? WHERE id = ?`, newUsername, hash, now, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE user_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Authenticate verifies credentials and returns the admin user.
func (s *Service) Authenticate(ctx context.Context, username, password string) (*User, error) {
	var id int64
	var storedHash string
	err := s.Store.R.QueryRowContext(ctx, `SELECT id, password_hash FROM admin_users WHERE username = ?`, username).Scan(&id, &storedHash)
	if errors.Is(err, sql.ErrNoRows) {
		VerifyPassword(dummy(), password)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(storedHash, password) {
		return nil, ErrInvalidCredentials
	}
	return &User{ID: id, Username: username}, nil
}

// CreateSession issues a new opaque session token and CSRF token.
func (s *Service) CreateSession(ctx context.Context, userID int64) (token string, csrf string, expiresAt time.Time, err error) {
	token, err = randomToken(32)
	if err != nil {
		return "", "", time.Time{}, err
	}
	csrf, err = randomToken(32)
	if err != nil {
		return "", "", time.Time{}, err
	}
	now := s.Now()
	expiresAt = now.Add(s.TTL)
	if _, err := s.Store.W.ExecContext(ctx, `
		INSERT INTO admin_sessions (token_hash, user_id, csrf_token, created_at, expires_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		hashCode(token), userID, csrf, now.Unix(), expiresAt.Unix(), now.Unix()); err != nil {
		return "", "", time.Time{}, err
	}
	return token, csrf, expiresAt, nil
}

// GetSession resolves a session token; expired sessions are rejected.
func (s *Service) GetSession(ctx context.Context, token string) (*Session, error) {
	if token == "" {
		return nil, ErrNoSession
	}
	hash := hashCode(token)
	var sess Session
	var userID int64
	err := s.Store.R.QueryRowContext(ctx, `
		SELECT s.token_hash, s.csrf_token, s.expires_at, s.last_seen_at, u.id, u.username
		FROM admin_sessions s JOIN admin_users u ON u.id = s.user_id
		WHERE s.token_hash = ?`, hash).Scan(&sess.TokenHash, &sess.CSRF, &sess.ExpiresAt, &sess.LastSeen, &userID, &sess.User.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	sess.User.ID = userID
	now := s.Now().Unix()
	if now >= sess.ExpiresAt {
		_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hash)
		return nil, ErrNoSession
	}
	if now-sess.LastSeen > 60 {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE admin_sessions SET last_seen_at = ? WHERE token_hash = ?`, now, hash)
		sess.LastSeen = now
	}
	return &sess, nil
}

func (s *Service) DeleteSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hashCode(token))
	return err
}

func (s *Service) DeleteOtherSessions(ctx context.Context, userID int64, keepTokenHash string) error {
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM admin_sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepTokenHash)
	return err
}

func (s *Service) DeleteAllSessions(ctx context.Context, userID int64) error {
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM admin_sessions WHERE user_id = ?`, userID)
	return err
}

func (s *Service) UpdatePassword(ctx context.Context, userID int64, newPassword string) error {
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.Store.W.ExecContext(ctx, `UPDATE admin_users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, s.Now().Unix(), userID)
	return err
}

func (s *Service) GetPasswordHash(ctx context.Context, userID int64) (string, error) {
	var hash string
	err := s.Store.R.QueryRowContext(ctx, `SELECT password_hash FROM admin_users WHERE id = ?`, userID).Scan(&hash)
	return hash, err
}

func (s *Service) HasUser(ctx context.Context, username string) (bool, error) {
	var count int
	err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users WHERE username = ?`, username).Scan(&count)
	return count > 0, err
}

func (s *Service) PruneExpiredSessions(ctx context.Context) (int64, error) {
	res, err := s.Store.W.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, s.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
