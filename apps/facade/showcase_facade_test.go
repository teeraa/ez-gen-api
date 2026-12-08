package facade

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
)

type fakeShowcaseRepo struct {
	rows  []repositories.ShowcaseRow
	calls int
}

func (r *fakeShowcaseRepo) ListPublic(_ context.Context, _ int) ([]repositories.ShowcaseRow, error) {
	r.calls++
	return r.rows, nil
}

type fakeShowcaseStorage struct{ fail map[string]bool }

func (s fakeShowcaseStorage) SignedURL(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	if s.fail[key] {
		return "", time.Time{}, errors.New("sign failed")
	}
	return "https://cdn.test/" + key + "?token=x", time.Now().Add(ttl), nil
}

func TestShowcaseSkipsUnsafeOrUnsignableAndCaches(t *testing.T) {
	thumb := "thumbs/u/a.jpg"
	repo := &fakeShowcaseRepo{rows: []repositories.ShowcaseRow{
		{ID: uuid.New(), Title: "ok", AspectRatio: "9:16", DurationSeconds: 5, OutputMediaKey: "outputs/u/a.mp4", OutputThumbKey: &thumb},
		{ID: uuid.New(), Title: "provider", OutputMediaKey: "https://ark.example.com/video.mp4"},
		{ID: uuid.New(), Title: "broken", OutputMediaKey: "outputs/u/broken.mp4"},
	}}
	now := time.Now()
	f := NewShowcaseFacade(repo, fakeShowcaseStorage{fail: map[string]bool{"outputs/u/broken.mp4": true}}).(*showcaseFacade)
	f.now = func() time.Time { return now }

	items, err := f.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "ok" || items[0].ThumbnailURL == nil {
		t.Fatalf("unexpected items: %+v", items)
	}

	if _, err := f.List(context.Background()); err != nil || repo.calls != 1 {
		t.Fatalf("expected cached result, calls=%d err=%v", repo.calls, err)
	}
	now = now.Add(showcaseCacheTTL + time.Second)
	if _, err := f.List(context.Background()); err != nil || repo.calls != 2 {
		t.Fatalf("expected refresh after TTL, calls=%d err=%v", repo.calls, err)
	}
}

func TestShowcaseServesFilmShotClips(t *testing.T) {
	doc := []byte(`{"shots":[
		{"id":"s1","seconds":5,"transition":"cut","video":{"status":"succeeded","clipKey":"film/u/s1.mp4","seconds":6}},
		{"id":"s2","seconds":5,"transition":"cut","video":{"status":"processing"}},
		{"id":"s3","seconds":8,"transition":"cut","video":{"status":"succeeded","clipKey":"film/u/s3.mp4"}}]}`)
	s1, s2, s3, gone := "s1", "s2", "s3", "missing"
	repo := &fakeShowcaseRepo{rows: []repositories.ShowcaseRow{
		{ID: uuid.New(), Title: "a", Slot: "reel", AspectRatio: "16:9", FilmShotID: &s1, FilmDocument: doc},
		{ID: uuid.New(), Title: "b", Slot: "reel", AspectRatio: "16:9", FilmShotID: &s2, FilmDocument: doc},
		{ID: uuid.New(), Title: "c", Slot: "reel", AspectRatio: "16:9", FilmShotID: &s3, FilmDocument: doc},
		{ID: uuid.New(), Title: "d", Slot: "reel", AspectRatio: "16:9", FilmShotID: &gone, FilmDocument: doc},
	}}
	f := NewShowcaseFacade(repo, fakeShowcaseStorage{})
	items, err := f.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title != "a" || items[0].Duration != 6 || items[1].Title != "c" || items[1].Duration != 8 {
		t.Fatalf("unexpected items: %+v", items)
	}
	if items[0].MediaURL != "https://cdn.test/film/u/s1.mp4?token=x" || items[0].MediaType != "video" || items[0].ThumbnailURL != nil {
		t.Fatalf("unexpected media: %+v", items[0])
	}
}
