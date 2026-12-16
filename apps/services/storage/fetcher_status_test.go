package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchStatusErrorNamesProviderCode(t *testing.T) {
	for _, tc := range []struct {
		status    int
		body      string
		code      string
		permanent bool
	}{
		{400, `<?xml version="1.0"?><Error><Code>InvalidArgument</Code><Message>X-Tos-Signature=secret</Message></Error>`, "InvalidArgument", true},
		{403, `{"Code":"AccessDenied","Message":"expired"}`, "AccessDenied", true},
		{429, ``, "", false},
		{503, `oops`, "", false},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		f := NewHTTPFetcher(srv.Client(), []string{"127.0.0.1"}, 1<<20)
		_, _, err := f.Fetch(context.Background(), srv.URL+"/v.mp4?X-Tos-Signature=secret")
		srv.Close()
		var se *FetchStatusError
		if !errors.As(err, &se) || se.Status != tc.status || se.Code != tc.code || se.Permanent() != tc.permanent {
			t.Fatalf("status %d: got %#v (%v)", tc.status, se, err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("error leaks the signed link: %v", err)
		}
	}
}
