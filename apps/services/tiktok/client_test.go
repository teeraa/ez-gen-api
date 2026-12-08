package tiktok

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestChunkPlan(t *testing.T) {
	cases := []struct {
		size  int64
		chunk int64
		count int
	}{
		{1 << 20, 1 << 20, 1},
		{64 << 20, 64 << 20, 1},
		{65 << 20, 10 << 20, 6}, // last chunk 15 MB
		{200 << 20, 10 << 20, 20},
	}
	for _, c := range cases {
		chunk, count := ChunkPlan(c.size)
		if chunk != c.chunk || count != c.count {
			t.Fatalf("ChunkPlan(%d) = %d,%d want %d,%d", c.size, chunk, count, c.chunk, c.count)
		}
		if last := c.size - chunk*int64(count-1); last > 128<<20 || (count > 1 && last < 5<<20) {
			t.Fatalf("ChunkPlan(%d): last chunk %d out of range", c.size, last)
		}
	}
}

func TestAuthorizeURL(t *testing.T) {
	c := New(Config{ClientKey: "ck", ClientSecret: "s", RedirectURL: "https://app.example/cb"})
	u, err := url.Parse(c.AuthorizeURL("st", DefaultScopes))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "www.tiktok.com" || u.Path != "/v2/auth/authorize/" || q.Get("client_key") != "ck" || q.Get("scope") != "user.info.basic,video.upload,video.publish" ||
		q.Get("redirect_uri") != "https://app.example/cb" || q.Get("state") != "st" || q.Get("response_type") != "code" {
		t.Fatalf("authorize url %s", u)
	}
}

func TestTokenExchangeAndError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/v2/oauth/token/" || r.Form.Get("client_secret") != "s" {
			t.Errorf("bad token request %s %v", r.URL.Path, r.Form)
		}
		if r.Form.Get("code") == "bad" {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"code expired","log_id":"L1"}`)
			return
		}
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != "https://app.example/cb" {
			t.Errorf("bad grant %v", r.Form)
		}
		_, _ = io.WriteString(w, `{"access_token":"act.1","expires_in":86400,"open_id":"o1","refresh_token":"rft.1","refresh_expires_in":31536000,"scope":"user.info.basic,video.upload","token_type":"Bearer"}`)
	}))
	defer srv.Close()
	c := New(Config{ClientKey: "ck", ClientSecret: "s", RedirectURL: "https://app.example/cb", APIBase: srv.URL})
	tok, err := c.ExchangeCode(context.Background(), "good")
	if err != nil || tok.AccessToken != "act.1" || tok.OpenID != "o1" || tok.RefreshExpiresIn != 31536000 {
		t.Fatalf("exchange = %+v, %v", tok, err)
	}
	_, err = c.ExchangeCode(context.Background(), "bad")
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.Code != "invalid_grant" || apiErr.LogID != "L1" {
		t.Fatalf("want invalid_grant, got %v", err)
	}
}

func TestInboxUploadFlow(t *testing.T) {
	var got []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/post/publish/inbox/video/init/":
			if r.Header.Get("Authorization") != "Bearer act.1" {
				w.WriteHeader(401)
				_, _ = io.WriteString(w, `{"error":{"code":"access_token_invalid","message":"expired","log_id":"x"}}`)
				return
			}
			var body struct {
				SourceInfo map[string]any `json:"source_info"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.SourceInfo["source"] != "FILE_UPLOAD" || body.SourceInfo["video_size"].(float64) != 11 || body.SourceInfo["total_chunk_count"].(float64) != 1 {
				t.Errorf("init body %v", body.SourceInfo)
			}
			_, _ = io.WriteString(w, `{"data":{"publish_id":"v_inbox_file~1","upload_url":"`+srv.URL+`/upload?id=1"},"error":{"code":"ok","message":"","log_id":"y"}}`)
		case "/upload":
			b, _ := io.ReadAll(r.Body)
			got = append(got, r.Method+" "+r.Header.Get("Content-Range")+" "+r.Header.Get("Content-Type")+" "+string(b))
			w.WriteHeader(201)
		case "/v2/post/publish/status/fetch/":
			_, _ = io.WriteString(w, `{"data":{"status":"SEND_TO_USER_INBOX"},"error":{"code":"ok"}}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(Config{ClientKey: "ck", ClientSecret: "s", RedirectURL: "r", APIBase: srv.URL})
	ctx := context.Background()
	if _, err := c.InitInboxVideo(ctx, "old", 11); !TokenExpired(err) {
		t.Fatalf("want token expired, got %v", err)
	}
	up, err := c.InitInboxVideo(ctx, "act.1", 11)
	if err != nil || up.PublishID != "v_inbox_file~1" {
		t.Fatalf("init = %+v, %v", up, err)
	}
	if err := c.UploadVideo(ctx, up.UploadURL, "video/mp4", []byte("hello video")); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "PUT bytes 0-10/11 video/mp4 hello video" {
		t.Fatalf("upload requests %q", got)
	}
	st, err := c.PostStatus(ctx, "act.1", up.PublishID)
	if err != nil || st.Status != StatusSendToInbox {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if !strings.Contains((&APIError{Code: "c"}).Error(), "c") {
		t.Fatal("error text")
	}
}
