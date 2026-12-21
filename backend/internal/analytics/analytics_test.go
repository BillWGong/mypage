package analytics

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
)

func newTestStore(t *testing.T) *db.Store {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store
}

func TestClassifyPath(t *testing.T) {
	cases := []struct {
		path     string
		ok       bool
		pageType string
		lang     string
	}{
		{"/", true, "home", "en"},
		{"/essays", true, "essays", "en"},
		{"/essays/hong-kong-to-seoul", true, "essay", "en"},
		{"/essays/hong-kong-to-seoul/zh", true, "essay", "zh"},
		{"/essays/hong-kong-to-seoul/zh/", true, "essay", "zh"},
		{"/guestbook", true, "guestbook", "en"},
		{"/guestbook/zh", true, "guestbook", "zh"},
		{"/privacy", true, "privacy", "en"},
		{"/privacy/zh", true, "privacy", "zh"},
		{"/essays/Bad_Slug", false, "", ""},
		{"/essays/a/b", false, "", ""},
		{"/admin", false, "", ""},
		{"/essays?x=1", false, "", ""},
		{"relative", false, "", ""},
	}
	for _, tc := range cases {
		info, ok := ClassifyPath(tc.path)
		if ok != tc.ok {
			t.Errorf("ClassifyPath(%q) ok=%v want %v", tc.path, ok, tc.ok)
			continue
		}
		if ok && (info.PageType != tc.pageType || info.Language != tc.lang) {
			t.Errorf("ClassifyPath(%q) = %s/%s want %s/%s", tc.path, info.PageType, info.Language, tc.pageType, tc.lang)
		}
	}
}

func TestChannelClassification(t *testing.T) {
	cases := map[string]string{
		"":                         ChannelDirect,
		"www.google.com":           ChannelSearch,
		"www.google.co.jp":         ChannelSearch,
		"cn.bing.com":              ChannelSearch,
		"www.baidu.com":            ChannelSearch,
		"x.com":                    ChannelSocial,
		"t.co":                     ChannelSocial,
		"news.ycombinator.com":     ChannelSocial,
		"chatgpt.com":              ChannelAI,
		"www.perplexity.ai":        ChannelAI,
		"claude.ai":                ChannelAI,
		"some-random-blog.example": ChannelExternal,
	}
	for host, want := range cases {
		if got := ChannelForHost(host); got != want {
			t.Errorf("ChannelForHost(%q) = %q want %q", host, got, want)
		}
	}
	if got := NormalizeReferrerHost("www.BillW.top"); got != "" {
		t.Errorf("same-site referrer should be empty, got %q", got)
	}
	if got := NormalizeReferrerHost("WWW.Google.com:443"); got != "google.com" {
		t.Errorf("normalize referrer = %q", got)
	}
}

func TestBotFilter(t *testing.T) {
	bots := []string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 AppleWebKit/537.36 (compatible; GPTBot/1.2; +https://openai.com/gptbot)",
		"curl/8.4.0",
		"python-requests/2.31.0",
		"",
	}
	for _, ua := range bots {
		if !IsBotUA(ua) {
			t.Errorf("expected bot UA %q to be filtered", ua)
		}
	}
	human := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	if IsBotUA(human) {
		t.Errorf("human UA should not be filtered")
	}
}

func TestIngestDedupeUVAndRollups(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	svc := New(store, []byte("test-pepper-0123456789abcdef"), time.UTC)
	svc.Loc, _ = time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, svc.Loc)
	svc.Now = func() time.Time { return now }
	alice := svc.HashVisitor("visitor-alice-0001")
	bob := svc.HashVisitor("visitor-bob-0002")
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"

	view := func(visitor, eventID, path, article, lang, nav, ref string) IngestResult {
		t.Helper()
		res, apiErr := svc.Ingest(ctx, visitor, PageViewInput{
			EventID: eventID, Path: path, ArticleID: article, Language: lang, Navigation: nav, ReferrerHost: ref,
		}, ua)
		if apiErr != nil {
			t.Fatalf("ingest: %v", apiErr)
		}
		return res
	}

	// 1. First view by alice on home via Google.
	r := view(alice, "11111111-1111-4111-8111-111111111111", "/", "", "en", "load", "www.google.com")
	if !r.Recorded {
		t.Fatalf("expected recorded")
	}
	// 2. Same event id retried -> duplicate.
	r = view(alice, "11111111-1111-4111-8111-111111111111", "/", "", "en", "load", "www.google.com")
	if !r.Duplicate {
		t.Fatalf("expected duplicate event id")
	}
	// 3. Same visitor same path within 5s with new event id -> deduped.
	now = now.Add(2 * time.Second)
	r = view(alice, "22222222-2222-4222-8222-222222222222", "/", "", "en", "load", "")
	if !r.Duplicate {
		t.Fatalf("expected short-window duplicate")
	}
	// 4. Another path via SPA navigation counts.
	now = now.Add(3 * time.Second)
	r = view(alice, "33333333-3333-4333-8333-333333333333", "/essays/which-part-would-you-do-again", "which-part-would-you-do-again", "en", "spa", "")
	if !r.Recorded {
		t.Fatalf("expected spa view recorded")
	}
	// 5. Same article Chinese edition by bob, same day.
	now = now.Add(30 * time.Second)
	view(bob, "44444444-4444-4444-8444-444444444444", "/essays/which-part-would-you-do-again/zh", "which-part-would-you-do-again", "zh", "load", "x.com")
	// 6. Same path after >5s by alice counts as a new PV.
	now = now.Add(6 * time.Second)
	r = view(alice, "55555555-5555-4555-8555-555555555555", "/", "", "en", "load", "")
	if !r.Recorded {
		t.Fatalf("expected new view after window")
	}

	stats, err := svc.SiteStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.PV != 4 || stats.UV != 2 {
		t.Fatalf("site stats = %+v want pv=4 uv=2", stats)
	}
	article, err := svc.ArticleStats(ctx, "which-part-would-you-do-again")
	if err != nil {
		t.Fatal(err)
	}
	if article.PV != 2 || article.UV != 2 {
		t.Fatalf("article stats = %+v want pv=2 uv=2", article)
	}

	// Day 2: alice returns. Cumulative UV must stay 2 (not sum of daily UV = 4).
	now = now.Add(24 * time.Hour)
	view(alice, "66666666-6666-4666-8666-666666666666", "/", "", "en", "load", "")
	now = now.Add(40 * time.Second) // expire the 30s cache
	stats, _ = svc.SiteStats(ctx)
	if stats.PV != 5 || stats.UV != 2 {
		t.Fatalf("cumulative stats day2 = %+v want pv=5 uv=2", stats)
	}
	var dailyUVSum int64
	if err := store.R.QueryRow(`SELECT SUM(uv) FROM daily_site`).Scan(&dailyUVSum); err != nil {
		t.Fatal(err)
	}
	if dailyUVSum != 3 {
		t.Fatalf("daily uv sum = %d want 3 (2 on day1, 1 on day2)", dailyUVSum)
	}

	// Channel rollup: day1 non-internal events: google (1), direct (1), x.com (1) == 3; internal == 1.
	var search, direct, social, internal int64
	day1 := "2026-12-21"
	_ = store.R.QueryRow(`SELECT pv FROM daily_sources WHERE day = ? AND channel = 'search'`, day1).Scan(&search)
	_ = store.R.QueryRow(`SELECT pv FROM daily_sources WHERE day = ? AND channel = 'direct'`, day1).Scan(&direct)
	_ = store.R.QueryRow(`SELECT pv FROM daily_sources WHERE day = ? AND channel = 'social'`, day1).Scan(&social)
	_ = store.R.QueryRow(`SELECT pv FROM daily_sources WHERE day = ? AND channel = 'internal'`, day1).Scan(&internal)
	if search != 1 || social != 1 || internal != 1 || direct != 1 {
		t.Fatalf("channels search=%d social=%d internal=%d direct=%d", search, social, internal, direct)
	}

	// Language split for article.
	var enPV, zhPV int64
	_ = store.R.QueryRow(`SELECT pv FROM daily_articles WHERE day = ? AND article_id = ? AND language = 'en'`, day1, "which-part-would-you-do-again").Scan(&enPV)
	_ = store.R.QueryRow(`SELECT pv FROM daily_articles WHERE day = ? AND article_id = ? AND language = 'zh'`, day1, "which-part-would-you-do-again").Scan(&zhPV)
	if enPV != 1 || zhPV != 1 {
		t.Fatalf("article language pv en=%d zh=%d", enPV, zhPV)
	}

	// Verify rollups match raw events.
	problems, err := svc.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("verify problems: %v", problems)
	}

	// Invalid inputs are rejected.
	if _, apiErr := svc.Ingest(ctx, alice, PageViewInput{
		EventID: "77777777-7777-4777-8777-777777777777", Path: "/essays/hong-kong-to-seoul", Language: "en", Navigation: "load",
	}, ua); apiErr == nil {
		t.Fatalf("expected error when articleId missing")
	}
	if _, apiErr := svc.Ingest(ctx, alice, PageViewInput{
		EventID: "88888888-8888-4888-8888-888888888888", Path: "/nope", Language: "en", Navigation: "load",
	}, ua); apiErr == nil {
		t.Fatalf("expected error for unknown path")
	}
	// Bot UA is ignored, not recorded.
	botRes, apiErr := svc.Ingest(ctx, alice, PageViewInput{
		EventID: "99999999-9999-4999-8999-999999999999", Path: "/", Language: "en", Navigation: "load",
	}, "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
	if apiErr != nil || !botRes.Ignored {
		t.Fatalf("expected bot ignored result, got %+v err=%v", botRes, apiErr)
	}
}

func TestPruneKeepsAggregates(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	svc := New(store, []byte("test-pepper-0123456789abcdef"), time.UTC)
	svc.Loc, _ = time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 10, 1, 10, 0, 0, 0, svc.Loc)
	svc.Now = func() time.Time { return now }
	visitor := svc.HashVisitor("visitor-alice-0001")
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	if _, apiErr := svc.Ingest(ctx, visitor, PageViewInput{EventID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Path: "/", Language: "en", Navigation: "load"}, ua); apiErr != nil {
		t.Fatal(apiErr)
	}
	// Simulate maintenance pruning raw rows from a later date.
	res, err := store.W.Exec(`DELETE FROM page_views WHERE day = '2026-10-01'`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("expected one raw row deleted")
	}
	problems, err := svc.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("verify after prune should pass: %v", problems)
	}
	var pv int64
	if err := store.R.QueryRow(`SELECT pv FROM site_totals WHERE id = 1`).Scan(&pv); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if pv != 1 {
		t.Fatalf("aggregate pv lost after raw prune: %d", pv)
	}
}

func TestVisitorPepperIsStable(t *testing.T) {
	a := New(nil, []byte("pepper-one-0123456789abcdef"), time.UTC)
	b := New(nil, []byte("pepper-two-0123456789abcdef"), time.UTC)
	if a.HashVisitor("same-id-0000000001") == a.HashVisitor("same-id-0000000002") {
		t.Fatal("different visitors must hash differently")
	}
	if a.HashVisitor("same-id-0000000001") == b.HashVisitor("same-id-0000000001") {
		t.Fatal("different peppers must hash differently")
	}
	if strings.Contains(a.HashVisitor("same-id-0000000001"), "same-id") {
		t.Fatal("raw visitor id must not appear in hash")
	}
}
