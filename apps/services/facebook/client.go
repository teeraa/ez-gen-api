// Package facebook finishes "Log in with Facebook" (OAuth 2.0 authorization code): it exchanges the
// code for an access token, asks who signed in, and forgets the token.
package facebook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Meta retires a Graph API version about two years after its release; the web's dialog URL
// (ez-gen-web/src/lib/auth/facebook.ts) uses the same one.
const defaultGraphURL = "https://graph.facebook.com/v24.0"

// ErrRejected means Facebook did not accept the code: wrong, used or expired.
var ErrRejected = errors.New("facebook: sign-in rejected")

type Config struct {
	AppID       string
	AppSecret   string
	RedirectURL string
	// GraphURL and HTTP are overridable for tests.
	GraphURL string
	HTTP     *http.Client
}

type Client struct{ cfg Config }

func New(cfg Config) *Client {
	if cfg.GraphURL == "" {
		cfg.GraphURL = defaultGraphURL
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{cfg: cfg}
}

// Configured reports whether the app credentials are set.
func (c *Client) Configured() bool {
	return c != nil && c.cfg.AppID != "" && c.cfg.AppSecret != "" && c.cfg.RedirectURL != ""
}

func (c *Client) AppID() string       { return c.cfg.AppID }
func (c *Client) RedirectURL() string { return c.cfg.RedirectURL }

// Identity is the Facebook account that signed in.
type Identity struct {
	Subject string // the account's permanent id for this app
	// Email is empty when the account has none or the user did not share it. Facebook does not say
	// whether it was verified, so it proves nothing about who owns the mailbox.
	Email string
	Name  string
}

type graphError struct {
	Code    int `json:"code"`
	Subcode int `json:"error_subcode"`
}

const (
	codeInvalidParameter    = 100
	subcodeRedirectMismatch = 36008
)

// Exchange trades the code of one sign-in attempt for the identity. The code is redeemed with our app
// secret, so the token it gives was issued to this app; never pass in a token that a browser sent.
func (c *Client) Exchange(ctx context.Context, code string) (*Identity, error) {
	form := url.Values{"client_id": {c.cfg.AppID}, "client_secret": {c.cfg.AppSecret}, "redirect_uri": {c.cfg.RedirectURL}, "code": {code}}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.GraphURL+"/oauth/access_token", strings.NewReader(form.Encode()))
	if e != nil {
		return nil, e
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		AccessToken string      `json:"access_token"`
		Error       *graphError `json:"error"`
	}
	status, e := c.do(r, &token)
	switch {
	case e != nil:
		return nil, fmt.Errorf("facebook: token request: %w", e)
	case token.Error != nil && token.Error.Code == codeInvalidParameter && token.Error.Subcode != subcodeRedirectMismatch:
		return nil, fmt.Errorf("%w: code %d/%d", ErrRejected, token.Error.Code, token.Error.Subcode)
	case token.Error != nil:
		// A wrong app secret, redirect URL, ...: our settings, not the user.
		return nil, fmt.Errorf("facebook: token endpoint answered %d, code %d/%d", status, token.Error.Code, token.Error.Subcode)
	case status != http.StatusOK || token.AccessToken == "":
		return nil, fmt.Errorf("facebook: token endpoint answered %d without a token", status)
	}

	proof := hmac.New(sha256.New, []byte(c.cfg.AppSecret))
	proof.Write([]byte(token.AccessToken))
	query := url.Values{"fields": {"id,name,email"}, "appsecret_proof": {hex.EncodeToString(proof.Sum(nil))}}
	r, e = http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.GraphURL+"/me?"+query.Encode(), nil)
	if e != nil {
		return nil, e
	}
	r.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var me struct {
		ID    string      `json:"id"`
		Name  string      `json:"name"`
		Email string      `json:"email"`
		Error *graphError `json:"error"`
	}
	status, e = c.do(r, &me)
	switch {
	case e != nil:
		return nil, fmt.Errorf("facebook: profile request: %w", e)
	case me.Error != nil:
		return nil, fmt.Errorf("facebook: profile endpoint answered %d, code %d/%d", status, me.Error.Code, me.Error.Subcode)
	case status != http.StatusOK || me.ID == "":
		return nil, fmt.Errorf("facebook: profile endpoint answered %d without an id", status)
	}
	return &Identity{Subject: me.ID, Email: strings.ToLower(strings.TrimSpace(me.Email)), Name: strings.TrimSpace(me.Name)}, nil
}

func (c *Client) do(r *http.Request, out any) (int, error) {
	res, e := c.cfg.HTTP.Do(r)
	if e != nil {
		// url.Error repeats the address, which carries the proof.
		var u *url.Error
		if errors.As(e, &u) {
			e = u.Err
		}
		return 0, e
	}
	defer res.Body.Close()
	body, e := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if e != nil {
		return res.StatusCode, e
	}
	if json.Unmarshal(body, out) != nil {
		return res.StatusCode, fmt.Errorf("unreadable answer, status %d", res.StatusCode)
	}
	return res.StatusCode, nil
}
