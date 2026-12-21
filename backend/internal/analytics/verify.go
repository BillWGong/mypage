package analytics

import (
	"context"
	"fmt"
)

// Verify recomputes aggregates from raw events for retained days and compares
// them with the rollup tables. It returns human-readable mismatch descriptions.
func (s *Service) Verify(ctx context.Context) ([]string, error) {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	var siteTotalPV int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT pv FROM site_totals WHERE id = 1`).Scan(&siteTotalPV); err != nil {
		return nil, err
	}
	var dailySum int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COALESCE(SUM(pv), 0) FROM daily_site`).Scan(&dailySum); err != nil {
		return nil, err
	}
	if siteTotalPV != dailySum {
		add("site_totals.pv=%d but SUM(daily_site.pv)=%d", siteTotalPV, dailySum)
	}
	var visitors int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitors`).Scan(&visitors); err != nil {
		return nil, err
	}
	var siteTotalUV int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT uv FROM site_totals WHERE id = 1`).Scan(&siteTotalUV); err != nil {
		return nil, err
	}
	if siteTotalUV != visitors {
		add("site_totals.uv=%d but visitors=%d", siteTotalUV, visitors)
	}

	days, err := s.queryInt64Strings(ctx, `SELECT DISTINCT day FROM page_views ORDER BY day`)
	if err != nil {
		return nil, err
	}
	for _, day := range days {
		var rawPV, rawUV int64
		if err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT visitor_key) FROM page_views WHERE day = ?`, day).Scan(&rawPV, &rawUV); err != nil {
			return nil, err
		}
		var dailyPV, dailyUV int64
		err := s.Store.R.QueryRowContext(ctx, `SELECT pv, uv FROM daily_site WHERE day = ?`, day).Scan(&dailyPV, &dailyUV)
		if err != nil {
			add("day %s: missing daily_site row (raw pv=%d)", day, rawPV)
		} else if dailyPV != rawPV || dailyUV != rawUV {
			add("day %s: daily_site pv/uv=%d/%d but raw=%d/%d", day, dailyPV, dailyUV, rawPV, rawUV)
		}
		var dayVisitors int64
		_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM daily_visitors WHERE day = ?`, day).Scan(&dayVisitors)
		if dayVisitors != rawUV {
			add("day %s: daily_visitors=%d but raw distinct=%d", day, dayVisitors, rawUV)
		}
		if err := s.compareGroups(ctx, day, "daily_pages", "path", "pv",
			`SELECT path, COUNT(*) FROM page_views WHERE day = ? GROUP BY path`,
			`SELECT path, pv FROM daily_pages WHERE day = ?`, add); err != nil {
			return nil, err
		}
		if err := s.compareGroups(ctx, day, "daily_sources", "channel", "pv",
			`SELECT channel, COUNT(*) FROM page_views WHERE day = ? GROUP BY channel`,
			`SELECT channel, pv FROM daily_sources WHERE day = ?`, add); err != nil {
			return nil, err
		}
		if err := s.compareGroups(ctx, day, "daily_languages", "language", "pv",
			`SELECT language, COUNT(*) FROM page_views WHERE day = ? GROUP BY language`,
			`SELECT language, pv FROM daily_languages WHERE day = ?`, add); err != nil {
			return nil, err
		}
		if err := s.compareGroups(ctx, day, "daily_articles", "article_id||'/'||language", "pv",
			`SELECT article_id || '/' || language, COUNT(*) FROM page_views WHERE day = ? AND article_id IS NOT NULL GROUP BY article_id, language`,
			`SELECT article_id || '/' || language, pv FROM daily_articles WHERE day = ?`, add); err != nil {
			return nil, err
		}
		if err := s.compareGroups(ctx, day, "daily_article_visitors", "article_id", "uv",
			`SELECT article_id, COUNT(DISTINCT visitor_key) FROM page_views WHERE day = ? AND article_id IS NOT NULL GROUP BY article_id`,
			`SELECT article_id, COUNT(*) FROM daily_article_visitors WHERE day = ? GROUP BY article_id`, add); err != nil {
			return nil, err
		}
		if err := s.compareGroups(ctx, day, "daily_article_sources", "article_id||'/'||channel", "pv",
			`SELECT article_id || '/' || channel, COUNT(*) FROM page_views WHERE day = ? AND article_id IS NOT NULL GROUP BY article_id, channel`,
			`SELECT article_id || '/' || channel, pv FROM daily_article_sources WHERE day = ?`, add); err != nil {
			return nil, err
		}
	}

	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT t.article_id, t.pv, t.uv,
		       COALESCE((SELECT SUM(pv) FROM daily_articles d WHERE d.article_id = t.article_id), 0),
		       (SELECT COUNT(*) FROM article_visitors v WHERE v.article_id = t.article_id)
		FROM article_totals t`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var pv, uv, rollupPV, rollupUV int64
		if err := rows.Scan(&id, &pv, &uv, &rollupPV, &rollupUV); err != nil {
			return nil, err
		}
		if pv != rollupPV {
			add("article %s: article_totals.pv=%d but SUM(daily_articles.pv)=%d", id, pv, rollupPV)
		}
		if uv != rollupUV {
			add("article %s: article_totals.uv=%d but article_visitors=%d", id, uv, rollupUV)
		}
	}
	return problems, rows.Err()
}

func (s *Service) queryInt64Strings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.Store.R.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) compareGroups(ctx context.Context, day, table, keyExpr, valueName, rawQuery, rollupQuery string, add func(string, ...any)) error {
	read := func(query string) (map[string]int64, error) {
		rows, err := s.Store.R.QueryContext(ctx, query, day)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]int64{}
		for rows.Next() {
			var key string
			var value int64
			if err := rows.Scan(&key, &value); err != nil {
				return nil, err
			}
			out[key] = value
		}
		return out, rows.Err()
	}
	raw, err := read(rawQuery)
	if err != nil {
		return err
	}
	rollup, err := read(rollupQuery)
	if err != nil {
		return err
	}
	for key, value := range raw {
		if rollup[key] != value {
			add("day %s %s[%s]: rollup=%d raw=%d", day, table, key, rollup[key], value)
		}
	}
	for key, value := range rollup {
		if _, ok := raw[key]; !ok && value != 0 {
			add("day %s %s[%s]: rollup=%d raw=0", day, table, key, value)
		}
	}
	return nil
}
