package middlewares

import (
	"context"
	"errors"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"net/http/httptest"
	"testing"
	"time"
)

func TestJWTAuthRequiresExactMethodExpiryAndUUID(t *testing.T) {
	secret := "test-fixture-secret-at-least-32-bytes"
	for _, tc := range []struct {
		name   string
		method jwt.SigningMethod
		sub    string
		expiry *time.Time
		want   int
	}{{"valid", jwt.SigningMethodHS256, uuid.NewString(), ptrTime(time.Now().Add(time.Hour)), 200}, {"no expiry", jwt.SigningMethodHS256, uuid.NewString(), nil, 401}, {"expired", jwt.SigningMethodHS256, uuid.NewString(), ptrTime(time.Now().Add(-time.Minute)), 401}, {"bad subject", jwt.SigningMethodHS256, "not-a-uuid", ptrTime(time.Now().Add(time.Hour)), 401}, {"HS384 rejected", jwt.SigningMethodHS384, uuid.NewString(), ptrTime(time.Now().Add(time.Hour)), 401}} {
		t.Run(tc.name, func(t *testing.T) {
			claims := jwt.MapClaims{"sub": tc.sub}
			if tc.expiry != nil {
				claims["exp"] = tc.expiry.Unix()
			}
			token, e := jwt.NewWithClaims(tc.method, claims).SignedString([]byte(secret))
			if e != nil {
				t.Fatal(e)
			}
			app := fiber.New()
			app.Get("/", JWTAuth(secret), func(c *fiber.Ctx) error { return c.SendStatus(200) })
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			res, e := app.Test(r)
			if e != nil || res.StatusCode != tc.want {
				t.Fatalf("status %v err %v", res, e)
			}
			res.Body.Close()
		})
	}
}

func TestJWTAuthRefusesEndedSignIns(t *testing.T) {
	secret, user := "test-fixture-secret-at-least-32-bytes", uuid.NewString()
	current := func(_ context.Context, id string, version int) (bool, error) {
		if version == 9 {
			return false, errors.New("database down")
		}
		return id == user && version == 2, nil
	}
	app := fiber.New()
	app.Get("/", JWTAuth(secret, current), func(c *fiber.Ctx) error { return c.SendStatus(200) })
	for name, tc := range map[string]struct {
		claims jwt.MapClaims
		want   int
	}{
		"current":        {jwt.MapClaims{"sub": user, "sv": 2}, 200},
		"ended":          {jwt.MapClaims{"sub": user, "sv": 1}, 401},
		"no version":     {jwt.MapClaims{"sub": user}, 401},
		"other user":     {jwt.MapClaims{"sub": uuid.NewString(), "sv": 2}, 401},
		"cannot be told": {jwt.MapClaims{"sub": user, "sv": 9}, 503},
	} {
		tc.claims["exp"] = time.Now().Add(time.Hour).Unix()
		token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.claims).SignedString([]byte(secret))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		res, e := app.Test(r)
		if e != nil || res.StatusCode != tc.want {
			t.Errorf("%s: %v %v, want %d", name, res, e, tc.want)
		}
	}
}
func ptrTime(v time.Time) *time.Time { return &v }
