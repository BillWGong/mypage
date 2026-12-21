package analytics

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
)

const (
	// ShortWindow deduplicates identical (visitor, path) views such as
	// double mounts or rapid refreshes.
	ShortWindow = 5 * time.Second
	// CacheTTL bounds staleness of public aggregate endpoints.
	CacheTTL = 30 * time.Second
)

type Service struct {
	Store  *db.Store
	Pepper []byte
	Loc    *time.Location
	Now    func() time.Time

	mu      sync.Mutex
	site    *siteCache
	article map[string]*articleCache
}

type siteCache struct {
	at  time.Time
	val SiteStats
}

type articleCache struct {
	at  time.Time
	val ArticleStats
}

func New(store *db.Store, pepper []byte, loc *time.Location) *Service {
	return &Service{
		Store:   store,
		Pepper:  pepper,
		Loc:     loc,
		Now:     time.Now,
		article: make(map[string]*articleCache),
	}
}

// HashVisitor returns the pseudonymous visitor key stored in the database.
func (s *Service) HashVisitor(visitorID string) string {
	mac := hmac.New(sha256.New, s.Pepper)
	mac.Write([]byte(visitorID))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) Day(t time.Time) string {
	return t.In(s.Loc).Format("2006-01-02")
}

// PageViewInput is the JSON payload accepted by POST /v1/events/pageview.
type PageViewInput struct {
	EventID      string `json:"eventId"`
	Path         string `json:"path"`
	ArticleID    string `json:"articleId"`
	Language     string `json:"language"`
	Navigation   string `json:"navigation"`
	ReferrerHost string `json:"referrerHost"`
}

type IngestResult struct {
	Recorded  bool
	Duplicate bool
	Ignored   bool
}

type validatedView struct {
	eventID      string
	info         PageInfo
	articleID    sql.NullString
	channel      string
	referrerHost sql.NullString
}

func validatePageView(in PageViewInput) (validatedView, *httpx.APIError) {
	var out validatedView
	if !httpx.ValidUUID(in.EventID) {
		return out, httpx.BadRequest("eventId must be a UUID.")
	}
	info, ok := ClassifyPath(in.Path)
	if !ok {
		return out, httpx.BadRequest("Unknown page path.")
	}
	if in.Language != info.Language {
		return out, httpx.BadRequest("Language does not match the page path.")
	}
	if in.Navigation != "load" && in.Navigation != "spa" {
		return out, httpx.BadRequest("navigation must be load or spa.")
	}
	if info.PageType == "essay" {
		if !validArticleID(in.ArticleID) {
			return out, httpx.BadRequest("articleId is required for essay pages.")
		}
		out.articleID = sql.NullString{String: in.ArticleID, Valid: true}
	} else if in.ArticleID != "" {
		return out, httpx.BadRequest("articleId is only allowed on essay pages.")
	}
	channel := ChannelInternal
	if in.Navigation == "load" {
		host := NormalizeReferrerHost(in.ReferrerHost)
		channel = ChannelForHost(host)
		if host != "" {
			out.referrerHost = sql.NullString{String: host, Valid: true}
		}
	} else if in.ReferrerHost != "" {
		return out, httpx.BadRequest("referrerHost is only allowed on load navigations.")
	}
	out.eventID = in.EventID
	out.info = info
	out.channel = channel
	return out, nil
}

// Ingest records a validated page view inside one write transaction, updating
// raw events and all rollups atomically.
func (s *Service) Ingest(ctx context.Context, visitorKey string, in PageViewInput, userAgent string) (IngestResult, *httpx.APIError) {
	view, apiErr := validatePageView(in)
	if apiErr != nil {
		return IngestResult{}, apiErr
	}
	if IsBotUA(userAgent) {
		return IngestResult{Ignored: true}, nil
	}
	now := s.Now()
	unix := now.Unix()
	day := s.Day(now)

	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM page_views WHERE event_id = ? LIMIT 1`, view.eventID).Scan(&exists)
	if err == nil {
		return IngestResult{Duplicate: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}

	recent := unix - int64(ShortWindow.Seconds())
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM page_views WHERE visitor_key = ? AND path = ? AND created_at >= ? LIMIT 1`,
		visitorKey, view.info.Path, recent).Scan(&exists)
	if err == nil {
		return IngestResult{Duplicate: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}

	var newVisitor int64
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO visitors (visitor_key, first_seen_at, last_seen_at) VALUES (?, ?, ?)`,
		visitorKey, unix, unix)
	if err != nil {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}
	if n, _ := res.RowsAffected(); n == 1 {
		newVisitor = 1
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE visitors SET last_seen_at = ? WHERE visitor_key = ?`, unix, visitorKey); err != nil {
			return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO page_views (event_id, visitor_key, path, page_type, article_id, language, channel, referrer_host, created_at, day)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		view.eventID, visitorKey, view.info.Path, view.info.PageType, view.articleID, view.info.Language,
		view.channel, view.referrerHost, unix, day); err != nil {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}

	var dailyUV int64
	res, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO daily_visitors (day, visitor_key) VALUES (?, ?)`, day, visitorKey)
	if err != nil {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}
	if n, _ := res.RowsAffected(); n == 1 {
		dailyUV = 1
	}

	stmts := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO site_totals (id, pv, uv) VALUES (1, 1, ?)
		  ON CONFLICT(id) DO UPDATE SET pv = pv + 1, uv = uv + excluded.uv`, []any{newVisitor}},
		{`INSERT INTO daily_site (day, pv, uv) VALUES (?, 1, ?)
		  ON CONFLICT(day) DO UPDATE SET pv = pv + 1, uv = uv + excluded.uv`, []any{day, dailyUV}},
		{`INSERT INTO daily_pages (day, path, pv) VALUES (?, ?, 1)
		  ON CONFLICT(day, path) DO UPDATE SET pv = pv + 1`, []any{day, view.info.Path}},
		{`INSERT INTO daily_sources (day, channel, pv) VALUES (?, ?, 1)
		  ON CONFLICT(day, channel) DO UPDATE SET pv = pv + 1`, []any{day, view.channel}},
		{`INSERT INTO daily_languages (day, language, pv) VALUES (?, ?, 1)
		  ON CONFLICT(day, language) DO UPDATE SET pv = pv + 1`, []any{day, view.info.Language}},
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
			return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
		}
	}

	if view.articleID.Valid {
		articleID := view.articleID.String
		var newArticleVisitor int64
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO article_visitors (article_id, visitor_key, first_seen_at) VALUES (?, ?, ?)`,
			articleID, visitorKey, unix)
		if err != nil {
			return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
		}
		if n, _ := res.RowsAffected(); n == 1 {
			newArticleVisitor = 1
		}
		articleStmts := []struct {
			query string
			args  []any
		}{
			{`INSERT INTO article_totals (article_id, pv, uv) VALUES (?, 1, ?)
			  ON CONFLICT(article_id) DO UPDATE SET pv = pv + 1, uv = uv + excluded.uv`, []any{articleID, newArticleVisitor}},
			{`INSERT INTO daily_articles (day, article_id, language, pv) VALUES (?, ?, ?, 1)
			  ON CONFLICT(day, article_id, language) DO UPDATE SET pv = pv + 1`, []any{day, articleID, view.info.Language}},
			{`INSERT OR IGNORE INTO daily_article_visitors (day, article_id, visitor_key) VALUES (?, ?, ?)`, []any{day, articleID, visitorKey}},
			{`INSERT INTO article_sources (article_id, channel, pv) VALUES (?, ?, 1)
			  ON CONFLICT(article_id, channel) DO UPDATE SET pv = pv + 1`, []any{articleID, view.channel}},
			{`INSERT INTO daily_article_sources (day, article_id, channel, pv) VALUES (?, ?, ?, 1)
			  ON CONFLICT(day, article_id, channel) DO UPDATE SET pv = pv + 1`, []any{day, articleID, view.channel}},
		}
		for _, stmt := range articleStmts {
			if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
				return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return IngestResult{}, httpx.Err(500, "internal_error", "Could not record view.")
	}
	return IngestResult{Recorded: true}, nil
}

// CountVisitorDay returns how many page views a visitor produced on the local day.
func (s *Service) CountVisitorDay(ctx context.Context, visitorKey string, t time.Time) (int, error) {
	local := t.In(s.Loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.Loc)
	end := start.AddDate(0, 0, 1)
	var count int
	err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM page_views WHERE visitor_key = ? AND created_at >= ? AND created_at < ?`,
		visitorKey, start.Unix(), end.Unix()).Scan(&count)
	return count, err
}

type SiteStats struct {
	PV        int64 `json:"pv"`
	UV        int64 `json:"uv"`
	UpdatedAt int64 `json:"updatedAt"`
}

func (s *Service) SiteStats(ctx context.Context) (SiteStats, error) {
	now := s.Now()
	s.mu.Lock()
	if s.site != nil && now.Sub(s.site.at) < CacheTTL {
		val := s.site.val
		s.mu.Unlock()
		return val, nil
	}
	s.mu.Unlock()

	var stats SiteStats
	err := s.Store.R.QueryRowContext(ctx, `SELECT pv, uv FROM site_totals WHERE id = 1`).Scan(&stats.PV, &stats.UV)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SiteStats{}, err
	}
	stats.UpdatedAt = now.Unix()
	s.mu.Lock()
	s.site = &siteCache{at: now, val: stats}
	s.mu.Unlock()
	return stats, nil
}

type ArticleStats struct {
	ArticleID string `json:"articleId"`
	PV        int64  `json:"pv"`
	UV        int64  `json:"uv"`
	Likes     int64  `json:"likes"`
	Comments  int64  `json:"comments"`
	UpdatedAt int64  `json:"updatedAt"`
}

func (s *Service) ArticleStats(ctx context.Context, articleID string) (ArticleStats, error) {
	now := s.Now()
	s.mu.Lock()
	if cached, ok := s.article[articleID]; ok && now.Sub(cached.at) < CacheTTL {
		val := cached.val
		s.mu.Unlock()
		return val, nil
	}
	s.mu.Unlock()

	stats := ArticleStats{ArticleID: articleID, UpdatedAt: now.Unix()}
	err := s.Store.R.QueryRowContext(ctx, `SELECT pv, uv FROM article_totals WHERE article_id = ?`, articleID).Scan(&stats.PV, &stats.UV)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ArticleStats{}, err
	}
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE article_id = ?`, articleID).Scan(&stats.Likes); err != nil {
		return ArticleStats{}, err
	}
	if err := s.Store.R.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM comments WHERE scope = 'article' AND article_id = ? AND status = 'published'`, articleID).Scan(&stats.Comments); err != nil {
		return ArticleStats{}, err
	}
	s.mu.Lock()
	if len(s.article) > 2000 {
		s.article = make(map[string]*articleCache)
	}
	s.article[articleID] = &articleCache{at: now, val: stats}
	s.mu.Unlock()
	return stats, nil
}

// InvalidateArticle clears cached aggregate counts after a like/comment change.
func (s *Service) InvalidateArticle(articleID string) {
	s.mu.Lock()
	delete(s.article, articleID)
	s.mu.Unlock()
}
