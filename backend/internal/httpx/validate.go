package httpx

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	articleIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)
	visitorIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	uuidPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	hostPattern      = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
)

func ValidArticleID(value string) bool { return articleIDPattern.MatchString(value) }

func ValidVisitorID(value string) bool { return visitorIDPattern.MatchString(value) }

func ValidUUID(value string) bool { return uuidPattern.MatchString(value) }

func ValidHostname(value string) bool {
	if len(value) > 253 || strings.Contains(value, "..") {
		return false
	}
	return hostPattern.MatchString(value)
}

// NormalizeNickname trims whitespace, removes control characters and limits
// the length to 24 runes.
func NormalizeNickname(raw string) (string, bool) {
	cleaned := stripControl(strings.TrimSpace(raw))
	if utf8.RuneCountInString(cleaned) > 24 {
		return "", false
	}
	return cleaned, true
}

// NormalizeBody trims outer whitespace, normalises line endings and rejects
// control characters, empty bodies and bodies over maxRunes.
func NormalizeBody(raw string, maxRunes int) (string, bool) {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	for _, r := range text {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
	}
	if utf8.RuneCountInString(text) > maxRunes {
		return "", false
	}
	return text, true
}

func stripControl(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r == '\n' || r == '\t' {
			b.WriteRune(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
