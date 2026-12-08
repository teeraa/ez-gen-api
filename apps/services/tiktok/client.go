// Package tiktok calls TikTok for Developers: Login Kit (OAuth v2) and the Content Posting API.
// Only what the marketplace needs: connect an account, send a video to the creator's inbox as
// a draft, and read the post status.
package tiktok

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAuthBase = "https://www.tiktok.com"
	defaultAPIBase  = "https://open.tiktokapis.com"

	// Media transfer rules: a file up to 64 MB goes as one chunk; larger files go in chunks of
	// 5-64 MB, the count is floor(size/chunk) and the last chunk takes the remainder (≤128 MB).
	maxSingleChunk = 64 << 20
	chunkSize      = 10 << 20
)

// Scopes the app asks for: profile to show who is connected, upload for inbox drafts and
// publish for direct posts.
var DefaultScopes = []string{"user.info.basic", "video.upload", "video.publish"}

// Post statuses from /v2/post/publish/status/fetch/.
const (
	StatusProcessingUpload   = "PROCESSING_UPLOAD"
	StatusProcessingDownload = "PROCESSING_DOWNLOAD"
	StatusSendToInbox        = "SEND_TO_USER_INBOX"
	StatusPublishComplete    = "PUBLISH_COMPLETE"
	StatusFailed             = "FAILED"
)

type Config struct {
	ClientKey    string
	ClientSecret string
	RedirectURL  string
	// AuthBase and APIBase are overridable for tests.
	AuthBase string
	APIBase  string
	HTTP     *http.Client
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	if cfg.AuthBase == "" {
		cfg.AuthBase = defaultAuthBase
	}
	if cfg.APIBase == "" {
		cfg.APIBase = defaultAPIBase
	}
	h := cfg.HTTP
	if h == nil {
		h = &http.Client{Timeout: 2 * time.Minute}
	}
	return &Client{cfg: cfg, http: h}
}

// Configured reports whether the app credentials are set.
func (c *Client) Configured() bool {
	return c != nil && c.cfg.ClientKey != "" && c.cfg.ClientSecret != "" && c.cfg.RedirectURL != ""
}

// APIError is a non-ok answer from TikTok. Code is TikTok's error code (e.g. access_token_invalid,
// invalid_grant, spam_risk_too_many_pending_share).
type APIError struct {
	HTTPStatus int
	Code       string
	Message    string
	LogID      string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("tiktok: %s (http %d): %s [log_id %s]", e.Code, e.HTTPStatus, e.Message, e.LogID)
}

// TokenExpired reports whether the error means the access token must be refreshed.
func TokenExpired(err error) bool {
	var e *APIError
	return errors.As(err, &e) && (e.Code == "access_token_invalid" || e.HTTPStatus == http.StatusUnauthorized)
}

// AuthorizeURL is the Login Kit page the user is sent to.
func (c *Client) AuthorizeURL(state string, scopes []string) string {
	q := url.Values{}
	q.Set("client_key", c.cfg.ClientKey)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(scopes, ","))
	q.Set("redirect_uri", c.cfg.RedirectURL)
	q.Set("state", state)
	return c.cfg.AuthBase + "/v2/auth/authorize/?" + q.Encode()
}

type Token struct {
	AccessToken      string `json:"access_token"`
	ExpiresIn        int64  `json:"expires_in"`
	OpenID           string `json:"open_id"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_expires_in"`
	Scope            string `json:"scope"`
}

// ExchangeCode trades the code from the redirect for tokens.
func (c *Client) ExchangeCode(ctx context.Context, code string) (*Token, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", c.cfg.RedirectURL)
	return c.token(ctx, form)
}

// Refresh gets a new access token (and possibly a new refresh token).
func (c *Client) Refresh(ctx context.Context, refreshToken string) (*Token, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	return c.token(ctx, form)
}

func (c *Client) token(ctx context.Context, form url.Values) (*Token, error) {
	form.Set("client_key", c.cfg.ClientKey)
	form.Set("client_secret", c.cfg.ClientSecret)
	var out struct {
		Token
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		LogID            string `json:"log_id"`
	}
	status, err := c.postForm(ctx, "/v2/oauth/token/", form, &out)
	if err != nil {
		return nil, err
	}
	if out.Error != "" || out.AccessToken == "" {
		code := out.Error
		if code == "" {
			code = "no_access_token"
		}
		return nil, &APIError{HTTPStatus: status, Code: code, Message: out.ErrorDescription, LogID: out.LogID}
	}
	return &out.Token, nil
}

// Revoke ends the app's access to the account.
func (c *Client) Revoke(ctx context.Context, accessToken string) error {
	form := url.Values{}
	form.Set("client_key", c.cfg.ClientKey)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("token", accessToken)
	var out struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		LogID            string `json:"log_id"`
	}
	status, err := c.postForm(ctx, "/v2/oauth/revoke/", form, &out)
	if err != nil {
		return err
	}
	if out.Error != "" {
		return &APIError{HTTPStatus: status, Code: out.Error, Message: out.ErrorDescription, LogID: out.LogID}
	}
	return nil
}

type User struct {
	OpenID      string `json:"open_id"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
}

func (c *Client) UserInfo(ctx context.Context, accessToken string) (*User, error) {
	var out struct {
		Data struct {
			User User `json:"user"`
		} `json:"data"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.APIBase+"/v2/user/info/?fields=open_id,display_name,avatar_url", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if err := c.doAPI(req, &out); err != nil {
		return nil, err
	}
	return &out.Data.User, nil
}

// InboxUpload is an initialised draft upload: send the file to UploadURL, then poll PublishID.
type InboxUpload struct {
	PublishID string
	UploadURL string
}

// ChunkPlan returns the chunk size and count TikTok expects for a file of this size.
func ChunkPlan(size int64) (int64, int) {
	if size <= maxSingleChunk {
		return size, 1
	}
	return chunkSize, int(size / chunkSize)
}

// InitInboxVideo starts a FILE_UPLOAD draft to the creator's inbox (scope video.upload).
func (c *Client) InitInboxVideo(ctx context.Context, accessToken string, size int64) (*InboxUpload, error) {
	chunk, count := ChunkPlan(size)
	body := map[string]any{"source_info": map[string]any{
		"source": "FILE_UPLOAD", "video_size": size, "chunk_size": chunk, "total_chunk_count": count,
	}}
	var out struct {
		Data struct {
			PublishID string `json:"publish_id"`
			UploadURL string `json:"upload_url"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, accessToken, "/v2/post/publish/inbox/video/init/", body, &out); err != nil {
		return nil, err
	}
	if out.Data.PublishID == "" || out.Data.UploadURL == "" {
		return nil, &APIError{Code: "no_upload_url", Message: "init returned no publish_id or upload_url"}
	}
	return &InboxUpload{PublishID: out.Data.PublishID, UploadURL: out.Data.UploadURL}, nil
}

// UploadVideo PUTs the file to the upload URL in the chunks ChunkPlan describes.
func (c *Client) UploadVideo(ctx context.Context, uploadURL, contentType string, data []byte) error {
	size := int64(len(data))
	chunk, count := ChunkPlan(size)
	for i := 0; i < count; i++ {
		start := int64(i) * chunk
		end := start + chunk - 1
		if i == count-1 {
			end = size - 1
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(data[start:end+1]))
		if err != nil {
			return err
		}
		req.ContentLength = end - start + 1
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("tiktok upload chunk %d/%d: %w", i+1, count, err)
		}
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode > 299 {
			return &APIError{HTTPStatus: res.StatusCode, Code: "upload_failed", Message: strings.TrimSpace(string(msg))}
		}
	}
	return nil
}

// CreatorInfo is what the Direct Post screen must show and obey (privacy options, interactions,
// longest allowed video), fetched fresh each time the screen opens.
type CreatorInfo struct {
	AvatarURL           string   `json:"creator_avatar_url"`
	Username            string   `json:"creator_username"`
	Nickname            string   `json:"creator_nickname"`
	PrivacyLevelOptions []string `json:"privacy_level_options"`
	CommentDisabled     bool     `json:"comment_disabled"`
	DuetDisabled        bool     `json:"duet_disabled"`
	StitchDisabled      bool     `json:"stitch_disabled"`
	MaxVideoSeconds     int      `json:"max_video_post_duration_sec"`
}

func (c *Client) CreatorInfo(ctx context.Context, accessToken string) (*CreatorInfo, error) {
	var out struct {
		Data CreatorInfo `json:"data"`
	}
	if err := c.postJSON(ctx, accessToken, "/v2/post/publish/creator_info/query/", map[string]any{}, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// DirectPost is the post_info of a Direct Post (scope video.publish).
type DirectPost struct {
	Title              string `json:"title,omitempty"`
	PrivacyLevel       string `json:"privacy_level"`
	DisableComment     bool   `json:"disable_comment"`
	DisableDuet        bool   `json:"disable_duet"`
	DisableStitch      bool   `json:"disable_stitch"`
	BrandContentToggle bool   `json:"brand_content_toggle"`
	BrandOrganicToggle bool   `json:"brand_organic_toggle"`
	IsAIGC             bool   `json:"is_aigc"`
}

// InitDirectVideo starts a FILE_UPLOAD direct post. Send the file to UploadURL afterwards.
func (c *Client) InitDirectVideo(ctx context.Context, accessToken string, post DirectPost, size int64) (*InboxUpload, error) {
	chunk, count := ChunkPlan(size)
	body := map[string]any{"post_info": post, "source_info": map[string]any{
		"source": "FILE_UPLOAD", "video_size": size, "chunk_size": chunk, "total_chunk_count": count,
	}}
	var out struct {
		Data struct {
			PublishID string `json:"publish_id"`
			UploadURL string `json:"upload_url"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, accessToken, "/v2/post/publish/video/init/", body, &out); err != nil {
		return nil, err
	}
	if out.Data.PublishID == "" || out.Data.UploadURL == "" {
		return nil, &APIError{Code: "no_upload_url", Message: "init returned no publish_id or upload_url"}
	}
	return &InboxUpload{PublishID: out.Data.PublishID, UploadURL: out.Data.UploadURL}, nil
}

type PostStatus struct {
	Status     string `json:"status"`
	FailReason string `json:"fail_reason"`
}

func (c *Client) PostStatus(ctx context.Context, accessToken, publishID string) (*PostStatus, error) {
	var out struct {
		Data PostStatus `json:"data"`
	}
	if err := c.postJSON(ctx, accessToken, "/v2/post/publish/status/fetch/", map[string]string{"publish_id": publishID}, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// ── transport ─────────────────────────────────────────────────────────────────

func (c *Client) postForm(ctx context.Context, path string, form url.Values, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.APIBase+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-cache")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("tiktok %s: %w", path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return res.StatusCode, err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return res.StatusCode, &APIError{HTTPStatus: res.StatusCode, Code: "bad_response", Message: "response is not JSON"}
	}
	return res.StatusCode, nil
}

func (c *Client) postJSON(ctx context.Context, accessToken, path string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.APIBase+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	return c.doAPI(req, out)
}

// doAPI runs a Content/Display API call; those answer {"data":..., "error":{"code","message","log_id"}}.
func (c *Client) doAPI(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tiktok %s: %w", req.URL.Path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			LogID   string `json:"log_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return &APIError{HTTPStatus: res.StatusCode, Code: "bad_response", Message: "response is not JSON"}
	}
	if (env.Error.Code != "" && env.Error.Code != "ok") || res.StatusCode >= 400 {
		code := env.Error.Code
		if code == "" || code == "ok" {
			code = http.StatusText(res.StatusCode)
		}
		return &APIError{HTTPStatus: res.StatusCode, Code: code, Message: env.Error.Message, LogID: env.Error.LogID}
	}
	return json.Unmarshal(raw, out)
}
