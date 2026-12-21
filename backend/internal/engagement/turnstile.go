package engagement

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/BillWGong/mypage/backend/internal/config"
)

const siteVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// Turnstile verifies Cloudflare Turnstile tokens. Test keys only work when the
// service is not running in production (enforced by config.TurnstileReady).
type Turnstile struct {
	SiteKey string
	Secret  string
	Client  *http.Client
}

func NewTurnstile(siteKey, secret string) *Turnstile {
	return &Turnstile{
		SiteKey: siteKey,
		Secret:  secret,
		Client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (t *Turnstile) Verify(ctx context.Context, token, remoteIP string) bool {
	if t == nil || t.Secret == "" || strings.TrimSpace(token) == "" {
		return false
	}
	switch t.Secret {
	case config.TestSecretPass:
		return true
	case config.TestSecretFail, config.TestSecretSpent:
		return false
	}
	form := url.Values{}
	form.Set("secret", t.Secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, siteVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := t.Client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	if !payload.Success && len(payload.ErrorCodes) > 0 {
		return false
	}
	return payload.Success
}

func (t *Turnstile) String() string {
	if t == nil {
		return "turnstile(disabled)"
	}
	return fmt.Sprintf("turnstile(site=%s)", t.SiteKey)
}
