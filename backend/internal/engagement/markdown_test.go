package engagement

import (
	"strings"
	"testing"
)

func TestRenderMarkdownSanitizesXSS(t *testing.T) {
	payloads := []string{
		`<script>alert(1)</script>`,
		`<img src=x onerror="alert(1)">`,
		`[click](javascript:alert(1))`,
		`<a href="javascript:alert(1)">x</a>`,
		`<div style="background:url(javascript:alert(1))">x</div>`,
		`<iframe src="https://evil.example"></iframe>`,
		`<svg onload=alert(1)>`,
		`[data](data:text/html;base64,PHNjcmlwdD4=)`,
		`<a href="#" onclick="alert(1)">x</a>`,
	}
	for _, payload := range payloads {
		out := RenderMarkdown(payload)
		lower := strings.ToLower(out)
		for _, forbidden := range []string{"<script", "onerror", "javascript:", "<iframe", "<svg", "onload", "onclick", "data:text/html", "style="} {
			if strings.Contains(lower, forbidden) {
				t.Errorf("payload %q produced unsafe output %q (contains %q)", payload, out, forbidden)
			}
		}
	}
}

func TestRenderMarkdownAllowsBasicFormatting(t *testing.T) {
	src := "Hello **world** and *friends*\n\n- one\n- two\n\n`code`\n\n[link](https://example.com/path)"
	out := RenderMarkdown(src)
	for _, want := range []string{"<strong>world</strong>", "<em>friends</em>", "<ul>", "<li>one</li>", "<code>code</code>", `href="https://example.com/path"`, "nofollow", `target="_blank"`} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output: %s", want, out)
		}
	}
	if strings.Contains(out, "<img") {
		t.Errorf("images must not be rendered: %s", out)
	}
}

func TestCountLinks(t *testing.T) {
	if n := CountLinks("see http://a.example and https://b.example"); n != 2 {
		t.Fatalf("expected 2 links, got %d", n)
	}
	if n := CountLinks("no links here"); n != 0 {
		t.Fatalf("expected 0 links, got %d", n)
	}
}
