package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store owns the write pool (single connection, serialising writes) and a
// read-only pool used for concurrent queries.
type Store struct {
	W    *sql.DB
	R    *sql.DB
	Path string
}

func dsn(path, query string) string {
	u := url.URL{Scheme: "file", Path: path, RawQuery: query}
	// url.URL encodes the leading slash of an absolute path as expected by SQLite URI filenames.
	return u.String()
}

// Open creates the database file if needed and returns a Store. The caller must
// run Migrate before serving traffic.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	writerDSN := dsn(path,
		"mode=rwc&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)")
	writer, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	if err := writer.Ping(); err != nil {
		writer.Close()
		return nil, fmt.Errorf("ping writer: %w", err)
	}
	readerDSN := dsn(path, "mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(ON)&_pragma=cache_size(-4000)")
	reader, err := sql.Open("sqlite", readerDSN)
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("open reader: %w", err)
	}
	reader.SetMaxOpenConns(4)
	reader.SetMaxIdleConns(4)
	if err := reader.Ping(); err != nil {
		writer.Close()
		return nil, fmt.Errorf("ping reader: %w", err)
	}
	return &Store{W: writer, R: reader, Path: path}, nil
}

// Close checkpoints the WAL and closes both pools.
func (s *Store) Close() error {
	ctx := context.Background()
	if s.W != nil {
		_, _ = s.W.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	}
	var firstErr error
	if s.R != nil {
		if err := s.R.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.W != nil {
		if err := s.W.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	var list []migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(entry.Name(), "_")
		if !ok {
			return nil, fmt.Errorf("migration %s: missing version prefix", entry.Name())
		}
		version, err := strconv.Atoi(prefix)
		if err != nil {
			return nil, fmt.Errorf("migration %s: invalid version prefix", entry.Name())
		}
		raw, err := migrationFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return nil, err
		}
		list = append(list, migration{version: version, name: entry.Name(), sql: string(raw)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].version < list[j].version })
	return list, nil
}

// ExpectedVersion returns the schema version required by this binary.
func ExpectedVersion() (int, error) {
	list, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, fmt.Errorf("no migrations embedded")
	}
	return list[len(list)-1].version, nil
}

// Migrate applies pending migrations in order. Each migration runs in its own
// transaction and is recorded in schema_migrations.
func Migrate(ctx context.Context, store *Store) (applied int, err error) {
	if _, err := store.W.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return 0, fmt.Errorf("create schema_migrations: %w", err)
	}
	list, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	rows, err := store.W.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return 0, fmt.Errorf("read schema_migrations: %w", err)
	}
	done := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return 0, err
		}
		done[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, m := range list {
		if done[m.version] {
			continue
		}
		tx, err := store.W.BeginTx(ctx, nil)
		if err != nil {
			return applied, err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, unixepoch())`, m.version); err != nil {
			tx.Rollback()
			return applied, fmt.Errorf("record migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return applied, fmt.Errorf("commit migration %s: %w", m.name, err)
		}
		applied++
	}
	return applied, nil
}

// SchemaVersion returns the highest applied migration version.
func SchemaVersion(ctx context.Context, store *Store) (int, error) {
	var version sql.NullInt64
	if err := store.R.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, err
	}
	if !version.Valid {
		return 0, nil
	}
	return int(version.Int64), nil
}
