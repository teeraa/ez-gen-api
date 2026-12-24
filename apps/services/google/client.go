// Package google finishes "Sign in with Google" (OAuth 2.0 authorization code with PKCE, OpenID
// Connect): it exchanges the code for an ID token and returns who signed in.
package google

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultTokenURL = "https://oauth2.googleapis.com/token"

// clockSkew is how far Google's clock and ours may differ.
const clockSkew = time.Minute

// ErrRejected means the sign-in could not be proven: a wrong, used or expired code, or an ID token
// that is not for this app and this attempt.
var ErrRejected = errors.New("google: sign-in rejected")

type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	// TokenURL, HTTP and Now are overridable for tests.
	TokenURL string
	HTTP     *http.Client
	Now      func() time.Time
}

type Client struct{ cfg Config }

func New(cfg Config) *Client {
	if cfg.TokenURL == "" {
		cfg.TokenURL = defaultTokenURL
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 15 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Client{cfg: cfg}
}

// Configured reports whether the app credentials are set.
func (c *Client) Configured() bool {
	return c != nil && c.cfg.ClientID != "" && c.cfg.ClientSecret != "" && c.cfg.RedirectURL != ""
}

func (c *Client) ClientID() string    { return c.cfg.ClientID }
func (c *Client) RedirectURL() string { return c.cfg.RedirectURL }

// Identity is the Google account that signed in.
type Identity struct {
	Subject       string // permanent account id
	Email         string
	EmailVerified bool
	// Authoritative: Google itself runs the mailbox (Gmail or a Workspace domain), so this account is
	// certainly the email's owner. Other addresses were only checked once, when the account was made.
	Authoritative bool
	Name          string
}

type idClaims struct {
	Issuer        string          `json:"iss"`
	Audience      string          `json:"aud"`
	Subject       string          `json:"sub"`
	Expires       int64           `json:"exp"`
	Nonce         string          `json:"nonce"`
	Email         string          `json:"email"`
	EmailVerified json.RawMessage `json:"email_verified"`
	HostedDomain  string          `json:"hd"`
	Name          string          `json:"name"`
}

// Exchange trades the code of one sign-in attempt (its PKCE verifier and nonce) for the identity.
// The ID token comes straight from Google over TLS, which stands in for checking its signature
// (OpenID Connect Core 3.1.3.7); never pass it a token that a browser sent.
func (c *Client) Exchange(ctx context.Context, code, verifier, nonce string) (*Identity, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}, "redirect_uri": {c.cfg.RedirectURL}}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, strings.NewReader(form.Encode()))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := c.cfg.HTTP.Do(r)
	if e != nil {
		return nil, fmt.Errorf("google: token request: %w", e)
	}
	defer res.Body.Close()
	body, e := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if e != nil {
		return nil, fmt.Errorf("google: token response: %w", e)
	}
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(body, &out)
	switch {
	case res.StatusCode == http.StatusBadRequest && out.Error == "invalid_grant":
		return nil, fmt.Errorf("%w: invalid_grant", ErrRejected)
	case res.StatusCode != http.StatusOK || out.IDToken == "":
		// invalid_client, redirect_uri_mismatch, ...: our settings, not the user.
		return nil, fmt.Errorf("google: token endpoint answered %d %q", res.StatusCode, out.Error)
	}
	return c.identity(out.IDToken, nonce)
}

func (c *Client) identity(token, nonce string) (*Identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: malformed id token", ErrRejected)
	}
	raw, e := base64.RawURLEncoding.DecodeString(parts[1])
	var cl idClaims
	if e != nil || json.Unmarshal(raw, &cl) != nil {
		return nil, fmt.Errorf("%w: unreadable id token", ErrRejected)
	}
	switch {
	case cl.Issuer != "https://accounts.google.com" && cl.Issuer != "accounts.google.com":
		return nil, fmt.Errorf("%w: issuer", ErrRejected)
	case cl.Audience != c.cfg.ClientID:
		return nil, fmt.Errorf("%w: audience", ErrRejected)
	case !c.cfg.Now().Before(time.Unix(cl.Expires, 0).Add(clockSkew)):
		return nil, fmt.Errorf("%w: expired", ErrRejected)
	case nonce == "" || subtle.ConstantTimeCompare([]byte(cl.Nonce), []byte(nonce)) != 1:
		return nil, fmt.Errorf("%w: nonce", ErrRejected)
	case cl.Subject == "":
		return nil, fmt.Errorf("%w: no subject", ErrRejected)
	}
	email := strings.ToLower(strings.TrimSpace(cl.Email))
	verified := string(cl.EmailVerified) == "true" || string(cl.EmailVerified) == `"true"`
	return &Identity{Subject: cl.Subject, Email: email, EmailVerified: verified && email != "", Authoritative: verified && (cl.HostedDomain != "" || strings.HasSuffix(email, "@gmail.com")), Name: strings.TrimSpace(cl.Name)}, nil
}
