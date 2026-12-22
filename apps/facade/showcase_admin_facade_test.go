package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

type fakeShowcaseAdminRepo struct {
	repo.ShowcaseAdminRepository
	created []*models.ShowcaseItem
	jobs    map[uuid.UUID]*repo.ShowcaseJobSource
}

func (r *fakeShowcaseAdminRepo) NextSortOrder(context.Context, string) (int, error) {
	return len(r.created), nil
}
func (r *fakeShowcaseAdminRepo) Create(_ context.Context, item *models.ShowcaseItem) error {
	for _, c := range r.created {
		if c.JobID != nil && item.JobID != nil && *c.JobID == *item.JobID {
			return repo.ErrConflict
		}
	}
	r.created = append(r.created, item)
	return nil
}
func (r *fakeShowcaseAdminRepo) ListAll(context.Context) ([]repo.ShowcaseAdminRow, error) {
	rows := []repo.ShowcaseAdminRow{}
	for _, c := range r.created {
		rows = append(rows, repo.ShowcaseAdminRow{ShowcaseRow: repo.ShowcaseRow{ID: c.ID, Title: c.Title, Slot: c.Slot}, JobID: c.JobID, MediaKey: c.MediaKey, IsActive: true, Servable: true})
	}
	return rows, nil
}
func (r *fakeShowcaseAdminRepo) OwnJob(_ context.Context, _, job uuid.UUID) (*repo.ShowcaseJobSource, error) {
	if j, ok := r.jobs[job]; ok {
		return j, nil
	}
	return nil, repo.ErrNotFound
}

type fakeShowcaseUsers struct{ role string }

func (u fakeShowcaseUsers) UserByID(context.Context, string) (*models.User, error) {
	return &models.User{Role: u.role}, nil
}

type fakeShowcaseAdminStorage struct{ uploads []string }

func (s *fakeShowcaseAdminStorage) SignedURL(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	return "https://cdn.test/" + key, time.Now().Add(ttl), nil
}
func (s *fakeShowcaseAdminStorage) Upload(_ context.Context, key string, _ []byte, _ string) error {
	s.uploads = append(s.uploads, key)
	return nil
}

type countingShowcase struct {
	ShowcaseFacade
	invalidated int
}

func (c *countingShowcase) Invalidate() { c.invalidated++ }

func showcaseAdminCode(err error) string {
	var known *ShowcaseAdminError
	if errors.As(err, &known) {
		return known.Code
	}
	return ""
}

func TestShowcaseAdminRequiresAdminRole(t *testing.T) {
	f := NewShowcaseAdminFacade(&fakeShowcaseAdminRepo{}, fakeShowcaseUsers{role: "user"}, &fakeShowcaseAdminStorage{}, nil, nil)
	if code := showcaseAdminCode(f.RequireAdmin(context.Background(), uuid.NewString())); code != "FORBIDDEN" {
		t.Fatalf("user role: code %q, want FORBIDDEN", code)
	}
	f.users = fakeShowcaseUsers{role: "admin"}
	if err := f.RequireAdmin(context.Background(), uuid.NewString()); err != nil {
		t.Fatalf("admin role refused: %v", err)
	}
}

func TestShowcaseAdminAddChecksSlotMediaAndDuplicates(t *testing.T) {
	video, image := uuid.New(), uuid.New()
	imageType := "image"
	r := &fakeShowcaseAdminRepo{jobs: map[uuid.UUID]*repo.ShowcaseJobSource{
		video: {ID: video, OutputMediaKey: "outputs/a.mp4"},
		image: {ID: image, OutputMediaKey: "outputs/a.png", OutputMediaType: &imageType},
	}}
	public := &countingShowcase{}
	f := NewShowcaseAdminFacade(r, fakeShowcaseUsers{role: "admin"}, &fakeShowcaseAdminStorage{}, public, nil)
	ctx, user := context.Background(), uuid.NewString()

	if _, err := f.Add(ctx, user, req.ShowcaseAddRequest{Slot: "character", Title: "x", SourceKind: "job", SourceID: video.String()}); showcaseAdminCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("video into an image slot: %v", err)
	}
	item, err := f.Add(ctx, user, req.ShowcaseAddRequest{Slot: "reel", Title: "  คลิป  เด่น ", SourceKind: "job", SourceID: video.String()})
	if err != nil || item.Title != "คลิป เด่น" || item.Source != "job" {
		t.Fatalf("add reel clip: %+v %v", item, err)
	}
	if public.invalidated != 1 {
		t.Fatalf("public cache invalidated %d times, want 1", public.invalidated)
	}
	if _, err := f.Add(ctx, user, req.ShowcaseAddRequest{Slot: "editor", Title: "again", SourceKind: "job", SourceID: video.String()}); showcaseAdminCode(err) != "ALREADY_SHOWCASED" {
		t.Fatalf("duplicate job: %v", err)
	}
	if _, err := f.Add(ctx, user, req.ShowcaseAddRequest{Slot: "product", Title: "x", SourceKind: "job", SourceID: uuid.NewString()}); showcaseAdminCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("someone else's or missing job: %v", err)
	}
}

func TestShowcaseAdminUploadChecksFile(t *testing.T) {
	store := &fakeShowcaseAdminStorage{}
	f := NewShowcaseAdminFacade(&fakeShowcaseAdminRepo{}, fakeShowcaseUsers{role: "admin"}, store, nil, nil)
	ctx, user := context.Background(), uuid.NewString()
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

	if _, err := f.Upload(ctx, user, "reel", "x", nil, "16:9", 5, png); showcaseAdminCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("image into the reel: %v", err)
	}
	if _, err := f.Upload(ctx, user, "product", "x", nil, "7:5", 0, png); showcaseAdminCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("unknown ratio: %v", err)
	}
	if _, err := f.Upload(ctx, user, "product", "x", nil, "1:1", 0, []byte("not media")); showcaseAdminCode(err) != "VALIDATION_ERROR" {
		t.Fatalf("not media: %v", err)
	}
	item, err := f.Upload(ctx, user, "product", "สินค้า", nil, "1:1", 0, png)
	if err != nil || item.Source != "upload" || len(store.uploads) != 1 {
		t.Fatalf("upload product still: %+v %v %v", item, err, store.uploads)
	}
}
