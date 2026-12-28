package gemini

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDescribeImagesSendsEveryUsablePicture(t *testing.T) {
	var got request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"PRODUCT: a keyboard"}]},"finishReason":"STOP"}]}`))
	}))
	defer srv.Close()
	a := NewStoryAnalyzerWithEndpoint("key", srv.URL, srv.Client())
	out, err := a.DescribeImages(context.Background(), "model", "where are the parts?", [][]byte{[]byte("one"), []byte("text"), []byte("two")}, []string{"image/png", "text/plain", "image/jpeg"})
	if err != nil || out != "PRODUCT: a keyboard" {
		t.Fatalf("describe: %q %v", out, err)
	}
	if p := got.Contents[0].Parts; len(p) != 3 || p[0].Text != "where are the parts?" || p[1].InlineData == nil || p[2].InlineData == nil {
		t.Fatalf("want the instruction and two pictures, got %+v", p)
	}
}
