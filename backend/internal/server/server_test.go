package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/auth"
	"github.com/BillWGong/mypage/backend/internal/config"
	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/httpx"
)

const (
	testOrigin   = "https://www.billw.top"
	testVisitor  = "visitor-alice-000001"
	testVisitor2 = "visitor-bob-000002"
	testVisitor3 = "visitor-carol-00003"
	testPassword = "test-admin-password-1"
	chromeUA     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type testEnv struct {
	t      *testing.T
	srv    *Server
	cfg    *config.Config
	store  *db.Store
	ts     *httptest.Server
	client *http.Client
	csrf   string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvCustom(t, nil)
}

func newTestEnvCustom(t *testing.T, mutate func(*config.Config)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Addr:             "127.0.0.1:0",
		DBPath:           dir + "/insights.db",
		Env:              "development",
		VisitorPepper:    "test-pepper-0123456789abcdef-0123456789",
		TurnstileSiteKey: config.TestSiteKeyPass,
		TurnstileSecret:  config.TestSecretPass,
		AllowedOrigins:   []string{testOrigin},
		EssaysIndexURL:   "http://127.0.0.1:1/essays/index.json",
		BackupDir:        dir + "/backups",
		SessionTTL:       time.Hour,
		RawRetentionDays: 90,
		BackupKeep:       5,
		Version:          "test",
		Commit:           "testcommit",
	}
	if mutate != nil {
		mutate(cfg)
	}
	store, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := auth.New(store, cfg.SessionTTL).SetPassword(context.Background(), "admin", testPassword); err != nil {
		t.Fatalf("set password: %v", err)
	}
	srv, err := New(cfg, store)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	// Relax IP-based buckets for test traffic coming from loopback.
	srv.pvIP = httpx.NewLimiter(1000, 10000)
	srv.likeIP = httpx.NewLimiter(1000, 10000)
	srv.commentIP = httpx.NewLimiter(1000, 10000)
	srv.reportIP = httpx.NewLimiter(1000, 10000)
	srv.commentLikeIP = httpx.NewLimiter(1000, 10000)
	srv.commentLikeVisitor = httpx.NewLimiter(1000, 10000)
	srv.verifyIP = httpx.NewLimiter(1000, 10000)
	srv.verifyEmail = httpx.NewLimiter(1000, 10000)
	srv.identityIP = httpx.NewLimiter(1000, 10000)
	srv.ownerIP = httpx.NewLimiter(1000, 10000)
	srv.ownerWriteIP = httpx.NewLimiter(1000, 10000)
	srv.unsubIP = httpx.NewLimiter(1000, 10000)
	srv.adminMailIP = httpx.NewLimiter(1000, 10000)
	// Never hit the real Gravatar service from tests.
	srv.Avatars.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &testEnv{t: t, srv: srv, cfg: cfg, store: store, ts: ts, client: &http.Client{Jar: jar}}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (e *testEnv) do(method, path string, body any, headers map[string]string) (int, http.Header, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		e.t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", chromeUA)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, data
}

func (e *testEnv) publicPost(path, visitor string, body any, extra map[string]string) (int, []byte) {
	e.t.Helper()
	headers := map[string]string{
		"Origin":         testOrigin,
		"X-Visitor-Id":   visitor,
		"X-BillW-Client": "1",
	}
	for k, v := range extra {
		headers[k] = v
	}
	status, _, data := e.do(http.MethodPost, path, body, headers)
	return status, data
}

func (e *testEnv) login() {
	e.t.Helper()
	status, _, data := e.do(http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": testPassword}, nil)
	if status != http.StatusOK {
		e.t.Fatalf("login failed: %d %s", status, data)
	}
	var payload struct {
		CSRF string `json:"csrfToken"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		e.t.Fatalf("login decode: %v", err)
	}
	e.csrf = payload.CSRF
}

func (e *testEnv) adminRequest(method, path string, body any) (int, []byte) {
	e.t.Helper()
	headers := map[string]string{}
	if e.csrf != "" && method != http.MethodGet {
		headers["X-CSRF-Token"] = e.csrf
	}
	status, _, data := e.do(method, path, body, headers)
	return status, data
}

func decodeMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode json: %v (%s)", err, data)
	}
	return out
}

// logoutVisitor clears the visitor session cookie on the shared test client.
func (e *testEnv) logoutVisitor() {
	e.t.Helper()
	status, _, data := e.do(http.MethodPost, "/v1/visitor/logout", nil, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		e.t.Fatalf("visitor logout: %d %s", status, data)
	}
}

// verifyLatestEmailToken reads the verification URL from the queued email job
// and completes the verification flow, storing the session cookie on e.client.
func (e *testEnv) verifyLatestEmailToken(email string) map[string]any {
	e.t.Helper()
	var varsJSON string
	err := e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'verify_email' AND recipient_email = ? ORDER BY id DESC LIMIT 1`, email).Scan(&varsJSON)
	if err != nil {
		e.t.Fatalf("verification email job for %s: %v", email, err)
	}
	var vars map[string]string
	if err := json.Unmarshal([]byte(varsJSON), &vars); err != nil {
		e.t.Fatalf("verification vars: %v", err)
	}
	verifyURL := vars["verify_url"]
	idx := strings.Index(verifyURL, "token=")
	if idx < 0 {
		e.t.Fatalf("verify url missing token: %s", verifyURL)
	}
	token := verifyURL[idx+len("token="):]
	status, _, data := e.do(http.MethodPost, "/v1/visitors/verify", map[string]string{"token": token}, map[string]string{
		"Origin": testOrigin,
	})
	if status != http.StatusOK {
		e.t.Fatalf("verify token: %d %s", status, data)
	}
	return decodeMap(e.t, data)
}

// postView sends a page view with a valid UUID event id.
func (e *testEnv) postView(visitor, eventID, path, articleID, language, navigation, referrer string) (int, []byte) {
	e.t.Helper()
	body := map[string]any{
		"eventId":    eventID,
		"path":       path,
		"language":   language,
		"navigation": navigation,
	}
	if articleID != "" {
		body["articleId"] = articleID
	}
	if referrer != "" {
		body["referrerHost"] = referrer
	}
	return e.publicPost("/v1/events/pageview", visitor, body, nil)
}

func TestCORSAndValidation(t *testing.T) {
	e := newTestEnv(t)

	// Preflight from allowed origin.
	req, _ := http.NewRequest(http.MethodOptions, e.ts.URL+"/v1/events/pageview", nil)
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != testOrigin {
		t.Fatalf("preflight = %d acao=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "X-Visitor-Id") {
		t.Fatalf("preflight missing allowed headers")
	}

	// Disallowed origin is rejected.
	status, _, _ := e.do(http.MethodGet, "/v1/stats/site", nil, map[string]string{"Origin": "https://evil.example"})
	if status != http.StatusForbidden {
		t.Fatalf("disallowed origin status = %d", status)
	}
	// POST without origin is rejected.
	status, _, _ = e.do(http.MethodPost, "/v1/events/pageview", map[string]any{}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("missing origin status = %d", status)
	}
	// Missing client header / visitor header.
	eid := "11111111-1111-4111-8111-111111111111"
	status, _ = e.publicPost("/v1/events/pageview", testVisitor, map[string]any{
		"eventId": eid, "path": "/", "language": "en", "navigation": "load",
	}, map[string]string{"X-BillW-Client": ""})
	if status != http.StatusBadRequest {
		t.Fatalf("missing client header status = %d", status)
	}
	status, _ = e.publicPost("/v1/events/pageview", "bad", map[string]any{
		"eventId": eid, "path": "/", "language": "en", "navigation": "load",
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid visitor status = %d", status)
	}
	// Unknown JSON field.
	status, _ = e.publicPost("/v1/events/pageview", testVisitor, map[string]any{
		"eventId": eid, "path": "/", "language": "en", "navigation": "load", "extra": 1,
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", status)
	}
	// Oversized body.
	big := strings.Repeat("a", 4096)
	status, _ = e.publicPost("/v1/events/pageview", testVisitor, map[string]any{
		"eventId": eid, "path": "/", "language": "en", "navigation": "load", "articleId": big,
	}, nil)
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d", status)
	}
	// Invalid article id (SQLi-ish) rejected.
	status, _, _ = e.do(http.MethodGet, "/v1/articles/abc%27or%201%3D1/stats", nil, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid article id status = %d", status)
	}
}

func TestPageViewsStatsAndIdempotency(t *testing.T) {
	e := newTestEnv(t)
	eid := "11111111-1111-4111-8111-111111111111"
	status, data := e.postView(testVisitor, eid, "/", "", "en", "load", "www.google.com")
	if status != http.StatusOK {
		t.Fatalf("pageview status = %d %s", status, data)
	}
	// Retry same event id.
	status, data = e.postView(testVisitor, eid, "/", "", "en", "load", "www.google.com")
	if status != http.StatusOK || !strings.Contains(string(data), `"duplicate":true`) {
		t.Fatalf("retry should be duplicate: %d %s", status, data)
	}
	// Same path within 5s with new event id dedupes.
	status, data = e.postView(testVisitor, "22222222-2222-4222-8222-222222222222", "/", "", "en", "load", "")
	if status != http.StatusOK || !strings.Contains(string(data), `"duplicate":true`) {
		t.Fatalf("short window should dedupe: %d %s", status, data)
	}
	// Bot UA is ignored.
	status, _, data = e.do(http.MethodPost, "/v1/events/pageview", map[string]any{
		"eventId": "33333333-3333-4333-8333-333333333333", "path": "/essays", "language": "en", "navigation": "load",
	}, map[string]string{
		"Origin": testOrigin, "X-Visitor-Id": testVisitor, "X-BillW-Client": "1",
		"User-Agent": "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
	})
	if status != http.StatusOK || strings.Contains(string(data), `"duplicate":true`) {
		t.Fatalf("bot view response unexpected: %d %s", status, data)
	}
	// Stats only count the one valid view.
	status, _, data = e.do(http.MethodGet, "/v1/stats/site", nil, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("site stats status = %d", status)
	}
	stats := decodeMap(t, data)
	if stats["pv"].(float64) != 1 || stats["uv"].(float64) != 1 {
		t.Fatalf("site stats = %v", stats)
	}

	// Article views in both languages by two visitors.
	status, _ = e.postView(testVisitor, "44444444-4444-4444-8444-444444444444", "/essays/hong-kong-to-seoul", "hong-kong-to-seoul", "en", "load", "x.com")
	if status != http.StatusOK {
		t.Fatalf("en article view status = %d", status)
	}
	status, _ = e.postView(testVisitor2, "55555555-5555-4555-8555-555555555555", "/essays/hong-kong-to-seoul/zh", "hong-kong-to-seoul", "zh", "load", "")
	if status != http.StatusOK {
		t.Fatalf("zh article view status = %d", status)
	}
	status, _, data = e.do(http.MethodGet, "/v1/articles/hong-kong-to-seoul/stats", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("article stats status = %d", status)
	}
	article := decodeMap(t, data)
	if article["pv"].(float64) != 2 || article["uv"].(float64) != 2 {
		t.Fatalf("article stats = %v", article)
	}
	// Wrong language for path rejected.
	status, data = e.postView(testVisitor3, "66666666-6666-4666-8666-666666666666", "/essays/hong-kong-to-seoul/zh", "hong-kong-to-seoul", "en", "load", "")
	if status != http.StatusBadRequest {
		t.Fatalf("mismatched language status = %d %s", status, data)
	}
	// Public config.
	status, _, data = e.do(http.MethodGet, "/v1/config", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("config status = %d", status)
	}
	cfg := decodeMap(t, data)
	if cfg["commentsEnabled"] != true || cfg["guestbookEnabled"] != true || cfg["turnstileSiteKey"] != config.TestSiteKeyPass {
		t.Fatalf("public config = %v", cfg)
	}
	problems, err := e.srv.Analytics.Verify(context.Background())
	if err != nil || len(problems) > 0 {
		t.Fatalf("verify: %v %v", problems, err)
	}
}

func TestLikesIdempotentAndConcurrent(t *testing.T) {
	e := newTestEnv(t)
	article := "hong-kong-to-seoul"

	status, _, data := e.do(http.MethodGet, "/v1/articles/"+article+"/like", nil, map[string]string{"Origin": testOrigin, "X-Visitor-Id": testVisitor})
	if status != http.StatusOK || decodeMap(t, data)["liked"] != false {
		t.Fatalf("initial like state: %d %s", status, data)
	}
	status, data = e.publicPost("/v1/articles/"+article+"/like", testVisitor, map[string]string{"action": "like"}, nil)
	if status != http.StatusOK {
		t.Fatalf("like status = %d %s", status, data)
	}
	liked := decodeMap(t, data)
	if liked["liked"] != true || liked["likes"].(float64) != 1 {
		t.Fatalf("like response = %v", liked)
	}
	// Repeating like is idempotent.
	_, data = e.publicPost("/v1/articles/"+article+"/like", testVisitor, map[string]string{"action": "like"}, nil)
	if decodeMap(t, data)["likes"].(float64) != 1 {
		t.Fatalf("repeat like incremented count: %s", data)
	}
	// Explicit target state: unlike twice.
	_, data = e.publicPost("/v1/articles/"+article+"/like", testVisitor, map[string]string{"action": "unlike"}, nil)
	if decodeMap(t, data)["liked"] != false || decodeMap(t, data)["likes"].(float64) != 0 {
		t.Fatalf("unlike response = %s", data)
	}
	_, data = e.publicPost("/v1/articles/"+article+"/like", testVisitor, map[string]string{"action": "unlike"}, nil)
	if decodeMap(t, data)["likes"].(float64) != 0 {
		t.Fatalf("repeat unlike changed count: %s", data)
	}
	// Invalid action.
	status, _ = e.publicPost("/v1/articles/"+article+"/like", testVisitor, map[string]string{"action": "toggle"}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("toggle action should be rejected, got %d", status)
	}
	// Concurrent likes from the same visitor keep a single row.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.publicPost("/v1/articles/"+article+"/like", testVisitor3, map[string]string{"action": "like"}, nil)
		}()
	}
	wg.Wait()
	_, data = e.publicPost("/v1/articles/"+article+"/like", testVisitor3, map[string]string{"action": "like"}, nil)
	if decodeMap(t, data)["likes"].(float64) != 1 {
		t.Fatalf("concurrent same-visitor likes = %s", data)
	}
	// Concurrent likes from distinct visitors all count.
	var wg2 sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg2.Add(1)
		visitor := "visitor-concurrent-" + string(rune('a'+i)) + "-0001"
		go func(v string) {
			defer wg2.Done()
			e.publicPost("/v1/articles/"+article+"/like", v, map[string]string{"action": "like"}, nil)
		}(visitor)
	}
	wg2.Wait()
	_, _, data = e.do(http.MethodGet, "/v1/articles/"+article+"/stats", nil, nil)
	stats := decodeMap(t, data)
	if stats["likes"].(float64) != 9 {
		t.Fatalf("likes after concurrent visitors = %v", stats)
	}
}

func TestCommentsModerationRepliesReports(t *testing.T) {
	e := newTestEnv(t)
	article := "which-part-would-you-do-again"
	base := "/v1/articles/" + article + "/comments"

	// Missing Turnstile token.
	status, data := e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "body": "hello", "language": "en",
	}, nil)
	if status != http.StatusBadRequest || !strings.Contains(string(data), "verification_failed") {
		t.Fatalf("missing turnstile: %d %s", status, data)
	}
	// Valid comment with XSS payload goes to pending and requires email verification.
	token := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	status, data = e.publicPost(base, testVisitor, map[string]any{
		"clientToken": token, "displayName": "Alice", "email": "alice@example.com", "language": "en",
		"body":           "**Hello** <script>alert(1)</script> [x](javascript:alert(1))",
		"turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create comment: %d %s", status, data)
	}
	created := decodeMap(t, data)
	rootID := int64(created["id"].(float64))
	if created["status"] != "pending" {
		t.Fatalf("new comment should be pending: %s", data)
	}
	if created["verificationRequired"] != true {
		t.Fatalf("new comment should require email verification: %s", data)
	}
	// Unverified comments cannot be approved by the admin.
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(rootID)+"/approve", nil)
	if status != http.StatusConflict || !strings.Contains(string(data), "email_unverified") {
		t.Fatalf("approve before verification: %d %s", status, data)
	}
	verifyResult := e.verifyLatestEmailToken("alice@example.com")
	visitor := verifyResult["visitor"].(map[string]any)
	if visitor["emailVerified"] != true || visitor["displayName"] != "Alice" {
		t.Fatalf("verified visitor profile unexpected: %s", data)
	}
	// Idempotent retry returns the same id even within the min-gap window.
	status, data = e.publicPost(base, testVisitor, map[string]any{
		"clientToken": token, "nickname": "Alice", "language": "en",
		"body":           "**Hello** <script>alert(1)</script> [x](javascript:alert(1))",
		"turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated || int64(decodeMap(t, data)["id"].(float64)) != rootID {
		t.Fatalf("idempotent retry: %d %s", status, data)
	}
	// Same visitor immediately posting a new comment hits the min gap.
	status, data = e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "cccccccc-cccc-4ccc-8ccc-cccccccccccc", "language": "en",
		"body": "second message", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusTooManyRequests {
		t.Fatalf("min gap: %d %s", status, data)
	}
	// Pending comment is not public.
	status, _, data = e.do(http.MethodGet, base, nil, nil)
	if status != http.StatusOK || decodeMap(t, data)["total"].(float64) != 0 {
		t.Fatalf("pending comment leaked publicly: %d %s", status, data)
	}

	// Admin moderation (already signed in above).
	status, data = e.adminRequest(http.MethodPost, "/api/comments/1/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, data)
	}
	status, _, data = e.do(http.MethodGet, base, nil, nil)
	page := decodeMap(t, data)
	if page["total"].(float64) != 1 {
		t.Fatalf("published total = %v", page)
	}
	items := page["items"].([]any)
	first := items[0].(map[string]any)
	html := first["bodyHtml"].(string)
	if !strings.Contains(html, "<strong>Hello</strong>") || strings.Contains(html, "<script") || strings.Contains(strings.ToLower(html), "javascript:") {
		t.Fatalf("sanitized html unexpected: %s", html)
	}

	// Reply by visitor 2 (fresh browser → email verification required).
	e.logoutVisitor()
	status, data = e.publicPost(base, testVisitor2, map[string]any{
		"clientToken": "dddddddd-dddd-4ddd-8ddd-dddddddddddd", "displayName": "Bob", "email": "bob@example.com", "language": "en",
		"body": "Reply one", "parentId": rootID, "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("reply: %d %s", status, data)
	}
	replyID := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("bob@example.com")
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(replyID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve reply: %d %s", status, data)
	}
	// Reply to the reply by visitor 3 gets flattened under the root.
	e.logoutVisitor()
	status, data = e.publicPost(base, testVisitor3, map[string]any{
		"clientToken": "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", "displayName": "Carol", "email": "carol@example.com", "language": "en",
		"body": "Reply to reply", "parentId": replyID, "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("nested reply: %d %s", status, data)
	}
	nestedID := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("carol@example.com")
	status, _ = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(nestedID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve nested: %d", status)
	}
	// Admin reply.
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(rootID)+"/reply", map[string]string{"body": "Thanks for reading!"})
	if status != http.StatusCreated {
		t.Fatalf("admin reply: %d %s", status, data)
	}
	status, _, data = e.do(http.MethodGet, base, nil, nil)
	page = decodeMap(t, data)
	root := page["items"].([]any)[0].(map[string]any)
	replies := root["replies"].([]any)
	if len(replies) != 3 {
		t.Fatalf("expected 3 replies (2 visitors + 1 admin), got %d: %s", len(replies), data)
	}
	adminSeen := false
	for _, raw := range replies {
		reply := raw.(map[string]any)
		if reply["isAdmin"] == true {
			adminSeen = true
			if reply["nickname"] != "BillW Gong" || reply["owner"] != true || reply["verified"] != true {
				t.Fatalf("owner reply profile = %v", reply)
			}
		}
		if reply["id"].(float64) == float64(nestedID) {
			if reply["parentId"].(float64) != float64(rootID) || reply["replyToId"].(float64) != float64(replyID) {
				t.Fatalf("nested reply not flattened correctly: %v", reply)
			}
			if reply["replyToName"] != "Bob" {
				t.Fatalf("replyToName = %v", reply["replyToName"])
			}
		}
	}
	if !adminSeen {
		t.Fatalf("admin reply missing")
	}

	// Report flow.
	status, data = e.publicPost("/v1/reports", testVisitor2, map[string]any{"commentId": rootID, "reason": "spam"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("report: %d %s", status, data)
	}
	status, _ = e.publicPost("/v1/reports", testVisitor2, map[string]any{"commentId": rootID, "reason": "spam"}, nil)
	if status != http.StatusCreated {
		t.Fatalf("duplicate report should be idempotent, got %d", status)
	}
	status, data = e.adminRequest(http.MethodGet, "/api/reports?status=open", nil)
	if status != http.StatusOK {
		t.Fatalf("list reports: %d %s", status, data)
	}
	reports := decodeMap(t, data)["items"].([]any)
	if len(reports) != 1 {
		t.Fatalf("expected 1 open report, got %d", len(reports))
	}
	reportID := int64(reports[0].(map[string]any)["id"].(float64))
	status, data = e.adminRequest(http.MethodPost, "/api/reports/"+itoa(reportID)+"/resolve", map[string]string{"action": "delete"})
	if status != http.StatusOK {
		t.Fatalf("resolve report: %d %s", status, data)
	}
	status, _, data = e.do(http.MethodGet, base, nil, nil)
	if decodeMap(t, data)["total"].(float64) != 0 {
		t.Fatalf("deleted thread still public: %s", data)
	}
	// CSRF is required for moderation.
	status, _, _ = e.do(http.MethodPost, "/api/comments/1/approve", nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("missing csrf status = %d", status)
	}
}

func TestGuestbookFlow(t *testing.T) {
	e := newTestEnv(t)
	// Replies are not allowed on the guestbook.
	status, _ := e.publicPost("/v1/guestbook", testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "body": "hi", "language": "en",
		"parentId": 1, "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("guestbook reply should be rejected, got %d", status)
	}
	status, data := e.publicPost("/v1/guestbook", testVisitor, map[string]any{
		"clientToken": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "displayName": "Alice", "email": "alice@example.com", "language": "zh",
		"body": "你好，**世界**", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create guestbook: %d %s", status, data)
	}
	id := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("alice@example.com")
	// Pending is hidden.
	_, _, data = e.do(http.MethodGet, "/v1/guestbook", nil, nil)
	if decodeMap(t, data)["total"].(float64) != 0 {
		t.Fatalf("pending guestbook message leaked")
	}
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(id)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve guestbook: %d %s", status, data)
	}
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(id)+"/reply", map[string]string{"body": "欢迎！"})
	if status != http.StatusCreated {
		t.Fatalf("guestbook admin reply: %d %s", status, data)
	}
	_, _, data = e.do(http.MethodGet, "/v1/guestbook", nil, nil)
	page := decodeMap(t, data)
	if page["total"].(float64) != 1 {
		t.Fatalf("guestbook total = %v", page)
	}
	item := page["items"].([]any)[0].(map[string]any)
	replies := item["replies"].([]any)
	if len(replies) != 1 || replies[0].(map[string]any)["isAdmin"] != true {
		t.Fatalf("guestbook admin reply missing: %s", data)
	}
}

func TestAdminAuthCSRFAndSettings(t *testing.T) {
	e := newTestEnv(t)
	// Unauthenticated admin API is rejected.
	status, _, _ := e.do(http.MethodGet, "/api/overview", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauth overview status = %d", status)
	}
	// Wrong credentials then brute-force limiter.
	for i := 0; i < 5; i++ {
		status, _, data := e.do(http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": "wrong-password"}, nil)
		if status != http.StatusUnauthorized || strings.Contains(string(data), "admin") {
			t.Fatalf("wrong login attempt %d: %d %s", i, status, data)
		}
	}
	status, _, _ = e.do(http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": "wrong-password"}, nil)
	if status != http.StatusTooManyRequests {
		t.Fatalf("expected brute-force limiter 429, got %d", status)
	}

	// Fresh environment for successful auth.
	e2 := newTestEnv(t)
	e2.login()
	status, data := e2.adminRequest(http.MethodGet, "/api/auth/me", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"username":"admin"`) {
		t.Fatalf("me: %d %s", status, data)
	}
	// Mutations require CSRF.
	status, _, _ = e2.do(http.MethodPatch, "/api/settings", map[string]any{"commentsEnabled": false}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("settings without csrf status = %d", status)
	}
	// Wrong Origin rejected even with CSRF.
	status, _, _ = e2.do(http.MethodPatch, "/api/settings", map[string]any{"commentsEnabled": false}, map[string]string{
		"X-CSRF-Token": e2.csrf, "Origin": "https://evil.example",
	})
	if status != http.StatusForbidden {
		t.Fatalf("settings wrong origin status = %d", status)
	}
	status, data = e2.adminRequest(http.MethodPatch, "/api/settings", map[string]any{"commentsEnabled": false})
	if status != http.StatusOK || !strings.Contains(string(data), `"commentsEnabled":false`) {
		t.Fatalf("disable comments: %d %s", status, data)
	}
	_, _, data = e2.do(http.MethodGet, "/v1/config", nil, nil)
	if decodeMap(t, data)["commentsEnabled"] != false {
		t.Fatalf("public config should reflect disabled comments: %s", data)
	}
	status, data = e2.publicPost("/v1/articles/hong-kong-to-seoul/comments", testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "body": "hi", "language": "en", "turnstileToken": "x",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(data), "comments_disabled") {
		t.Fatalf("comment while disabled: %d %s", status, data)
	}
	status, _ = e2.adminRequest(http.MethodPatch, "/api/settings", map[string]any{"commentsEnabled": true})
	if status != http.StatusOK {
		t.Fatalf("re-enable comments: %d", status)
	}
	// Password change requires current password.
	status, _ = e2.adminRequest(http.MethodPost, "/api/auth/password", map[string]string{"currentPassword": "wrong", "newPassword": "another-strong-pass"})
	if status != http.StatusUnauthorized {
		t.Fatalf("password change with wrong current = %d", status)
	}
	// Logout invalidates the session.
	status, data = e2.adminRequest(http.MethodPost, "/api/auth/logout", nil)
	_ = data
	if status != http.StatusOK {
		t.Fatalf("logout status = %d", status)
	}
	status, _, _ = e2.do(http.MethodGet, "/api/auth/me", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d", status)
	}
}

func TestProductionServerDisablesWritesWithoutRealKeys(t *testing.T) {
	e := newTestEnvCustom(t, func(cfg *config.Config) {
		cfg.Env = "production"
		cfg.TurnstileSiteKey = config.TestSiteKeyPass
		cfg.TurnstileSecret = config.TestSecretPass
	})
	status, _, data := e.do(http.MethodGet, "/v1/config", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("config status = %d", status)
	}
	cfgResp := decodeMap(t, data)
	if cfgResp["commentsEnabled"] != false || cfgResp["guestbookEnabled"] != false || cfgResp["turnstileSiteKey"] != "" {
		t.Fatalf("production config with test keys must disable writes: %s", data)
	}
	status, data = e.publicPost("/v1/articles/hong-kong-to-seoul/comments", testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "body": "hi", "language": "en", "turnstileToken": "x",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(data), "writes_unavailable") {
		t.Fatalf("comment write should be rejected in production without live keys: %d %s", status, data)
	}
	status, data = e.publicPost("/v1/guestbook", testVisitor, map[string]any{
		"clientToken": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "body": "hi", "language": "en", "turnstileToken": "x",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(data), "writes_unavailable") {
		t.Fatalf("guestbook write should be rejected in production without live keys: %d %s", status, data)
	}
	// Likes and page views keep working while comments are disabled.
	status, _ = e.postView(testVisitor, "11111111-1111-4111-8111-111111111111", "/", "", "en", "load", "")
	if status != http.StatusOK {
		t.Fatalf("page view should still work: %d", status)
	}
	status, _ = e.publicPost("/v1/articles/hong-kong-to-seoul/like", testVisitor, map[string]string{"action": "like"}, nil)
	if status != http.StatusOK {
		t.Fatalf("like should still work: %d", status)
	}
}

func TestProdDisablesWritesWithTestKeys(t *testing.T) {
	cfg := &config.Config{
		Env: "production", TurnstileSiteKey: config.TestSiteKeyPass, TurnstileSecret: config.TestSecretPass,
		VisitorPepper: strings.Repeat("x", 40),
	}
	if cfg.TurnstileReady() {
		t.Fatal("production must not accept Cloudflare test keys for public writes")
	}
	cfg.TurnstileSiteKey, cfg.TurnstileSecret = "", ""
	if cfg.TurnstileReady() {
		t.Fatal("missing keys must disable public writes")
	}
	cfg.TurnstileSiteKey, cfg.TurnstileSecret = "0x4AAAAAAArealSiteKeyExample", "0x4AAAAAAArealSecretExample"
	if !cfg.TurnstileReady() {
		t.Fatal("real keys should enable public writes")
	}
	dev := &config.Config{Env: "development", TurnstileSiteKey: config.TestSiteKeyPass, TurnstileSecret: config.TestSecretPass}
	if !dev.TurnstileReady() {
		t.Fatal("development should accept test keys")
	}
}

func TestAdminAnalyticsExportAndSystem(t *testing.T) {
	e := newTestEnv(t)
	// Seed views: home via Google, article en via X, article zh direct, essays SPA.
	e.postView(testVisitor, "11111111-1111-4111-8111-111111111111", "/", "", "en", "load", "www.google.com")
	e.postView(testVisitor, "22222222-2222-4222-8222-222222222222", "/essays/hong-kong-to-seoul", "hong-kong-to-seoul", "en", "spa", "")
	e.postView(testVisitor2, "33333333-3333-4333-8333-333333333333", "/essays/hong-kong-to-seoul/zh", "hong-kong-to-seoul", "zh", "load", "x.com")
	e.postView(testVisitor3, "44444444-4444-4444-8444-444444444444", "/guestbook", "", "en", "load", "")
	e.publicPost("/v1/articles/hong-kong-to-seoul/like", testVisitor, map[string]string{"action": "like"}, nil)
	e.login()

	status, data := e.adminRequest(http.MethodGet, "/api/overview?range=7d", nil)
	if status != http.StatusOK {
		t.Fatalf("overview: %d %s", status, data)
	}
	overview := decodeMap(t, data)
	totals := overview["totals"].(map[string]any)
	if totals["pv"].(float64) != 4 || totals["uv"].(float64) != 3 {
		t.Fatalf("overview totals = %v", totals)
	}
	if len(overview["series"].([]any)) != 7 {
		t.Fatalf("overview series should have 7 points: %v", overview["series"])
	}
	if overview["newLikes"].(float64) != 1 {
		t.Fatalf("newLikes = %v", overview["newLikes"])
	}
	top := overview["topArticles"].([]any)
	if len(top) != 1 || top[0].(map[string]any)["articleId"] != "hong-kong-to-seoul" {
		t.Fatalf("top articles = %v", top)
	}

	for _, view := range []string{"pages", "articles", "sources", "languages"} {
		status, data = e.adminRequest(http.MethodGet, "/api/analytics?view="+view, nil)
		if status != http.StatusOK {
			t.Fatalf("analytics %s: %d %s", view, status, data)
		}
		payload := decodeMap(t, data)
		if payload["view"] != view {
			t.Fatalf("analytics %s payload = %v", view, payload)
		}
	}
	// Article detail.
	status, data = e.adminRequest(http.MethodGet, "/api/analytics/article?id=hong-kong-to-seoul", nil)
	if status != http.StatusOK {
		t.Fatalf("article analytics: %d %s", status, data)
	}
	detail := decodeMap(t, data)
	rangeObj := detail["range"].(map[string]any)
	if rangeObj["pv"].(float64) != 2 || rangeObj["enPv"].(float64) != 1 || rangeObj["zhPv"].(float64) != 1 {
		t.Fatalf("article detail range = %v", rangeObj)
	}
	// CSV export with BOM and safe cells.
	status, _, data = e.do(http.MethodGet, "/api/analytics/export?view=pages", nil, nil)
	if status != http.StatusOK || !bytes.HasPrefix(data, []byte("\xEF\xBB\xBF")) {
		t.Fatalf("export csv status=%d prefix=%q", status, data[:min(6, len(data))])
	}
	if !strings.Contains(string(data), "date_from,date_to,path,pv,share_pct") || !strings.Contains(string(data), "/essays/hong-kong-to-seoul") {
		t.Fatalf("export csv content unexpected: %s", data)
	}
	// System status.
	status, data = e.adminRequest(http.MethodGet, "/api/system", nil)
	if status != http.StatusOK {
		t.Fatalf("system: %d %s", status, data)
	}
	system := decodeMap(t, data)
	service := system["service"].(map[string]any)
	if service["version"] != "test" {
		t.Fatalf("system service = %v", service)
	}
	database := system["database"].(map[string]any)
	if database["schemaVersion"].(float64) < 1 || database["journalMode"] != "wal" || database["quickCheck"] != "ok" {
		t.Fatalf("system database = %v", database)
	}
	// Likes admin.
	status, data = e.adminRequest(http.MethodGet, "/api/engagement/likes?range=30d", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"totalLikes":1`) {
		t.Fatalf("admin likes: %d %s", status, data)
	}
	if csvSafe("=cmd|' /C calc'!A0") != "'=cmd|' /C calc'!A0" {
		t.Fatalf("csv formula injection not neutralised")
	}
	// Admin comments list filters.
	status, data = e.adminRequest(http.MethodGet, "/api/comments?scope=all&status=pending", nil)
	if status != http.StatusOK {
		t.Fatalf("admin comments: %d %s", status, data)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
