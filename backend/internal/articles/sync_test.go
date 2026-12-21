package articles

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BillWGong/mypage/backend/internal/db"
)

func TestSyncUpsertsMetadata(t *testing.T) {
	payload := `{"essays":[{"id":"hong-kong-to-seoul","editions":[
		{"language":"en","title":"Moving nine sites","url":"https://www.billw.top/essays/hong-kong-to-seoul","publishedAt":"2026-12-20"},
		{"language":"zh-CN","title":"从香港到首尔","url":"https://www.billw.top/essays/hong-kong-to-seoul/zh","publishedAt":"2026-12-20"}
	]}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()

	store, err := db.Open(t.TempDir() + "/articles.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	syncer := New(store, server.URL)
	if err := syncer.Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var enTitle, zhTitle string
	if err := store.R.QueryRow(`SELECT title FROM article_editions WHERE article_id = 'hong-kong-to-seoul' AND language = 'en'`).Scan(&enTitle); err != nil {
		t.Fatal(err)
	}
	if err := store.R.QueryRow(`SELECT title FROM article_editions WHERE article_id = 'hong-kong-to-seoul' AND language = 'zh'`).Scan(&zhTitle); err != nil {
		t.Fatal(err)
	}
	if enTitle != "Moving nine sites" || zhTitle != "从香港到首尔" {
		t.Fatalf("titles en=%q zh=%q", enTitle, zhTitle)
	}
	var articleCount int
	if err := store.R.QueryRow(`SELECT COUNT(*) FROM articles`).Scan(&articleCount); err != nil || articleCount != 1 {
		t.Fatalf("article count = %d err=%v", articleCount, err)
	}
	lastAt, lastErr := syncer.Status()
	if lastAt.IsZero() || lastErr != "" {
		t.Fatalf("status lastAt=%v err=%q", lastAt, lastErr)
	}

	// A failing sync keeps previous metadata.
	server.Close()
	if err := syncer.Sync(context.Background()); err == nil {
		t.Fatal("expected sync failure")
	}
	if err := store.R.QueryRow(`SELECT title FROM article_editions WHERE article_id = 'hong-kong-to-seoul' AND language = 'en'`).Scan(&enTitle); err != nil || enTitle != "Moving nine sites" {
		t.Fatalf("metadata lost after failed sync: %q %v", enTitle, err)
	}
}
