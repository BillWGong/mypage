package engagement

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.Strikethrough),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

var sanitizer = newSanitizer()

func newSanitizer() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "b", "em", "i", "del", "s", "code", "pre", "blockquote", "ul", "ol", "li")
	p.AllowAttrs("href").OnElements("a")
	p.RequireParseableURLs(true)
	p.AllowURLSchemes("http", "https")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.RequireCrossOriginAnonymous(true)
	return p
}

// RenderMarkdown converts a comment body to a strict, sanitized HTML subset.
// Raw HTML, images, styles and scripts are never emitted.
func RenderMarkdown(source string) string {
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(source), &buf); err != nil {
		return ""
	}
	safe := sanitizer.SanitizeBytes(buf.Bytes())
	return strings.TrimSpace(string(safe))
}

var urlPattern = regexp.MustCompile(`(?i)https?://`)

// CountLinks bounds spammy comments by counting URL schemes in the source.
func CountLinks(source string) int {
	return len(urlPattern.FindAllStringIndex(source, -1))
}

// IsSafeLink is a helper used by tests to assert only http(s) links survive.
func IsSafeLink(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}
