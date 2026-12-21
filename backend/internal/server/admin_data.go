package server

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/engagement"
	"github.com/BillWGong/mypage/backend/internal/httpx"
)

func parseDay(value string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", value, loc)
	return t, err == nil
}

// parseDayRange parses optional from/to (YYYY-MM-DD, Asia/Shanghai). Defaults
// to the last defaultDays days including today.
func (s *Server) parseDayRange(r *http.Request, defaultDays int) (from, to string, startUnix, endUnix int64, apiErr *httpx.APIError) {
	now := time.Now().In(s.Loc)
	toT := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Loc)
	if raw := strings.TrimSpace(r.URL.Query().Get("to")); raw != "" {
		parsed, ok := parseDay(raw, s.Loc)
		if !ok {
			return "", "", 0, 0, httpx.BadRequest("to must use YYYY-MM-DD.")
		}
		toT = parsed
	}
	fromT := toT.AddDate(0, 0, -(defaultDays - 1))
	if raw := strings.TrimSpace(r.URL.Query().Get("from")); raw != "" {
		parsed, ok := parseDay(raw, s.Loc)
		if !ok {
			return "", "", 0, 0, httpx.BadRequest("from must use YYYY-MM-DD.")
		}
		fromT = parsed
	}
	if fromT.After(toT) {
		return "", "", 0, 0, httpx.BadRequest("from must not be after to.")
	}
	if toT.Sub(fromT) > 730*24*time.Hour {
		return "", "", 0, 0, httpx.BadRequest("Date range is too large.")
	}
	return fromT.Format("2006-01-02"), toT.Format("2006-01-02"), fromT.Unix(), toT.AddDate(0, 0, 1).Unix(), nil
}

func (s *Server) parsePreset(r *http.Request) (days int, from, to string, startUnix, endUnix int64, apiErr *httpx.APIError) {
	preset := strings.TrimSpace(r.URL.Query().Get("range"))
	switch preset {
	case "", "30d":
		days = 30
	case "today":
		days = 1
	case "7d":
		days = 7
	case "90d":
		days = 90
	default:
		return 0, "", "", 0, 0, httpx.BadRequest("range must be today, 7d, 30d or 90d.")
	}
	now := time.Now().In(s.Loc)
	toT := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Loc)
	fromT := toT.AddDate(0, 0, -(days - 1))
	return days, fromT.Format("2006-01-02"), toT.Format("2006-01-02"), fromT.Unix(), toT.AddDate(0, 0, 1).Unix(), nil
}

type dayPoint struct {
	Day string `json:"day"`
	PV  int64  `json:"pv"`
	UV  int64  `json:"uv"`
}

func (s *Server) titleMaps(r *http.Request) map[string][2]string {
	out := map[string][2]string{}
	rows, err := s.Store.R.QueryContext(r.Context(), `SELECT article_id, language, title FROM article_editions`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, lang, title string
		if err := rows.Scan(&id, &lang, &title); err != nil {
			continue
		}
		entry := out[id]
		if lang == "en" {
			entry[0] = title
		} else if lang == "zh" {
			entry[1] = title
		}
		out[id] = entry
	}
	return out
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	_, from, to, start, end, apiErr := s.parsePreset(r)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	totals, err := s.Analytics.SiteStats(ctx)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load overview."))
		return
	}
	today := time.Now().In(s.Loc).Format("2006-01-02")
	var todayPV, todayUV int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT pv, uv FROM daily_site WHERE day = ?`, today).Scan(&todayPV, &todayUV)

	var rangePV, rangeUV int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COALESCE(SUM(pv), 0) FROM daily_site WHERE day BETWEEN ? AND ?`, from, to).Scan(&rangePV); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load overview."))
		return
	}
	if err := s.Store.R.QueryRowContext(ctx, `SELECT COUNT(DISTINCT visitor_key) FROM page_views WHERE day BETWEEN ? AND ?`, from, to).Scan(&rangeUV); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load overview."))
		return
	}

	series, err := s.dailySeries(r, from, to)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load overview."))
		return
	}

	titles := s.titleMaps(r)
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT t.article_id, t.pv, t.uv,
		       COALESCE(r.pv, 0), COALESCE(v.uv, 0), COALESCE(l.likes, 0), COALESCE(c.comments, 0)
		FROM article_totals t
		LEFT JOIN (SELECT article_id, SUM(pv) AS pv FROM daily_articles WHERE day BETWEEN ? AND ? GROUP BY article_id) r ON r.article_id = t.article_id
		LEFT JOIN (SELECT article_id, COUNT(*) AS uv FROM daily_article_visitors WHERE day BETWEEN ? AND ? GROUP BY article_id) v ON v.article_id = t.article_id
		LEFT JOIN (SELECT article_id, COUNT(*) AS likes FROM likes GROUP BY article_id) l ON l.article_id = t.article_id
		LEFT JOIN (SELECT article_id, COUNT(*) AS comments FROM comments WHERE scope = 'article' AND status = 'published' GROUP BY article_id) c ON c.article_id = t.article_id
		ORDER BY COALESCE(r.pv, 0) DESC, t.pv DESC
		LIMIT 10`, from, to, from, to)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load overview."))
		return
	}
	defer rows.Close()
	top := []map[string]any{}
	for rows.Next() {
		var id string
		var totalPV, totalUV, rPV, rUV, likes, comments int64
		if err := rows.Scan(&id, &totalPV, &totalUV, &rPV, &rUV, &likes, &comments); err != nil {
			continue
		}
		t := titles[id]
		top = append(top, map[string]any{
			"articleId": id, "title": t[0], "titleZh": t[1],
			"rangePv": rPV, "rangeUv": rUV, "totalPv": totalPV, "totalUv": totalUV,
			"likes": likes, "comments": comments,
		})
	}

	var newLikes, newComments, newGuestbook, pending, openReports int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE created_at >= ? AND created_at < ?`, start, end).Scan(&newLikes)
	cRows, _ := s.Store.R.QueryContext(ctx, `SELECT scope, COUNT(*) FROM comments WHERE created_at >= ? AND created_at < ? AND status <> 'deleted' GROUP BY scope`, start, end)
	if cRows != nil {
		for cRows.Next() {
			var scope string
			var n int64
			if err := cRows.Scan(&scope, &n); err == nil {
				if scope == "article" {
					newComments = n
				} else {
					newGuestbook = n
				}
			}
		}
		cRows.Close()
	}
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE status = 'pending'`).Scan(&pending)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM reports WHERE status = 'open'`).Scan(&openReports)

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"totals":       map[string]any{"pv": totals.PV, "uv": totals.UV},
		"today":        map[string]any{"day": today, "pv": todayPV, "uv": todayUV},
		"range":        map[string]any{"from": from, "to": to, "pv": rangePV, "uv": rangeUV},
		"series":       series,
		"topArticles":  top,
		"newLikes":     newLikes,
		"newComments":  newComments,
		"newGuestbook": newGuestbook,
		"pending":      pending,
		"openReports":  openReports,
	})
}

func (s *Server) dailySeries(r *http.Request, from, to string) ([]dayPoint, error) {
	fromT, _ := parseDay(from, s.Loc)
	toT, _ := parseDay(to, s.Loc)
	rows, err := s.Store.R.QueryContext(r.Context(), `SELECT day, pv, uv FROM daily_site WHERE day BETWEEN ? AND ? ORDER BY day`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[string]dayPoint{}
	for rows.Next() {
		var p dayPoint
		if err := rows.Scan(&p.Day, &p.PV, &p.UV); err != nil {
			return nil, err
		}
		byDay[p.Day] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	series := []dayPoint{}
	for d := fromT; !d.After(toT); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		if p, ok := byDay[key]; ok {
			series = append(series, p)
		} else {
			series = append(series, dayPoint{Day: key})
		}
	}
	return series, nil
}

func pct(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(part)/float64(total)*1000) / 10
}

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	view := strings.TrimSpace(r.URL.Query().Get("view"))
	if view == "" {
		view = "pages"
	}
	from, to, _, _, apiErr := s.parseDayRange(r, 30)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	switch view {
	case "pages":
		rows, err := s.Store.R.QueryContext(ctx, `SELECT path, SUM(pv) AS pv FROM daily_pages WHERE day BETWEEN ? AND ? GROUP BY path ORDER BY pv DESC LIMIT 200`, from, to)
		if err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load analytics."))
			return
		}
		defer rows.Close()
		type row struct {
			Path  string  `json:"path"`
			PV    int64   `json:"pv"`
			Share float64 `json:"share"`
		}
		out := []row{}
		var total int64
		for rows.Next() {
			var item row
			if err := rows.Scan(&item.Path, &item.PV); err != nil {
				continue
			}
			total += item.PV
			out = append(out, item)
		}
		for i := range out {
			out[i].Share = pct(out[i].PV, total)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"view": "pages", "from": from, "to": to, "total": total, "rows": out})
	case "articles":
		apiErr := s.writeArticlesAnalytics(w, r, from, to)
		if apiErr != nil {
			httpx.WriteError(w, apiErr)
		}
	case "sources":
		chRows, err := s.Store.R.QueryContext(ctx, `SELECT channel, SUM(pv) AS pv FROM daily_sources WHERE day BETWEEN ? AND ? GROUP BY channel ORDER BY pv DESC`, from, to)
		if err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load analytics."))
			return
		}
		type channelRow struct {
			Channel string  `json:"channel"`
			PV      int64   `json:"pv"`
			Share   float64 `json:"share"`
		}
		channels := []channelRow{}
		var total int64
		for chRows.Next() {
			var item channelRow
			if err := chRows.Scan(&item.Channel, &item.PV); err == nil {
				total += item.PV
				channels = append(channels, item)
			}
		}
		chRows.Close()
		for i := range channels {
			channels[i].Share = pct(channels[i].PV, total)
		}
		rawFrom := s.retentionStart(from)
		refRows, err := s.Store.R.QueryContext(ctx, `
			SELECT referrer_host, COUNT(*) AS pv FROM page_views
			WHERE day BETWEEN ? AND ? AND referrer_host IS NOT NULL AND referrer_host <> ''
			GROUP BY referrer_host ORDER BY pv DESC LIMIT 20`, rawFrom, to)
		referrers := []map[string]any{}
		if err == nil {
			for refRows.Next() {
				var host string
				var pv int64
				if err := refRows.Scan(&host, &pv); err == nil {
					referrers = append(referrers, map[string]any{"host": host, "pv": pv})
				}
			}
			refRows.Close()
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"view": "sources", "from": from, "to": to, "total": total,
			"channels": channels, "referrers": referrers, "rawFrom": rawFrom,
		})
	case "languages":
		rows, err := s.Store.R.QueryContext(ctx, `SELECT language, SUM(pv) AS pv FROM daily_languages WHERE day BETWEEN ? AND ? GROUP BY language ORDER BY pv DESC`, from, to)
		if err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load analytics."))
			return
		}
		defer rows.Close()
		type row struct {
			Language string  `json:"language"`
			PV       int64   `json:"pv"`
			Share    float64 `json:"share"`
		}
		out := []row{}
		var total int64
		for rows.Next() {
			var item row
			if err := rows.Scan(&item.Language, &item.PV); err == nil {
				total += item.PV
				out = append(out, item)
			}
		}
		for i := range out {
			out[i].Share = pct(out[i].PV, total)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"view": "languages", "from": from, "to": to, "total": total, "rows": out})
	default:
		httpx.WriteError(w, httpx.BadRequest("view must be pages, articles, sources or languages."))
	}
}

// retentionStart returns the earliest day still covered by raw page_views.
func (s *Server) retentionStart(from string) string {
	today := time.Now().In(s.Loc)
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, s.Loc).AddDate(0, 0, -(s.Cfg.RawRetentionDays - 1))
	startStr := start.Format("2006-01-02")
	if from > startStr {
		return from
	}
	return startStr
}

type articleAnalyticsRow struct {
	ArticleID string  `json:"articleId"`
	Title     string  `json:"title"`
	TitleZh   string  `json:"titleZh"`
	EnPV      int64   `json:"enPv"`
	ZhPV      int64   `json:"zhPv"`
	PV        int64   `json:"pv"`
	UV        int64   `json:"uv"`
	Likes     int64   `json:"likes"`
	Comments  int64   `json:"comments"`
	TotalPV   int64   `json:"totalPv"`
	Share     float64 `json:"share"`
}

func (s *Server) articlesAnalytics(r *http.Request, from, to string) ([]articleAnalyticsRow, int64, *httpx.APIError) {
	ctx := r.Context()
	rows, err := s.Store.R.QueryContext(ctx, `SELECT article_id, language, SUM(pv) FROM daily_articles WHERE day BETWEEN ? AND ? GROUP BY article_id, language`, from, to)
	if err != nil {
		return nil, 0, httpx.Err(500, "internal_error", "Could not load analytics.")
	}
	type acc struct {
		en, zh int64
	}
	byID := map[string]*acc{}
	for rows.Next() {
		var id, lang string
		var pv int64
		if err := rows.Scan(&id, &lang, &pv); err == nil {
			a, ok := byID[id]
			if !ok {
				a = &acc{}
				byID[id] = a
			}
			if lang == "zh" {
				a.zh += pv
			} else {
				a.en += pv
			}
		}
	}
	rows.Close()
	uvMap := map[string]int64{}
	if uvRows, err := s.Store.R.QueryContext(ctx, `SELECT article_id, COUNT(*) FROM daily_article_visitors WHERE day BETWEEN ? AND ? GROUP BY article_id`, from, to); err == nil {
		for uvRows.Next() {
			var id string
			var uv int64
			if err := uvRows.Scan(&id, &uv); err == nil {
				uvMap[id] = uv
			}
		}
		uvRows.Close()
	}
	likesMap := map[string]int64{}
	if likeRows, err := s.Store.R.QueryContext(ctx, `SELECT article_id, COUNT(*) FROM likes GROUP BY article_id`); err == nil {
		for likeRows.Next() {
			var id string
			var n int64
			if err := likeRows.Scan(&id, &n); err == nil {
				likesMap[id] = n
			}
		}
		likeRows.Close()
	}
	commentsMap := map[string]int64{}
	if cRows, err := s.Store.R.QueryContext(ctx, `SELECT article_id, COUNT(*) FROM comments WHERE scope = 'article' AND status = 'published' GROUP BY article_id`); err == nil {
		for cRows.Next() {
			var id string
			var n int64
			if err := cRows.Scan(&id, &n); err == nil {
				commentsMap[id] = n
			}
		}
		cRows.Close()
	}
	totalsMap := map[string]int64{}
	if tRows, err := s.Store.R.QueryContext(ctx, `SELECT article_id, pv FROM article_totals`); err == nil {
		for tRows.Next() {
			var id string
			var pv int64
			if err := tRows.Scan(&id, &pv); err == nil {
				totalsMap[id] = pv
			}
		}
		tRows.Close()
	}
	titles := s.titleMaps(r)
	out := []articleAnalyticsRow{}
	var total int64
	for id, a := range byID {
		pv := a.en + a.zh
		total += pv
		t := titles[id]
		out = append(out, articleAnalyticsRow{
			ArticleID: id, Title: t[0], TitleZh: t[1],
			EnPV: a.en, ZhPV: a.zh, PV: pv, UV: uvMap[id],
			Likes: likesMap[id], Comments: commentsMap[id], TotalPV: totalsMap[id],
		})
	}
	// Stable order: PV desc, then cumulative PV desc, then ID.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0; j-- {
			a, b := out[j-1], out[j]
			if a.PV < b.PV || (a.PV == b.PV && (a.TotalPV < b.TotalPV || (a.TotalPV == b.TotalPV && a.ArticleID > b.ArticleID))) {
				out[j-1], out[j] = b, a
			} else {
				break
			}
		}
	}
	for i := range out {
		out[i].Share = pct(out[i].PV, total)
	}
	return out, total, nil
}

func (s *Server) writeArticlesAnalytics(w http.ResponseWriter, r *http.Request, from, to string) *httpx.APIError {
	rows, total, apiErr := s.articlesAnalytics(r, from, to)
	if apiErr != nil {
		return apiErr
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"view": "articles", "from": from, "to": to, "total": total, "rows": rows})
	return nil
}

func (s *Server) handleArticleAnalytics(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !httpx.ValidArticleID(id) {
		httpx.WriteError(w, httpx.BadRequest("Invalid article id."))
		return
	}
	from, to, _, _, apiErr := s.parseDayRange(r, 30)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	fromT, _ := parseDay(from, s.Loc)
	toT, _ := parseDay(to, s.Loc)
	rows, err := s.Store.R.QueryContext(ctx, `SELECT day, language, SUM(pv) FROM daily_articles WHERE article_id = ? AND day BETWEEN ? AND ? GROUP BY day, language`, id, from, to)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load analytics."))
		return
	}
	type langPV struct{ en, zh int64 }
	byDay := map[string]*langPV{}
	for rows.Next() {
		var day, lang string
		var pv int64
		if err := rows.Scan(&day, &lang, &pv); err == nil {
			v, ok := byDay[day]
			if !ok {
				v = &langPV{}
				byDay[day] = v
			}
			if lang == "zh" {
				v.zh += pv
			} else {
				v.en += pv
			}
		}
	}
	rows.Close()
	uvByDay := map[string]int64{}
	if uvRows, err := s.Store.R.QueryContext(ctx, `SELECT day, COUNT(*) FROM daily_article_visitors WHERE article_id = ? AND day BETWEEN ? AND ? GROUP BY day`, id, from, to); err == nil {
		for uvRows.Next() {
			var day string
			var uv int64
			if err := uvRows.Scan(&day, &uv); err == nil {
				uvByDay[day] = uv
			}
		}
		uvRows.Close()
	}
	type detailPoint struct {
		Day string `json:"day"`
		En  int64  `json:"en"`
		Zh  int64  `json:"zh"`
		PV  int64  `json:"pv"`
		UV  int64  `json:"uv"`
	}
	series := []detailPoint{}
	var rangePV, rangeEn, rangeZh int64
	for d := fromT; !d.After(toT); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		p := detailPoint{Day: key, UV: uvByDay[key]}
		if v, ok := byDay[key]; ok {
			p.En, p.Zh, p.PV = v.en, v.zh, v.en+v.zh
		}
		rangePV += p.PV
		rangeEn += p.En
		rangeZh += p.Zh
		series = append(series, p)
	}
	var rangeUV int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM daily_article_visitors WHERE article_id = ? AND day BETWEEN ? AND ?`, id, from, to).Scan(&rangeUV)
	sources := []map[string]any{}
	if sRows, err := s.Store.R.QueryContext(ctx, `SELECT channel, SUM(pv) FROM daily_article_sources WHERE article_id = ? AND day BETWEEN ? AND ? GROUP BY channel ORDER BY 2 DESC`, id, from, to); err == nil {
		for sRows.Next() {
			var channel string
			var pv int64
			if err := sRows.Scan(&channel, &pv); err == nil {
				sources = append(sources, map[string]any{"channel": channel, "pv": pv})
			}
		}
		sRows.Close()
	}
	var totalPV, totalUV int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT pv, uv FROM article_totals WHERE article_id = ?`, id).Scan(&totalPV, &totalUV)
	var likes, comments int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM likes WHERE article_id = ?`, id).Scan(&likes)
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE scope = 'article' AND article_id = ? AND status = 'published'`, id).Scan(&comments)
	titles := s.titleMaps(r)
	t := titles[id]
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"articleId": id, "title": t[0], "titleZh": t[1], "from": from, "to": to,
		"range":  map[string]any{"pv": rangePV, "uv": rangeUV, "enPv": rangeEn, "zhPv": rangeZh},
		"series": series, "sources": sources,
		"cumulative": map[string]any{"pv": totalPV, "uv": totalUV, "likes": likes, "comments": comments},
	})
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	view := strings.TrimSpace(r.URL.Query().Get("view"))
	if view == "" {
		view = "pages"
	}
	from, to, _, _, apiErr := s.parseDayRange(r, 30)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	cw := csv.NewWriter(&buf)
	write := func(record ...string) {
		for i := range record {
			record[i] = csvSafe(record[i])
		}
		_ = cw.Write(record)
	}
	ctx := r.Context()
	switch view {
	case "pages":
		write("date_from", "date_to", "path", "pv", "share_pct")
		rows, err := s.Store.R.QueryContext(ctx, `SELECT path, SUM(pv) AS pv FROM daily_pages WHERE day BETWEEN ? AND ? GROUP BY path ORDER BY pv DESC`, from, to)
		if err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not export data."))
			return
		}
		type item struct {
			path string
			pv   int64
		}
		var items []item
		var total int64
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.path, &it.pv); err == nil {
				total += it.pv
				items = append(items, it)
			}
		}
		rows.Close()
		for _, it := range items {
			write(from, to, it.path, strconv.FormatInt(it.pv, 10), strconv.FormatFloat(pct(it.pv, total), 'f', -1, 64))
		}
	case "articles":
		write("article_id", "title", "en_pv", "zh_pv", "pv", "uv", "likes", "comments", "total_pv")
		rows, _, apiErr := s.articlesAnalytics(r, from, to)
		if apiErr != nil {
			httpx.WriteError(w, apiErr)
			return
		}
		for _, it := range rows {
			write(it.ArticleID, it.Title, strconv.FormatInt(it.EnPV, 10), strconv.FormatInt(it.ZhPV, 10),
				strconv.FormatInt(it.PV, 10), strconv.FormatInt(it.UV, 10), strconv.FormatInt(it.Likes, 10),
				strconv.FormatInt(it.Comments, 10), strconv.FormatInt(it.TotalPV, 10))
		}
	case "sources":
		write("type", "name", "pv")
		if rows, err := s.Store.R.QueryContext(ctx, `SELECT channel, SUM(pv) AS pv FROM daily_sources WHERE day BETWEEN ? AND ? GROUP BY channel ORDER BY pv DESC`, from, to); err == nil {
			for rows.Next() {
				var channel string
				var pv int64
				if err := rows.Scan(&channel, &pv); err == nil {
					write("channel", channel, strconv.FormatInt(pv, 10))
				}
			}
			rows.Close()
		}
		rawFrom := s.retentionStart(from)
		if rows, err := s.Store.R.QueryContext(ctx, `
			SELECT referrer_host, COUNT(*) AS pv FROM page_views
			WHERE day BETWEEN ? AND ? AND referrer_host IS NOT NULL AND referrer_host <> ''
			GROUP BY referrer_host ORDER BY pv DESC LIMIT 200`, rawFrom, to); err == nil {
			for rows.Next() {
				var host string
				var pv int64
				if err := rows.Scan(&host, &pv); err == nil {
					write("referrer", host, strconv.FormatInt(pv, 10))
				}
			}
			rows.Close()
		}
	case "languages":
		write("language", "pv", "share_pct")
		rows, err := s.Store.R.QueryContext(ctx, `SELECT language, SUM(pv) AS pv FROM daily_languages WHERE day BETWEEN ? AND ? GROUP BY language ORDER BY pv DESC`, from, to)
		if err != nil {
			httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not export data."))
			return
		}
		type item struct {
			lang string
			pv   int64
		}
		var items []item
		var total int64
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.lang, &it.pv); err == nil {
				total += it.pv
				items = append(items, it)
			}
		}
		rows.Close()
		for _, it := range items {
			write(it.lang, strconv.FormatInt(it.pv, 10), strconv.FormatFloat(pct(it.pv, total), 'f', -1, 64))
		}
	default:
		httpx.WriteError(w, httpx.BadRequest("view must be pages, articles, sources or languages."))
		return
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not export data."))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="billw-insights-%s-%s-%s.csv"`, view, from, to))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleAdminLikes(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	ctx := r.Context()
	from, to, start, end, apiErr := s.parseDayRange(r, 30)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	rows, err := s.Store.R.QueryContext(ctx, `
		SELECT t.article_id, t.pv, COALESCE(l.total, 0), COALESCE(n.recent, 0)
		FROM article_totals t
		LEFT JOIN (SELECT article_id, COUNT(*) AS total FROM likes GROUP BY article_id) l ON l.article_id = t.article_id
		LEFT JOIN (SELECT article_id, COUNT(*) AS recent FROM likes WHERE created_at >= ? AND created_at < ? GROUP BY article_id) n ON n.article_id = t.article_id
		ORDER BY COALESCE(l.total, 0) DESC, t.pv DESC
		LIMIT 200`, start, end)
	if err != nil {
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not load likes."))
		return
	}
	defer rows.Close()
	titles := s.titleMaps(r)
	items := []map[string]any{}
	for rows.Next() {
		var id string
		var pv, total, recent int64
		if err := rows.Scan(&id, &pv, &total, &recent); err != nil {
			continue
		}
		t := titles[id]
		items = append(items, map[string]any{
			"articleId": id, "title": t[0], "titleZh": t[1],
			"totalLikes": total, "newLikes": recent, "views": pv,
		})
	}
	var anomalies int64
	_ = s.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM security_events WHERE kind = 'like_anomaly' AND created_at >= ? AND created_at < ?`, start, end).Scan(&anomalies)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "rows": items, "anomalies": anomalies})
}

func (s *Server) handleAdminComments(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	q := r.URL.Query()
	cursor, _ := strconv.ParseInt(q.Get("cursor"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	page, apiErr := s.Engagement.AdminListComments(r.Context(), engagement.AdminFilters{
		Scope:     strings.TrimSpace(q.Get("scope")),
		Status:    strings.TrimSpace(q.Get("status")),
		ArticleID: strings.TrimSpace(q.Get("articleId")),
		Query:     q.Get("q"),
		Cursor:    cursor,
		Limit:     limit,
	})
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

func parseIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, httpx.BadRequest("Invalid id."))
		return 0, false
	}
	return id, true
}

func (s *Server) moderateHandler(action string) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
		id, ok := parseIDParam(w, r)
		if !ok {
			return
		}
		if apiErr := s.Engagement.ModerateComment(r.Context(), id, action, sess.User.Username); apiErr != nil {
			httpx.WriteError(w, apiErr)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}

func (s *Server) handleAdminReply(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 8192); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	replyID, apiErr := s.Engagement.AdminReply(r.Context(), id, in.Body, sess.User.Username)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": replyID})
}

func (s *Server) handleAdminReports(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	items, apiErr := s.Engagement.AdminListReports(r.Context(), strings.TrimSpace(r.URL.Query().Get("status")))
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleResolveReport(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 1024); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.AdminResolveReport(r.Context(), id, in.Action, sess.User.Username); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var in engagement.SettingsPatch
	if apiErr := httpx.DecodeJSON(w, r, &in, 4096); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if in.CommentsEnabled == nil && in.GuestbookEnabled == nil && in.RequireModeration == nil &&
		in.OwnerDisplayName == nil && in.OwnerAvatarURL == nil && in.EmailFromName == nil && in.EmailFromAddress == nil {
		httpx.WriteError(w, httpx.BadRequest("No settings provided."))
		return
	}
	settings, err := s.Engagement.UpdateSettings(r.Context(), sess.User.Username, in)
	if err != nil {
		var apiErr *httpx.APIError
		if errors.As(err, &apiErr) {
			httpx.WriteError(w, apiErr)
			return
		}
		slog.Error("update settings failed", "error", err.Error())
		httpx.WriteError(w, httpx.Err(500, "internal_error", "Could not update settings."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settings)
}

func (s *Server) handleAdminPin(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 512); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.SetPinned(r.Context(), id, in.Pinned, sess.User.Username); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "pinned": in.Pinned})
}

func (s *Server) handleAdminEditComment(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id, ok := parseIDParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if apiErr := httpx.DecodeJSON(w, r, &in, 8192); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	if apiErr := s.Engagement.EditComment(r.Context(), id, in.Body, sess.User.Username); apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminCommentLikes(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, apiErr := s.Engagement.CommentLikesAdmin(r.Context(), limit)
	if apiErr != nil {
		httpx.WriteError(w, apiErr)
		return
	}
	var total int64
	_ = s.Store.R.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM comment_likes`).Scan(&total)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": rows, "total": total})
}
