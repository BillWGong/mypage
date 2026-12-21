package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/gravatar"
)

func (e *testEnv) requestVerification(email string, notify map[string]any) (int, []byte) {
	e.t.Helper()
	body := map[string]any{"email": email}
	if notify != nil {
		body["notify"] = notify
	}
	return e.publicPost("/v1/visitors/request-verification", testVisitor, body, nil)
}

// signInByEmail clears any visitor cookie and completes a fresh email
// verification flow for the address, leaving the session cookie on e.client.
func (e *testEnv) signInByEmail(email string, notify map[string]any) map[string]any {
	e.t.Helper()
	e.logoutVisitor()
	status, data := e.requestVerification(email, notify)
	if status != http.StatusOK || !strings.Contains(string(data), `"ok":true`) {
		e.t.Fatalf("request verification: %d %s", status, data)
	}
	return e.verifyLatestEmailToken(email)
}

func (e *testEnv) visitorID(email string) string {
	e.t.Helper()
	var id string
	if err := e.store.R.QueryRow(`SELECT id FROM visitor_accounts WHERE email = ?`, email).Scan(&id); err != nil {
		e.t.Fatalf("visitor %s: %v", email, err)
	}
	return id
}

func (e *testEnv) jobCount(kind, status string) int {
	e.t.Helper()
	var n int
	if err := e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = ? AND status = ?`, kind, status).Scan(&n); err != nil {
		e.t.Fatalf("job count: %v", err)
	}
	return n
}

func TestEmailImpersonationAndVerificationGating(t *testing.T) {
	e := newTestEnv(t)
	base := "/v1/articles/sample-article/comments"

	// 1. New visitor submits without a session.
	token1 := "11111111-1111-4111-8111-111111111111"
	status, data := e.publicPost(base, testVisitor, map[string]any{
		"clientToken": token1, "displayName": "Alice", "email": "Alice@Example.com", "language": "en",
		"body": "First comment", "turnstileToken": "test-token", "notify": map[string]any{"replies": true},
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, data)
	}
	created := decodeMap(t, data)
	firstID := int64(created["id"].(float64))
	if created["verificationRequired"] != true || created["emailMasked"] != "a***@example.com" {
		t.Fatalf("unexpected create response: %s", data)
	}
	if strings.Contains(string(data), "alice@example.com") || strings.Contains(strings.ToLower(string(data)), "alice@example") {
		t.Fatalf("raw email leaked in API response: %s", data)
	}

	// 2. Unverified content is never public.
	_, _, data = e.do(http.MethodGet, base, nil, nil)
	if decodeMap(t, data)["total"].(float64) != 0 {
		t.Fatalf("unverified comment leaked publicly: %s", data)
	}
	// Preview shows the pending comment before the email owner confirms, and
	// never consumes the single-use token.
	var varsJSON string
	if err := e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'verify_email' AND recipient_email = 'alice@example.com' ORDER BY id DESC LIMIT 1`).Scan(&varsJSON); err != nil {
		t.Fatal(err)
	}
	var vars map[string]string
	_ = json.Unmarshal([]byte(varsJSON), &vars)
	verifyToken := vars["verify_url"][strings.Index(vars["verify_url"], "token=")+len("token="):]
	_, _, previewData := e.do(http.MethodGet, "/v1/visitors/verify-preview?token="+url.QueryEscape(verifyToken), nil, nil)
	preview := decodeMap(t, previewData)
	if preview["email"] != "alice@example.com" || preview["displayName"] != "Alice" {
		t.Fatalf("preview: %s", previewData)
	}
	if pc, ok := preview["pendingComment"].(map[string]any); !ok || pc["bodyPreview"] != "First comment" {
		t.Fatalf("preview should include pending comment: %s", previewData)
	}
	status, _, _ = e.do(http.MethodGet, "/v1/visitors/verify-preview?token="+url.QueryEscape(verifyToken), nil, nil)
	if status != http.StatusOK {
		t.Fatalf("preview consumed token: %d", status)
	}
	// Admin cannot approve before verification.
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(firstID)+"/approve", nil)
	if status != http.StatusConflict || !strings.Contains(string(data), "email_unverified") {
		t.Fatalf("approve unverified: %d %s", status, data)
	}

	// 3. An attacker (different browser, no session) submits using Alice's email.
	e.logoutVisitor()
	token2 := "22222222-2222-4222-8222-222222222222"
	status, data = e.publicPost(base, testVisitor2, map[string]any{
		"clientToken": token2, "displayName": "Mallory", "email": "alice@example.com", "language": "en",
		"body": "Forged message", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("attacker create: %d %s", status, data)
	}
	forgedID := int64(decodeMap(t, data)["id"].(float64))

	// The existing account identity is never modified by unauthenticated input,
	// and the comment snapshot uses the existing display name.
	status, data = e.adminRequest(http.MethodGet, "/api/visitors?q=alice", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"displayName":"Alice"`) || strings.Contains(string(data), "Mallory") {
		t.Fatalf("existing account modified by attacker: %d %s", status, data)
	}
	status, data = e.adminRequest(http.MethodGet, "/api/comments?scope=article&status=pending", nil)
	if status != http.StatusOK || strings.Contains(string(data), "Mallory") {
		t.Fatalf("attacker display name leaked into comment snapshot: %d %s", status, data)
	}
	_ = forgedID

	// The real mailbox owner completes verification; only then can comments be approved.
	e.verifyLatestEmailToken("alice@example.com")
	resp, err := e.client.Get(e.ts.URL + "/v1/visitor/me")
	if err != nil {
		t.Fatal(err)
	}
	meData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	me := decodeMap(t, meData)["visitor"].(map[string]any)
	if me["displayName"] != "Alice" || me["emailVerified"] != true {
		t.Fatalf("verified visitor profile: %s", meData)
	}
	if _, hasEmail := me["email"]; hasEmail {
		t.Fatalf("public visitor API exposed email: %s", meData)
	}
	// Approve now succeeds and public API never exposes the email.
	status, _ = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(firstID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve after verification: %d", status)
	}
	_, _, pubData := e.do(http.MethodGet, base, nil, nil)
	if !strings.Contains(string(pubData), "First comment") || strings.Contains(string(pubData), "alice@example.com") {
		t.Fatalf("public listing unexpected: %s", pubData)
	}

	// 4. Without a session an attacker cannot change profile, like, or post as owner.
	e.logoutVisitor()
	status, _, _ = e.do(http.MethodPatch, "/v1/visitor/me", map[string]any{"displayName": "Hacked"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusUnauthorized {
		t.Fatalf("anonymous profile update: %d", status)
	}
	status, _, _ = e.do(http.MethodPost, "/v1/owner/comments", map[string]any{"scope": "guestbook", "language": "en", "body": "fake owner", "clientToken": "33333333-3333-4333-8333-333333333333"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusUnauthorized {
		t.Fatalf("forged owner comment accepted: %d", status)
	}
	status, _, _ = e.do(http.MethodPost, "/v1/comments/"+itoa(firstID)+"/like", map[string]string{"action": "like"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusUnauthorized {
		t.Fatalf("anonymous like accepted: %d", status)
	}

	// 5. Forged nickname markers cannot grant verification or owner status.
	e.logoutVisitor()
	status, data = e.publicPost("/v1/guestbook", testVisitor3, map[string]any{
		"clientToken": "44444444-4444-4444-8444-444444444444", "displayName": "BillW Gong", "email": "faker@example.com",
		"language": "en", "body": "I am the owner", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("fake owner name submit: %d %s", status, data)
	}
	fakeID := int64(decodeMap(t, data)["id"].(float64))
	e.signInByEmail("faker@example.com", nil)
	status, _ = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(fakeID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve fake: %d", status)
	}
	_, _, gbData := e.do(http.MethodGet, "/v1/guestbook", nil, nil)
	gbItems := decodeMap(t, gbData)["items"].([]any)
	if len(gbItems) != 1 {
		t.Fatalf("guestbook items: %s", gbData)
	}
	item := gbItems[0].(map[string]any)
	if item["owner"] != false || item["verified"] != false || item["role"] != "visitor" || item["isAdmin"] != false {
		t.Fatalf("nickname marker granted identity: %s", item)
	}
	if strings.Contains(string(gbData), "faker@example.com") || strings.Contains(string(gbData), "email_hash") {
		t.Fatalf("email leaked in public listing: %s", gbData)
	}

	// 6. Admin visitor listing shows email (authenticated admin only).
	status, data = e.adminRequest(http.MethodGet, "/api/visitors?q=faker", nil)
	if status != http.StatusOK || !strings.Contains(string(data), "faker@example.com") {
		t.Fatalf("admin visitors: %d %s", status, data)
	}
	// Visitor endpoints require admin session.
	e2 := newTestEnv(t)
	status, _, _ = e2.do(http.MethodGet, "/api/visitors", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated visitors endpoint: %d", status)
	}
}

func TestVerificationNoEnumerationAndTokenHardening(t *testing.T) {
	e := newTestEnv(t)
	// Existing vs unknown email produce identical generic responses.
	status1, data1 := e.requestVerification("known@example.com", nil)
	e.logoutVisitor()
	status2, data2 := e.requestVerification("known@example.com", nil)
	if status1 != http.StatusOK || status2 != http.StatusOK || string(data1) != string(data2) {
		t.Fatalf("responses differ: %d %s vs %d %s", status1, data1, status2, data2)
	}
	// Throttle: third request in the same minute does not create another job.
	e.logoutVisitor()
	e.requestVerification("known@example.com", nil)
	e.logoutVisitor()
	e.requestVerification("known@example.com", nil)
	var jobs int
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'verify_email' AND recipient_email = 'known@example.com'`).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("expected 1 verification job under throttle, got %d", jobs)
	}
	// Invalid email is rejected (not an enumeration vector).
	status, _ := e.requestVerification("not-an-email", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid email status = %d", status)
	}

	// Invalid / tampered / replayed tokens.
	status, _ = e.publicPost("/v1/visitors/verify", testVisitor, map[string]string{"token": "not-a-real-token"}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid token status = %d", status)
	}
	var varsJSON string
	_ = e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'verify_email' ORDER BY id DESC LIMIT 1`).Scan(&varsJSON)
	var vars map[string]string
	_ = json.Unmarshal([]byte(varsJSON), &vars)
	rawToken := vars["verify_url"][strings.Index(vars["verify_url"], "token=")+len("token="):]
	// Token is single-use; first verify succeeds and sets a hardened cookie.
	status, data := e.publicPost("/v1/visitors/verify", testVisitor, map[string]string{"token": rawToken}, nil)
	if status != http.StatusOK {
		t.Fatalf("verify: %d %s", status, data)
	}
	status, _ = e.publicPost("/v1/visitors/verify", testVisitor, map[string]string{"token": rawToken}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("replayed token status = %d", status)
	}
	// Verify cookie attributes.
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/v1/visitors/verify", strings.NewReader(`{"token":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("X-Visitor-Id", testVisitor)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	_ = req
	// Sign in fresh to inspect Set-Cookie attributes.
	e.logoutVisitor()
	e.requestVerification("cookie@example.com", nil)
	varsJSON = ""
	_ = e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'verify_email' AND recipient_email = 'cookie@example.com' ORDER BY id DESC LIMIT 1`).Scan(&varsJSON)
	vars = nil
	_ = json.Unmarshal([]byte(varsJSON), &vars)
	tok := vars["verify_url"][strings.Index(vars["verify_url"], "token=")+len("token="):]
	req2, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/v1/visitors/verify", strings.NewReader(`{"token":"`+tok+`"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Origin", testOrigin)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	cookieFound := false
	for _, c := range resp2.Cookies() {
		if c.Name == "billw_visitor" {
			cookieFound = true
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
				t.Fatalf("visitor cookie attributes weak: %+v", c)
			}
		}
	}
	if !cookieFound {
		t.Fatal("visitor session cookie not set")
	}
}

func TestCommentLikesIdempotentSelfLikeAndCooldown(t *testing.T) {
	e := newTestEnv(t)
	base := "/v1/articles/sample-article/comments"
	// Alice submits a comment and enables like notifications.
	status, data := e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "displayName": "Alice", "email": "alice@example.com",
		"language": "en", "body": "Like me", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, data)
	}
	commentID := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("alice@example.com")
	// Enable optional like notifications for Alice.
	status, _, _ = e.do(http.MethodPatch, "/v1/visitor/me", map[string]any{
		"notify": map[string]any{"replies": false, "likes": true, "moderation": false, "account": false},
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("enable like pref: %d", status)
	}
	// Approve Alice's comment first so it is public and likeable.
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(commentID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, data)
	}
	// Self-like is rejected.
	status, data = e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor, map[string]string{"action": "like"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusForbidden || !strings.Contains(string(data), "self_like") {
		t.Fatalf("self like: %d %s", status, data)
	}
	// Sign in as Bob.
	e.signInByEmail("bob@example.com", nil)
	// Idempotent like, including concurrent retries.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "like"}, map[string]string{"Origin": testOrigin})
		}()
	}
	wg.Wait()
	status, data = e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "like"}, map[string]string{"Origin": testOrigin})
	likedResp := decodeMap(t, data)
	if status != http.StatusOK || likedResp["liked"] != true || likedResp["likes"].(float64) != 1 {
		t.Fatalf("like state: %d %s", status, data)
	}
	// Toggle is not accepted.
	status, _ = e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "toggle"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusBadRequest {
		t.Fatalf("toggle accepted: %d", status)
	}
	// Bob's like queues exactly one notification for Alice.
	if n := e.jobCount("comment_liked", "queued"); n != 1 {
		t.Fatalf("queued like notifications = %d, want 1", n)
	}
	// Unlike cancels the queued notification and is idempotent.
	status, data = e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "unlike"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK || decodeMap(t, data)["likes"].(float64) != 0 || decodeMap(t, data)["liked"] != false {
		t.Fatalf("unlike: %d %s", status, data)
	}
	e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "unlike"}, map[string]string{"Origin": testOrigin})
	if n := e.jobCount("comment_liked", "cancelled"); n != 1 {
		t.Fatalf("cancelled like notifications = %d, want 1", n)
	}
	// Re-liking within the cooldown must not create a second notification.
	e.publicPost("/v1/comments/"+itoa(commentID)+"/like", testVisitor2, map[string]string{"action": "like"}, map[string]string{"Origin": testOrigin})
	var totalLikes int
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'comment_liked'`).Scan(&totalLikes)
	if totalLikes != 1 {
		t.Fatalf("cooldown created duplicate like notification: %d", totalLikes)
	}
	// Public listing exposes count and likedByMe for the session visitor.
	_, _, listData := e.do(http.MethodGet, base, nil, nil)
	_ = listData
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+base, nil)
	req.Header.Set("Origin", testOrigin)
	// Use the cookie jar through a helper request.
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := decodeMap(t, body)
	item := page["items"].([]any)[0].(map[string]any)
	if item["likeCount"].(float64) != 1 || item["likedByMe"] != true {
		t.Fatalf("like state in listing: %s", body)
	}
	if item["avatarUrl"] == "" || item["role"] != "visitor" || item["verified"] != false {
		t.Fatalf("comment identity fields: %s", body)
	}
}

func TestPinsOwnerModeAndOwnerIdentity(t *testing.T) {
	e := newTestEnv(t)
	e.login()
	// Grant owner mode code (admin session + CSRF required).
	status, _, _ := e.do(http.MethodPost, "/api/owner/grant", nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("grant without csrf: %d", status)
	}
	status, data := e.adminRequest(http.MethodPost, "/api/owner/grant", nil)
	if status != http.StatusOK {
		t.Fatalf("grant: %d %s", status, data)
	}
	grant := decodeMap(t, data)
	code := grant["code"].(string)
	if !strings.HasPrefix(grant["activateUrl"].(string), "https://www.billw.top/owner?code=") {
		t.Fatalf("activate url: %v", grant)
	}
	// Exchange code (no admin cookie needed; simulate the public site with a fresh client).
	status, data = e.publicPost("/v1/owner/exchange", testVisitor, map[string]string{"code": code}, nil)
	if status != http.StatusOK {
		t.Fatalf("exchange: %d %s", status, data)
	}
	// Single-use: replay fails.
	status, _ = e.publicPost("/v1/owner/exchange", testVisitor, map[string]string{"code": code}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("grant replay status = %d", status)
	}
	// Owner session status; admin username must never be exposed.
	_, _, sessData := e.do(http.MethodGet, "/v1/owner/session", nil, nil)
	sess := decodeMap(t, sessData)
	if sess["owner"] != true {
		t.Fatalf("owner session: %s", sessData)
	}
	if strings.Contains(string(sessData), `"admin"`) || strings.Contains(string(sessData), `"username"`) {
		t.Fatalf("admin account info leaked: %s", sessData)
	}
	ownerProfile := sess["ownerProfile"].(map[string]any)
	if ownerProfile["displayName"] != "BillW Gong" || ownerProfile["avatarUrl"] != "/v1/avatars/owner" {
		t.Fatalf("owner profile: %v", ownerProfile)
	}
	// Owner comments are published immediately without Turnstile.
	status, data = e.publicPost("/v1/owner/comments", testVisitor, map[string]any{
		"scope": "article", "articleId": "sample-article", "language": "en", "body": "Owner announcement one",
		"clientToken": "11111111-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusCreated {
		t.Fatalf("owner comment: %d %s", status, data)
	}
	c1 := int64(decodeMap(t, data)["id"].(float64))
	status, data = e.publicPost("/v1/owner/comments", testVisitor, map[string]any{
		"scope": "article", "articleId": "sample-article", "language": "en", "body": "Owner announcement two",
		"clientToken": "22222222-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusCreated {
		t.Fatalf("owner comment 2: %d %s", status, data)
	}
	c2 := int64(decodeMap(t, data)["id"].(float64))
	// Pin second, then first; only one pinned per article section.
	status, _ = e.publicPost("/v1/owner/comments/"+itoa(c2)+"/pin", testVisitor, map[string]bool{"pinned": true}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("pin c2: %d", status)
	}
	status, _ = e.publicPost("/v1/owner/comments/"+itoa(c1)+"/pin", testVisitor, map[string]bool{"pinned": true}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("pin c1: %d", status)
	}
	_, _, listData := e.do(http.MethodGet, "/v1/articles/sample-article/comments", nil, nil)
	page := decodeMap(t, listData)
	items := page["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("article items: %s", listData)
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["pinned"] != true || int64(first["id"].(float64)) != c1 || second["pinned"] != false {
		t.Fatalf("pin ordering: %s", listData)
	}
	if first["owner"] != true || first["verified"] != true || first["isAdmin"] != true || first["nickname"] != "BillW Gong" || first["avatarUrl"] != "/v1/avatars/owner" {
		t.Fatalf("owner badge fields: %s", first)
	}
	// Pinning a reply is rejected: create a reply first.
	status, data = e.publicPost("/v1/owner/comments", testVisitor, map[string]any{
		"scope": "article", "articleId": "sample-article", "language": "en", "body": "Owner reply",
		"parentId": c1, "clientToken": "33333333-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusCreated {
		t.Fatalf("owner reply: %d %s", status, data)
	}
	replyID := int64(decodeMap(t, data)["id"].(float64))
	status, _ = e.publicPost("/v1/owner/comments/"+itoa(replyID)+"/pin", testVisitor, map[string]bool{"pinned": true}, map[string]string{"Origin": testOrigin})
	if status != http.StatusBadRequest {
		t.Fatalf("pinning reply should be rejected: %d", status)
	}
	// Guestbook pinning is independent from the article section.
	status, data = e.publicPost("/v1/owner/comments", testVisitor, map[string]any{
		"scope": "guestbook", "language": "zh", "body": "欢迎来到留言板，请友善交流。",
		"clientToken": "44444444-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusCreated {
		t.Fatalf("guestbook announcement: %d %s", status, data)
	}
	gbPin := int64(decodeMap(t, data)["id"].(float64))
	status, _ = e.publicPost("/v1/owner/comments/"+itoa(gbPin)+"/pin", testVisitor, map[string]bool{"pinned": true}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("guestbook pin: %d", status)
	}
	_, _, gbData := e.do(http.MethodGet, "/v1/guestbook", nil, nil)
	gbItem := decodeMap(t, gbData)["items"].([]any)[0].(map[string]any)
	if gbItem["pinned"] != true || int64(gbItem["id"].(float64)) != gbPin {
		t.Fatalf("guestbook pin missing: %s", gbData)
	}
	// Owner can edit own comment.
	status, _, _ = e.do(http.MethodPatch, "/v1/owner/comments/"+itoa(c1), map[string]string{"body": "Owner announcement one (edited)"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("owner edit: %d", status)
	}
	_, _, listData = e.do(http.MethodGet, "/v1/articles/sample-article/comments", nil, nil)
	edited := decodeMap(t, listData)["items"].([]any)[0].(map[string]any)
	if !strings.Contains(edited["bodyHtml"].(string), "edited") || edited["editedAt"] == nil {
		t.Fatalf("edit not reflected: %v", edited)
	}
	// Owner cannot edit a visitor comment or another owner's? (only owner role is editable)
	now := time.Now().Unix()
	tx, _ := e.store.W.BeginTx(context.Background(), nil)
	_, _ = tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, author_role, created_at, updated_at)
		VALUES ('article', 'sample-article', 'en', 'vk', 'Legacy', 'old admin style', '<p>old admin style</p>', '55555555-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'published', 1, 'owner', ?, ?)`, now, now)
	_, _ = tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, author_role, created_at, updated_at)
		VALUES ('article', 'sample-article', 'en', 'vk', 'Visitor', 'visitor text', '<p>visitor text</p>', '66666666-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'published', 0, 'legacy', ?, ?)`, now, now)
	_ = tx.Commit()
	var legacyOwnerID, legacyVisitorID int64
	_ = e.store.R.QueryRow(`SELECT id FROM comments WHERE client_token = '55555555-aaaa-4aaa-8aaa-aaaaaaaaaaaa'`).Scan(&legacyOwnerID)
	_ = e.store.R.QueryRow(`SELECT id FROM comments WHERE client_token = '66666666-aaaa-4aaa-8aaa-aaaaaaaaaaaa'`).Scan(&legacyVisitorID)
	status, _, _ = e.do(http.MethodPatch, "/v1/owner/comments/"+itoa(legacyVisitorID), map[string]string{"body": "hacked"}, map[string]string{"Origin": testOrigin})
	if status != http.StatusForbidden {
		t.Fatalf("owner edited visitor comment: %d", status)
	}
	// Legacy admin reply displays as current owner identity.
	_, _, listData = e.do(http.MethodGet, "/v1/articles/sample-article/comments", nil, nil)
	foundLegacy := false
	for _, raw := range decodeMap(t, listData)["items"].([]any) {
		it := raw.(map[string]any)
		if int64(it["id"].(float64)) == legacyOwnerID {
			foundLegacy = true
			if it["nickname"] != "BillW Gong" || it["owner"] != true || it["verified"] != true {
				t.Fatalf("legacy admin reply not shown as owner: %v", it)
			}
		}
		if int64(it["id"].(float64)) == legacyVisitorID {
			if it["owner"] != false || it["verified"] != false || it["role"] != "legacy" || it["nickname"] != "Visitor" {
				t.Fatalf("legacy visitor comment altered: %v", it)
			}
		}
	}
	if !foundLegacy {
		t.Fatal("legacy admin reply missing from listing")
	}
	// Owner deletes own comment.
	status, _, _ = e.do(http.MethodDelete, "/v1/owner/comments/"+itoa(c2), nil, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("owner delete: %d", status)
	}
	// Exit owner mode.
	status, _, _ = e.do(http.MethodPost, "/v1/owner/logout", nil, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("owner logout: %d", status)
	}
	status, data = e.publicPost("/v1/owner/comments", testVisitor, map[string]any{
		"scope": "guestbook", "language": "en", "body": "after logout", "clientToken": "77777777-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusUnauthorized {
		t.Fatalf("owner post after logout: %d %s", status, data)
	}
	_, _, sessData = e.do(http.MethodGet, "/v1/owner/session", nil, nil)
	if decodeMap(t, sessData)["owner"] != false {
		t.Fatalf("owner session still active: %s", sessData)
	}
}

func TestManualVerificationBadgeGrantRevoke(t *testing.T) {
	e := newTestEnv(t)
	base := "/v1/articles/sample-article/comments"
	status, data := e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "displayName": "Alice", "email": "alice@example.com",
		"language": "en", "body": "Hello verified world", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, data)
	}
	commentID := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("alice@example.com")
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(commentID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, data)
	}
	visitorID := e.visitorID("alice@example.com")
	firstItem := func() map[string]any {
		_, _, d := e.do(http.MethodGet, base, nil, nil)
		return decodeMap(t, d)["items"].([]any)[0].(map[string]any)
	}
	if it := firstItem(); it["verified"] != false || it["role"] != "visitor" {
		t.Fatalf("unexpected initial badge: %v", it)
	}
	// Grant manual verification.
	status, data = e.adminRequest(http.MethodPost, "/api/visitors/"+visitorID+"/verification", map[string]any{"verified": true, "note": "Friend of the site"})
	if status != http.StatusOK {
		t.Fatalf("grant: %d %s", status, data)
	}
	detail := decodeMap(t, data)
	if detail["verifiedAt"] == nil || detail["verifiedBy"] != "admin" || detail["adminNote"] != "Friend of the site" {
		t.Fatalf("visitor detail after grant: %s", data)
	}
	if it := firstItem(); it["verified"] != true {
		t.Fatalf("historical comment should show verified badge: %v", it)
	}
	// New comment also inherits the badge (session still Alice? re-sign in after throttle window).
	e.srv.Identity.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	e.srv.Engagement.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	e.signInByEmail("alice@example.com", nil)
	status, data = e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "language": "en",
		"body": "Second comment as verified", "turnstileToken": "test-token",
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusCreated {
		t.Fatalf("second comment: %d %s", status, data)
	}
	secondID := int64(decodeMap(t, data)["id"].(float64))
	status, _ = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(secondID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve second: %d", status)
	}
	// Revoke: badge disappears from both historical and new content.
	status, data = e.adminRequest(http.MethodPost, "/api/visitors/"+visitorID+"/verification", map[string]any{"verified": false, "note": "No longer"})
	if status != http.StatusOK || decodeMap(t, data)["verifiedAt"] != nil {
		t.Fatalf("revoke: %d %s", status, data)
	}
	_, _, d := e.do(http.MethodGet, base, nil, nil)
	for _, raw := range decodeMap(t, d)["items"].([]any) {
		it := raw.(map[string]any)
		if it["verified"] != false {
			t.Fatalf("revoked badge still visible: %v", it)
		}
	}
	// Audit history recorded both operations.
	status, data = e.adminRequest(http.MethodGet, "/api/verifications", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"grant"`) || !strings.Contains(string(data), `"revoke"`) {
		t.Fatalf("verification history: %d %s", status, data)
	}
	// Account-level notification pref controls grant/revoke emails.
	status, _, _ = e.do(http.MethodPatch, "/v1/visitor/me", map[string]any{
		"notify": map[string]any{"account": true},
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("enable account notice: %d", status)
	}
	status, _ = e.adminRequest(http.MethodPost, "/api/visitors/"+visitorID+"/verification", map[string]any{"verified": true})
	if status != http.StatusOK {
		t.Fatalf("re-grant: %d", status)
	}
	if n := e.jobCount("verification_granted", "queued"); n != 1 {
		t.Fatalf("grant notice jobs = %d", n)
	}
	// Disable visitor: session no longer works and visitor detail shows it.
	status, data = e.adminRequest(http.MethodPost, "/api/visitors/"+visitorID+"/disabled", map[string]any{"disabled": true, "reason": "spam"})
	if status != http.StatusOK || decodeMap(t, data)["disabledAt"] == nil {
		t.Fatalf("disable: %d %s", status, data)
	}
	_, _, meData := e.do(http.MethodGet, "/v1/visitor/me", nil, nil)
	if decodeMap(t, meData)["visitor"] != nil {
		t.Fatalf("disabled visitor session still active: %s", meData)
	}
	// Searching visitors by email/name.
	status, data = e.adminRequest(http.MethodGet, "/api/visitors?q=alice", nil)
	if status != http.StatusOK || !strings.Contains(string(data), "alice@example.com") {
		t.Fatalf("search visitors: %d %s", status, data)
	}
	// Admin deletion anonymizes content and removes the account.
	status, data = e.adminRequest(http.MethodPost, "/api/visitors/"+visitorID+"/delete", map[string]any{"confirm": true})
	if status != http.StatusOK {
		t.Fatalf("delete visitor: %d %s", status, data)
	}
	if it := firstItem(); it["role"] != "legacy" || it["verified"] != false || it["nickname"] != "Alice" {
		t.Fatalf("deleted visitor comment not anonymized: %v", it)
	}
}

func TestUnsubscribePagesAndOneClick(t *testing.T) {
	e := newTestEnv(t)
	base := "/v1/articles/sample-article/comments"
	e.logoutVisitor()
	status, data := e.publicPost(base, testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "displayName": "Alice", "email": "alice@example.com",
		"language": "en", "body": "Original comment", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, data)
	}
	commentID := int64(decodeMap(t, data)["id"].(float64))
	e.verifyLatestEmailToken("alice@example.com")
	// Enable reply + moderation notifications.
	status, _, _ = e.do(http.MethodPatch, "/v1/visitor/me", map[string]any{
		"notify": map[string]any{"replies": true, "moderation": true, "likes": false, "account": false},
	}, map[string]string{"Origin": testOrigin})
	if status != http.StatusOK {
		t.Fatalf("prefs: %d", status)
	}
	e.login()
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(commentID)+"/approve", nil)
	if status != http.StatusOK {
		t.Fatalf("approve: %d %s", status, data)
	}
	if n := e.jobCount("comment_approved", "queued"); n != 1 {
		t.Fatalf("approval notification jobs = %d", n)
	}
	// Owner reply queues a reply_owner notification.
	status, data = e.adminRequest(http.MethodPost, "/api/comments/"+itoa(commentID)+"/reply", map[string]string{"body": "Owner reply!"})
	if status != http.StatusCreated {
		t.Fatalf("admin reply: %d %s", status, data)
	}
	if n := e.jobCount("reply_owner", "queued"); n != 1 {
		t.Fatalf("reply notification jobs = %d", n)
	}
	// Read the unsubscribe URL from the queued reply job.
	var varsJSON string
	_ = e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'reply_owner' ORDER BY id DESC LIMIT 1`).Scan(&varsJSON)
	var vars map[string]string
	_ = json.Unmarshal([]byte(varsJSON), &vars)
	unsubURL := vars["unsubscribe_url"]
	prefsURL := vars["prefs_url"]
	if !strings.HasPrefix(unsubURL, "https://api.billw.top/v1/unsubscribe?token=") {
		t.Fatalf("unsubscribe url unexpected: %s", unsubURL)
	}
	path := strings.TrimPrefix(unsubURL, "https://api.billw.top")

	// GET shows a confirmation page and MUST NOT change state (mail scanners).
	status, _, page := e.do(http.MethodGet, path, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(page), "Confirm unsubscribe") || !strings.Contains(string(page), "<form") {
		t.Fatalf("GET confirm page: %d", status)
	}
	var mutes, queued int
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM thread_mutes`).Scan(&mutes)
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'reply_owner' AND status = 'queued'`).Scan(&queued)
	if mutes != 0 || queued != 1 {
		t.Fatalf("GET mutated state: mutes=%d queued=%d", mutes, queued)
	}
	// GET on the preferences token returns the preferences form, also without mutation.
	prefsPath := strings.TrimPrefix(prefsURL, "https://api.billw.top")
	status, _, page = e.do(http.MethodGet, prefsPath, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(page), "save_prefs") || !strings.Contains(string(page), "Reply notifications") {
		t.Fatalf("GET prefs page: %d", status)
	}
	var paused int
	_ = e.store.R.QueryRow(`SELECT notify_all_paused FROM visitor_accounts WHERE email = 'alice@example.com'`).Scan(&paused)
	if paused != 0 {
		t.Fatal("GET prefs mutated state")
	}

	// RFC 8058 one-click POST applies the unsubscribe immediately and cancels queued jobs.
	form := url.Values{"List-Unsubscribe": {"One-Click"}}
	status, _, result := e.postForm(path, form)
	if status != http.StatusOK || !strings.Contains(string(result), "Done") {
		t.Fatalf("one-click POST: %d", status)
	}
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM thread_mutes`).Scan(&mutes)
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'reply_owner' AND status = 'cancelled'`).Scan(&queued)
	if mutes != 1 || queued != 1 {
		t.Fatalf("one-click did not cancel: mutes=%d cancelled=%d", mutes, queued)
	}
	// Identity and history remain intact after unsubscribing.
	var visitors, comments int
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM visitor_accounts WHERE email = 'alice@example.com'`).Scan(&visitors)
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM comments WHERE id = ?`, commentID).Scan(&comments)
	if visitors != 1 || comments != 1 {
		t.Fatal("unsubscribe deleted identity or comments")
	}

	// Preferences form POST updates flags and pauses everything when cleared.
	form = url.Values{"action": {"save_prefs"}, "likes": {"1"}}
	status, _, result = e.postForm(prefsPath, form)
	if status != http.StatusOK || !strings.Contains(string(result), "saved") {
		t.Fatalf("save prefs: %d", status)
	}
	var replies, likes, moderation, allPaused int
	_ = e.store.R.QueryRow(`SELECT notify_replies, notify_likes, notify_moderation, notify_all_paused FROM visitor_accounts WHERE email = 'alice@example.com'`).Scan(&replies, &likes, &moderation, &allPaused)
	if replies != 0 || likes != 1 || moderation != 0 || allPaused != 0 {
		t.Fatalf("prefs not saved: replies=%d likes=%d moderation=%d paused=%d", replies, likes, moderation, allPaused)
	}
	// Invalid token returns an error page.
	status, _, _ = e.do(http.MethodGet, "/v1/unsubscribe?token=invalid", nil, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid token GET status = %d", status)
	}
	status, _, _ = e.postForm("/v1/unsubscribe?token=invalid", url.Values{"List-Unsubscribe": {"One-Click"}})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid token POST status = %d", status)
	}
	// Unsubscribe-all cancels the queued moderation notification too.
	var allURL string
	_ = e.store.R.QueryRow(`SELECT vars_json FROM email_jobs WHERE kind = 'comment_approved' ORDER BY id DESC LIMIT 1`).Scan(&varsJSON)
	_ = json.Unmarshal([]byte(varsJSON), &vars)
	allURL = strings.TrimPrefix(vars["unsubscribe_all_url"], "https://api.billw.top")
	status, _, _ = e.postForm(allURL, url.Values{"List-Unsubscribe": {"One-Click"}})
	if status != http.StatusOK {
		t.Fatalf("unsubscribe all: %d", status)
	}
	_ = e.store.R.QueryRow(`SELECT notify_all_paused FROM visitor_accounts WHERE email = 'alice@example.com'`).Scan(&allPaused)
	_ = e.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'comment_approved' AND status = 'cancelled'`).Scan(&queued)
	if allPaused != 1 || queued != 1 {
		t.Fatalf("unsubscribe all: paused=%d cancelled=%d", allPaused, queued)
	}
}

func (e *testEnv) postForm(path string, values url.Values) (int, http.Header, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.ts.URL+path, strings.NewReader(values.Encode()))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, data
}

func TestAvatarsProxyFallbackAndOwnerAsset(t *testing.T) {
	e := newTestEnv(t)
	// Default avatar.
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/v1/avatars/default", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || !strings.Contains(string(body), "<svg") {
		t.Fatalf("default avatar: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Owner avatar uses the site's existing photo.
	resp, err = http.Get(e.ts.URL + "/v1/avatars/owner")
	if err != nil {
		t.Fatal(err)
	}
	ownerBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/jpeg" || len(ownerBytes) < 1000 {
		t.Fatalf("owner avatar: %d %s len=%d", resp.StatusCode, resp.Header.Get("Content-Type"), len(ownerBytes))
	}
	// Create a visitor via comment submission (no session needed) to test avatar.
	e.logoutVisitor()
	status, data := e.publicPost("/v1/guestbook", testVisitor, map[string]any{
		"clientToken": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "displayName": "Alice", "email": "alice@example.com",
		"language": "en", "body": "hi", "turnstileToken": "test-token",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, data)
	}
	visitorID := e.visitorID("alice@example.com")
	// No gravatar upstream configured in tests → fallback SVG with initial A.
	resp, err = http.Get(e.ts.URL + "/v1/avatars/" + visitorID)
	if err != nil {
		t.Fatal(err)
	}
	avatarBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || !strings.Contains(string(avatarBody), ">A</text>") {
		t.Fatalf("fallback avatar: %d %s %s", resp.StatusCode, resp.Header.Get("Content-Type"), avatarBody)
	}
	if strings.Contains(strings.ToLower(string(avatarBody)), "alice@example.com") || strings.Contains(string(avatarBody), "md5") {
		t.Fatalf("avatar leaked email data: %s", avatarBody)
	}
	// With a custom gravatar the proxy serves image bytes from cache.
	upstreamCalls := 0
	freshAvatars := gravatar.New(t.TempDir())
	freshAvatars.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		upstreamCalls++
		if !strings.HasPrefix(r.URL.String(), "https://secure.gravatar.com/avatar/") {
			t.Fatalf("unexpected upstream url: %s", r.URL)
		}
		jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{1}, 300)...)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader(jpeg))}, nil
	})}
	e.srv.Avatars = freshAvatars
	resp, err = http.Get(e.ts.URL + "/v1/avatars/" + visitorID)
	if err != nil {
		t.Fatal(err)
	}
	custom, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "image/jpeg" || len(custom) < 300 {
		t.Fatalf("custom gravatar proxy: %s", resp.Header.Get("Content-Type"))
	}
	// Second request is cached.
	resp, _ = http.Get(e.ts.URL + "/v1/avatars/" + visitorID)
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if upstreamCalls != 1 {
		t.Fatalf("gravatar not cached: calls=%d", upstreamCalls)
	}
	// Visitor opt-out disables Gravatar lookups.
	if _, err := e.store.W.Exec(`UPDATE visitor_accounts SET gravatar_enabled = 0 WHERE id = ?`, visitorID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := e.store.W.Exec(`UPDATE visitor_accounts SET display_name = 'Alice' WHERE id = ?`, visitorID); err != nil {
		t.Fatal(err)
	}
	resp, _ = http.Get(e.ts.URL + "/v1/avatars/" + visitorID)
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || upstreamCalls != 1 {
		t.Fatalf("gravatar opt-out ignored: %s calls=%d", resp.Header.Get("Content-Type"), upstreamCalls)
	}
	// Unknown/forged ids never query upstream.
	resp, _ = http.Get(e.ts.URL + "/v1/avatars/v_000000000000000000000000")
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || upstreamCalls != 1 {
		t.Fatalf("unknown avatar id: %s", resp.Header.Get("Content-Type"))
	}
}

func TestSettingsAndEmailAdminEndpoints(t *testing.T) {
	e := newTestEnv(t)
	e.login()
	// Settings endpoint returns structured config without secrets.
	status, data := e.adminRequest(http.MethodGet, "/api/settings", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"ownerDisplayName":"BillW Gong"`) {
		t.Fatalf("get settings: %d %s", status, data)
	}
	status, data = e.adminRequest(http.MethodGet, "/api/email/status", nil)
	if status != http.StatusOK {
		t.Fatalf("email status: %d %s", status, data)
	}
	// In this environment SMTP is not configured: status must say so honestly.
	emailStatus := decodeMap(t, data)["mail"].(map[string]any)
	if emailStatus["smtpConfigured"] != false || emailStatus["workerEnabled"] != false {
		t.Fatalf("email status should report unconfigured: %s", data)
	}
	// Templates list includes system templates in both locales.
	status, data = e.adminRequest(http.MethodGet, "/api/email/templates?category=system&locale=zh", nil)
	if status != http.StatusOK || !strings.Contains(string(data), "verify_email") || !strings.Contains(string(data), "验证邮箱") {
		t.Fatalf("templates: %d %s", status, data)
	}
	templates := decodeMap(t, data)["items"].([]any)
	var verifyZhID int64
	for _, raw := range templates {
		item := raw.(map[string]any)
		if item["templateKey"] == "verify_email" && item["locale"] == "zh" {
			verifyZhID = int64(item["id"].(float64))
		}
	}
	if verifyZhID == 0 {
		t.Fatal("zh verify template missing")
	}
	// Update + version + restore.
	status, data = e.adminRequest(http.MethodPatch, "/api/email/templates/"+itoa(verifyZhID), map[string]any{
		"locale": "zh", "name": "邮箱验证", "subject": "验证你的邮箱 · {{.site_name}}",
		"html": "<p>你好 {{.recipient_name}}</p><p><a href=\"{{.verify_url}}\">验证</a></p>", "text": "验证：{{.verify_url}}",
	})
	if status != http.StatusOK || decodeMap(t, data)["version"].(float64) != 2 {
		t.Fatalf("update template: %d %s", status, data)
	}
	status, data = e.adminRequest(http.MethodGet, "/api/email/templates/"+itoa(verifyZhID)+"/versions", nil)
	if status != http.StatusOK || len(decodeMap(t, data)["items"].([]any)) != 2 {
		t.Fatalf("versions: %d %s", status, data)
	}
	status, data = e.adminRequest(http.MethodPost, "/api/email/templates/"+itoa(verifyZhID)+"/restore", nil)
	if status != http.StatusOK || decodeMap(t, data)["version"].(float64) != 3 {
		t.Fatalf("restore: %d %s", status, data)
	}
	// Preview escapes variables.
	status, data = e.adminRequest(http.MethodPost, "/api/email/templates/preview", map[string]any{
		"locale": "en", "name": "x", "subject": "Hi {{.recipient_name}}", "html": "<p>{{.message}}</p>", "text": "{{.message}}",
	})
	if status != http.StatusOK || !strings.Contains(string(data), "Alex Chen") {
		t.Fatalf("preview: %d %s", status, data)
	}
	// Manual send queues a job (status queued, never a fake "sent").
	status, data = e.adminRequest(http.MethodPost, "/api/email/send", map[string]any{
		"to": []string{"someone@example.com"}, "subject": "Hello", "text": "Plain body", "fromIdentity": "notifications",
	})
	if status != http.StatusCreated {
		t.Fatalf("manual send: %d %s", status, data)
	}
	jobID := int64(decodeMap(t, data)["jobId"].(float64))
	var jobStatus string
	_ = e.store.R.QueryRow(`SELECT status FROM email_jobs WHERE id = ?`, jobID).Scan(&jobStatus)
	if jobStatus != "queued" {
		t.Fatalf("manual job status = %s, want queued (no fake success)", jobStatus)
	}
	// Invalid recipients rejected.
	status, _ = e.adminRequest(http.MethodPost, "/api/email/send", map[string]any{
		"to": []string{"not-an-email"}, "subject": "Hello", "text": "x",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid recipient status = %d", status)
	}
	// Cancel and retry flow.
	status, _ = e.adminRequest(http.MethodPost, "/api/email/jobs/"+itoa(jobID)+"/cancel", nil)
	if status != http.StatusOK {
		t.Fatalf("cancel job: %d", status)
	}
	status, _ = e.adminRequest(http.MethodPost, "/api/email/jobs/"+itoa(jobID)+"/retry", nil)
	if status != http.StatusOK {
		t.Fatalf("retry job: %d", status)
	}
	// Job listing shows recipient (admin only).
	status, data = e.adminRequest(http.MethodGet, "/api/email/jobs?status=queued", nil)
	if status != http.StatusOK || !strings.Contains(string(data), "someone@example.com") {
		t.Fatalf("jobs list: %d %s", status, data)
	}
	// Attachment upload + download.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="hello.txt"`)
	hdr.Set("Content-Type", "text/plain")
	part, _ := mw.CreatePart(hdr)
	_, _ = part.Write([]byte("attachment content"))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/api/email/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", e.csrf)
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	attData, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attachment upload: %d %s", resp.StatusCode, attData)
	}
	attID := decodeMap(t, attData)["id"].(string)
	status, _, attFile := e.do(http.MethodGet, "/api/email/attachments/"+attID, nil, nil)
	if status != http.StatusOK || string(attFile) != "attachment content" {
		t.Fatalf("attachment download: %d %q", status, attFile)
	}
	// Suppression add/remove.
	status, _ = e.adminRequest(http.MethodPost, "/api/email/suppressions", map[string]any{"email": "bad@example.com", "reason": "manual", "detail": "test"})
	if status != http.StatusOK {
		t.Fatalf("add suppression: %d", status)
	}
	status, _ = e.adminRequest(http.MethodDelete, "/api/email/suppressions?email=bad@example.com", nil)
	if status != http.StatusOK {
		t.Fatalf("remove suppression: %d", status)
	}
	// Settings update: owner display name reflected publicly; invalid values rejected.
	status, _ = e.adminRequest(http.MethodPatch, "/api/settings", map[string]any{"ownerDisplayName": ""})
	if status != http.StatusBadRequest {
		t.Fatalf("empty owner name accepted: %d", status)
	}
	status, data = e.adminRequest(http.MethodPatch, "/api/settings", map[string]any{"ownerDisplayName": "BillW", "requireModeration": true})
	if status != http.StatusOK || !strings.Contains(string(data), `"ownerDisplayName":"BillW"`) {
		t.Fatalf("update owner name: %d %s", status, data)
	}
	_, _, cfgData := e.do(http.MethodGet, "/v1/config", nil, nil)
	if decodeMap(t, cfgData)["ownerDisplayName"] != "BillW" {
		t.Fatalf("public config owner name: %s", cfgData)
	}
	// CORS preflight allows credentials and PATCH for the public site.
	req, _ = http.NewRequest(http.MethodOptions, e.ts.URL+"/v1/visitor/me", nil)
	req.Header.Set("Origin", testOrigin)
	req.Header.Set("Access-Control-Request-Method", "PATCH")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Credentials") != "true" || !strings.Contains(resp.Header.Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("preflight headers: %d %v", resp.StatusCode, resp.Header)
	}
}
