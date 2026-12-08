package facade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/tiktok"
	"github.com/google/uuid"
)

type fakeTikTokAPI struct {
	refreshed, inits int
	uploaded         []byte
	expireFirstInit  bool
	refreshErr       error
	direct           *tiktok.DirectPost
}

func (a *fakeTikTokAPI) Configured() bool { return true }
func (a *fakeTikTokAPI) AuthorizeURL(state string, scopes []string) string {
	return "https://www.tiktok.com/v2/auth/authorize/?state=" + state
}
func (a *fakeTikTokAPI) ExchangeCode(ctx context.Context, code string) (*tiktok.Token, error) {
	return &tiktok.Token{AccessToken: "act.first", RefreshToken: "rft.first", OpenID: "open-1", ExpiresIn: 86400, RefreshExpiresIn: 86400 * 365, Scope: "user.info.basic,video.upload,video.publish"}, nil
}
func (a *fakeTikTokAPI) Refresh(ctx context.Context, rt string) (*tiktok.Token, error) {
	if a.refreshErr != nil {
		return nil, a.refreshErr
	}
	a.refreshed++
	return &tiktok.Token{AccessToken: "act.new", RefreshToken: "rft.new", OpenID: "open-1", ExpiresIn: 86400, RefreshExpiresIn: 86400 * 365}, nil
}
func (a *fakeTikTokAPI) Revoke(ctx context.Context, at string) error { return nil }
func (a *fakeTikTokAPI) UserInfo(ctx context.Context, at string) (*tiktok.User, error) {
	return &tiktok.User{OpenID: "open-1", DisplayName: "givemetenbucks"}, nil
}
func (a *fakeTikTokAPI) InitInboxVideo(ctx context.Context, at string, size int64) (*tiktok.InboxUpload, error) {
	a.inits++
	if a.expireFirstInit && a.inits == 1 {
		return nil, &tiktok.APIError{HTTPStatus: 401, Code: "access_token_invalid"}
	}
	return &tiktok.InboxUpload{PublishID: "pub-1", UploadURL: "https://upload"}, nil
}
func (a *fakeTikTokAPI) UploadVideo(ctx context.Context, u, ct string, data []byte) error {
	a.uploaded = data
	return nil
}
func (a *fakeTikTokAPI) PostStatus(ctx context.Context, at, pid string) (*tiktok.PostStatus, error) {
	return &tiktok.PostStatus{Status: tiktok.StatusSendToInbox}, nil
}

func (a *fakeTikTokAPI) CreatorInfo(ctx context.Context, at string) (*tiktok.CreatorInfo, error) {
	return &tiktok.CreatorInfo{Nickname: "ทวย", PrivacyLevelOptions: []string{"FOLLOWER_OF_CREATOR", "MUTUAL_FOLLOW_FRIENDS", "SELF_ONLY"}, StitchDisabled: true, MaxVideoSeconds: 60}, nil
}
func (a *fakeTikTokAPI) InitDirectVideo(ctx context.Context, at string, post tiktok.DirectPost, size int64) (*tiktok.InboxUpload, error) {
	a.direct = &post
	return &tiktok.InboxUpload{PublishID: "pub-direct", UploadURL: "https://upload"}, nil
}

type fakeTikTokRepo struct {
	account *models.TikTokAccount
	posts   map[uuid.UUID]*models.TikTokPost
}

func (r *fakeTikTokRepo) FindAccount(ctx context.Context, uid uuid.UUID) (*models.TikTokAccount, error) {
	if r.account == nil || r.account.UserID != uid {
		return nil, nil
	}
	cp := *r.account
	return &cp, nil
}
func (r *fakeTikTokRepo) SaveAccount(ctx context.Context, a *models.TikTokAccount) error {
	cp := *a
	r.account = &cp
	return nil
}
func (r *fakeTikTokRepo) DeleteAccount(ctx context.Context, uid uuid.UUID) error {
	r.account = nil
	return nil
}
func (r *fakeTikTokRepo) CreatePost(ctx context.Context, p *models.TikTokPost) error {
	p.ID = uuid.New()
	cp := *p
	r.posts[p.ID] = &cp
	return nil
}
func (r *fakeTikTokRepo) UpdatePost(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	p := r.posts[id]
	for k, v := range fields {
		switch k {
		case "status":
			p.Status = v.(string)
		case "publish_id":
			p.PublishID = v.(string)
		case "fail_reason":
			p.FailReason = v.(string)
		case "updated_at":
			p.UpdatedAt = v.(time.Time)
		}
	}
	return nil
}
func (r *fakeTikTokRepo) FindPost(ctx context.Context, id, uid uuid.UUID) (*models.TikTokPost, error) {
	if p, ok := r.posts[id]; ok && p.UserID == uid {
		cp := *p
		return &cp, nil
	}
	return nil, nil
}
func (r *fakeTikTokRepo) ListPosts(ctx context.Context, cid, uid uuid.UUID, limit int) ([]models.TikTokPost, error) {
	out := []models.TikTokPost{}
	for _, p := range r.posts {
		if p.ContentID == cid && p.UserID == uid {
			out = append(out, *p)
		}
	}
	return out, nil
}

type fakeTikTokContents struct{ c *models.MarketplaceContent }

func (f fakeTikTokContents) FindContent(ctx context.Context, id, uid uuid.UUID) (*models.MarketplaceContent, error) {
	if f.c != nil && f.c.ID == id && f.c.UserID == uid {
		return f.c, nil
	}
	return nil, nil
}

type fakeTikTokJobs struct{ status string }

func (j fakeTikTokJobs) CreateJob(ctx context.Context, userID string, in CreateJobInput) (*dto.CreateJobResponseDTO, error) {
	return nil, errors.New("unused")
}
func (j fakeTikTokJobs) GetJob(ctx context.Context, id, userID string) (*dto.JobDTO, error) {
	return &dto.JobDTO{JobID: id, Status: j.status, Result: &dto.JobResult{MediaURL: "https://cdn/clip.mp4"}}, nil
}

func newTikTokTest(t *testing.T, jobStatus string) (*TikTokFacade, *fakeTikTokAPI, *fakeTikTokRepo, uuid.UUID, uuid.UUID) {
	t.Helper()
	uid := uuid.New()
	jobID := uuid.New()
	content := &models.MarketplaceContent{Base: models.Base{ID: uuid.New()}, UserID: uid, RefType: "video_job", RefID: &jobID}
	api := &fakeTikTokAPI{}
	repo := &fakeTikTokRepo{posts: map[uuid.UUID]*models.TikTokPost{}}
	f := NewTikTokFacade(api, repo, fakeTikTokContents{c: content}, fakeTikTokJobs{status: jobStatus}, strings.Repeat("s", 40))
	f.goRun = func(fn func()) { fn() }
	f.fetch = func(ctx context.Context, url string) ([]byte, string, error) {
		return []byte("mp4-bytes"), "video/mp4", nil
	}
	return f, api, repo, uid, content.ID
}

func connectTikTok(t *testing.T, f *TikTokFacade, uid uuid.UUID) {
	t.Helper()
	link, err := f.ConnectURL(context.Background(), uid.String())
	if err != nil {
		t.Fatal(err)
	}
	state := link.URL[strings.Index(link.URL, "state=")+6:]
	if _, err := f.Callback(context.Background(), uid.String(), "code", state); err != nil {
		t.Fatal(err)
	}
}

func TestTikTokCallbackStoresEncryptedTokens(t *testing.T) {
	f, _, repo, uid, _ := newTikTokTest(t, "succeeded")
	connectTikTok(t, f, uid)
	a := repo.account
	if a == nil || a.OpenID != "open-1" || a.DisplayName != "givemetenbucks" {
		t.Fatalf("account = %+v", a)
	}
	if strings.Contains(a.AccessTokenEnc, "act.first") || strings.Contains(a.RefreshTokenEnc, "rft.first") {
		t.Fatal("tokens stored in clear text")
	}
	if got, err := f.open(a.AccessTokenEnc); err != nil || got != "act.first" {
		t.Fatalf("decrypt = %q, %v", got, err)
	}
	view, _ := f.Account(context.Background(), uid.String())
	if !view.Connected || !view.CanDraft || view.NeedsReconnect {
		t.Fatalf("view = %+v", view)
	}
}

func TestTikTokStateRejectsOtherUserAndExpiry(t *testing.T) {
	f, _, _, uid, _ := newTikTokTest(t, "succeeded")
	state, _ := f.state(uid.String())
	if err := f.checkState(state, uuid.NewString()); !errors.Is(err, ErrTikTokState) {
		t.Fatalf("other user: %v", err)
	}
	if err := f.checkState(state+"x", uid.String()); !errors.Is(err, ErrTikTokState) {
		t.Fatalf("tampered: %v", err)
	}
	f.now = func() time.Time { return time.Now().Add(tiktokStateTTL + time.Minute) }
	if err := f.checkState(state, uid.String()); !errors.Is(err, ErrTikTokState) {
		t.Fatalf("expired: %v", err)
	}
}

func TestTikTokSendDraftUploadsAndRetriesExpiredToken(t *testing.T) {
	f, api, repo, uid, cid := newTikTokTest(t, "succeeded")
	connectTikTok(t, f, uid)
	api.expireFirstInit = true
	post, err := f.SendDraft(context.Background(), uid.String(), cid.String())
	if err != nil {
		t.Fatal(err)
	}
	stored := repo.posts[uuid.MustParse(post.ID)]
	if stored.Status != tiktok.StatusSendToInbox || stored.PublishID != "pub-1" || string(api.uploaded) != "mp4-bytes" {
		t.Fatalf("post = %+v uploaded=%q", stored, api.uploaded)
	}
	if api.refreshed != 1 || api.inits != 2 {
		t.Fatalf("refreshed=%d inits=%d", api.refreshed, api.inits)
	}
	if tiktokState(stored.Status) != "inbox" {
		t.Fatal("state should be inbox")
	}
}

func TestTikTokSendDraftGuards(t *testing.T) {
	ctx := context.Background()
	f, _, _, uid, cid := newTikTokTest(t, "processing")
	if _, err := f.SendDraft(ctx, uid.String(), cid.String()); !errors.Is(err, ErrTikTokNotConnected) {
		t.Fatalf("not connected: %v", err)
	}
	connectTikTok(t, f, uid)
	if _, err := f.SendDraft(ctx, uid.String(), cid.String()); !errors.Is(err, ErrTikTokClipNotReady) {
		t.Fatalf("not ready: %v", err)
	}
	if _, err := f.SendDraft(ctx, uuid.NewString(), cid.String()); !errors.Is(err, ErrTikTokNotConnected) {
		t.Fatalf("other user: %v", err)
	}
}

func TestTikTokExpiredRefreshNeedsReconnect(t *testing.T) {
	f, _, repo, uid, cid := newTikTokTest(t, "succeeded")
	connectTikTok(t, f, uid)
	repo.account.AccessExpiresAt = time.Now().Add(-time.Hour)
	repo.account.RefreshExpiresAt = time.Now().Add(-time.Minute)
	if _, err := f.SendDraft(context.Background(), uid.String(), cid.String()); !errors.Is(err, ErrTikTokReconnect) {
		t.Fatalf("want reconnect, got %v", err)
	}
}

func TestTikTokSendDirectFollowsCreatorInfo(t *testing.T) {
	ctx := context.Background()
	f, api, repo, uid, cid := newTikTokTest(t, "succeeded")
	connectTikTok(t, f, uid)
	if _, err := f.SendDirect(ctx, uid.String(), cid.String(), TikTokDirectInput{PrivacyLevel: "PUBLIC_TO_EVERYONE"}); !errors.Is(err, ErrTikTokPrivacy) {
		t.Fatalf("privacy not offered: %v", err)
	}
	if _, err := f.SendDirect(ctx, uid.String(), cid.String(), TikTokDirectInput{PrivacyLevel: "SELF_ONLY", BrandContent: true}); !errors.Is(err, ErrTikTokBrandPrivate) {
		t.Fatalf("branded private: %v", err)
	}
	post, err := f.SendDirect(ctx, uid.String(), cid.String(), TikTokDirectInput{Title: "รองเท้าแตะ #ad", PrivacyLevel: "SELF_ONLY", AllowComment: true, AllowStitch: true, BrandOrganic: true})
	if err != nil {
		t.Fatal(err)
	}
	d := api.direct
	if d == nil || d.Title != "รองเท้าแตะ #ad" || d.PrivacyLevel != "SELF_ONLY" || d.DisableComment || !d.DisableDuet || !d.DisableStitch || !d.IsAIGC || !d.BrandOrganicToggle || d.BrandContentToggle {
		t.Fatalf("direct post = %+v", d)
	}
	stored := repo.posts[uuid.MustParse(post.ID)]
	if stored.Mode != "direct" || stored.PublishID != "pub-direct" || len(stored.PostInfo) == 0 {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestTikTokDirectNeedsPublishScope(t *testing.T) {
	f, _, repo, uid, cid := newTikTokTest(t, "succeeded")
	connectTikTok(t, f, uid)
	repo.account.Scopes = "user.info.basic,video.upload"
	if _, err := f.SendDirect(context.Background(), uid.String(), cid.String(), TikTokDirectInput{PrivacyLevel: "SELF_ONLY"}); !errors.Is(err, ErrTikTokPublishScope) {
		t.Fatalf("want publish scope error, got %v", err)
	}
	if _, err := f.Creator(context.Background(), uid.String()); !errors.Is(err, ErrTikTokPublishScope) {
		t.Fatalf("creator: %v", err)
	}
}
