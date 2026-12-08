package handler

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func authLimitApp(t *testing.T, trusted []string) *fiber.App {
	t.Helper()
	app := fiber.New(fiber.Config{ProxyHeader: "X-Client-IP", EnableTrustedProxyCheck: true, TrustedProxies: trusted, EnableIPValidation: true})
	perIP, perEmail := authLimiters()
	fail := func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusUnauthorized) }
	app.Post("/auth/login", perIP, perEmail, fail)
	app.Post("/auth/register", perIP, fail)
	return app
}

func authPost(t *testing.T, app *fiber.App, path, email, clientIP string) int {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(`{"email":"`+email+`","password":"wrong-password"}`))
	r.Header.Set("Content-Type", "application/json")
	if clientIP != "" {
		r.Header.Set("X-Client-IP", clientIP)
	}
	res, err := app.Test(r)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode
}

// One visitor's failed sign-ins must not lock out other visitors relayed by the same web server.
func TestAuthLimitKeyedByForwardedVisitor(t *testing.T) {
	app := authLimitApp(t, []string{"0.0.0.0/0", "::/0"})
	for i := 0; i < 10; i++ {
		if got := authPost(t, app, "/auth/login", "attacker"+string(rune('a'+i))+"@x.test", "203.0.113.7"); got != 401 {
			t.Fatalf("attempt %d: got %d", i, got)
		}
	}
	if got := authPost(t, app, "/auth/login", "more@x.test", "203.0.113.7"); got != 429 {
		t.Fatalf("attacker 11th attempt: got %d, want 429", got)
	}
	if got := authPost(t, app, "/auth/login", "victim@x.test", "198.51.100.9"); got != 401 {
		t.Fatalf("other visitor login: got %d, want 401 (not rate limited)", got)
	}
	if got := authPost(t, app, "/auth/register", "new@x.test", "198.51.100.10"); got != 401 {
		t.Fatalf("other visitor register: got %d, want 401 (not rate limited)", got)
	}
}

// Failed sign-ins for one email are capped even when they come from many addresses.
func TestAuthLimitPerEmail(t *testing.T) {
	app := authLimitApp(t, []string{"0.0.0.0/0", "::/0"})
	for i := 0; i < 10; i++ {
		ip := "203.0.113." + string(rune('1'+i%9))
		if got := authPost(t, app, "/auth/login", "Victim@X.test", ip); got != 401 {
			t.Fatalf("attempt %d: got %d", i, got)
		}
	}
	if got := authPost(t, app, "/auth/login", " victim@x.test ", "192.0.2.50"); got != 429 {
		t.Fatalf("same email from new ip: got %d, want 429", got)
	}
	if got := authPost(t, app, "/auth/login", "other@x.test", "192.0.2.51"); got != 401 {
		t.Fatalf("other email: got %d, want 401", got)
	}
}

// A caller outside TRUSTED_PROXIES cannot pick its own key by sending X-Client-IP.
func TestAuthLimitIgnoresUntrustedForwardedHeader(t *testing.T) {
	app := authLimitApp(t, []string{"192.0.2.1"})
	for i := 0; i < 10; i++ {
		authPost(t, app, "/auth/register", "a@x.test", "203.0.113."+string(rune('1'+i%9)))
	}
	if got := authPost(t, app, "/auth/register", "b@x.test", "198.51.100.200"); got != 429 {
		t.Fatalf("spoofed header from untrusted caller: got %d, want 429", got)
	}
}
