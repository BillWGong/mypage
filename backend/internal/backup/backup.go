package backup

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/BillWGong/mypage/backend/internal/db"
)

type Info struct {
	Name      string    `json:"name"`
	Path      string    `json:"-"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"modTime"`
	Integrity string    `json:"integrity,omitempty"`
}

var tagRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Create writes a consistent snapshot of the live database using VACUUM INTO,
// verifies it with PRAGMA integrity_check and atomically moves it into place.
func Create(ctx context.Context, store *db.Store, dir, tag string, now time.Time) (Info, error) {
	if tag != "" && !tagRe.MatchString(tag) {
		return Info{}, fmt.Errorf("invalid backup tag")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Info{}, fmt.Errorf("create backup dir: %w", err)
	}
	base := "insights-" + now.UTC().Format("20060102T150405Z")
	if tag != "" {
		base += "-" + tag
	}
	finalPath := filepath.Join(dir, base+".db")
	tmpPath := finalPath + ".tmp"
	_ = os.Remove(tmpPath)
	escaped := strings.ReplaceAll(tmpPath, "'", "''")
	if _, err := store.W.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return Info{}, fmt.Errorf("vacuum into: %w", err)
	}
	integrity, err := checkIntegrity(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return Info{}, fmt.Errorf("verify backup: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o640); err != nil {
		_ = os.Remove(tmpPath)
		return Info{}, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return Info{}, err
	}
	stat, err := os.Stat(finalPath)
	if err != nil {
		return Info{}, err
	}
	return Info{Name: base + ".db", Path: finalPath, Size: stat.Size(), ModTime: stat.ModTime(), Integrity: integrity}, nil
}

func checkIntegrity(path string) (string, error) {
	dsn := "file:" + path + "?mode=ro"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	rows, err := conn.Query(`PRAGMA integrity_check`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	result := strings.Join(lines, "; ")
	if result != "ok" {
		return result, fmt.Errorf("integrity check failed: %s", result)
	}
	return result, nil
}

// List returns backups sorted newest first.
func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if errorsIsNotExist(err) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "insights-") || !strings.HasSuffix(name, ".db") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{Name: name, Path: filepath.Join(dir, name), Size: info.Size(), ModTime: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].ModTime.After(out[j].ModTime)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

func errorsIsNotExist(err error) bool {
	return err != nil && os.IsNotExist(err)
}

// Prune deletes oldest backups beyond keep.
func Prune(dir string, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	list, err := List(dir)
	if err != nil {
		return nil, err
	}
	var removed []string
	for i := keep; i < len(list); i++ {
		if err := os.Remove(list[i].Path); err == nil {
			removed = append(removed, list[i].Name)
		}
	}
	return removed, nil
}

// PruneRaw removes raw events older than cutoffDay (YYYY-MM-DD) and expired
// sessions/security events while keeping all aggregate tables untouched.
func PruneRaw(ctx context.Context, store *db.Store, cutoffDay string, now int64) (map[string]int64, error) {
	results := map[string]int64{}
	tx, err := store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stmts := []struct {
		name string
		sql  string
		args []any
	}{
		{"page_views", `DELETE FROM page_views WHERE day < ?`, []any{cutoffDay}},
		{"like_events", `DELETE FROM like_events WHERE day < ?`, []any{cutoffDay}},
		{"security_events", `DELETE FROM security_events WHERE day < ?`, []any{cutoffDay}},
		{"admin_sessions", `DELETE FROM admin_sessions WHERE expires_at <= ?`, []any{now}},
	}
	for _, stmt := range stmts {
		res, err := tx.ExecContext(ctx, stmt.sql, stmt.args...)
		if err != nil {
			return nil, err
		}
		n, _ := res.RowsAffected()
		results[stmt.name] = n
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}
