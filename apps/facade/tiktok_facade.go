package facade

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/tiktok"
	"github.com/google/uuid"
)

var (
	ErrTikTokUnavailable  = errors.New("tiktok is not configured")
	ErrTikTokNotConnected = errors.New("tiktok account not connected")
	ErrTikTokState        = errors.New("tiktok authorization state is invalid or expired")
	ErrTikTokReconnect    = errors.New("tiktok authorization expired; connect again")
	ErrTikTokScope        = errors.New("tiktok account did not grant video.upload")
	ErrTikTokClipNotReady = errors.New("promo clip has no finished video")
	ErrTikTokBusy         = errors.New("this clip is already being sent to tiktok")
	ErrTikTokFailed       = errors.New("tiktok request failed")
	ErrTikTokPublishScope = errors.New("tiktok account did not grant video.publish")
	ErrTikTokPostCap      = errors.New("tiktok says this creator cannot post more right now")
	ErrTikTokPrivacy      = errors.New("privacy level is not one the creator can use")
	ErrTikTokBrandPrivate = errors.New("branded content cannot be private")
	ErrTikTokTooLong      = errors.New("clip is longer than the creator may post")
	ErrTikTokTitle        = errors.New("title is longer than tiktok allows")
)

// TikTokAPI is the part of services/tiktok the facade uses.
type TikTokAPI interface {
	Configured() bool
	AuthorizeURL(state string, scopes []string) string
	ExchangeCode(ctx context.Context, code string) (*tiktok.Token, error)
	Refresh(ctx context.Context, refreshToken string) (*tiktok.Token, error)
	Revoke(ctx context.Context, accessToken string) error
	UserInfo(ctx context.Context, accessToken string) (*tiktok.User, error)
	InitInboxVideo(ctx context.Context, accessToken string, size int64) (*tiktok.InboxUpload, error)
	UploadVideo(ctx context.Context, uploadURL, contentType string, data []byte) error
	PostStatus(ctx context.Context, accessToken, publishID string) (*tiktok.PostStatus, error)
	CreatorInfo(ctx context.Context, accessToken string) (*tiktok.CreatorInfo, error)
	InitDirectVideo(ctx context.Context, accessToken string, post tiktok.DirectPost, size int64) (*tiktok.InboxUpload, error)
}

type tiktokContents interface {
	FindContent(ctx context.Context, id, userID uuid.UUID) (*models.MarketplaceContent, error)
}

const (
	tiktokStateTTL       = 10 * time.Minute
	tiktokRefreshMargin  = 5 * time.Minute
	tiktokSendTimeout    = 8 * time.Minute
	tiktokUploadStale    = 20 * time.Minute
	tiktokStatusMinAge   = 3 * time.Second
	tiktokMaxVideoBytes  = 500 << 20
	tiktokPostsPerList   = 5
	tiktokStatusSending  = "uploading"
	tiktokFailReasonSize = 300
)

// TikTokFacade connects a user's TikTok account and sends promo clips to its inbox as drafts.
type TikTokFacade struct {
	api      TikTokAPI
	repo     repositories.TikTokRepository
	contents tiktokContents
	jobs     MarketplaceJobs
	aead     cipher.AEAD
	stateKey []byte
	now      func() time.Time
	// fetch downloads the finished clip; go runs the background send. Both are swapped in tests.
	fetch func(ctx context.Context, url string) ([]byte, string, error)
	goRun func(func())
}

// NewTikTokFacade derives the token-encryption and state-signing keys from secret (JWT_SECRET).
func NewTikTokFacade(api TikTokAPI, repo repositories.TikTokRepository, contents tiktokContents, jobs MarketplaceJobs, secret string) *TikTokFacade {
	tokenKey := sha256.Sum256([]byte("tiktok-token-v1|" + secret))
	stateKey := sha256.Sum256([]byte("tiktok-state-v1|" + secret))
	block, err := aes.NewCipher(tokenKey[:])
	if err != nil {
		panic(err) // a 32-byte key always works
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &TikTokFacade{api: api, repo: repo, contents: contents, jobs: jobs, aead: aead, stateKey: stateKey[:],
		now: time.Now, fetch: tiktokFetch, goRun: func(fn func()) { go fn() }}
}

func (f *TikTokFacade) configured() bool { return f != nil && f.api != nil && f.api.Configured() }

// ── tokens at rest ────────────────────────────────────────────────────────────

func (f *TikTokFacade) seal(plain string) (string, error) {
	nonce := make([]byte, f.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "v1:" + base64.StdEncoding.EncodeToString(f.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (f *TikTokFacade) open(sealed string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	if err != nil || len(raw) < f.aead.NonceSize() {
		return "", errors.New("token ciphertext is malformed")
	}
	n := f.aead.NonceSize()
	plain, err := f.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", errors.New("token ciphertext does not decrypt")
	}
	return string(plain), nil
}

// ── OAuth state ───────────────────────────────────────────────────────────────

// state binds the redirect to the user who started it and expires after tiktokStateTTL.
func (f *TikTokFacade) state(userID string) (string, error) {
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := userID + "." + strconv.FormatInt(f.now().Add(tiktokStateTTL).Unix(), 10) + "." + hex.EncodeToString(nonce)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + f.sign(payload), nil
}

func (f *TikTokFacade) sign(payload string) string {
	m := hmac.New(sha256.New, f.stateKey)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (f *TikTokFacade) checkState(state, userID string) error {
	enc, sig, ok := strings.Cut(state, ".")
	if !ok {
		return ErrTikTokState
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || !hmac.Equal([]byte(sig), []byte(f.sign(string(raw)))) {
		return ErrTikTokState
	}
	parts := strings.Split(string(raw), ".")
	if len(parts) != 3 || parts[0] != userID {
		return ErrTikTokState
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || f.now().Unix() > exp {
		return ErrTikTokState
	}
	return nil
}

// ── account ───────────────────────────────────────────────────────────────────

func tiktokScopes(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func tiktokHasScope(scopes, want string) bool {
	for _, s := range tiktokScopes(scopes) {
		if s == want {
			return true
		}
	}
	return false
}

func (f *TikTokFacade) accountDTO(a *models.TikTokAccount) *dto.TikTokAccountDTO {
	d := &dto.TikTokAccountDTO{Configured: f.configured(), Scopes: []string{}}
	if a == nil {
		return d
	}
	d.Connected = true
	d.DisplayName, d.AvatarURL, d.Scopes = a.DisplayName, a.AvatarURL, tiktokScopes(a.Scopes)
	d.CanDraft = tiktokHasScope(a.Scopes, "video.upload")
	d.CanDirect = tiktokHasScope(a.Scopes, "video.publish")
	d.NeedsReconnect = !f.now().Before(a.RefreshExpiresAt)
	return d
}

func tiktokUser(userID string) (uuid.UUID, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return uuid.Nil, ErrUnauthorized
	}
	return uid, nil
}

func (f *TikTokFacade) Account(ctx context.Context, userID string) (*dto.TikTokAccountDTO, error) {
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	a, err := f.repo.FindAccount(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("find tiktok account: %w", err)
	}
	return f.accountDTO(a), nil
}

// ConnectURL is the TikTok authorization page for this user.
func (f *TikTokFacade) ConnectURL(ctx context.Context, userID string) (*dto.TikTokConnectDTO, error) {
	if !f.configured() {
		return nil, ErrTikTokUnavailable
	}
	if _, err := tiktokUser(userID); err != nil {
		return nil, err
	}
	state, err := f.state(userID)
	if err != nil {
		return nil, err
	}
	return &dto.TikTokConnectDTO{URL: f.api.AuthorizeURL(state, tiktok.DefaultScopes)}, nil
}

func (f *TikTokFacade) sealToken(t *tiktok.Token, a *models.TikTokAccount) error {
	access, err := f.seal(t.AccessToken)
	if err != nil {
		return err
	}
	refresh, err := f.seal(t.RefreshToken)
	if err != nil {
		return err
	}
	now := f.now()
	a.AccessTokenEnc, a.RefreshTokenEnc = access, refresh
	a.AccessExpiresAt = now.Add(time.Duration(t.ExpiresIn) * time.Second)
	a.RefreshExpiresAt = now.Add(time.Duration(t.RefreshExpiresIn) * time.Second)
	if t.Scope != "" {
		a.Scopes = t.Scope
	}
	a.UpdatedAt = now
	return nil
}

// Callback finishes the connection with the code and state TikTok sent to the redirect page.
func (f *TikTokFacade) Callback(ctx context.Context, userID, code, state string) (*dto.TikTokAccountDTO, error) {
	if !f.configured() {
		return nil, ErrTikTokUnavailable
	}
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	if err := f.checkState(state, userID); err != nil {
		return nil, err
	}
	tok, err := f.api.ExchangeCode(ctx, code)
	if err != nil {
		slog.WarnContext(ctx, "tiktok code exchange failed", "error", err)
		return nil, fmt.Errorf("%w: %v", ErrTikTokFailed, err)
	}
	a := &models.TikTokAccount{UserID: uid, OpenID: tok.OpenID, CreatedAt: f.now()}
	if err := f.sealToken(tok, a); err != nil {
		return nil, err
	}
	// The profile is only for display; a failure here does not undo the connection.
	if u, err := f.api.UserInfo(ctx, tok.AccessToken); err == nil {
		a.DisplayName, a.AvatarURL = u.DisplayName, u.AvatarURL
		if u.OpenID != "" {
			a.OpenID = u.OpenID
		}
	} else {
		slog.WarnContext(ctx, "tiktok user info failed", "error", err)
	}
	if err := f.repo.SaveAccount(ctx, a); err != nil {
		return nil, fmt.Errorf("save tiktok account: %w", err)
	}
	return f.accountDTO(a), nil
}

// Disconnect revokes the app's access (best effort) and deletes the stored tokens.
func (f *TikTokFacade) Disconnect(ctx context.Context, userID string) error {
	uid, err := tiktokUser(userID)
	if err != nil {
		return err
	}
	a, err := f.repo.FindAccount(ctx, uid)
	if err != nil {
		return fmt.Errorf("find tiktok account: %w", err)
	}
	if a == nil {
		return nil
	}
	if f.configured() {
		if access, err := f.open(a.AccessTokenEnc); err == nil {
			if err := f.api.Revoke(ctx, access); err != nil {
				slog.WarnContext(ctx, "tiktok revoke failed", "error", err)
			}
		}
	}
	return f.repo.DeleteAccount(ctx, uid)
}

// accessToken returns a usable access token, refreshing it when it is close to expiry or force is set.
func (f *TikTokFacade) accessToken(ctx context.Context, a *models.TikTokAccount, force bool) (string, error) {
	now := f.now()
	if !force && now.Add(tiktokRefreshMargin).Before(a.AccessExpiresAt) {
		if t, err := f.open(a.AccessTokenEnc); err == nil {
			return t, nil
		}
	}
	if !now.Before(a.RefreshExpiresAt) {
		return "", ErrTikTokReconnect
	}
	refresh, err := f.open(a.RefreshTokenEnc)
	if err != nil {
		return "", ErrTikTokReconnect
	}
	tok, err := f.api.Refresh(ctx, refresh)
	if err != nil {
		var apiErr *tiktok.APIError
		if errors.As(err, &apiErr) && apiErr.Code == "invalid_grant" {
			return "", ErrTikTokReconnect
		}
		return "", fmt.Errorf("%w: refresh: %v", ErrTikTokFailed, err)
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = refresh
		tok.RefreshExpiresIn = int64(time.Until(a.RefreshExpiresAt) / time.Second)
	}
	if err := f.sealToken(tok, a); err != nil {
		return "", err
	}
	if err := f.repo.SaveAccount(ctx, a); err != nil {
		return "", fmt.Errorf("save refreshed tiktok token: %w", err)
	}
	return tok.AccessToken, nil
}

// ── sending clips ─────────────────────────────────────────────────────────────

func tiktokState(status string) string {
	switch status {
	case tiktok.StatusSendToInbox:
		return "inbox"
	case tiktok.StatusPublishComplete:
		return "posted"
	case tiktok.StatusFailed:
		return "failed"
	}
	return "sending"
}

func tiktokPostDTO(p models.TikTokPost) dto.TikTokPostDTO {
	return dto.TikTokPostDTO{ID: p.ID.String(), ContentID: p.ContentID.String(), Mode: p.Mode, Status: p.Status,
		State: tiktokState(p.Status), FailReason: p.FailReason, CreatedAt: libraryTime(p.CreatedAt), UpdatedAt: libraryTime(p.UpdatedAt)}
}

func tiktokReason(err error) string {
	msg := err.Error()
	var apiErr *tiktok.APIError
	if errors.As(err, &apiErr) {
		msg = apiErr.Code
		if apiErr.Message != "" {
			msg += ": " + apiErr.Message
		}
	}
	if len(msg) > tiktokFailReasonSize {
		msg = msg[:tiktokFailReasonSize]
	}
	return msg
}

// connected returns the user's account ready for posting, or the reason it is not.
func (f *TikTokFacade) connected(ctx context.Context, uid uuid.UUID) (*models.TikTokAccount, error) {
	if !f.configured() {
		return nil, ErrTikTokUnavailable
	}
	a, err := f.repo.FindAccount(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("find tiktok account: %w", err)
	}
	if a == nil {
		return nil, ErrTikTokNotConnected
	}
	return a, nil
}

// tiktokClip is a promo clip checked and ready to send.
type tiktokClip struct {
	uid, cid uuid.UUID
	account  *models.TikTokAccount
	mediaURL string
	seconds  int
}

// prepare checks everything a send needs: a connected account with the scope, a finished clip
// owned by the user, nothing already on its way, and a usable token.
func (f *TikTokFacade) prepare(ctx context.Context, userID, contentID, scope string) (*tiktokClip, error) {
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	cid, err := uuid.Parse(contentID)
	if err != nil {
		return nil, ErrNotFound
	}
	a, err := f.connected(ctx, uid)
	if err != nil {
		return nil, err
	}
	if !tiktokHasScope(a.Scopes, scope) {
		if scope == "video.publish" {
			return nil, ErrTikTokPublishScope
		}
		return nil, ErrTikTokScope
	}
	c, err := f.contents.FindContent(ctx, cid, uid)
	if err != nil {
		return nil, fmt.Errorf("find content: %w", err)
	}
	if c == nil {
		return nil, ErrNotFound
	}
	if c.RefType != "video_job" || c.RefID == nil || f.jobs == nil {
		return nil, ErrTikTokClipNotReady
	}
	if recent, err := f.repo.ListPosts(ctx, cid, uid, 1); err == nil && len(recent) == 1 {
		p := recent[0]
		if tiktokState(p.Status) == "sending" && f.now().Sub(p.UpdatedAt) < tiktokUploadStale {
			return nil, ErrTikTokBusy
		}
	}
	job, err := f.jobs.GetJob(ctx, c.RefID.String(), userID)
	if err != nil || job.Status != string(models.JobStatusSucceeded) || job.Result == nil || job.Result.MediaURL == "" {
		return nil, ErrTikTokClipNotReady
	}
	if _, err := f.accessToken(ctx, a, false); err != nil {
		return nil, err
	}
	seconds := job.Duration
	if job.OutputDurationMs != nil && *job.OutputDurationMs > 0 {
		seconds = (*job.OutputDurationMs + 999) / 1000
	}
	return &tiktokClip{uid: uid, cid: cid, account: a, mediaURL: job.Result.MediaURL, seconds: seconds}, nil
}

func (f *TikTokFacade) start(ctx context.Context, clip *tiktokClip, mode string, postInfo []byte, init tiktokInit) (*dto.TikTokPostDTO, error) {
	now := f.now()
	post := &models.TikTokPost{UserID: clip.uid, ContentID: clip.cid, OpenID: clip.account.OpenID, Mode: mode, Status: tiktokStatusSending, PostInfo: postInfo, CreatedAt: now, UpdatedAt: now}
	if err := f.repo.CreatePost(ctx, post); err != nil {
		return nil, fmt.Errorf("create tiktok post: %w", err)
	}
	f.goRun(func() { f.send(clip.uid, post.ID, clip.mediaURL, init) })
	d := tiktokPostDTO(*post)
	return &d, nil
}

// tiktokInit starts the TikTok side of a send (inbox draft or direct post) for a file of size bytes.
type tiktokInit func(ctx context.Context, token string, size int64) (*tiktok.InboxUpload, error)

// SendDraft sends a finished promo clip to the connected account's TikTok inbox. The upload runs
// in the background; poll Post for its progress. The creator finishes the post in the TikTok app.
func (f *TikTokFacade) SendDraft(ctx context.Context, userID, contentID string) (*dto.TikTokPostDTO, error) {
	clip, err := f.prepare(ctx, userID, contentID, "video.upload")
	if err != nil {
		return nil, err
	}
	return f.start(ctx, clip, "inbox", nil, f.api.InitInboxVideo)
}

func tiktokCreatorError(err error) error {
	var apiErr *tiktok.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "spam_risk_too_many_posts", "spam_risk_user_banned_from_posting", "reached_active_user_cap":
			return ErrTikTokPostCap
		case "scope_not_authorized":
			return ErrTikTokPublishScope
		}
	}
	return fmt.Errorf("%w: creator info: %v", ErrTikTokFailed, err)
}

// Creator returns fresh creator_info for the Post to TikTok screen.
func (f *TikTokFacade) Creator(ctx context.Context, userID string) (*dto.TikTokCreatorDTO, error) {
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	a, err := f.connected(ctx, uid)
	if err != nil {
		return nil, err
	}
	if !tiktokHasScope(a.Scopes, "video.publish") {
		return nil, ErrTikTokPublishScope
	}
	token, err := f.accessToken(ctx, a, false)
	if err != nil {
		return nil, err
	}
	info, err := f.api.CreatorInfo(ctx, token)
	if err != nil {
		return nil, tiktokCreatorError(err)
	}
	options := info.PrivacyLevelOptions
	if options == nil {
		options = []string{}
	}
	return &dto.TikTokCreatorDTO{Nickname: info.Nickname, Username: info.Username, AvatarURL: info.AvatarURL, PrivacyLevelOptions: options,
		CommentDisabled: info.CommentDisabled, DuetDisabled: info.DuetDisabled, StitchDisabled: info.StitchDisabled, MaxVideoSeconds: info.MaxVideoSeconds}, nil
}

// TikTokDirectInput is what the creator set on the Post to TikTok screen.
type TikTokDirectInput struct {
	Title, PrivacyLevel                  string
	AllowComment, AllowDuet, AllowStitch bool
	BrandOrganic, BrandContent           bool
}

const tiktokTitleMaxUTF16 = 2200

func tiktokUTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// SendDirect posts a finished promo clip straight to the creator's profile (scope video.publish).
// It re-reads creator_info and refuses anything the creator cannot do. The clip is always labelled
// as AI-generated. Unaudited apps can only post SELF_ONLY from a private account.
func (f *TikTokFacade) SendDirect(ctx context.Context, userID, contentID string, in TikTokDirectInput) (*dto.TikTokPostDTO, error) {
	title := strings.TrimSpace(in.Title)
	if tiktokUTF16Len(title) > tiktokTitleMaxUTF16 {
		return nil, ErrTikTokTitle
	}
	if in.BrandContent && in.PrivacyLevel == "SELF_ONLY" {
		return nil, ErrTikTokBrandPrivate
	}
	clip, err := f.prepare(ctx, userID, contentID, "video.publish")
	if err != nil {
		return nil, err
	}
	token, err := f.accessToken(ctx, clip.account, false)
	if err != nil {
		return nil, err
	}
	info, err := f.api.CreatorInfo(ctx, token)
	if err != nil {
		return nil, tiktokCreatorError(err)
	}
	allowed := false
	for _, o := range info.PrivacyLevelOptions {
		if o == in.PrivacyLevel {
			allowed = true
		}
	}
	if !allowed {
		return nil, ErrTikTokPrivacy
	}
	if info.MaxVideoSeconds > 0 && clip.seconds > info.MaxVideoSeconds {
		return nil, ErrTikTokTooLong
	}
	post := tiktok.DirectPost{
		Title: title, PrivacyLevel: in.PrivacyLevel,
		DisableComment:     !in.AllowComment || info.CommentDisabled,
		DisableDuet:        !in.AllowDuet || info.DuetDisabled,
		DisableStitch:      !in.AllowStitch || info.StitchDisabled,
		BrandContentToggle: in.BrandContent, BrandOrganicToggle: in.BrandOrganic,
		IsAIGC: true,
	}
	raw, err := json.Marshal(post)
	if err != nil {
		return nil, err
	}
	return f.start(ctx, clip, "direct", raw, func(ctx context.Context, token string, size int64) (*tiktok.InboxUpload, error) {
		return f.api.InitDirectVideo(ctx, token, post, size)
	})
}

func (f *TikTokFacade) fail(ctx context.Context, postID uuid.UUID, err error) {
	slog.WarnContext(ctx, "tiktok send failed", "post_id", postID, "error", err)
	if uerr := f.repo.UpdatePost(ctx, postID, map[string]any{"status": tiktok.StatusFailed, "fail_reason": tiktokReason(err), "updated_at": f.now()}); uerr != nil {
		slog.ErrorContext(ctx, "tiktok post update failed", "post_id", postID, "error", uerr)
	}
}

// send downloads the clip and uploads it to TikTok. It runs detached from the request.
func (f *TikTokFacade) send(uid, postID uuid.UUID, mediaURL string, init tiktokInit) {
	ctx, cancel := context.WithTimeout(context.Background(), tiktokSendTimeout)
	defer cancel()
	a, err := f.repo.FindAccount(ctx, uid)
	if err != nil || a == nil {
		f.fail(ctx, postID, ErrTikTokNotConnected)
		return
	}
	data, contentType, err := f.fetch(ctx, mediaURL)
	if err != nil {
		f.fail(ctx, postID, fmt.Errorf("download clip: %w", err))
		return
	}
	token, err := f.accessToken(ctx, a, false)
	if err != nil {
		f.fail(ctx, postID, err)
		return
	}
	up, err := init(ctx, token, int64(len(data)))
	if tiktok.TokenExpired(err) {
		if token, err = f.accessToken(ctx, a, true); err == nil {
			up, err = init(ctx, token, int64(len(data)))
		}
	}
	if err != nil {
		f.fail(ctx, postID, err)
		return
	}
	if err := f.repo.UpdatePost(ctx, postID, map[string]any{"publish_id": up.PublishID, "status": tiktok.StatusProcessingUpload, "updated_at": f.now()}); err != nil {
		slog.ErrorContext(ctx, "tiktok post update failed", "post_id", postID, "error", err)
	}
	if err := f.api.UploadVideo(ctx, up.UploadURL, contentType, data); err != nil {
		f.fail(ctx, postID, err)
		return
	}
	if st, err := f.api.PostStatus(ctx, token, up.PublishID); err == nil && st.Status != "" {
		_ = f.repo.UpdatePost(ctx, postID, map[string]any{"status": st.Status, "fail_reason": st.FailReason, "updated_at": f.now()})
	}
}

// Post returns one sent clip, asking TikTok for a fresh status while it is still on its way.
func (f *TikTokFacade) Post(ctx context.Context, userID, postID string) (*dto.TikTokPostDTO, error) {
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	pid, err := uuid.Parse(postID)
	if err != nil {
		return nil, ErrNotFound
	}
	p, err := f.repo.FindPost(ctx, pid, uid)
	if err != nil {
		return nil, fmt.Errorf("find tiktok post: %w", err)
	}
	if p == nil {
		return nil, ErrNotFound
	}
	f.refresh(ctx, uid, p)
	d := tiktokPostDTO(*p)
	return &d, nil
}

// refresh updates a still-sending post from TikTok, or fails it when it has been stuck too long.
func (f *TikTokFacade) refresh(ctx context.Context, uid uuid.UUID, p *models.TikTokPost) {
	if tiktokState(p.Status) != "sending" || f.now().Sub(p.UpdatedAt) < tiktokStatusMinAge {
		return
	}
	if p.PublishID == "" {
		if f.now().Sub(p.UpdatedAt) > tiktokUploadStale {
			p.Status, p.FailReason = tiktok.StatusFailed, "upload timed out"
			_ = f.repo.UpdatePost(ctx, p.ID, map[string]any{"status": p.Status, "fail_reason": p.FailReason, "updated_at": f.now()})
		}
		return
	}
	if !f.configured() {
		return
	}
	a, err := f.repo.FindAccount(ctx, uid)
	if err != nil || a == nil {
		return
	}
	token, err := f.accessToken(ctx, a, false)
	if err != nil {
		return
	}
	st, err := f.api.PostStatus(ctx, token, p.PublishID)
	if err != nil || st.Status == "" {
		return
	}
	p.Status, p.FailReason, p.UpdatedAt = st.Status, st.FailReason, f.now()
	_ = f.repo.UpdatePost(ctx, p.ID, map[string]any{"status": p.Status, "fail_reason": p.FailReason, "updated_at": p.UpdatedAt})
}

// Posts lists the latest sends of a promo clip, newest first.
func (f *TikTokFacade) Posts(ctx context.Context, userID, contentID string) ([]dto.TikTokPostDTO, error) {
	uid, err := tiktokUser(userID)
	if err != nil {
		return nil, err
	}
	cid, err := uuid.Parse(contentID)
	if err != nil {
		return nil, ErrNotFound
	}
	c, err := f.contents.FindContent(ctx, cid, uid)
	if err != nil {
		return nil, fmt.Errorf("find content: %w", err)
	}
	if c == nil {
		return nil, ErrNotFound
	}
	rows, err := f.repo.ListPosts(ctx, cid, uid, tiktokPostsPerList)
	if err != nil {
		return nil, fmt.Errorf("list tiktok posts: %w", err)
	}
	out := make([]dto.TikTokPostDTO, 0, len(rows))
	for i := range rows {
		if i == 0 {
			f.refresh(ctx, uid, &rows[i])
		}
		out = append(out, tiktokPostDTO(rows[i]))
	}
	return out, nil
}

var tiktokHTTP = &http.Client{Timeout: 4 * time.Minute}

// tiktokFetch downloads the clip from storage (a signed URL).
func tiktokFetch(ctx context.Context, url string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := tiktokHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("storage answered http %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, tiktokMaxVideoBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > tiktokMaxVideoBytes {
		return nil, "", ErrFileTooLarge
	}
	if len(data) == 0 {
		return nil, "", errors.New("clip file is empty")
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	switch ct {
	case "video/mp4", "video/quicktime", "video/webm":
	default:
		ct = "video/mp4"
	}
	return data, ct, nil
}
