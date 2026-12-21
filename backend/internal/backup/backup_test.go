package backup

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/analytics"
	"github.com/BillWGong/mypage/backend/internal/db"
)

func newStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/live.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBackupIsConsistentUnderWALWritesAndRestorable(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	dir := t.TempDir()
	loc, _ := time.LoadLocation("Asia/Shanghai")
	svc := analytics.New(store, []byte("backup-test-pepper-0123456789"), loc)
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"

	// Seed one row synchronously, then keep writing concurrently with the backup.
	now := time.Now()
	if _, apiErr := svc.Ingest(ctx, svc.HashVisitor("visitor-backup-seed01"), analytics.PageViewInput{
		EventID: uuidFor(999999), Path: "/", Language: "en", Navigation: "load",
	}, ua); apiErr != nil {
		t.Fatalf("seed ingest: %v", apiErr)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		paths := []string{"/", "/essays", "/guestbook", "/privacy"}
		for i := 1; i <= 300; i++ {
			select {
			case <-stop:
				return
			default:
			}
			eid := uuidFor(i)
			visitor := svc.HashVisitor("visitor-backup-" + fmt.Sprintf("%04d", i))
			_, _ = svc.Ingest(ctx, visitor, analytics.PageViewInput{
				EventID: eid, Path: paths[i%len(paths)], Language: "en", Navigation: "load",
			}, ua)
			time.Sleep(100 * time.Microsecond)
		}
	}()
	time.Sleep(5 * time.Millisecond)
	info, err := Create(ctx, store, dir, "test", now)
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}
	close(stop)
	wg.Wait()
	if info.Integrity != "ok" {
		t.Fatalf("integrity = %q", info.Integrity)
	}
	if stat, err := os.Stat(info.Path); err != nil || stat.Size() == 0 {
		t.Fatalf("backup file missing: %v", err)
	}

	// Restore into a fresh file and verify contents are readable and coherent.
	restoredPath := filepath.Join(t.TempDir(), "restored.db")
	data, err := os.ReadFile(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(restoredPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := db.Open(restoredPath)
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer restored.Close()
	var pv, uv int64
	if err := restored.R.QueryRow(`SELECT pv, uv FROM site_totals WHERE id = 1`).Scan(&pv, &uv); err != nil {
		t.Fatalf("query restored: %v", err)
	}
	if pv == 0 {
		t.Fatalf("restored snapshot unexpectedly empty")
	}
	if uv > pv {
		t.Fatalf("restored snapshot incoherent: pv=%d uv=%d", pv, uv)
	}
	// The backup taken mid-flight must satisfy rollup consistency itself.
	var rawCount, rollupCount int64
	_ = restored.R.QueryRow(`SELECT COUNT(*) FROM page_views`).Scan(&rawCount)
	_ = restored.R.QueryRow(`SELECT COALESCE(SUM(pv), 0) FROM daily_site`).Scan(&rollupCount)
	if rawCount != rollupCount {
		t.Fatalf("backup inconsistent: raw=%d rollup=%d", rawCount, rollupCount)
	}
	var check string
	if err := restored.R.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Fatalf("restored integrity = %q err=%v", check, err)
	}
}

func TestBackupRetentionAndRawPrune(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	dir := t.TempDir()
	base := time.Date(2026, 12, 1, 3, 45, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		if _, err := Create(ctx, store, dir, "", base.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatalf("create backup %d: %v", i, err)
		}
	}
	list, err := List(dir)
	if err != nil || len(list) != 4 {
		t.Fatalf("list = %d err=%v", len(list), err)
	}
	removed, err := Prune(dir, 2)
	if err != nil || len(removed) != 2 {
		t.Fatalf("prune removed=%d err=%v", len(removed), err)
	}
	list, _ = List(dir)
	if len(list) != 2 {
		t.Fatalf("after prune count = %d", len(list))
	}
	if _, err := Create(ctx, store, dir, "bad tag!", time.Now()); err == nil {
		t.Fatalf("invalid tag should fail")
	}

	// Raw pruning keeps aggregates.
	if _, err := store.W.Exec(`INSERT INTO page_views (event_id, visitor_key, path, page_type, language, channel, created_at, day)
		VALUES ('e1', 'v1', '/', 'home', 'en', 'direct', 1, '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.W.Exec(`INSERT INTO daily_site (day, pv, uv) VALUES ('2026-01-01', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	pruned, err := PruneRaw(ctx, store, "2026-06-01", time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if pruned["page_views"] != 1 {
		t.Fatalf("pruned page_views = %d", pruned["page_views"])
	}
	var rawLeft int
	_ = store.R.QueryRow(`SELECT COUNT(*) FROM page_views WHERE day = '2026-01-01'`).Scan(&rawLeft)
	if rawLeft != 0 {
		t.Fatalf("raw rows remain: %d", rawLeft)
	}
	var aggPV int64
	if err := store.R.QueryRow(`SELECT pv FROM daily_site WHERE day = '2026-01-01'`).Scan(&aggPV); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if aggPV != 1 {
		t.Fatalf("aggregate lost after prune: %d", aggPV)
	}
}

func uuidFor(i int) string {
	const hex = "0123456789abcdef"
	buf := []byte("00000000-0000-4000-8000-000000000000")
	put := func(pos, width, value int) {
		for j := 0; j < width; j++ {
			buf[pos+width-1-j] = hex[value&0xf]
			value >>= 4
		}
	}
	put(0, 8, i)
	put(9, 4, i*7919)
	put(14, 4, 0x4000|(i&0xfff))
	put(19, 4, 0x8000|(i&0x3fff))
	put(24, 12, i*104729+7)
	return string(buf)
}
