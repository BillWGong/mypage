package mailer

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BillWGong/mypage/backend/internal/db"
	"github.com/BillWGong/mypage/backend/internal/identity"
	"github.com/BillWGong/mypage/backend/internal/notify"
)

// fakeSMTP is a tiny in-process SMTP server for delivery tests.
type fakeSMTP struct {
	ln       net.Listener
	mu       sync.Mutex
	messages []smtpMessage
	failCode int // temporary failure code for RCPT, if non-zero
	permCode int // permanent failure code for RCPT, if non-zero
	attempts int
}

type smtpMessage struct {
	From string
	To   []string
	Data string
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln}
	go f.serve()
	t.Cleanup(func() { ln.Close() })
	return f
}

func (f *fakeSMTP) addr() string { return f.ln.Addr().String() }

func (f *fakeSMTP) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	write := func(line string) {
		w.WriteString(line + "\r\n")
		w.Flush()
	}
	write("220 fake.smtp ESMTP")
	var msg smtpMessage
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			write("250-fake.smtp")
			write("250 OK")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			f.mu.Lock()
			f.attempts++
			msg = smtpMessage{From: strings.Trim(line[len("MAIL FROM:"):], " <>")}
			perm := f.permCode
			f.mu.Unlock()
			if perm != 0 {
				write(fmt.Sprintf("%d permanent failure", perm))
				continue
			}
			write("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			f.mu.Lock()
			rcpt := strings.Trim(line[len("RCPT TO:"):], " <>")
			fail, perm := f.failCode, f.permCode
			f.mu.Unlock()
			if perm != 0 {
				write(fmt.Sprintf("%d permanent failure", perm))
				continue
			}
			if fail != 0 {
				write(fmt.Sprintf("%d temporary failure", fail))
				continue
			}
			msg.To = append(msg.To, rcpt)
			write("250 OK")
		case upper == "DATA":
			write("354 End data with <CR><LF>.<CR><LF>")
			var sb strings.Builder
			for {
				dl, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dl == ".\r\n" || dl == ".\n" {
					break
				}
				if strings.HasPrefix(dl, "..") {
					dl = dl[1:]
				}
				sb.WriteString(dl)
			}
			msg.Data = sb.String()
			f.mu.Lock()
			fail := f.failCode
			f.mu.Unlock()
			if fail != 0 {
				write(fmt.Sprintf("%d temporary failure", fail))
				continue
			}
			f.mu.Lock()
			f.messages = append(f.messages, msg)
			f.mu.Unlock()
			write("250 OK queued")
		case upper == "QUIT":
			write("221 Bye")
			return
		case upper == "RSET":
			msg = smtpMessage{}
			write("250 OK")
		default:
			write("250 OK")
		}
	}
}

func (f *fakeSMTP) waitMessages(t *testing.T, n int, timeout time.Duration) []smtpMessage {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		if len(f.messages) >= n {
			out := append([]smtpMessage{}, f.messages...)
			f.mu.Unlock()
			return out
		}
		f.mu.Unlock()
		time.Sleep(30 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Fatalf("timed out waiting for %d smtp messages, got %d", n, len(f.messages))
	return nil
}

func (f *fakeSMTP) setFailures(temp, perm int) {
	f.mu.Lock()
	f.failCode, f.permCode = temp, perm
	f.mu.Unlock()
}

func decodePart(raw, contentType string) string {
	boundary := ""
	if idx := strings.Index(raw, "boundary=\""); idx >= 0 {
		rest := raw[idx+len("boundary=\""):]
		if end := strings.Index(rest, "\""); end >= 0 {
			boundary = rest[:end]
		}
	}
	if boundary != "" {
		raw = raw + "\r\n--" + boundary + "--\r\n"
	}
	var out strings.Builder
	blocks := strings.Split(raw, "--"+boundary)
	for _, block := range blocks {
		if !strings.Contains(block, contentType) || !strings.Contains(block, "base64") {
			continue
		}
		_, body, ok := strings.Cut(block, "\r\n\r\n")
		if !ok {
			continue
		}
		body = strings.TrimSpace(body)
		decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\r\n", ""))
		if err == nil {
			out.Write(decoded)
		}
	}
	return out.String()
}

type testRig struct {
	t      *testing.T
	store  *db.Store
	id     *identity.Service
	mail   *Service
	smtp   *fakeSMTP
	cancel context.CancelFunc
}

func newRig(t *testing.T, mutate func(*Options)) *testRig {
	t.Helper()
	store, err := db.Open(t.TempDir() + "/mail.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := db.Migrate(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	smtp := newFakeSMTP(t)
	opts := Options{
		SMTP:     SMTPConfig{Addr: smtp.addr(), FromName: "BillW Gong", FromAddress: "notifications@billw.top", TLSMode: "none"},
		SiteBase: "https://www.billw.top", PublicBase: "https://api.billw.top",
		DataDir: t.TempDir(), WorkerEnabled: true,
		HourlyLimit: 50, DailyLimit: 500, RecipientHourlyMax: 20, RecipientDailyMax: 100,
	}
	if mutate != nil {
		mutate(&opts)
	}
	mail := New(store, loc, opts)
	if err := mail.EnsureTemplates(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := identity.New(store, loc, identity.Options{
		SessionTTL: 24 * time.Hour, VerifyTTL: 30 * time.Minute,
		OwnerTTL: time.Hour, OwnerGrantTTL: 5 * time.Minute,
		SiteBase: "https://www.billw.top", PublicBase: "https://api.billw.top",
		UnsubKey: []byte("rig-unsub-secret-0123456789abcdef"),
	})
	id.Mailer = mail
	mail.Identity = id
	ctx, cancel := context.WithCancel(context.Background())
	go mail.Run(ctx)
	t.Cleanup(cancel)
	return &testRig{t: t, store: store, id: id, mail: mail, smtp: smtp, cancel: cancel}
}

func (r *testRig) createVerifiedVisitor(email, name, locale string, prefs identity.Prefs) *identity.Visitor {
	r.t.Helper()
	ctx := context.Background()
	tx, _ := r.store.W.BeginTx(ctx, nil)
	v, _, err := identity.EnsureAccountTx(ctx, tx, email, name, locale, prefs, time.Now().Unix())
	if err != nil {
		r.t.Fatal(err)
	}
	_ = tx.Commit()
	if _, err := r.store.W.Exec(`UPDATE visitor_accounts SET email_verified_at = ?, notify_replies = ?, notify_likes = ?, notify_moderation = ?, notify_account = ? WHERE id = ?`,
		time.Now().Unix(), boolToInt(prefs.Replies), boolToInt(prefs.Likes), boolToInt(prefs.Moderation), boolToInt(prefs.Account), v.ID); err != nil {
		r.t.Fatal(err)
	}
	updated, _ := r.id.GetByID(ctx, v.ID)
	return updated
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (r *testRig) waitJobStatus(kind string, status string, timeout time.Duration) (int64, string) {
	r.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var id int64
		var st, lastErr string
		err := r.store.R.QueryRow(`SELECT id, status, COALESCE(last_error, '') FROM email_jobs WHERE kind = ? ORDER BY id DESC LIMIT 1`, kind).Scan(&id, &st, &lastErr)
		if err == nil && st == status {
			return id, lastErr
		}
		time.Sleep(40 * time.Millisecond)
	}
	var id int64
	var st, lastErr string
	_ = r.store.R.QueryRow(`SELECT id, status, COALESCE(last_error, '') FROM email_jobs WHERE kind = ? ORDER BY id DESC LIMIT 1`, kind).Scan(&id, &st, &lastErr)
	r.t.Fatalf("job %s did not reach status %s (currently %s, err=%s)", kind, status, st, lastErr)
	return 0, ""
}

func TestVerificationEmailDeliveryAndBranding(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	tx, _ := rig.store.W.BeginTx(ctx, nil)
	v, req, err := rig.id.RequestVerification(ctx, tx, "alice@example.com", "Alice", "en", identity.Prefs{}, &notify.PendingComment{ID: 0, Scope: "guestbook", BodyPreview: "Hello there"})
	if err != nil || !req.Sent {
		t.Fatalf("request verification: %v %+v", err, req)
	}
	_ = tx.Commit()
	msgs := rig.smtp.waitMessages(t, 1, 5*time.Second)
	raw := msgs[0].Data
	if msgs[0].To[0] != "alice@example.com" {
		t.Fatalf("recipient = %v", msgs[0].To)
	}
	if !strings.Contains(raw, "From: BillW Gong <notifications@billw.top>") && !strings.Contains(raw, "notifications@billw.top") {
		t.Fatalf("from header unexpected: %s", raw[:300])
	}
	if strings.Contains(raw, "List-Unsubscribe") {
		t.Fatal("transactional verification email must not include List-Unsubscribe")
	}
	html := decodePart(raw, "text/html")
	text := decodePart(raw, "text/plain")
	if !strings.Contains(text, "https://www.billw.top/verify?token=") {
		t.Fatalf("verification link missing from text part: %s", text)
	}
	if !strings.Contains(html, "billw") || !strings.Contains(html, "Verify email") {
		t.Fatalf("branded html unexpected: %s", html[:200])
	}
	if strings.Contains(strings.ToLower(html), "<img") || strings.Contains(strings.ToLower(html), "tracking") {
		t.Fatal("email must not include remote images or tracking pixels")
	}
	if !strings.Contains(html, "#fbfaf8") || !strings.Contains(html, "#66705b") {
		t.Fatal("email should reuse site palette")
	}
	id, _ := rig.waitJobStatus("verify_email", "sent", 3*time.Second)
	var recipient, varsJSON string
	if err := rig.store.R.QueryRow(`SELECT recipient_email, vars_json FROM email_jobs WHERE id = ?`, id).Scan(&recipient, &varsJSON); err != nil {
		t.Fatal(err)
	}
	if recipient != "alice@example.com" || v.ID == "" {
		t.Fatal("unexpected job data")
	}
	// Locale zh template renders Chinese content.
	var zhVars map[string]string
	_ = json.Unmarshal([]byte(varsJSON), &zhVars)
	zhHTML, zhText, err := rig.mail.previewByKey("verify_email", "zh", zhVars)
	if err != nil || !strings.Contains(zhHTML, "验证邮箱") || !strings.Contains(zhText, "验证邮箱") {
		t.Fatalf("zh template unexpected: %v", err)
	}
}

func (s *Service) previewByKey(key, locale string, vars map[string]string) (string, string, error) {
	t, err := s.resolveTemplate(context.Background(), key, locale)
	if err != nil {
		return "", "", err
	}
	res, err := Render(*t, vars)
	if err != nil {
		return "", "", err
	}
	return res.HTML, res.Text, nil
}

func TestRetryBackoffAndPermanentFailure(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	rig.smtp.setFailures(451, 0)
	jobID, apiErr := rig.mail.EnqueueManual(ctx, ManualInput{
		To: []string{"bob@example.com"}, Subject: "Retry test", Text: "hello", FromIdentity: "notifications",
	}, "admin")
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	// Wait for first attempt to fail and return to queued.
	deadline := time.Now().Add(4 * time.Second)
	var attempts int
	var nextAt int64
	var lastErr, status string
	for time.Now().Before(deadline) {
		_ = rig.store.R.QueryRow(`SELECT status, attempts, next_attempt_at, COALESCE(last_error, '') FROM email_jobs WHERE id = ?`, jobID).Scan(&status, &attempts, &nextAt, &lastErr)
		if attempts == 1 && status == "queued" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if attempts != 1 || status != "queued" || !strings.Contains(lastErr, "451") || nextAt <= time.Now().Unix() {
		t.Fatalf("after temporary failure: status=%s attempts=%d next=%d err=%q", status, attempts, nextAt, lastErr)
	}
	// Bring the retry forward and let it succeed.
	rig.smtp.setFailures(0, 0)
	if _, err := rig.store.W.Exec(`UPDATE email_jobs SET next_attempt_at = 0 WHERE id = ?`, jobID); err != nil {
		t.Fatal(err)
	}
	rig.mail.Wake()
	rig.waitJobStatus("manual", "sent", 5*time.Second)

	// Permanent 550 fails immediately with attempts = 1.
	rig.smtp.setFailures(0, 550)
	job2, _ := rig.mail.EnqueueManual(ctx, ManualInput{
		To: []string{"carol@example.com"}, Subject: "Perm fail", Text: "hello", FromIdentity: "notifications",
	}, "admin")
	if _, err := rig.store.W.Exec(`UPDATE email_jobs SET max_attempts = 5 WHERE id = ?`, job2); err != nil {
		t.Fatal(err)
	}
	rig.mail.Wake()
	_, lastErr = rig.waitJobStatusFixed(t, job2, "failed", 5*time.Second)
	if !strings.Contains(lastErr, "550") {
		t.Fatalf("permanent failure error = %q", lastErr)
	}
	var gotAttempts int
	_ = rig.store.R.QueryRow(`SELECT attempts FROM email_jobs WHERE id = ?`, job2).Scan(&gotAttempts)
	if gotAttempts != 1 {
		t.Fatalf("permanent failure attempts = %d, want 1", gotAttempts)
	}
}

func (r *testRig) waitJobStatusFixed(t *testing.T, jobID int64, want string, timeout time.Duration) (string, string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var st, lastErr string
		if err := r.store.R.QueryRow(`SELECT status, COALESCE(last_error, '') FROM email_jobs WHERE id = ?`, jobID).Scan(&st, &lastErr); err == nil && st == want {
			return st, lastErr
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("job %d did not reach %s", jobID, want)
	return "", ""
}

func TestSuppressionAndUnsubscribeCancelQueuedOptionalNotifications(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	alice := rig.createVerifiedVisitor("alice@example.com", "Alice", "en", identity.Prefs{Replies: true, Likes: true})
	now := time.Now().Unix()
	tx, _ := rig.store.W.BeginTx(ctx, nil)
	res, err := tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, visitor_id, author_role, created_at, updated_at)
		VALUES ('article', 'sample-article', 'en', 'vk', 'Alice', 'hello', '<p>hello</p>', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'published', 0, ?, 'visitor', ?, ?)`, alice.ID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	commentID, _ := res.LastInsertId()
	threadKey := fmt.Sprintf("article:sample-article:%d", commentID)
	c := notify.CommentMail{CommentID: commentID, Scope: "article", ArticleID: "sample-article", Language: "en", ThreadKey: threadKey, BodyPreview: "hello", AuthorName: "Bob"}
	if err := rig.mail.QueueReply(ctx, tx, alice.ID, c, true); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var jobID int64
	var optional int
	if err := rig.store.R.QueryRow(`SELECT id, optional FROM email_jobs WHERE kind = 'reply_owner' ORDER BY id DESC LIMIT 1`).Scan(&jobID, &optional); err != nil {
		t.Fatal(err)
	}
	if optional != 1 {
		t.Fatal("reply notification must be optional")
	}
	// Unsubscribe from the thread cancels the queued job immediately.
	if err := rig.id.ApplyUnsubscribe(ctx, identity.UnsubThread, alice.ID, threadKey); err != nil {
		t.Fatal(err)
	}
	var status, lastErr string
	_ = rig.store.R.QueryRow(`SELECT status, COALESCE(last_error, '') FROM email_jobs WHERE id = ?`, jobID).Scan(&status, &lastErr)
	if status != "cancelled" || lastErr != "unsubscribed_thread" {
		t.Fatalf("queued optional job not cancelled: %s %s", status, lastErr)
	}
	// Muted thread also blocks new notifications from being queued.
	tx2, _ := rig.store.W.BeginTx(ctx, nil)
	_ = rig.mail.QueueReply(ctx, tx2, alice.ID, c, false)
	_ = tx2.Commit()
	var count int
	_ = rig.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'reply_visitor'`).Scan(&count)
	if count != 0 {
		t.Fatalf("muted thread queued notification: %d", count)
	}

	// Suppression list prevents sending entirely.
	if err := rig.mail.AddSuppression(ctx, "bob@example.com", "bounce", "550"); err != nil {
		t.Fatal(err)
	}
	job, _ := rig.mail.EnqueueManual(ctx, ManualInput{To: []string{"bob@example.com"}, Subject: "Hi", Text: "x"}, "admin")
	rig.mail.Wake()
	_, errMsg := rig.waitJobStatusFixed(t, job, "cancelled", 4*time.Second)
	if errMsg != "suppressed" {
		t.Fatalf("suppressed job last error = %q", errMsg)
	}
}

func TestLikeNotificationCooldownAndCancel(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	alice := rig.createVerifiedVisitor("alice@example.com", "Alice", "en", identity.Prefs{Likes: true})
	now := time.Now().Unix()
	tx, _ := rig.store.W.BeginTx(ctx, nil)
	res, err := tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, visitor_id, author_role, created_at, updated_at)
		VALUES ('guestbook', NULL, 'en', 'vk', 'Alice', 'my note', '<p>my note</p>', 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', 'published', 0, ?, 'visitor', ?, ?)`, alice.ID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	commentID, _ := res.LastInsertId()
	c := notify.CommentMail{CommentID: commentID, Scope: "guestbook", ThreadKey: fmt.Sprintf("guestbook:%d", commentID), BodyPreview: "my note"}
	if err := rig.mail.QueueCommentLike(ctx, tx, alice.ID, "v_other", "Bob", c); err != nil {
		t.Fatal(err)
	}
	// Same liker within the cooldown is deduplicated.
	if err := rig.mail.QueueCommentLike(ctx, tx, alice.ID, "v_other", "Bob", c); err != nil {
		t.Fatal(err)
	}
	// Self-like never notifies.
	if err := rig.mail.QueueCommentLike(ctx, tx, alice.ID, alice.ID, "Alice", c); err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit()
	var count int
	_ = rig.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'comment_liked'`).Scan(&count)
	if count != 1 {
		t.Fatalf("expected exactly 1 like notification, got %d", count)
	}
	// Unlike cancels the queued notification.
	txCancel, err := rig.store.W.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.mail.CancelCommentLike(ctx, txCancel, alice.ID, commentID, "v_other"); err != nil {
		t.Fatal(err)
	}
	if err := txCancel.Commit(); err != nil {
		t.Fatal(err)
	}
	var status, lastErr string
	_ = rig.store.R.QueryRow(`SELECT status, COALESCE(last_error, '') FROM email_jobs WHERE kind = 'comment_liked'`).Scan(&status, &lastErr)
	if status != "cancelled" || lastErr != "like_removed" {
		t.Fatalf("unlike did not cancel queued like notice: %s %s", status, lastErr)
	}
	// Re-like within the cooldown window does not create another notification.
	tx3, _ := rig.store.W.BeginTx(ctx, nil)
	_ = rig.mail.QueueCommentLike(ctx, tx3, alice.ID, "v_other", "Bob", c)
	_ = tx3.Commit()
	_ = rig.store.R.QueryRow(`SELECT COUNT(*) FROM email_jobs WHERE kind = 'comment_liked'`).Scan(&count)
	if count != 1 {
		t.Fatalf("cooldown produced duplicate like notification: %d", count)
	}
}

func TestOptionalReplyCarriesListUnsubscribeHeaders(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	alice := rig.createVerifiedVisitor("alice@example.com", "Alice", "en", identity.Prefs{Replies: true})
	now := time.Now().Unix()
	tx, _ := rig.store.W.BeginTx(ctx, nil)
	res, _ := tx.Exec(`INSERT INTO comments (scope, article_id, language, visitor_key, nickname, body, body_html, client_token, status, is_admin, visitor_id, author_role, created_at, updated_at)
		VALUES ('article', 'sample-article', 'en', 'vk', 'Alice', 'hello', '<p>hello</p>', 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', 'published', 0, ?, 'visitor', ?, ?)`, alice.ID, now, now)
	commentID, _ := res.LastInsertId()
	_ = rig.mail.QueueReply(ctx, tx, alice.ID, notify.CommentMail{CommentID: commentID, Scope: "article", ArticleID: "sample-article", Language: "en", ThreadKey: fmt.Sprintf("article:sample-article:%d", commentID), BodyPreview: "Thanks!", AuthorName: "Bob"}, false)
	_ = tx.Commit()
	msgs := rig.smtp.waitMessages(t, 1, 5*time.Second)
	raw := msgs[0].Data
	if !strings.Contains(raw, "List-Unsubscribe: <https://api.billw.top/v1/unsubscribe?token=") {
		t.Fatalf("missing List-Unsubscribe header: %s", raw[:400])
	}
	if !strings.Contains(raw, "List-Unsubscribe-Post: List-Unsubscribe=One-Click") {
		t.Fatal("missing List-Unsubscribe-Post header")
	}
	if !strings.Contains(raw, "Auto-Submitted: auto-generated") {
		t.Fatal("missing Auto-Submitted header")
	}
	html := decodePart(raw, "text/html")
	if !strings.Contains(html, "unsubscribe") || !strings.Contains(html, "Manage preferences") {
		t.Fatalf("optional footer links missing: %s", html[len(html)-600:])
	}
}

func TestManualSendWithAttachmentAndLimits(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	att, apiErr := rig.mail.CreateAttachment(ctx, "note.txt", "text/plain", strings.NewReader("attachment body"))
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	_, apiErr = rig.mail.EnqueueManual(ctx, ManualInput{
		To: []string{"dave@example.com"}, Cc: []string{"eve@example.com"}, Bcc: []string{"frank@example.com"},
		Subject: "With attachment", HTML: "<p>Hello <strong>Dave</strong></p>", Text: "Hello Dave",
		FromIdentity: "me", Attachments: []string{att.ID},
	}, "admin")
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	msgs := rig.smtp.waitMessages(t, 1, 5*time.Second)
	raw := msgs[0].Data
	if msgs[0].From != "me@billw.top" {
		t.Fatalf("from = %s", msgs[0].From)
	}
	if len(msgs[0].To) != 3 {
		t.Fatalf("envelope recipients = %v", msgs[0].To)
	}
	if !strings.Contains(raw, "multipart/mixed") || !strings.Contains(raw, "note.txt") {
		t.Fatalf("multipart attachment missing: %s", raw[:300])
	}
	if !strings.Contains(raw, "Content-Disposition: attachment") {
		t.Fatal("attachment disposition missing")
	}
	if strings.Contains(raw, "Bcc:") {
		t.Fatal("Bcc header must not appear in message data")
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("attachment body"))
	if !strings.Contains(strings.ReplaceAll(raw, "\r\n", ""), encoded) {
		t.Fatal("attachment data missing from MIME")
	}
	var env string
	_ = rig.store.R.QueryRow(`SELECT envelope_json FROM email_jobs WHERE kind = 'manual' ORDER BY id DESC LIMIT 1`).Scan(&env)
	if !strings.Contains(env, "eve@example.com") || !strings.Contains(env, "frank@example.com") {
		t.Fatalf("envelope not stored: %s", env)
	}

	// Rate limits: per recipient hourly and global daily.
	now := time.Now().Unix()
	rig.mail.RecipHourly = 2
	for i := 0; i < 3; i++ {
		if _, err := rig.store.W.Exec(`INSERT INTO email_jobs (kind, recipient_email, status, next_attempt_at, created_at, updated_at, sent_at) VALUES ('manual', 'limit@example.com', 'sent', ?, ?, ?, ?)`, now, now, now, now); err != nil {
			t.Fatalf("seed sent job: %v", err)
		}
	}
	if rig.mail.withinRecipientLimits(ctx, "limit@example.com", now) {
		t.Fatal("recipient hourly limit not enforced")
	}
	if !rig.mail.withinGlobalLimits(ctx, now) {
		t.Fatal("global limit should still allow (limit is 50)")
	}
	rig.mail.HourlyLimit = 1
	if rig.mail.withinGlobalLimits(ctx, now) {
		t.Fatal("global hourly limit not enforced")
	}
}

func TestTemplateRenderingEscapesVariablesAndPreview(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	tmpl, err := rig.mail.getTemplateByKey(ctx, KeyReplyOwner, "en")
	if err != nil || tmpl == nil {
		t.Fatalf("system template missing: %v", err)
	}
	res, err := Render(*tmpl, map[string]string{
		"recipient_name": `<script>alert(1)</script>`,
		"message":        `<img src=x onerror=alert(1)> & "quotes"`,
		"commenter_name": "<b>Evil</b>",
		"article_title":  `" title`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.HTML, "<script>alert(1)</script>") || strings.Contains(res.HTML, "<img src=x") || strings.Contains(res.HTML, "<b>Evil</b>") {
		t.Fatalf("variables were not escaped: %s", res.HTML)
	}
	if !strings.Contains(res.HTML, "&lt;script&gt;") || !strings.Contains(res.HTML, "&lt;img") {
		t.Fatal("escaped variables missing from output")
	}
	preview, err := PreviewTemplate(TemplateInput{Locale: "zh", Subject: "测试 {{.recipient_name}}", HTML: "<p>{{.message}}</p>", Text: "{{.message}}"})
	if err != nil || !strings.Contains(preview.Subject, "林小满") || preview.HTML == "" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
}

func TestTemplateCRUDVersioningAndEscapingValidation(t *testing.T) {
	rig := newRig(t, nil)
	ctx := context.Background()
	created, err := rig.mail.CreateTemplate(ctx, TemplateInput{
		TemplateKey: "custom_note", Locale: "zh", Name: "自定义", Subject: "你好 {{.recipient_name}}",
		HTML: "<p>{{.message}}</p>", Text: "{{.message}}",
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if created.Category != "personal" || created.Version != 1 {
		t.Fatalf("created template: %+v", created)
	}
	if _, err := rig.mail.CreateTemplate(ctx, TemplateInput{TemplateKey: "custom_note", Locale: "zh", Name: "dup", Subject: "x", HTML: "<p>x</p>", Text: "x"}, "admin"); err == nil {
		t.Fatal("duplicate key+locale should fail")
	}
	// Invalid template syntax is rejected.
	if _, err := rig.mail.UpdateTemplate(ctx, created.ID, TemplateInput{Locale: "zh", Name: "bad", Subject: "{{.x", HTML: "<p>x</p>", Text: "x"}, "admin"); err == nil {
		t.Fatal("invalid template syntax accepted")
	}
	updated, err := rig.mail.UpdateTemplate(ctx, created.ID, TemplateInput{Locale: "zh", Name: "自定义 v2", Subject: "新主题", HTML: "<p>{{.message}}</p>", Text: "{{.message}}"}, "admin")
	if err != nil || updated.Version != 2 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	versions, err := rig.mail.TemplateVersions(ctx, created.ID)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 {
		t.Fatalf("versions: %+v %v", versions, err)
	}
	dup, err := rig.mail.DuplicateTemplate(ctx, created.ID, "admin")
	if err != nil || dup.Key == created.Key || dup.Category != "personal" {
		t.Fatalf("duplicate: %+v %v", dup, err)
	}
	if err := rig.mail.DeleteTemplate(ctx, dup.ID); err != nil {
		t.Fatal(err)
	}
	// System templates cannot be deleted but can be restored.
	sys, _ := rig.mail.getTemplateByKey(ctx, KeyVerifyEmail, "en")
	if err := rig.mail.DeleteTemplate(ctx, sys.ID); err == nil {
		t.Fatal("system template deletion should fail")
	}
	if _, err := rig.mail.UpdateTemplate(ctx, sys.ID, TemplateInput{Locale: "en", Name: "edited", Subject: "Edited", HTML: "<p>edited</p>", Text: "edited"}, "admin"); err != nil {
		t.Fatal(err)
	}
	restored, err := rig.mail.RestoreTemplate(ctx, sys.ID, "admin")
	if err != nil || !strings.Contains(restored.Subject, "Verify your email") {
		t.Fatalf("restore: %+v %v", restored, err)
	}
}

func TestParseDSN(t *testing.T) {
	dsn := `From: MAILER-DAEMON@billw.top
Subject: Delivery Status Notification

Reporting-MTA: dns; mail.billw.top

Final-Recipient: rfc822; missing@example.com
Action: failed
Status: 5.1.1
Diagnostic-Code: smtp; 550 5.1.1 User unknown
Original-Message-ID: <abc123@billw.top>

Final-Recipient: rfc822; ok@example.com
Action: delayed
Status: 4.4.1
`
	reports := parseDSN(dsn)
	if len(reports) != 2 {
		t.Fatalf("reports = %+v", reports)
	}
	if reports[0].Recipient != "missing@example.com" || reports[0].Status != "5.1.1" || reports[0].Action != "failed" || reports[0].MessageID != "<abc123@billw.top>" {
		t.Fatalf("first report = %+v", reports[0])
	}
	if reports[1].Recipient != "ok@example.com" || reports[1].Status != "4.4.1" {
		t.Fatalf("second report = %+v", reports[1])
	}
}

func TestSanitizeEmailHTML(t *testing.T) {
	raw := `<p>Hello <img src="https://tracker.example/pixel.png" width="1"> <script>alert(1)</script><a href="javascript:alert(1)">x</a> <a href="https://example.com">ok</a></p><iframe src="https://evil.example"></iframe>`
	clean := SanitizeEmailHTML(raw)
	if strings.Contains(clean, "<script") || strings.Contains(clean, "<iframe") || strings.Contains(clean, "javascript:") || strings.Contains(clean, "<img") {
		t.Fatalf("unsafe html survived: %s", clean)
	}
	if !strings.Contains(clean, "https://example.com") || !strings.Contains(clean, "Remote images are blocked") {
		t.Fatalf("safe content missing: %s", clean)
	}
}
