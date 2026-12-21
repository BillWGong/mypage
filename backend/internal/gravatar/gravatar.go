// Package gravatar provides a privacy-preserving Gravatar proxy with a
// site-designed fallback avatar. Email hashes only ever exist server-side; the
// outbound target is hardcoded to Gravatar's official secure endpoint and
// responses are strictly limited to prevent SSRF and abuse.
package gravatar

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	gravatarBase   = "https://secure.gravatar.com/avatar/"
	maxAvatarBytes = 512 * 1024
	timeout        = 4 * time.Second
	positiveTTL    = 24 * time.Hour
	negativeTTL    = 6 * time.Hour
	sizeParam      = 80
)

var (
	ErrNotFound  = errors.New("no gravatar")
	ErrUpstream  = errors.New("gravatar upstream error")
	ErrBadFormat = errors.New("invalid gravatar response")
)

type cacheEntry struct {
	data        []byte
	contentType string
	source      string
	expires     time.Time
}

type Service struct {
	CacheDir string
	Client   *http.Client
	Now      func() time.Time

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

func New(cacheDir string) *Service {
	if cacheDir != "" {
		_ = os.MkdirAll(cacheDir, 0o750)
	}
	return &Service{
		CacheDir: cacheDir,
		Now:      time.Now,
		cache:    make(map[string]cacheEntry),
		Client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				MaxIdleConns:          4,
				IdleConnTimeout:       30 * time.Second,
				ResponseHeaderTimeout: timeout,
				DisableCompression:    true,
			},
		},
	}
}

// GravatarHash returns the MD5 digest of the normalized email as required by
// the Gravatar specification.
func GravatarHash(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	sum := md5.Sum([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// Resolve returns avatar bytes for an email. When the visitor has no custom
// Gravatar, disabled Gravatar, or the service fails, the caller receives
// ErrNotFound/ErrUpstream and should serve DefaultAvatarSVG.
func (s *Service) Resolve(ctx context.Context, email string) (data []byte, contentType string, err error) {
	hash := GravatarHash(email)
	key := sha256.Sum256([]byte("gravatar|" + hash))
	cacheKey := hex.EncodeToString(key[:16])

	now := s.Now()
	s.mu.RLock()
	if entry, ok := s.cache[cacheKey]; ok && now.Before(entry.expires) {
		s.mu.RUnlock()
		if entry.data == nil {
			return nil, "", ErrNotFound
		}
		return entry.data, entry.contentType, nil
	}
	s.mu.RUnlock()

	if data, ctype, ok := s.readDisk(cacheKey, now); ok {
		s.put(cacheKey, data, ctype, "disk", now)
		if data == nil {
			return nil, "", ErrNotFound
		}
		return data, ctype, nil
	}

	data, ctype, err := s.fetch(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			s.put(cacheKey, nil, "", "", now)
			s.writeDisk(cacheKey, nil, now)
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	s.put(cacheKey, data, ctype, "gravatar", now)
	s.writeDisk(cacheKey, data, now)
	return data, ctype, nil
}

func (s *Service) fetch(ctx context.Context, hash string) ([]byte, string, error) {
	target := fmt.Sprintf("%s%s?s=%d&d=404&r=g", gravatarBase, hash, sizeParam)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", ErrUpstream
	}
	req.Header.Set("User-Agent", "BillWInsights/1.0 (+https://www.billw.top)")
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, "", ErrUpstream
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", ErrUpstream
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarBytes+1))
	if err != nil {
		return nil, "", ErrUpstream
	}
	if len(body) == 0 || len(body) > maxAvatarBytes {
		return nil, "", ErrBadFormat
	}
	ctype := http.DetectContentType(body)
	switch ctype {
	case "image/jpeg", "image/png", "image/webp":
		return body, ctype, nil
	default:
		return nil, "", ErrBadFormat
	}
}

func (s *Service) put(key string, data []byte, ctype, source string, now time.Time) {
	ttl := positiveTTL
	if data == nil {
		ttl = negativeTTL
	}
	s.mu.Lock()
	if len(s.cache) > 600 {
		for k, v := range s.cache {
			if now.After(v.expires) {
				delete(s.cache, k)
			}
		}
	}
	s.cache[key] = cacheEntry{data: data, contentType: ctype, source: source, expires: now.Add(ttl)}
	s.mu.Unlock()
}

func (s *Service) diskPath(key string) string {
	return filepath.Join(s.CacheDir, "g_"+key+".img")
}

func (s *Service) negativePath(key string) string {
	return filepath.Join(s.CacheDir, "n_"+key)
}

func (s *Service) readDisk(key string, now time.Time) ([]byte, string, bool) {
	if s.CacheDir == "" {
		return nil, "", false
	}
	if info, err := os.Stat(s.negativePath(key)); err == nil && now.Sub(info.ModTime()) < negativeTTL {
		return nil, "", true
	}
	data, err := os.ReadFile(s.diskPath(key))
	if err != nil || len(data) == 0 || len(data) > maxAvatarBytes {
		return nil, "", false
	}
	info, err := os.Stat(s.diskPath(key))
	if err != nil || now.Sub(info.ModTime()) >= positiveTTL {
		return nil, "", false
	}
	ctype := http.DetectContentType(data)
	switch ctype {
	case "image/jpeg", "image/png", "image/webp":
		return data, ctype, true
	default:
		return nil, "", false
	}
}

func (s *Service) writeDisk(key string, data []byte, now time.Time) {
	if s.CacheDir == "" {
		return
	}
	if data == nil {
		_ = os.WriteFile(s.negativePath(key), []byte(now.UTC().Format(time.RFC3339)), 0o640)
		return
	}
	tmp := s.diskPath(key) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err == nil {
		_ = os.Rename(tmp, s.diskPath(key))
	}
}

// Prune removes stale cache files older than 7 days.
func (s *Service) Prune() {
	if s.CacheDir == "" {
		return
	}
	entries, err := os.ReadDir(s.CacheDir)
	if err != nil {
		return
	}
	cutoff := s.Now().Add(-7 * 24 * time.Hour)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.CacheDir, entry.Name()))
		}
	}
}

// ---- Fallback avatars -------------------------------------------------------

var safeInitialPattern = regexp.MustCompile(`^[\p{L}\p{N}]$`)

// initialOf picks the first letter or digit of a display name.
func initialOf(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			continue
		}
		r = unicode.ToUpper(r)
		if safeInitialPattern.MatchString(string(r)) && utf8.RuneCountInString(string(r)) == 1 {
			return string(r)
		}
		break
	}
	return ""
}

// DefaultAvatarSVG renders the site's designed fallback avatar: a warm neutral
// circle with a single serif initial (or a minimal person glyph for anonymous
// comments). It intentionally avoids random colours and emoji.
func DefaultAvatarSVG(name string) []byte {
	initial := initialOf(name)
	if initial != "" && utf8.RuneCountInString(initial) == 1 && unicode.Is(unicode.Han, []rune(initial)[0]) {
		return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80" width="80" height="80" role="img" aria-label="%s"><circle cx="40" cy="40" r="40" fill="#e6e0d4"/><text x="40" y="52" text-anchor="middle" font-family="'Songti SC','Noto Serif SC',Georgia,serif" font-size="34" font-weight="500" fill="#3f3a33">%s</text></svg>`, html.EscapeString(initial), html.EscapeString(initial)))
	}
	if initial != "" {
		return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80" width="80" height="80" role="img" aria-label="%s"><circle cx="40" cy="40" r="40" fill="#e6e0d4"/><text x="40" y="53" text-anchor="middle" font-family="Spectral,Georgia,'Times New Roman',serif" font-size="38" font-weight="500" fill="#3f3a33">%s</text></svg>`, html.EscapeString(initial), html.EscapeString(initial)))
	}
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80" width="80" height="80" role="img" aria-label="Anonymous"><circle cx="40" cy="40" r="40" fill="#e6e0d4"/><circle cx="40" cy="32" r="11" fill="none" stroke="#5c554b" stroke-width="3"/><path d="M18 66c3-13 11-19 22-19s19 6 22 19" fill="none" stroke="#5c554b" stroke-width="3" stroke-linecap="round"/></svg>`)
}
