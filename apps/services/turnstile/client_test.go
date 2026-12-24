package turnstile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func verify(t *testing.T, answer, token string) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("secret") != "secret" || r.PostForm.Get("response") != token || r.PostForm.Get("remoteip") != "203.0.113.7" {
			t.Errorf("sent %v", r.PostForm)
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	return New(Config{SiteKey: "site", SecretKey: "secret", VerifyURL: srv.URL}).Verify(context.Background(), token, "203.0.113.7", "login")
}

func TestVerify(t *testing.T) {
	for name, tc := range map[string]struct {
		answer, token string
		ok, failed    bool
	}{
		"passed":          {`{"success":true,"action":"login"}`, "t", true, false},
		"test key":        {`{"success":true}`, "t", true, false},
		"used or expired": {`{"success":false,"error-codes":["timeout-or-duplicate"]}`, "t", false, true},
		"other form":      {`{"success":true,"action":"signup"}`, "t", false, true},
		"no token":        {`{"success":true}`, "", false, true},
		"oversized token": {`{"success":true}`, strings.Repeat("x", maxToken+1), false, true},
		// These are ours or Cloudflare's, not the visitor's.
		"wrong secret":     {`{"success":false,"error-codes":["invalid-input-secret"]}`, "t", false, false},
		"cloudflare error": {`{"success":false,"error-codes":["internal-error"]}`, "t", false, false},
		"not json":         {`<html>`, "t", false, false},
	} {
		if e := verify(t, tc.answer, tc.token); (e == nil) != tc.ok || errors.Is(e, ErrFailed) != tc.failed {
			t.Errorf("%s: %v", name, e)
		}
	}
}
