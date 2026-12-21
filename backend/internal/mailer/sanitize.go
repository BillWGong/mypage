package mailer

import (
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

var emailPolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "strong", "b", "em", "i", "u", "s", "ul", "ol", "li",
		"blockquote", "pre", "code", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "small", "sup", "sub",
		"table", "thead", "tbody", "tr", "td", "th", "caption")
	p.AllowAttrs("colspan", "rowspan").Matching(bluemonday.Integer).OnElements("td", "th")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("title").OnElements("a")
	p.RequireParseableURLs(true)
	p.AllowURLSchemes("http", "https", "mailto")
	p.RequireNoFollowOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs("class").Matching(bluemonday.SpaceSeparatedTokens).OnElements("div", "span", "p", "td")
	return p
}()

// SanitizeEmailHTML removes scripts, styles, remote images, tracking pixels,
// forms and iframes from external email HTML while keeping readable structure.
func SanitizeEmailHTML(raw string) string {
	cleaned := emailPolicy.Sanitize(raw)
	// Remote images and tracking pixels are stripped by the policy (img is not
	// allowed). Provide a small hint when the original had images.
	if strings.Contains(strings.ToLower(raw), "<img") {
		cleaned += `<p style="color:#6c6b63;font-size:12px;margin-top:14px;">[Remote images are blocked for privacy.]</p>`
	}
	return cleaned
}
