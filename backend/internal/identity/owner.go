package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Owner mode lets the site owner post from the public site without sharing the
// admin session cookie across subdomains. Insights creates a short-lived,
// single-use grant code; the public site exchanges it for an HttpOnly owner
// session cookie that is scoped to the API host only.

// CreateOwnerGrant issues a one-time grant code bound to the authenticated
// admin user. Codes are stored hashed and expire quickly.
func (s *Service) CreateOwnerGrant(ctx context.Context, adminUser string) (string, int64, error) {
	code, err := randomToken(32)
	if err != nil {
		return "", 0, err
	}
	now := s.Now()
	expires := now.Add(s.OwnerGrantTTL).Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	_, _ = tx.ExecContext(ctx, `DELETE FROM owner_grants WHERE expires_at < ?`, now.Unix()-3600)
	if _, err := tx.ExecContext(ctx, `INSERT INTO owner_grants (code_hash, admin_user, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hashToken(code), adminUser, now.Unix(), expires); err != nil {
		return "", 0, err
	}
	if err := tx.Commit(); err != nil {
		return "", 0, err
	}
	return code, expires, nil
}

// ExchangeOwnerGrant consumes a grant code and creates an owner session.
func (s *Service) ExchangeOwnerGrant(ctx context.Context, code string) (token string, expiresAt int64, adminUser string, err error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > 200 {
		return "", 0, "", ErrInvalidToken
	}
	now := s.Now()
	nowUnix := now.Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, "", err
	}
	defer tx.Rollback()
	var admin string
	var expires int64
	var usedAt sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT admin_user, expires_at, used_at FROM owner_grants WHERE code_hash = ?`, hashToken(code)).
		Scan(&admin, &expires, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", ErrInvalidToken
	}
	if err != nil {
		return "", 0, "", err
	}
	if usedAt.Valid || nowUnix >= expires {
		return "", 0, "", ErrInvalidToken
	}
	res, err := tx.ExecContext(ctx, `UPDATE owner_grants SET used_at = ? WHERE code_hash = ? AND used_at IS NULL`, nowUnix, hashToken(code))
	if err != nil {
		return "", 0, "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", 0, "", ErrInvalidToken
	}
	token, err = randomToken(32)
	if err != nil {
		return "", 0, "", err
	}
	expiresAt = now.Add(s.OwnerTTL).Unix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO owner_sessions (token_hash, admin_user, created_at, expires_at, last_seen_at) VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), admin, nowUnix, expiresAt, nowUnix); err != nil {
		return "", 0, "", err
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM owner_sessions WHERE expires_at <= ?`, nowUnix)
	if err := tx.Commit(); err != nil {
		return "", 0, "", err
	}
	return token, expiresAt, admin, nil
}

// OwnerSession resolves an owner session token.
func (s *Service) OwnerSession(ctx context.Context, token string) (adminUser string, expiresAt int64, err error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", 0, ErrNoSession
	}
	hash := hashToken(token)
	var lastSeen int64
	err = s.Store.R.QueryRowContext(ctx, `SELECT admin_user, expires_at, last_seen_at FROM owner_sessions WHERE token_hash = ?`, hash).
		Scan(&adminUser, &expiresAt, &lastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNoSession
	}
	if err != nil {
		return "", 0, err
	}
	now := s.Now().Unix()
	if now >= expiresAt {
		_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM owner_sessions WHERE token_hash = ?`, hash)
		return "", 0, ErrNoSession
	}
	if now-lastSeen > 120 {
		_, _ = s.Store.W.ExecContext(ctx, `UPDATE owner_sessions SET last_seen_at = ? WHERE token_hash = ?`, now, hash)
	}
	return adminUser, expiresAt, nil
}

// DeleteOwnerSession removes an owner session (exit owner mode).
func (s *Service) DeleteOwnerSession(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	_, err := s.Store.W.ExecContext(ctx, `DELETE FROM owner_sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// PruneExpired removes stale identity rows.
func (s *Service) PruneExpired(ctx context.Context) {
	now := s.Now().Unix()
	_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM visitor_sessions WHERE expires_at <= ?`, now)
	_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM owner_sessions WHERE expires_at <= ?`, now)
	_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM owner_grants WHERE expires_at < ?`, now-3600)
	_, _ = s.Store.W.ExecContext(ctx, `DELETE FROM visitor_email_tokens WHERE created_at < ?`, now-int64((7*24*time.Hour).Seconds()))
}
