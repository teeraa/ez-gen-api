package google

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

var now = time.Unix(1_800_000_000, 0)

func claims(change map[string]any) map[string]any {
	c := map[string]any{"iss": "https://accounts.google.com", "aud": "client", "sub": "g-1", "exp": now.Add(time.Hour).Unix(), "nonce": "n", "email": "Someone@Gmail.com", "email_verified": true, "name": "Some One"}
	for k, v := range change {
		c[k] = v
	}
	return c
}

// exchange runs Exchange against a fake token endpoint.
func exchange(t *testing.T, status int, answer map[string]any, nonce string) (*Identity, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		for k, want := range map[string]string{"grant_type": "authorization_code", "code": "code", "code_verifier": "verifier", "client_id": "client", "client_secret": "secret", "redirect_uri": "https://app.test/cb"} {
			if r.PostForm.Get(k) != want {
				t.Errorf("%s = %q, want %q", k, r.PostForm.Get(k), want)
			}
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer srv.Close()
	c := New(Config{ClientID: "client", ClientSecret: "secret", RedirectURL: "https://app.test/cb", TokenURL: srv.URL, Now: func() time.Time { return now }})
	return c.Exchange(context.Background(), "code", "verifier", nonce)
}

func idToken(c map[string]any) map[string]any {
	b, _ := json.Marshal(c)
	return map[string]any{"id_token": "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"}
}

func TestExchangeReturnsTheIdentity(t *testing.T) {
	id, e := exchange(t, 200, idToken(claims(nil)), "n")
	if e != nil || id.Subject != "g-1" || id.Email != "someone@gmail.com" || !id.EmailVerified || !id.Authoritative || id.Name != "Some One" {
		t.Fatalf("%+v %v", id, e)
	}
	for name, c := range map[string]struct {
		change        map[string]any
		verified, own bool
	}{
		"workspace":         {map[string]any{"email": "a@corp.test", "hd": "corp.test"}, true, true},
		"other mail host":   {map[string]any{"email": "a@hotmail.test"}, true, false},
		"unverified":        {map[string]any{"email_verified": false}, false, false},
		"verified as text":  {map[string]any{"email_verified": "true"}, true, true},
		"gmail lookalike":   {map[string]any{"email": "a@notgmail.com"}, true, false},
		"no email returned": {map[string]any{"email": ""}, false, false},
	} {
		id, e := exchange(t, 200, idToken(claims(c.change)), "n")
		if e != nil || id.EmailVerified != c.verified || id.Authoritative != c.own {
			t.Errorf("%s: %+v %v", name, id, e)
		}
	}
}

func TestExchangeRejectsTokensNotForThisSignIn(t *testing.T) {
	for name, change := range map[string]map[string]any{
		"other app":    {"aud": "someone-else"},
		"other issuer": {"iss": "https://evil.test"},
		"expired":      {"exp": now.Add(-2 * time.Minute).Unix()},
		"other nonce":  {"nonce": "x"},
		"no subject":   {"sub": ""},
	} {
		if _, e := exchange(t, 200, idToken(claims(change)), "n"); !errors.Is(e, ErrRejected) {
			t.Errorf("%s: %v", name, e)
		}
	}
	if _, e := exchange(t, 200, idToken(claims(map[string]any{"nonce": ""})), ""); !errors.Is(e, ErrRejected) {
		t.Errorf("empty nonce: %v", e)
	}
	if _, e := exchange(t, 200, map[string]any{"id_token": "junk"}, "n"); !errors.Is(e, ErrRejected) {
		t.Errorf("junk: %v", e)
	}
	if _, e := exchange(t, 400, map[string]any{"error": "invalid_grant"}, "n"); !errors.Is(e, ErrRejected) {
		t.Errorf("used code: %v", e)
	}
	// Wrong settings are our failure, not a rejected user.
	if _, e := exchange(t, 401, map[string]any{"error": "invalid_client"}, "n"); e == nil || errors.Is(e, ErrRejected) {
		t.Errorf("bad settings: %v", e)
	}
}
