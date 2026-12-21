package seclog

import (
	"context"
	"log/slog"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
)

// Logger records aggregated security/anomaly counters. Subjects are never
// visitor keys, IP addresses or message bodies.
type Logger struct {
	Store *db.Store
	Loc   *time.Location
	Now   func() time.Time
}

func New(store *db.Store, loc *time.Location) *Logger {
	return &Logger{Store: store, Loc: loc, Now: time.Now}
}

func (l *Logger) Record(ctx context.Context, kind, subject string) {
	if l == nil || l.Store == nil {
		return
	}
	now := l.Now()
	day := now.In(l.Loc).Format("2006-01-02")
	if _, err := l.Store.W.ExecContext(ctx,
		`INSERT INTO security_events (kind, subject, day, created_at) VALUES (?, ?, ?, ?)`,
		kind, subject, day, now.Unix()); err != nil {
		slog.Warn("record security event failed", "kind", kind, "error", err.Error())
	}
}

// Prune removes events older than the cutoff day.
func (l *Logger) Prune(ctx context.Context, cutoffDay string) (int64, error) {
	res, err := l.Store.W.ExecContext(ctx, `DELETE FROM security_events WHERE day < ?`, cutoffDay)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
