package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/turnstile"
	"github.com/gofiber/fiber/v2"
)

type humanFake struct {
	off    bool
	outage bool
}

func (h *humanFake) Configured() bool { return !h.off }
func (h *humanFake) Verify(_ context.Context, token, _, action string) error {
	if h.outage {
		return errors.New("cloudflare is down")
	}
	if token != "good-"+action {
		return turnstile.ErrFailed
	}
	return nil
}

func humanApp(v humanVerifier) *fiber.App {
	app := fiber.New()
	wrong := func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusUnauthorized) }
	_, perEmail := authLimiters()
	app.Post("/auth/login", humanCheck(v, "login", true), perEmail, wrong)
	app.Post("/auth/register", humanCheck(v, "signup", false), func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusCreated) })
	return app
}

func humanPost(t *testing.T, app *fiber.App, path, token string) int {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(`{"email":"a@x.test","turnstileToken":"`+token+`"}`))
	r.Header.Set("Content-Type", "application/json")
	res, e := app.Test(r)
	if e != nil {
		t.Fatal(e)
	}
	return res.StatusCode
}

func TestHumanCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		v           *humanFake
		path, token string
		want        int
	}{
		"login passes":                   {&humanFake{}, "/auth/login", "good-login", 401},
		"login without a token":          {&humanFake{}, "/auth/login", "", 403},
		"token of the other form":        {&humanFake{}, "/auth/register", "good-login", 403},
		"sign-up passes":                 {&humanFake{}, "/auth/register", "good-signup", 201},
		"off lets everyone through":      {&humanFake{off: true}, "/auth/register", "", 201},
		"outage keeps sign-in open":      {&humanFake{outage: true}, "/auth/login", "x", 401},
		"outage holds back new accounts": {&humanFake{outage: true}, "/auth/register", "x", 503},
	} {
		if got := humanPost(t, humanApp(tc.v), tc.path, tc.token); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

// A script that fails the check must not use up the owner's password attempts.
func TestHumanCheckFailuresDoNotLockTheOwnerOut(t *testing.T) {
	app := humanApp(&humanFake{})
	for range 30 {
		if got := humanPost(t, app, "/auth/login", "bot"); got != 403 {
			t.Fatalf("bot got %d", got)
		}
	}
	if got := humanPost(t, app, "/auth/login", "good-login"); got != 401 {
		t.Fatalf("owner got %d, want 401 (not locked)", got)
	}
}
