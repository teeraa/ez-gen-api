package facebook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// exchange runs Exchange against a fake Graph API.
func exchange(t *testing.T, tokenStatus int, token string, meStatus int, me string) (*Identity, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/access_token" {
			_ = r.ParseForm()
			for k, want := range map[string]string{"client_id": "app", "client_secret": "secret", "redirect_uri": "https://app.test/cb", "code": "code"} {
				if r.PostForm.Get(k) != want {
					t.Errorf("%s = %q, want %q", k, r.PostForm.Get(k), want)
				}
			}
			if strings.Contains(r.URL.RawQuery, "secret") {
				t.Error("the app secret is in the address")
			}
			w.WriteHeader(tokenStatus)
			_, _ = io.WriteString(w, token)
			return
		}
		// HMAC-SHA256 of "tok" with the key "secret".
		const proof = "f0c099f5e1c2eaf7ec38d2ecff522ea9fe584937e6f681b12734af2b1fe25e2c"
		if r.URL.Path != "/me" || r.Header.Get("Authorization") != "Bearer tok" || r.URL.Query().Get("appsecret_proof") != proof || !strings.Contains(r.URL.Query().Get("fields"), "email") {
			t.Errorf("profile request %s %s", r.URL, r.Header.Get("Authorization"))
		}
		w.WriteHeader(meStatus)
		_, _ = io.WriteString(w, me)
	}))
	defer srv.Close()
	return New(Config{AppID: "app", AppSecret: "secret", RedirectURL: "https://app.test/cb", GraphURL: srv.URL}).Exchange(context.Background(), "code")
}

const goodToken = `{"access_token":"tok","token_type":"bearer","expires_in":5000000}`

func TestExchangeReturnsTheIdentity(t *testing.T) {
	id, e := exchange(t, 200, goodToken, 200, `{"id":"f-1","name":" Some One ","email":"Someone@Mail.test"}`)
	if e != nil || id.Subject != "f-1" || id.Name != "Some One" || id.Email != "someone@mail.test" {
		t.Fatalf("%+v %v", id, e)
	}
	if id, e = exchange(t, 200, goodToken, 200, `{"id":"f-1","name":"A"}`); e != nil || id.Email != "" {
		t.Fatalf("no email: %+v %v", id, e)
	}
}

func TestExchangeFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		tokenStatus int
		token       string
		meStatus    int
		me          string
		rejected    bool
	}{
		"used code":          {400, `{"error":{"code":100,"error_subcode":36009}}`, 0, "", true},
		"expired code":       {400, `{"error":{"code":100,"error_subcode":36007}}`, 0, "", true},
		"malformed code":     {400, `{"error":{"code":100}}`, 0, "", true},
		"wrong redirect url": {400, `{"error":{"code":100,"error_subcode":36008}}`, 0, "", false},
		"wrong app secret":   {400, `{"error":{"code":1}}`, 0, "", false},
		"no token":           {200, `{}`, 0, "", false},
		"not json":           {502, `<html>`, 0, "", false},
		"profile refused":    {200, goodToken, 400, `{"error":{"code":190}}`, false},
		"profile without id": {200, goodToken, 200, `{"name":"x"}`, false},
	} {
		id, e := exchange(t, tc.tokenStatus, tc.token, max(tc.meStatus, 200), tc.me)
		if e == nil || id != nil || errors.Is(e, ErrRejected) != tc.rejected {
			t.Errorf("%s: %+v %v", name, id, e)
		}
	}
}

func TestConfiguredNeedsEverySetting(t *testing.T) {
	if (*Client)(nil).Configured() || New(Config{AppID: "a", AppSecret: "b"}).Configured() || !New(Config{AppID: "a", AppSecret: "b", RedirectURL: "c"}).Configured() {
		t.Fatal("Configured")
	}
}
