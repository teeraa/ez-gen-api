package handler

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/gofiber/fiber/v2"
)

type callbackWaker chan string

func (w callbackWaker) Wake(_ context.Context, id string, _ bool) (int64, error) {
	select {
	case w <- id:
	default:
	}
	return 1, nil
}

func TestVideoCallbackHandler(t *testing.T) {
	const token = "fixture-token-0123456789-abcdefghij"
	woken := make(callbackWaker, 1)
	app := fiber.New()
	NewVideoCallbackHandler(facade.NewVideoCallbackFacade(woken), token).Register(app, modelark.CallbackPath)
	passed := 0
	app.Use(func(c *fiber.Ctx) error { passed++; return c.SendStatus(fiber.StatusTeapot) }) // stands for the logger
	for _, tc := range []struct {
		name, method, token, body string
		want                      int
	}{
		{"wrong token", "POST", token + "x", `{"id":"cgt-1","status":"succeeded"}`, 404},
		{"wrong method", "GET", token, "", 404},
		{"not json", "POST", token, "hello", 400},
		{"no task id", "POST", token, `{"status":"succeeded"}`, 400},
		{"too large", "POST", token, `{"id":"` + strings.Repeat("a", videoCallbackMaxBytes) + `"}`, 413},
	} {
		res, e := app.Test(httptest.NewRequest(tc.method, modelark.CallbackPath+tc.token, strings.NewReader(tc.body)))
		if e != nil || res.StatusCode != tc.want {
			t.Fatalf("%s: %v %v", tc.name, res, e)
		}
		b, _ := io.ReadAll(res.Body)
		if strings.Contains(string(b), token) {
			t.Fatalf("%s: the reply shows the token", tc.name)
		}
	}
	select {
	case id := <-woken:
		t.Fatalf("refused callback woke %s", id)
	case <-time.After(50 * time.Millisecond):
	}
	res, e := app.Test(httptest.NewRequest("POST", modelark.CallbackPath+token, strings.NewReader(`{"id":"cgt-1","status":"succeeded","content":{"video_url":"https://x.test/v.mp4"}}`)))
	if e != nil || res.StatusCode != 200 {
		t.Fatalf("callback: %v %v", res, e)
	}
	select {
	case id := <-woken:
		if id != "cgt-1" {
			t.Fatalf("woke %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job not woken")
	}
	if passed != 0 {
		t.Fatalf("%d callback requests reached the logger", passed)
	}
}
