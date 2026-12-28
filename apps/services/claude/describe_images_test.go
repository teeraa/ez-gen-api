package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDescribeImagesSendsEveryUsablePicture(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 40)))
	var got request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"PRODUCT: a keyboard"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	a := NewStoryAnalyzerWithEndpoint("key", srv.URL, srv.Client())
	out, err := a.DescribeImages(context.Background(), "model", "where are the parts?", [][]byte{buf.Bytes(), []byte("not a picture"), buf.Bytes()}, []string{"image/png", "text/plain", "image/png"})
	if err != nil || out != "PRODUCT: a keyboard" {
		t.Fatalf("describe: %q %v", out, err)
	}
	c := got.Messages[0].Content
	if len(c) != 3 || c[0].Type != "image" || c[1].Type != "image" || c[2].Text != "where are the parts?" {
		t.Fatalf("want two pictures then the instruction, got %d blocks", len(c))
	}
	if _, err := a.DescribeImages(context.Background(), "model", "x", [][]byte{[]byte("no")}, []string{"text/plain"}); err == nil {
		t.Fatal("no usable picture must be an error")
	}
}
