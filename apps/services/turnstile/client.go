// Package turnstile checks Cloudflare Turnstile tokens: proof that a person's browser, not a script,
// filled in a form.
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// maxToken is the longest token Cloudflare issues.
const maxToken = 2048

// ErrFailed means the token is missing, wrong, used before, older than 5 minutes or for another form.
var ErrFailed = errors.New("turnstile: check failed")

type Config struct {
	SiteKey   string // public, shown to browsers
	SecretKey string
	// VerifyURL and HTTP are overridable for tests.
	VerifyURL string
	HTTP      *http.Client
}

type Client struct{ cfg Config }

func New(cfg Config) *Client {
	if cfg.VerifyURL == "" {
		cfg.VerifyURL = defaultVerifyURL
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 8 * time.Second}
	}
	return &Client{cfg: cfg}
}

// Configured reports whether both keys are set.
func (c *Client) Configured() bool {
	return c != nil && c.cfg.SiteKey != "" && c.cfg.SecretKey != ""
}

func (c *Client) SiteKey() string { return c.cfg.SiteKey }

// Verify checks a token made for `action`. It returns ErrFailed when the visitor did not pass, and
// another error when Cloudflare could not tell (unreachable, or our secret is wrong).
func (c *Client) Verify(ctx context.Context, token, ip, action string) error {
	if token == "" || len(token) > maxToken {
		return fmt.Errorf("%w: no token", ErrFailed)
	}
	form := url.Values{"secret": {c.cfg.SecretKey}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.VerifyURL, strings.NewReader(form.Encode()))
	if e != nil {
		return e
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := c.cfg.HTTP.Do(r)
	if e != nil {
		return fmt.Errorf("turnstile: %w", e)
	}
	defer res.Body.Close()
	var out struct {
		Success bool     `json:"success"`
		Codes   []string `json:"error-codes"`
		Action  string   `json:"action"`
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); e != nil {
		return fmt.Errorf("turnstile: answer %d: %w", res.StatusCode, e)
	}
	if !out.Success {
		for _, code := range out.Codes {
			// Not the visitor's doing.
			if code == "internal-error" || strings.HasSuffix(code, "-input-secret") {
				return fmt.Errorf("turnstile: %s", code)
			}
		}
		return fmt.Errorf("%w: %s", ErrFailed, strings.Join(out.Codes, ","))
	}
	// Cloudflare's test keys answer without an action.
	if out.Action != "" && out.Action != action {
		return fmt.Errorf("%w: made for %q", ErrFailed, out.Action)
	}
	return nil
}
