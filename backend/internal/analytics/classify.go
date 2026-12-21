package analytics

import (
	"net"
	"regexp"
	"strings"
)

const (
	ChannelDirect   = "direct"
	ChannelSearch   = "search"
	ChannelSocial   = "social"
	ChannelAI       = "ai"
	ChannelExternal = "external"
	ChannelInternal = "internal"
)

// PageInfo is the server-derived identity of a tracked public page.
type PageInfo struct {
	Path      string
	PageType  string
	Language  string
	ArticleID string
}

// ClassifyPath maps a site path to a tracked page. Unknown paths, query
// strings and hashes are rejected so scanners cannot pollute statistics.
func ClassifyPath(raw string) (PageInfo, bool) {
	if len(raw) == 0 || len(raw) > 256 || raw[0] != '/' || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return PageInfo{}, false
	}
	path := raw
	if len(path) > 1 && strings.HasSuffix(path, "/") {
		path = strings.TrimSuffix(path, "/")
	}
	switch path {
	case "/":
		return PageInfo{Path: "/", PageType: "home", Language: "en"}, true
	case "/essays":
		return PageInfo{Path: "/essays", PageType: "essays", Language: "en"}, true
	case "/guestbook":
		return PageInfo{Path: "/guestbook", PageType: "guestbook", Language: "en"}, true
	case "/guestbook/zh":
		return PageInfo{Path: "/guestbook/zh", PageType: "guestbook", Language: "zh"}, true
	case "/privacy":
		return PageInfo{Path: "/privacy", PageType: "privacy", Language: "en"}, true
	case "/privacy/zh":
		return PageInfo{Path: "/privacy/zh", PageType: "privacy", Language: "zh"}, true
	}
	if strings.HasPrefix(path, "/essays/") {
		rest := strings.TrimPrefix(path, "/essays/")
		language := "en"
		if strings.HasSuffix(rest, "/zh") {
			language = "zh"
			rest = strings.TrimSuffix(rest, "/zh")
		}
		if strings.Contains(rest, "/") || !validArticleID(rest) {
			return PageInfo{}, false
		}
		return PageInfo{Path: path, PageType: "essay", Language: language}, true
	}
	return PageInfo{}, false
}

var articleIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

func validArticleID(value string) bool { return articleIDRe.MatchString(value) }

// NormalizeReferrerHost lowercases a referrer hostname, strips ports and a
// leading www. Same-site referrers are treated as direct traffic.
func NormalizeReferrerHost(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	host = strings.TrimPrefix(host, "www.")
	if host == "" || len(host) > 253 || strings.Contains(host, "..") {
		return ""
	}
	if host == "billw.top" {
		return ""
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '.' && r != '-' {
			return ""
		}
	}
	return host
}

func hostMatches(host string, domains []string) bool {
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

var searchDomains = []string{
	"google.com", "google.co.jp", "google.com.hk", "google.com.tw", "google.co.uk", "google.de",
	"google.fr", "google.ca", "google.com.au", "google.com.sg", "google.co.in", "google.com.br",
	"bing.com", "baidu.com", "duckduckgo.com", "search.yahoo.com", "yandex.com", "yandex.ru",
	"naver.com", "sogou.com", "so.com", "ecosia.org", "startpage.com", "search.brave.com",
	"qwant.com", "kagi.com", "searx.be", "search.marcia.cc",
}

var socialDomains = []string{
	"x.com", "twitter.com", "t.co", "zhihu.com", "github.com", "reddit.com", "weibo.com",
	"bsky.app", "mastodon.social", "facebook.com", "instagram.com", "linkedin.com", "threads.net",
	"discord.com", "t.me", "telegram.org", "v2ex.com", "news.ycombinator.com", "youtube.com",
	"bilibili.com", "pinterest.com", "douban.com", "juejin.cn", "xiaohongshu.com", "xhslink.com",
}

var aiDomains = []string{
	"chatgpt.com", "chat.openai.com", "openai.com", "perplexity.ai", "claude.ai", "anthropic.com",
	"gemini.google.com", "bard.google.com", "copilot.microsoft.com", "poe.com", "deepseek.com",
	"chat.deepseek.com", "doubao.com", "kimi.moonshot.cn", "yuanbao.tencent.com", "grok.com",
	"meta.ai", "mistral.ai", "character.ai", "chatglm.cn", "tongyi.aliyun.com", "qianwen.com",
}

var googleCountryRe = regexp.MustCompile(`^google\.[a-z]{2,3}(\.[a-z]{2})?$`)

// ChannelForHost classifies an external referrer hostname.
func ChannelForHost(host string) string {
	if host == "" {
		return ChannelDirect
	}
	if hostMatches(host, aiDomains) {
		return ChannelAI
	}
	if hostMatches(host, searchDomains) || googleCountryRe.MatchString(host) {
		return ChannelSearch
	}
	if hostMatches(host, socialDomains) {
		return ChannelSocial
	}
	return ChannelExternal
}

var botUA = regexp.MustCompile(`(?i)(googlebot|bingbot|bingpreview|adidxbot|baiduspider|yandex(bot|images|video)|duckduckbot|applebot|gptbot|oai-searchbot|chatgpt-user|claudebot|claude-web|anthropic-ai|perplexitybot|perplexity-user|ccbot|google-extended|bytespider|amazonbot|facebookexternalhit|facebookcatalog|twitterbot|slackbot|discordbot|telegrambot|whatsapp|linkedinbot|pinterestbot|redditbot|embedly|quora link preview|w3c_validator|uptimerobot|pingdom|statuscake|newrelicpinger|datadog|site24x7|headlesschrome|phantomjs|puppeteer|playwright|lighthouse|pagespeed|curl/|wget/|python-requests|python-urllib|httpx|go-http-client|okhttp|libwww-perl|node-fetch|axios/|scrapy|postmanruntime|semrushbot|ahrefsbot|mj12bot|dotbot|petalbot|yisouspider)`)

// IsBotUA reports whether a User-Agent belongs to a known crawler, AI bot or
// automation client. It is a best-effort filter, not a proof of humanity.
func IsBotUA(ua string) bool {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" || len(trimmed) < 12 {
		return true
	}
	return botUA.MatchString(trimmed)
}
