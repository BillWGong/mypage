package server

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/BillWGong/mypage/backend/internal/identity"
)

type unsubView struct {
	Lang            string
	Heading         string
	Intro           string
	ConfirmLabel    string
	Note            string
	Action          string
	Token           string
	Kind            string
	ShowForm        bool
	ShowPrefsForm   bool
	Done            bool
	DoneHeading     string
	DoneBody        string
	Prefs           identity.Prefs
	SiteURL         string
	PrefsURL        string
	HomeLabel       string
	ManageLabel     string
	RepliesLabel    string
	LikesLabel      string
	ModerationLabel string
	AccountLabel    string
	PausedLabel     string
	SaveLabel       string
	UnsubAllLabel   string
}

var unsubTemplate = template.Must(template.New("unsub").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Heading}} · billw.top</title>
<style>
:root { --bg:#fbfaf8; --surface:#f3f1ed; --text:#292b27; --body:#484a44; --muted:#6c6b63; --line:#e3e1da; --accent:#66705b; --focus:#526647; }
@media (prefers-color-scheme: dark) { :root { --bg:#171816; --surface:#20211e; --text:#e5e4dd; --body:#c0c1b7; --muted:#a2a497; --line:#32342e; --accent:#adb99d; --focus:#c4d4b2; } }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--text); font-family: Georgia, 'Times New Roman', serif; font-size:17px; line-height:1.65; }
.page { width: calc(100% - 40px); max-width: 560px; margin: 0 auto; padding: 34px 0 40px; }
.wordmark { font-size: 22px; font-weight: 500; letter-spacing: -0.8px; text-decoration: none; color: var(--text); display:inline-block; margin-bottom: 22px; }
.wordmark span { color: var(--accent); }
.card { background: var(--surface); border: 1px solid var(--line); border-radius: 6px; padding: 26px 26px 24px; }
h1 { margin: 0 0 12px; font-size: 26px; line-height: 1.2; font-weight: 500; letter-spacing: -0.6px; }
p { margin: 0 0 12px; color: var(--body); }
label.row { display:flex; gap:10px; align-items:flex-start; padding: 9px 0; border-top: 1px solid var(--line); font-family: system-ui, -apple-system, 'Segoe UI', Arial, sans-serif; font-size: 14px; color: var(--text); }
label.row:first-of-type { border-top: 0; }
label.row input { margin-top: 4px; accent-color: var(--accent); }
label.row span small { display:block; color: var(--muted); font-size: 12px; }
.actions { display:flex; gap:10px; flex-wrap:wrap; align-items:center; margin-top: 18px; }
button { font: 500 14px/1.4 system-ui, -apple-system, 'Segoe UI', Arial, sans-serif; padding: 9px 16px; border-radius: 4px; border: 1px solid var(--text); background: var(--text); color: var(--bg); cursor: pointer; }
button.secondary { background: transparent; color: var(--text); border-color: var(--line); font-weight: 400; }
button:hover { border-color: var(--accent); }
button:focus-visible { outline: 2px solid var(--focus); outline-offset: 3px; }
a { color: var(--accent); text-underline-offset: 3px; }
.note { font-family: system-ui, -apple-system, 'Segoe UI', Arial, sans-serif; font-size: 12px; color: var(--muted); margin-top: 14px; }
.footer { margin-top: 18px; font-family: system-ui, -apple-system, 'Segoe UI', Arial, sans-serif; font-size: 12px; color: var(--muted); }
</style>
</head>
<body>
<div class="page">
<a class="wordmark" href="{{.SiteURL}}">billw<span>.</span></a>
<div class="card">
<h1>{{.Heading}}</h1>
{{if .Done}}
<p>{{.DoneBody}}</p>
<div class="actions">
<a href="{{.SiteURL}}">{{.HomeLabel}}</a>
</div>
{{else}}
<p>{{.Intro}}</p>
{{if .ShowPrefsForm}}
<form method="post" action="/v1/unsubscribe?token={{.Token}}">
<input type="hidden" name="action" value="save_prefs">
<label class="row"><input type="checkbox" name="replies" value="1" {{if .Prefs.Replies}}checked{{end}}><span>{{.RepliesLabel}}</span></label>
<label class="row"><input type="checkbox" name="likes" value="1" {{if .Prefs.Likes}}checked{{end}}><span>{{.LikesLabel}}</span></label>
<label class="row"><input type="checkbox" name="moderation" value="1" {{if .Prefs.Moderation}}checked{{end}}><span>{{.ModerationLabel}}</span></label>
<label class="row"><input type="checkbox" name="account" value="1" {{if .Prefs.Account}}checked{{end}}><span>{{.AccountLabel}}</span></label>
<label class="row"><input type="checkbox" name="paused" value="1" {{if .Prefs.AllPaused}}checked{{end}}><span>{{.PausedLabel}}</span></label>
<div class="actions">
<button type="submit">{{.SaveLabel}}</button>
</div>
</form>
{{else}}
<form method="post" action="/v1/unsubscribe?token={{.Token}}">
<input type="hidden" name="action" value="confirm">
<div class="actions">
<button type="submit">{{.ConfirmLabel}}</button>
<a href="{{.PrefsURL}}">{{.ManageLabel}}</a>
</div>
</form>
{{end}}
<p class="note">{{.Note}}</p>
{{end}}
</div>
<div class="footer">BillW Gong · <a href="{{.SiteURL}}">billw.top</a></div>
</div>
</body>
</html>`))

func (s *Server) renderUnsub(w http.ResponseWriter, status int, view unsubView) {
	view.SiteURL = s.Cfg.SiteBase()
	if view.HomeLabel == "" {
		if view.Lang == "zh" {
			view.HomeLabel = "返回 billw.top"
			view.ManageLabel = "管理通知偏好"
		} else {
			view.HomeLabel = "Back to billw.top"
			view.ManageLabel = "Manage notification preferences"
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = unsubTemplate.Execute(w, view)
}

func unsubTexts(lang string) map[string]string {
	if lang == "zh" {
		return map[string]string{
			"thread_heading":  "取消当前主题订阅？",
			"thread_intro":    "确认后，你将不再收到这个评论线程的后续回复、审核结果与点赞通知。你的访客身份、历史评论和认证状态不会受到影响。",
			"article_intro":   "确认后，你将不再收到这篇文章相关的评论回复与审核结果通知。你的访客身份、历史评论和认证状态不会受到影响。",
			"article_heading": "取消这篇文章的通知？",
			"all_heading":     "取消全部非必要通知？",
			"all_intro":       "确认后，我们会暂停所有非必要的互动通知（回复、点赞、审核结果与认证状态）。邮箱验证等必要的事务邮件仍会发送。你的访客身份、历史评论和认证状态不会受到影响。",
			"confirm":         "确认退订",
			"note":            "退订立即生效，尚未发送的相关通知会被取消。此操作无需登录。",
			"prefs_heading":   "管理通知偏好",
			"prefs_intro":     "选择你愿意接收的邮件通知。所有选项均可随时修改，也可以完全关闭。",
			"done_heading":    "已完成",
			"done_thread":     "已取消当前主题的订阅，尚未发送的相关通知已取消。",
			"done_article":    "已取消这篇文章相关的通知，尚未发送的相关通知已取消。",
			"done_all":        "已关闭全部非必要邮件通知。",
			"done_prefs":      "通知偏好已保存。",
			"replies":         "回复通知",
			"likes":           "点赞通知",
			"moderation":      "审核结果通知",
			"account":         "认证状态通知",
			"paused":          "暂停所有非必要通知",
			"save":            "保存偏好",
			"error_heading":   "链接无效",
			"error_body":      "这个退订链接无效或已失效，请从邮件底部重新打开，或前往偏好页面管理通知。",
		}
	}
	return map[string]string{
		"thread_heading":  "Unsubscribe from this thread?",
		"thread_intro":    "Once confirmed, you will no longer receive replies, moderation results or like notifications for this comment thread. Your visitor identity, past comments and verification status are not affected.",
		"article_heading": "Unsubscribe from this article?",
		"article_intro":   "Once confirmed, you will no longer receive comment replies or moderation results related to this article. Your visitor identity, past comments and verification status are not affected.",
		"all_heading":     "Turn off all optional emails?",
		"all_intro":       "Once confirmed, all optional notifications (replies, likes, moderation results and verification status) will be paused. Required transactional emails such as email verification are still delivered. Your visitor identity, past comments and verification status are not affected.",
		"confirm":         "Confirm unsubscribe",
		"note":            "Unsubscribing takes effect immediately and cancels matching queued notifications. No sign-in is required.",
		"prefs_heading":   "Manage notification preferences",
		"prefs_intro":     "Choose which emails you would like to receive. You can change these choices at any time or turn everything off.",
		"done_heading":    "Done",
		"done_thread":     "You have unsubscribed from this thread. Matching queued notifications were cancelled.",
		"done_article":    "You have unsubscribed from this article. Matching queued notifications were cancelled.",
		"done_all":        "All optional email notifications have been turned off.",
		"done_prefs":      "Your notification preferences have been saved.",
		"replies":         "Reply notifications",
		"likes":           "Like notifications",
		"moderation":      "Moderation results",
		"account":         "Verification status",
		"paused":          "Pause all optional notifications",
		"save":            "Save preferences",
		"error_heading":   "Invalid link",
		"error_body":      "This unsubscribe link is invalid or has expired. Please use the link in your email again, or open the preferences page to manage notifications.",
	}
}

func kindLabel(lang, kind string) (heading, intro string) {
	t := unsubTexts(lang)
	switch kind {
	case identity.UnsubThread:
		return t["thread_heading"], t["thread_intro"]
	case identity.UnsubArticle:
		return t["article_heading"], t["article_intro"]
	case identity.UnsubPrefs:
		return t["prefs_heading"], t["prefs_intro"]
	default:
		return t["all_heading"], t["all_intro"]
	}
}

// handleUnsubscribePage renders the confirmation or preferences page. GET
// requests never change notification state, protecting against mail scanners
// that prefetch links.
func (s *Server) handleUnsubscribePage(w http.ResponseWriter, r *http.Request) {
	if !s.unsubIP.Allow(s.ipKey(r)) {
		http.Error(w, "Too many requests", http.StatusTooManyRequests)
		return
	}
	rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
	kind, visitorID, _, ok := s.Identity.ParseUnsubscribeToken(rawToken)
	view := unsubView{Action: "confirm", Token: rawToken, Kind: kind}
	if !ok {
		s.renderUnsubError(w, "en", rawToken)
		return
	}
	v, err := s.Identity.GetByID(r.Context(), visitorID)
	if err != nil {
		s.renderUnsubError(w, "en", rawToken)
		return
	}
	view.Lang = v.Locale
	if view.Lang != "zh" {
		view.Lang = "en"
	}
	t := unsubTexts(view.Lang)
	view.Heading, view.Intro = kindLabel(view.Lang, kind)
	view.Note = t["note"]
	view.ConfirmLabel = t["confirm"]
	if kind == identity.UnsubPrefs {
		view.ShowPrefsForm = true
		view.Prefs = v.Prefs
		view.RepliesLabel = t["replies"]
		view.LikesLabel = t["likes"]
		view.ModerationLabel = t["moderation"]
		view.AccountLabel = t["account"]
		view.PausedLabel = t["paused"]
		view.SaveLabel = t["save"]
	} else {
		view.ShowForm = true
		view.PrefsURL = s.publicUnsubURL(v.ID, identity.UnsubPrefs, "")
	}
	s.renderUnsub(w, http.StatusOK, view)
}

func (s *Server) publicUnsubURL(visitorID, kind, target string) string {
	return s.Cfg.PublicBase() + "/v1/unsubscribe?token=" + s.Identity.UnsubscribeToken(kind, visitorID, target)
}

func (s *Server) renderUnsubError(w http.ResponseWriter, lang, token string) {
	t := unsubTexts(lang)
	view := unsubView{
		Lang: lang, Heading: t["error_heading"], Intro: t["error_body"], Done: false,
		ShowForm: false, ShowPrefsForm: false, Note: t["note"], Token: token,
	}
	s.renderUnsub(w, http.StatusBadRequest, view)
}

func (s *Server) renderUnsubDone(w http.ResponseWriter, lang, token, doneKey, prefsURL string) {
	t := unsubTexts(lang)
	view := unsubView{
		Lang: lang, Heading: t["done_heading"], Done: true, DoneHeading: t["done_heading"], DoneBody: t[doneKey],
		Token: token, PrefsURL: prefsURL,
	}
	if prefsURL != "" {
		// Done page shows site + preferences link in the intro area is not used; keep minimal.
	}
	s.renderUnsub(w, http.StatusOK, view)
}

// handleUnsubscribePost applies unsubscribes. It accepts both RFC 8058
// one-click POSTs from mail clients (body "List-Unsubscribe=One-Click") and the
// confirmation/preferences forms rendered by the GET page.
func (s *Server) handleUnsubscribePost(w http.ResponseWriter, r *http.Request) {
	if !s.unsubIP.Allow(s.ipKey(r)) {
		http.Error(w, "Too many requests", http.StatusTooManyRequests)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if rawToken == "" {
		rawToken = strings.TrimSpace(r.Form.Get("token"))
	}
	kind, visitorID, target, ok := s.Identity.ParseUnsubscribeToken(rawToken)
	if !ok {
		s.renderUnsubError(w, "en", rawToken)
		return
	}
	v, err := s.Identity.GetByID(r.Context(), visitorID)
	if err != nil {
		s.renderUnsubError(w, "en", rawToken)
		return
	}
	lang := v.Locale
	if lang != "zh" {
		lang = "en"
	}
	ctx := r.Context()
	action := strings.TrimSpace(r.Form.Get("action"))
	oneClick := strings.EqualFold(strings.TrimSpace(r.Form.Get("List-Unsubscribe")), "One-Click")
	if oneClick && action == "" {
		action = "confirm"
	}
	switch action {
	case "confirm":
		if kind == identity.UnsubPrefs {
			// Preferences token is not a one-click target; treat as all-off.
			kind = identity.UnsubAll
		}
		if err := s.Identity.ApplyUnsubscribe(ctx, kind, visitorID, target); err != nil {
			s.renderUnsubError(w, lang, rawToken)
			return
		}
		doneKey := "done_all"
		switch kind {
		case identity.UnsubThread:
			doneKey = "done_thread"
		case identity.UnsubArticle:
			doneKey = "done_article"
		}
		s.renderUnsubDone(w, lang, rawToken, doneKey, s.publicUnsubURL(v.ID, identity.UnsubPrefs, ""))
	case "save_prefs":
		prefs := identity.Prefs{
			Replies: r.Form.Get("replies") == "1", Likes: r.Form.Get("likes") == "1",
			Moderation: r.Form.Get("moderation") == "1", Account: r.Form.Get("account") == "1",
			AllPaused: r.Form.Get("paused") == "1",
		}
		if err := s.Identity.UpdatePrefs(ctx, v.ID, prefs, "", nil); err != nil {
			s.renderUnsubError(w, lang, rawToken)
			return
		}
		if prefs.AllPaused || (!prefs.Replies && !prefs.Likes && !prefs.Moderation && !prefs.Account) {
			tx, err := s.Store.W.BeginTx(ctx, nil)
			if err == nil {
				_ = s.Mail.CancelOptional(ctx, tx, v.ID, identity.UnsubAll, "")
				_ = tx.Commit()
			}
		}
		view := unsubView{
			Lang: lang, Heading: unsubTexts(lang)["done_heading"], Done: true,
			DoneBody: unsubTexts(lang)["done_prefs"], Token: rawToken,
		}
		s.renderUnsub(w, http.StatusOK, view)
	default:
		s.renderUnsubError(w, lang, rawToken)
	}
}
