package articles

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
)

// Syncer periodically reads the public essays index so the admin backend can
// label article IDs without redeploying when content changes.
type Syncer struct {
	Store  *db.Store
	URL    string
	Client *http.Client
	Now    func() time.Time

	mu      sync.RWMutex
	lastAt  time.Time
	lastErr string
}

func New(store *db.Store, url string) *Syncer {
	return &Syncer{
		Store:  store,
		URL:    url,
		Client: &http.Client{Timeout: 10 * time.Second},
		Now:    time.Now,
	}
}

type indexPayload struct {
	Essays []struct {
		ID       string `json:"id"`
		Editions []struct {
			Language    string `json:"language"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			PublishedAt string `json:"publishedAt"`
		} `json:"editions"`
	} `json:"essays"`
}

func normalizeLanguage(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "zh", "zh-cn", "zh-hans":
		return "zh"
	case "en", "en-us", "en-gb":
		return "en"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// Sync fetches the essays index and upserts article metadata.
func (s *Syncer) Sync(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "billw-insights-sync/1.0")
	resp, err := s.Client.Do(req)
	if err != nil {
		s.record(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("unexpected status %d", resp.StatusCode)
		s.record(err)
		return err
	}
	var payload indexPayload
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&payload); err != nil {
		s.record(err)
		return err
	}
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		s.record(err)
		return err
	}
	defer tx.Rollback()
	for _, essay := range payload.Essays {
		id := strings.TrimSpace(essay.ID)
		if id == "" || len(id) > 80 || strings.ContainsAny(id, " \t\r\n'\"%") {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO articles (article_id, updated_at) VALUES (?, ?)
			ON CONFLICT(article_id) DO UPDATE SET updated_at = excluded.updated_at`, id, now); err != nil {
			s.record(err)
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM article_editions WHERE article_id = ?`, id); err != nil {
			s.record(err)
			return err
		}
		for _, edition := range essay.Editions {
			lang := normalizeLanguage(edition.Language)
			title := strings.TrimSpace(edition.Title)
			if lang == "" || title == "" || len(title) > 300 {
				continue
			}
			url := strings.TrimSpace(edition.URL)
			if len(url) > 500 {
				url = url[:500]
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO article_editions (article_id, language, title, url, published_at) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(article_id, language) DO UPDATE SET title = excluded.title, url = excluded.url, published_at = excluded.published_at`,
				id, lang, title, url, strings.TrimSpace(edition.PublishedAt)); err != nil {
				s.record(err)
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		s.record(err)
		return err
	}
	s.mu.Lock()
	s.lastAt = s.Now()
	s.lastErr = ""
	s.mu.Unlock()
	slog.Info("articles synced", "count", len(payload.Essays))
	return nil
}

func (s *Syncer) record(err error) {
	s.mu.Lock()
	s.lastErr = err.Error()
	s.mu.Unlock()
	slog.Warn("articles sync failed", "error", err.Error())
}

// Run performs an immediate sync and then repeats every interval until ctx ends.
func (s *Syncer) Run(ctx context.Context, interval time.Duration) {
	if err := s.Sync(ctx); err != nil {
		// Keep serving with cached metadata; retry on the next tick.
		_ = err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.Sync(ctx)
		}
	}
}

func (s *Syncer) Status() (lastSync time.Time, lastErr string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastAt, s.lastErr
}
