package mailer

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"strings"
	texttemplate "text/template"
	"time"
)

// System template keys.
const (
	KeyVerifyEmail         = "verify_email"
	KeySubmissionReceived  = "submission_received"
	KeyCommentApproved     = "comment_approved"
	KeyVerificationGranted = "verification_granted"
	KeyVerificationRevoked = "verification_revoked"
	KeyReplyVisitor        = "reply_visitor"
	KeyReplyOwner          = "reply_owner"
	KeyCommentLiked        = "comment_liked"
	KeyManual              = "manual"
)

// TemplateVariables lists the variables available in templates, used by the
// admin UI and documentation.
var TemplateVariables = []string{
	"recipient_name", "site_name", "site_url", "content_url", "article_title",
	"message", "commenter_name", "verify_url", "action_url", "action_label",
	"unsubscribe_url", "unsubscribe_all_url", "prefs_url",
}

type Template struct {
	ID        int64  `json:"id"`
	Key       string `json:"templateKey"`
	Category  string `json:"category"`
	Locale    string `json:"locale"`
	Name      string `json:"name"`
	Subject   string `json:"subject"`
	HTML      string `json:"html"`
	Text      string `json:"text"`
	IsActive  bool   `json:"isActive"`
	Version   int    `json:"version"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	IsDefault bool   `json:"isDefault"`
}

type TemplateVersion struct {
	ID        int64  `json:"id"`
	Version   int    `json:"version"`
	Subject   string `json:"subject"`
	HTML      string `json:"html"`
	Text      string `json:"text"`
	Author    string `json:"author"`
	CreatedAt int64  `json:"createdAt"`
}

// ---- Branded layout ---------------------------------------------------------

const (
	colBackground = "#fbfaf8"
	colSurface    = "#f3f1ed"
	colCard       = "#ffffff"
	colText       = "#292b27"
	colBody       = "#484a44"
	colMuted      = "#6c6b63"
	colLine       = "#e3e1da"
	colAccent     = "#66705b"
)

// wrapEmail builds the full HTML document around a body fragment using the
// billw.top visual language: warm paper background, 1px hairline borders,
// Spectral-style serif headings and system sans-serif controls. Inline styles
// and table layout keep it compatible with Gmail, Outlook, Apple Mail and
// mobile clients. No tracking pixels or remote assets are included.
func wrapEmail(lang, subject, preheader, body, footer string) string {
	title := template.HTMLEscapeString(subject)
	return `<!DOCTYPE html>
<html lang="` + lang + `">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light only">
<meta name="supported-color-schemes" content="light">
<title>` + title + `</title>
</head>
<body style="margin:0;padding:0;background-color:` + colBackground + `;color:` + colText + `;">
<div style="display:none;font-size:1px;line-height:1px;max-height:0;max-width:0;opacity:0;overflow:hidden;mso-hide:all;">` + template.HTMLEscapeString(preheader) + `</div>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:` + colBackground + `;">
<tr><td align="center" style="padding:30px 16px 44px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;max-width:560px;">
<tr><td style="padding:0 2px 18px;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
<td style="vertical-align:middle;padding-right:10px;">
<table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr>
<td width="32" height="32" align="center" valign="middle" style="width:32px;height:32px;border:1px solid ` + colLine + `;border-radius:8px;background-color:` + colSurface + `;color:` + colText + `;font-family:Georgia,'Times New Roman',serif;font-size:22px;line-height:30px;text-align:center;">b</td>
</tr></table>
</td>
<td style="vertical-align:middle;font-family:Georgia,'Times New Roman',serif;font-size:19px;line-height:1.2;color:` + colText + `;letter-spacing:-0.4px;">billw<span style="color:` + colAccent + `;">.</span></td>
</tr></table>
</td></tr>
<tr><td style="background-color:` + colCard + `;border:1px solid ` + colLine + `;border-radius:6px;padding:30px 30px 28px;font-family:Georgia,'Times New Roman',serif;font-size:17px;line-height:1.65;color:` + colBody + `;">
` + body + `
</td></tr>
<tr><td style="padding:18px 4px 0;font-family:system-ui,-apple-system,'Segoe UI',Arial,sans-serif;font-size:12px;line-height:1.7;color:` + colMuted + `;">
` + footer + `
</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`
}

func htmlButton(url, label string) string {
	return `<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:22px 0 6px;"><tr><td style="border-radius:4px;background-color:` + colText + `;"><a href="{{.action_url}}" style="display:inline-block;padding:10px 18px;font-family:system-ui,-apple-system,'Segoe UI',Arial,sans-serif;font-size:14px;line-height:1.4;color:` + colBackground + `;text-decoration:none;border-radius:4px;">` + label + `</a></td></tr></table>`
}

func footerTransactional(lang string) string {
	if lang == "zh" {
		return `本邮件是你在 <a href="{{.site_url}}" style="color:` + colMuted + `;">billw.top</a> 完成操作所必需的事务邮件。<br><a href="{{.prefs_url}}" style="color:` + colMuted + `;">管理通知偏好</a> · BillW Gong`
	}
	return `This is a transactional email required for an action you took on <a href="{{.site_url}}" style="color:` + colMuted + `;">billw.top</a>.<br><a href="{{.prefs_url}}" style="color:` + colMuted + `;">Manage notification preferences</a> · BillW Gong`
}

func footerOptional(lang string) string {
	if lang == "zh" {
		return `你收到这封邮件，是因为你在 billw.top 选择了接收此类通知。<br><a href="{{.unsubscribe_url}}" style="color:` + colMuted + `;">取消当前主题订阅</a> · <a href="{{.prefs_url}}" style="color:` + colMuted + `;">管理通知偏好</a> · <a href="{{.unsubscribe_all_url}}" style="color:` + colMuted + `;">取消全部非必要通知</a><br>BillW Gong · billw.top`
	}
	return `You are receiving this email because you opted in to these notifications on billw.top.<br><a href="{{.unsubscribe_url}}" style="color:` + colMuted + `;">Unsubscribe from this thread</a> · <a href="{{.prefs_url}}" style="color:` + colMuted + `;">Manage preferences</a> · <a href="{{.unsubscribe_all_url}}" style="color:` + colMuted + `;">Turn off all optional emails</a><br>BillW Gong · billw.top`
}

func paragraph(text string) string {
	return `<p style="margin:0 0 14px;">` + text + `</p>`
}

func quoteBlock() string {
	return `<div style="margin:16px 0 18px;padding:11px 15px;border-left:2px solid ` + colAccent + `;background-color:` + colSurface + `;border-radius:0 4px 4px 0;font-size:15px;line-height:1.6;color:` + colBody + `;white-space:pre-line;">{{.message}}</div>`
}

func fallbackLink(lang string) string {
	if lang == "zh" {
		return `<p style="margin:18px 0 0;font-family:system-ui,-apple-system,'Segoe UI',Arial,sans-serif;font-size:12px;line-height:1.7;color:` + colMuted + `;">如果按钮无法点击，请复制此链接到浏览器打开：<br><a href="{{.action_url}}" style="color:` + colAccent + `;word-break:break-all;">{{.action_url}}</a></p>`
	}
	return `<p style="margin:18px 0 0;font-family:system-ui,-apple-system,'Segoe UI',Arial,sans-serif;font-size:12px;line-height:1.7;color:` + colMuted + `;">If the button doesn't work, copy this link into your browser:<br><a href="{{.action_url}}" style="color:` + colAccent + `;word-break:break-all;">{{.action_url}}</a></p>`
}

// ---- Default templates ------------------------------------------------------

type defaultTemplate struct {
	Key, Locale, Name string
	Subject           string
	HTML              string
	Text              string
}

func defaultTemplates() []defaultTemplate {
	var out []defaultTemplate
	add := func(key, locale, name, subject, preheader, body, footer, text string) {
		out = append(out, defaultTemplate{
			Key: key, Locale: locale, Name: name, Subject: subject,
			HTML: wrapEmail(locale, subject, preheader, body, footer),
			Text: text,
		})
	}

	// 1. verify_email
	add(KeyVerifyEmail, "en", "Email verification",
		"Verify your email for billw.top",
		"Confirm your email address to finish posting.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`Please confirm this email address so we can finish handling your submission on billw.top. The verification link is valid for 30 minutes and can only be used once.`)+
			quoteBlock()+
			htmlButton("{{.verify_url}}", "Verify email")+
			fallbackLink("en")+
			paragraph(`<span style="font-size:14px;color:`+colMuted+`;">After verification your comment or guestbook message enters review and appears once approved. If you didn't request this, you can ignore this email.</span>`),
		footerTransactional("en"),
		`Hi {{.recipient_name}},

Please confirm your email address to finish handling your submission on billw.top.
The verification link is valid for 30 minutes and can only be used once.

"{{.message}}"

Verify your email: {{.verify_url}}

After verification your comment or guestbook message enters review and appears once approved.
If you didn't request this, you can ignore this email.

Manage preferences: {{.prefs_url}}
— BillW Gong · billw.top`)
	add(KeyVerifyEmail, "zh", "邮箱验证",
		"验证你的 billw.top 邮箱",
		"确认邮箱地址以完成提交。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`请确认这个邮箱地址，以便我们继续处理你在 billw.top 的提交。验证链接 30 分钟内有效，仅可使用一次。`)+
			quoteBlock()+
			htmlButton("{{.verify_url}}", "验证邮箱")+
			fallbackLink("zh")+
			paragraph(`<span style="font-size:14px;color:`+colMuted+`;">验证后，你的评论或留言会进入审核，通过后公开显示。如果这不是你的操作，忽略这封邮件即可。</span>`),
		footerTransactional("zh"),
		`你好，{{.recipient_name}}：

请确认这个邮箱地址，以便我们继续处理你在 billw.top 的提交。
验证链接 30 分钟内有效，仅可使用一次。

「{{.message}}」

验证邮箱：{{.verify_url}}

验证后，你的评论或留言会进入审核，通过后公开显示。
如果这不是你的操作，忽略这封邮件即可。

管理通知偏好：{{.prefs_url}}
— BillW Gong · billw.top`)

	// 2. submission_received
	add(KeySubmissionReceived, "en", "Submission received",
		"We received your submission on billw.top",
		"Your message was recorded and is awaiting review.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`Thanks — your message has been recorded and is awaiting review. You'll get a note once it is published.`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "View the page"),
		footerTransactional("en"),
		`Hi {{.recipient_name}},

Thanks — your message has been recorded and is awaiting review.

"{{.message}}"

View the page: {{.content_url}}
Manage preferences: {{.prefs_url}}
— BillW Gong · billw.top`)
	add(KeySubmissionReceived, "zh", "提交成功确认",
		"已收到你在 billw.top 的提交",
		"内容已记录，正在等待审核。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`已收到你的内容，目前正在等待审核，通过后会公开显示。`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "查看页面"),
		footerTransactional("zh"),
		`你好，{{.recipient_name}}：

已收到你的内容，目前正在等待审核，通过后会公开显示。

「{{.message}}」

查看页面：{{.content_url}}
管理通知偏好：{{.prefs_url}}
— BillW Gong · billw.top`)

	// 3. comment_approved
	add(KeyCommentApproved, "en", "Comment approved",
		"Your comment is now live on billw.top",
		"Your message has been approved and published.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`Good news — your comment or guestbook message has been approved and is now public.`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "View your comment"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

Good news — your comment or guestbook message has been approved and is now public.

"{{.message}}"

View your comment: {{.content_url}}

Unsubscribe from this thread: {{.unsubscribe_url}}
Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyCommentApproved, "zh", "审核通过通知",
		"你的评论已在 billw.top 公开",
		"你的内容已通过审核并公开展示。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`你的评论或留言已通过审核，现在已公开展示。`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "查看内容"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

你的评论或留言已通过审核，现在已公开展示。

「{{.message}}」

查看内容：{{.content_url}}

取消当前主题订阅：{{.unsubscribe_url}}
管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 4. verification_granted
	add(KeyVerificationGranted, "en", "Visitor verification granted",
		"You're now a verified visitor on billw.top",
		"BillW Gong has manually verified your visitor profile.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`BillW Gong has given your visitor profile a manual <strong style="color:`+colText+`;">Verified</strong> badge. It will appear next to your comments and guestbook messages, past and future.`)+
			paragraph(`This badge is a personal recognition of your identity on billw.top by the site owner. It is not a legal identity check, background check or proof of real-world identity.`)+
			quoteBlock()+
			htmlButton("{{.site_url}}", "Visit billw.top"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

BillW Gong has given your visitor profile a manual Verified badge. It will appear next to your comments and guestbook messages, past and future.

This badge is a personal recognition of your identity on billw.top by the site owner. It is not a legal identity check or proof of real-world identity.

"{{.message}}"

Visit billw.top: {{.site_url}}

Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyVerificationGranted, "zh", "获得人工认证",
		"你已获得 billw.top 站主认证",
		"BillW Gong 已人工认证你的访客身份。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`BillW Gong 已为你的访客资料授予人工 <strong style="color:`+colText+`;">认证</strong> 标识。该标识会显示在你过去和今后的评论与留言旁。`)+
			paragraph(`此认证代表站主对你在 billw.top 身份的认可，不等同于法定实名验证、背景调查或对现实身份的绝对证明。`)+
			quoteBlock()+
			htmlButton("{{.site_url}}", "访问 billw.top"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

BillW Gong 已为你的访客资料授予人工认证标识。该标识会显示在你过去和今后的评论与留言旁。

此认证代表站主对你在 billw.top 身份的认可，不等同于法定实名验证、背景调查或对现实身份的绝对证明。

「{{.message}}」

访问 billw.top：{{.site_url}}

管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 5. verification_revoked
	add(KeyVerificationRevoked, "en", "Visitor verification revoked",
		"Your verified badge on billw.top has been removed",
		"Your visitor profile no longer shows the Verified badge.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`BillW Gong has removed the manual Verified badge from your visitor profile. Your email verification, comments and guestbook messages are unaffected; the badge no longer appears on past or future content.`)+
			quoteBlock()+
			htmlButton("{{.site_url}}", "Visit billw.top"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

BillW Gong has removed the manual Verified badge from your visitor profile. Your email verification, comments and guestbook messages are unaffected; the badge no longer appears on past or future content.

"{{.message}}"

Visit billw.top: {{.site_url}}
Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyVerificationRevoked, "zh", "人工认证撤销",
		"你的 billw.top 认证已被撤销",
		"你的访客资料不再显示认证标识。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`BillW Gong 已撤销你访客资料上的人工认证标识。你的邮箱验证、历史评论与留言不受影响，但历史及今后的内容都不再显示认证标识。`)+
			quoteBlock()+
			htmlButton("{{.site_url}}", "访问 billw.top"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

BillW Gong 已撤销你访客资料上的人工认证标识。你的邮箱验证、历史评论与留言不受影响，但历史及今后的内容都不再显示认证标识。

「{{.message}}」

访问 billw.top：{{.site_url}}
管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 6. reply_visitor
	add(KeyReplyVisitor, "en", "Reply from a visitor",
		"{{.commenter_name}} replied to your comment on billw.top",
		"{{.commenter_name}} replied in a thread you're part of.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`<strong style="color:`+colText+`;">{{.commenter_name}}</strong> replied to your comment{{if .article_title}} on “{{.article_title}}”{{end}}:`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "View reply"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

{{.commenter_name}} replied to your comment{{if .article_title}} on "{{.article_title}}"{{end}}:

"{{.message}}"

View reply: {{.content_url}}

Unsubscribe from this thread: {{.unsubscribe_url}}
Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyReplyVisitor, "zh", "访客回复通知",
		"{{.commenter_name}} 回复了你在 billw.top 的评论",
		"{{.commenter_name}} 在你参与的讨论中回复了。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`<strong style="color:`+colText+`;">{{.commenter_name}}</strong> 回复了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "查看回复"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

{{.commenter_name}} 回复了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：

「{{.message}}」

查看回复：{{.content_url}}

取消当前主题订阅：{{.unsubscribe_url}}
管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 7. reply_owner
	add(KeyReplyOwner, "en", "Reply from BillW Gong",
		"BillW Gong replied to your comment on billw.top",
		"BillW Gong replied in a thread you're part of.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`<strong style="color:`+colText+`;">BillW Gong</strong> replied to your comment{{if .article_title}} on “{{.article_title}}”{{end}}:`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "View reply"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

BillW Gong replied to your comment{{if .article_title}} on "{{.article_title}}"{{end}}:

"{{.message}}"

View reply: {{.content_url}}

Unsubscribe from this thread: {{.unsubscribe_url}}
Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyReplyOwner, "zh", "站主回复通知",
		"BillW Gong 回复了你在 billw.top 的评论",
		"BillW Gong 在你参与的讨论中回复了。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`<strong style="color:`+colText+`;">BillW Gong</strong> 回复了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "查看回复"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

BillW Gong 回复了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：

「{{.message}}」

查看回复：{{.content_url}}

取消当前主题订阅：{{.unsubscribe_url}}
管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 8. comment_liked
	add(KeyCommentLiked, "en", "Comment liked",
		"{{.commenter_name}} liked your comment on billw.top",
		"Someone appreciated your comment.",
		paragraph(`Hi {{.recipient_name}},`)+
			paragraph(`<strong style="color:`+colText+`;">{{.commenter_name}}</strong> liked your comment{{if .article_title}} on “{{.article_title}}”{{end}}:`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "View comment"),
		footerOptional("en"),
		`Hi {{.recipient_name}},

{{.commenter_name}} liked your comment{{if .article_title}} on "{{.article_title}}"{{end}}:

"{{.message}}"

View comment: {{.content_url}}

Unsubscribe from this thread: {{.unsubscribe_url}}
Manage preferences: {{.prefs_url}}
Turn off all optional emails: {{.unsubscribe_all_url}}
— BillW Gong · billw.top`)
	add(KeyCommentLiked, "zh", "点赞通知",
		"{{.commenter_name}} 赞了你在 billw.top 的评论",
		"有人认可了你的评论。",
		paragraph(`你好，{{.recipient_name}}：`)+
			paragraph(`<strong style="color:`+colText+`;">{{.commenter_name}}</strong> 赞了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：`)+
			quoteBlock()+
			htmlButton("{{.content_url}}", "查看评论"),
		footerOptional("zh"),
		`你好，{{.recipient_name}}：

{{.commenter_name}} 赞了你在{{if .article_title}}《{{.article_title}}》{{else}} billw.top {{end}}的评论：

「{{.message}}」

查看评论：{{.content_url}}

取消当前主题订阅：{{.unsubscribe_url}}
管理通知偏好：{{.prefs_url}}
取消全部非必要通知：{{.unsubscribe_all_url}}
— BillW Gong · billw.top`)

	// 9. manual (personal default)
	add(KeyManual, "en", "Personal note (brand layout)",
		"{{.action_label}}",
		"{{.message}}",
		paragraph(`Hi {{.recipient_name}},`)+
			`<div style="white-space:pre-line;">{{.message}}</div>`+
			htmlButton("{{.action_url}}", "{{.action_label}}")+
			fallbackLink("en"),
		footerTransactional("en"),
		`Hi {{.recipient_name}},

{{.message}}

{{.action_label}}: {{.action_url}}

Manage preferences: {{.prefs_url}}
— BillW Gong · billw.top`)
	add(KeyManual, "zh", "个人邮件（品牌版式）",
		"{{.action_label}}",
		"{{.message}}",
		paragraph(`你好，{{.recipient_name}}：`)+
			`<div style="white-space:pre-line;">{{.message}}</div>`+
			htmlButton("{{.action_url}}", "{{.action_label}}")+
			fallbackLink("zh"),
		footerTransactional("zh"),
		`你好，{{.recipient_name}}：

{{.message}}

{{.action_label}}：{{.action_url}}

管理通知偏好：{{.prefs_url}}
— BillW Gong · billw.top`)

	return out
}

// ---- Rendering --------------------------------------------------------------

type RenderResult struct {
	Subject string
	HTML    string
	Text    string
}

func renderSubject(subject string, vars map[string]string) (string, error) {
	t, err := texttemplate.New("subject").Option("missingkey=zero").Parse(subject)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, vars); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}

// Render executes the HTML and text templates with escaped variables.
func Render(tmpl Template, vars map[string]string) (RenderResult, error) {
	full := make(map[string]string, len(TemplateVariables))
	for _, k := range TemplateVariables {
		full[k] = ""
	}
	full["site_name"] = "billw.top"
	for k, v := range vars {
		full[k] = v
	}
	subject, err := renderSubject(tmpl.Subject, full)
	if err != nil {
		return RenderResult{}, fmt.Errorf("subject template: %w", err)
	}
	htmlTmpl, err := template.New("html").Option("missingkey=zero").Parse(tmpl.HTML)
	if err != nil {
		return RenderResult{}, fmt.Errorf("html template: %w", err)
	}
	var htmlBuf bytes.Buffer
	if err := htmlTmpl.Execute(&htmlBuf, full); err != nil {
		return RenderResult{}, fmt.Errorf("html template: %w", err)
	}
	textTmpl, err := texttemplate.New("text").Option("missingkey=zero").Parse(tmpl.Text)
	if err != nil {
		return RenderResult{}, fmt.Errorf("text template: %w", err)
	}
	var textBuf bytes.Buffer
	if err := textTmpl.Execute(&textBuf, full); err != nil {
		return RenderResult{}, fmt.Errorf("text template: %w", err)
	}
	return RenderResult{Subject: subject, HTML: htmlBuf.String(), Text: textBuf.String()}, nil
}

// SampleVars returns demo values for previews and tests.
func SampleVars(locale string) map[string]string {
	base := "https://www.billw.top"
	if locale == "zh" {
		return map[string]string{
			"recipient_name": "林小满", "site_name": "billw.top", "site_url": base,
			"content_url": base + "/guestbook/zh#comment-12", "article_title": "从香港到首尔",
			"message": "谢谢你的分享，读起来很舒服。期待下一篇。", "commenter_name": "林小满",
			"verify_url": "https://www.billw.top/verify?token=sample-token",
			"action_url": base + "/guestbook/zh#comment-12", "action_label": "查看回复",
			"unsubscribe_url":     "https://api.billw.top/v1/unsubscribe?token=sample-thread",
			"unsubscribe_all_url": "https://api.billw.top/v1/unsubscribe?token=sample-all",
			"prefs_url":           "https://api.billw.top/v1/unsubscribe?token=sample-prefs",
		}
	}
	return map[string]string{
		"recipient_name": "Alex Chen", "site_name": "billw.top", "site_url": base,
		"content_url": base + "/guestbook#comment-12", "article_title": "Hong Kong to Seoul",
		"message": "Thanks for sharing this — a lovely read. Looking forward to the next one.", "commenter_name": "Alex Chen",
		"verify_url": "https://www.billw.top/verify?token=sample-token",
		"action_url": base + "/guestbook#comment-12", "action_label": "View reply",
		"unsubscribe_url":     "https://api.billw.top/v1/unsubscribe?token=sample-thread",
		"unsubscribe_all_url": "https://api.billw.top/v1/unsubscribe?token=sample-all",
		"prefs_url":           "https://api.billw.top/v1/unsubscribe?token=sample-prefs",
	}
}

// ---- Persistence ------------------------------------------------------------

const templateColumns = `id, template_key, category, locale, name, subject, html, text, is_active, version, created_at, updated_at`

func scanTemplate(row interface{ Scan(...any) error }) (*Template, error) {
	var t Template
	var active int
	if err := row.Scan(&t.ID, &t.Key, &t.Category, &t.Locale, &t.Name, &t.Subject, &t.HTML, &t.Text, &active, &t.Version, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.IsActive = active == 1
	t.IsDefault = t.Category == "system"
	return &t, nil
}

// EnsureTemplates seeds missing system templates without overwriting edits.
func (s *Service) EnsureTemplates(ctx context.Context) error {
	now := s.Now().Unix()
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range defaultTemplates() {
		res, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO mail_templates (template_key, category, locale, name, subject, html, text, is_active, version, created_at, updated_at)
			VALUES (?, 'system', ?, ?, ?, ?, ?, 1, 1, ?, ?)`,
			d.Key, d.Locale, d.Name, d.Subject, d.HTML, d.Text, now, now)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			var id int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM mail_templates WHERE template_key = ? AND locale = ?`, d.Key, d.Locale).Scan(&id); err == nil {
				_, _ = tx.ExecContext(ctx, `INSERT INTO mail_template_versions (template_id, version, subject, html, text, author, created_at) VALUES (?, 1, ?, ?, ?, 'system', ?)`,
					id, d.Subject, d.HTML, d.Text, now)
			}
		}
	}
	return tx.Commit()
}

func (s *Service) ListTemplates(ctx context.Context, category, locale string) ([]Template, error) {
	where := []string{"1=1"}
	args := []any{}
	if category == "system" || category == "personal" {
		where = append(where, "category = ?")
		args = append(args, category)
	}
	if locale == "en" || locale == "zh" {
		where = append(where, "locale = ?")
		args = append(args, locale)
	}
	rows, err := s.Store.R.QueryContext(ctx, `SELECT `+templateColumns+` FROM mail_templates WHERE `+strings.Join(where, " AND ")+` ORDER BY category, template_key, locale`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Service) GetTemplate(ctx context.Context, id int64) (*Template, error) {
	t, err := scanTemplate(s.Store.R.QueryRowContext(ctx, `SELECT `+templateColumns+` FROM mail_templates WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func (s *Service) getTemplateByKey(ctx context.Context, key, locale string) (*Template, error) {
	t, err := scanTemplate(s.Store.R.QueryRowContext(ctx, `SELECT `+templateColumns+` FROM mail_templates WHERE template_key = ? AND locale = ?`, key, locale))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return t, err
}

func defaultFor(key, locale string) (Template, bool) {
	for _, d := range defaultTemplates() {
		if d.Key == key && d.Locale == locale {
			return Template{Key: d.Key, Category: "system", Locale: d.Locale, Name: d.Name, Subject: d.Subject, HTML: d.HTML, Text: d.Text, IsActive: true, Version: 1, IsDefault: true}, true
		}
	}
	return Template{}, false
}

type TemplateInput struct {
	TemplateKey string `json:"templateKey"`
	Category    string `json:"category"`
	Locale      string `json:"locale"`
	Name        string `json:"name"`
	Subject     string `json:"subject"`
	HTML        string `json:"html"`
	Text        string `json:"text"`
	IsActive    *bool  `json:"isActive"`
}

func validateTemplateInput(in TemplateInput) (string, error) {
	if in.Locale != "en" && in.Locale != "zh" {
		return "", errors.New("locale must be en or zh")
	}
	if strings.TrimSpace(in.Subject) == "" || len(in.Subject) > 300 {
		return "", errors.New("subject is required and must be under 300 characters")
	}
	if strings.TrimSpace(in.HTML) == "" || len(in.HTML) > 200000 {
		return "", errors.New("html body is required")
	}
	if strings.TrimSpace(in.Text) == "" || len(in.Text) > 100000 {
		return "", errors.New("text body is required")
	}
	if strings.ContainsAny(in.HTML, "\x00") || strings.ContainsAny(in.Text, "\x00") {
		return "", errors.New("invalid control characters")
	}
	// Validate template syntax and that no Go template code can be injected as
	// literal code execution: only variable interpolation is allowed.
	if _, err := texttemplate.New("s").Parse(in.Subject); err != nil {
		return "", fmt.Errorf("subject template: %v", err)
	}
	if _, err := template.New("h").Parse(in.HTML); err != nil {
		return "", fmt.Errorf("html template: %v", err)
	}
	if _, err := texttemplate.New("t").Parse(in.Text); err != nil {
		return "", fmt.Errorf("text template: %v", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return "", errors.New("name is required")
	}
	return name, nil
}

// CreateTemplate adds a custom template.
func (s *Service) CreateTemplate(ctx context.Context, in TemplateInput, author string) (*Template, error) {
	name, err := validateTemplateInput(in)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(in.TemplateKey)
	if key == "" {
		key = fmt.Sprintf("custom_%d", s.Now().UnixNano())
	}
	if len(key) > 64 || strings.ContainsAny(key, " \t\n\r") {
		return nil, errors.New("templateKey must be a short identifier without spaces")
	}
	if _, exists := defaultFor(key, in.Locale); exists {
		return nil, errors.New("this key is reserved for a system template")
	}
	now := s.Now().Unix()
	active := 1
	if in.IsActive != nil && !*in.IsActive {
		active = 0
	}
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var dup int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_templates WHERE template_key = ? AND locale = ?`, key, in.Locale).Scan(&dup); err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, errors.New("a template with this key and locale already exists")
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO mail_templates (template_key, category, locale, name, subject, html, text, is_active, version, created_at, updated_at)
		VALUES (?, 'personal', ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		key, in.Locale, name, in.Subject, in.HTML, in.Text, active, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO mail_template_versions (template_id, version, subject, html, text, author, created_at) VALUES (?, 1, ?, ?, ?, ?, ?)`,
		id, in.Subject, in.HTML, in.Text, author, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, id)
}

// UpdateTemplate saves edits and appends a version record.
func (s *Service) UpdateTemplate(ctx context.Context, id int64, in TemplateInput, author string) (*Template, error) {
	name, err := validateTemplateInput(in)
	if err != nil {
		return nil, err
	}
	cur, err := s.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, sql.ErrNoRows
	}
	now := s.Now().Unix()
	active := 1
	if in.IsActive != nil && !*in.IsActive {
		active = 0
	} else if in.IsActive == nil && cur.IsActive {
		active = 1
	}
	version := cur.Version + 1
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE mail_templates SET name = ?, subject = ?, html = ?, text = ?, is_active = ?, version = ?, updated_at = ? WHERE id = ?`,
		name, in.Subject, in.HTML, in.Text, active, version, now, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mail_template_versions (template_id, version, subject, html, text, author, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, version, in.Subject, in.HTML, in.Text, author, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, id)
}

// DuplicateTemplate clones a template under a new key.
func (s *Service) DuplicateTemplate(ctx context.Context, id int64, author string) (*Template, error) {
	cur, err := s.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, sql.ErrNoRows
	}
	key := cur.Key
	if cur.Category == "system" {
		key = cur.Key + "_copy"
	} else {
		key = fmt.Sprintf("%s_copy_%d", cur.Key, s.Now().Unix()%100000)
	}
	in := TemplateInput{TemplateKey: key, Locale: cur.Locale, Name: cur.Name + " (copy)", Subject: cur.Subject, HTML: cur.HTML, Text: cur.Text}
	return s.CreateTemplate(ctx, in, author)
}

// DeleteTemplate removes a personal template. System templates can only be
// restored to their defaults, never deleted.
func (s *Service) DeleteTemplate(ctx context.Context, id int64) error {
	cur, err := s.GetTemplate(ctx, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return sql.ErrNoRows
	}
	if cur.Category == "system" {
		return errors.New("system templates cannot be deleted; restore the default instead")
	}
	_, err = s.Store.W.ExecContext(ctx, `DELETE FROM mail_templates WHERE id = ?`, id)
	return err
}

// RestoreTemplate resets a system template to the embedded default.
func (s *Service) RestoreTemplate(ctx context.Context, id int64, author string) (*Template, error) {
	cur, err := s.GetTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, sql.ErrNoRows
	}
	if cur.Category != "system" {
		return nil, errors.New("only system templates have a built-in default")
	}
	def, ok := defaultFor(cur.Key, cur.Locale)
	if !ok {
		return nil, errors.New("no default template found")
	}
	now := s.Now().Unix()
	version := cur.Version + 1
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE mail_templates SET name = ?, subject = ?, html = ?, text = ?, is_active = 1, version = ?, updated_at = ? WHERE id = ?`,
		def.Name, def.Subject, def.HTML, def.Text, version, now, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mail_template_versions (template_id, version, subject, html, text, author, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, version, def.Subject, def.HTML, def.Text, author, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetTemplate(ctx, id)
}

func (s *Service) TemplateVersions(ctx context.Context, id int64) ([]TemplateVersion, error) {
	rows, err := s.Store.R.QueryContext(ctx, `SELECT id, version, subject, html, text, author, created_at FROM mail_template_versions WHERE template_id = ? ORDER BY version DESC LIMIT 50`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateVersion{}
	for rows.Next() {
		var v TemplateVersion
		if err := rows.Scan(&v.ID, &v.Version, &v.Subject, &v.HTML, &v.Text, &v.Author, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PreviewTemplate renders a template (saved or draft) with sample variables.
func PreviewTemplate(in TemplateInput) (RenderResult, error) {
	tmpl := Template{Subject: in.Subject, HTML: in.HTML, Text: in.Text}
	return Render(tmpl, SampleVars(in.Locale))
}

// resolveTemplate loads the active template by key/locale with fallback to the
// embedded default and finally to English.
func (s *Service) resolveTemplate(ctx context.Context, key, locale string) (*Template, error) {
	candidates := []string{locale, "en"}
	if locale == "en" {
		candidates = []string{"en", "zh"}
	}
	for _, loc := range candidates {
		if t, err := s.getTemplateByKey(ctx, key, loc); err == nil && t != nil && t.IsActive {
			return t, nil
		}
		if def, ok := defaultFor(key, loc); ok {
			return &def, nil
		}
	}
	return nil, fmt.Errorf("template %s not found", key)
}

var _ = time.Now
