package gravatar

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeClient(fn roundTripFunc) *http.Client {
	return &http.Client{
		Transport: fn,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func TestGravatarHashSpec(t *testing.T) {
	// Official Gravatar example: "MyEmailAddress@example.com " → 0bc83cb571cd1c50ba6f3e8a78ef1346
	got := GravatarHash(" MyEmailAddress@example.com ")
	if got != "0bc83cb571cd1c50ba6f3e8a78ef1346" {
		t.Fatalf("gravatar hash = %s", got)
	}
}

func TestResolveOnlyTargetsOfficialGravatarAndValidatesResponses(t *testing.T) {
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 300)...)
	requests := 0
	var sawURL string
	svc := New(t.TempDir())
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		requests++
		sawURL = r.URL.String()
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
			Body:       io.NopCloser(strings.NewReader(string(jpeg))),
		}, nil
	})
	data, ctype, err := svc.Resolve(context.Background(), "alice@example.com")
	if err != nil || ctype != "image/jpeg" || len(data) != len(jpeg) {
		t.Fatalf("resolve: %v %s %d", err, ctype, len(data))
	}
	if !strings.HasPrefix(sawURL, "https://secure.gravatar.com/avatar/") || !strings.Contains(sawURL, "d=404") {
		t.Fatalf("unexpected gravatar URL: %s", sawURL)
	}
	// Second call is served from cache (no additional upstream request).
	if _, _, err := svc.Resolve(context.Background(), "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("expected cached resolve, requests=%d", requests)
	}
}

func TestResolveHandlesMissingInvalidOversizedAndUpstreamErrors(t *testing.T) {
	ctx := context.Background()

	svc := New(t.TempDir())
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if _, _, err := svc.Resolve(ctx, "a@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 should be ErrNotFound, got %v", err)
	}

	// HTML disguised as 200 must be rejected.
	svc = New(t.TempDir())
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader("<html><script>alert(1)</script></html>"))}, nil
	})
	if _, _, err := svc.Resolve(ctx, "a@example.com"); !errors.Is(err, ErrBadFormat) {
		t.Fatalf("html response should be rejected, got %v", err)
	}

	// Oversized response is truncated and rejected.
	svc = New(t.TempDir())
	big := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, maxAvatarBytes+100)...)
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(strings.NewReader(string(big)))}, nil
	})
	if _, _, err := svc.Resolve(ctx, "a@example.com"); !errors.Is(err, ErrBadFormat) {
		t.Fatalf("oversized response should be rejected, got %v", err)
	}

	// Redirects are not followed (SSRF protection).
	svc = New(t.TempDir())
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"http://169.254.169.254/latest/meta-data"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if _, _, err := svc.Resolve(ctx, "a@example.com"); !errors.Is(err, ErrUpstream) {
		t.Fatalf("redirect should not be followed, got %v", err)
	}

	// Upstream failure falls back as ErrUpstream.
	svc = New(t.TempDir())
	svc.Client = fakeClient(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial timeout")
	})
	if _, _, err := svc.Resolve(ctx, "a@example.com"); !errors.Is(err, ErrUpstream) {
		t.Fatalf("network error should be ErrUpstream, got %v", err)
	}
}

func TestDefaultAvatarSVGIsSafe(t *testing.T) {
	svg := string(DefaultAvatarSVG(`<script>alert(1)</script>Alice`))
	if strings.Contains(svg, "<script>") {
		t.Fatalf("svg not escaped: %s", svg)
	}
	zh := string(DefaultAvatarSVG("林"))
	if !strings.Contains(zh, "林") || !strings.Contains(zh, "<svg") {
		t.Fatalf("chinese initial missing: %s", zh)
	}
	anon := string(DefaultAvatarSVG(""))
	if !strings.Contains(anon, "Anonymous") {
		t.Fatalf("anonymous glyph unexpected: %s", anon)
	}
}

func TestDiskCachePersistsAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 200)...)
	requests := 0
	client := fakeClient(func(r *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(strings.NewReader(string(jpeg)))}, nil
	})
	svc1 := New(dir)
	svc1.Client = client
	svc1.Now = func() time.Time { return time.Now() }
	if _, _, err := svc1.Resolve(context.Background(), "bob@example.com"); err != nil {
		t.Fatal(err)
	}
	svc2 := New(dir)
	svc2.Client = client
	if _, _, err := svc2.Resolve(context.Background(), "bob@example.com"); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("second instance should read disk cache, requests=%d", requests)
	}
}
