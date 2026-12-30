package modelark

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/volcengine/ark-runtime-go/arkruntime"
)

const fixtureCallbackToken = "fixture-token-0123456789-abcdefghij"

func TestCallbackURL(t *testing.T) {
	for _, tc := range []struct {
		name, base, token, want string
		fails                   bool
	}{
		{"off", "", "", "", false},
		{"on", "https://films.example/", fixtureCallbackToken, "https://films.example/webhooks/byteplus/" + fixtureCallbackToken, false},
		{"token only", "", fixtureCallbackToken, "", true},
		{"base only", "https://films.example", "", "", true},
		{"short token", "https://films.example", "short", "", true},
		{"token with a slash", "https://films.example", fixtureCallbackToken + "/x", "", true},
		{"plain http", "http://films.example", fixtureCallbackToken, "", true},
		{"query", "https://films.example?a=b", fixtureCallbackToken, "", true},
	} {
		got, e := CallbackURL(tc.base, tc.token)
		if got != tc.want || (e != nil) != tc.fails {
			t.Errorf("%s: %q, %v", tc.name, got, e)
		}
		if e != nil && tc.token != "" && strings.Contains(e.Error(), tc.token) {
			t.Errorf("%s: the error shows the token", tc.name)
		}
	}
}

func TestCallbackURLIsSentOnlyWhenConfigured(t *testing.T) {
	for _, want := range []string{"", "https://films.example/webhooks/byteplus/" + fixtureCallbackToken} {
		var got map[string]any
		transport := draftTransport(func(r *http.Request) (*http.Response, error) {
			if e := json.NewDecoder(r.Body).Decode(&got); e != nil {
				t.Fatal(e)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"task"}`))}, nil
		})
		client := WithCallback(&arkClient{sdk: newSDKClient("fixture-only", arkruntime.WithBaseUrl("https://fixture.invalid/api/v3"), arkruntime.WithHTTPClient(&http.Client{Transport: transport}), arkruntime.WithRetryTimes(0))}, want)
		if _, e := client.CreateTask(context.Background(), CreateTaskRequest{Model: "m", Content: []ContentItem{{Type: ContentTypeText, Text: "a shot"}}}); e != nil {
			t.Fatal(e)
		}
		if sent, ok := got["callback_url"]; ok != (want != "") || ok && sent != want {
			t.Fatalf("callback_url = %v, want %q", got["callback_url"], want)
		}
	}
}

func TestExpiredTaskIsAConfirmedFailure(t *testing.T) {
	transport := draftTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"task","model":"m","status":"expired","created_at":1,"updated_at":2}`))}, nil
	})
	client := &arkClient{sdk: newSDKClient("fixture-only", arkruntime.WithBaseUrl("https://fixture.invalid/api/v3"), arkruntime.WithHTTPClient(&http.Client{Transport: transport}), arkruntime.WithRetryTimes(0))}
	got, e := client.GetTask(context.Background(), "task")
	if e != nil {
		t.Fatal(e)
	}
	if got.Status != ProviderStatusExpired || got.ErrorCode != "PROVIDER_GENERATION_FAILED" || got.ErrorMessage == "" {
		t.Fatalf("expired task: %+v", got)
	}
}
