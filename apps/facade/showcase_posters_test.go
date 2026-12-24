package facade

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/storage"
	"github.com/google/uuid"
)

type posterStorage struct {
	mu      sync.Mutex
	objects map[string]bool
}

func (s *posterStorage) SignedURL(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.objects[key] {
		return "", time.Time{}, fmt.Errorf("sign: %w", storage.ErrObjectNotFound)
	}
	return "https://cdn.test/" + key, time.Now().Add(ttl), nil
}
func (s *posterStorage) Upload(_ context.Context, key string, _ []byte, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = true
	return nil
}

func TestShowcaseMakesMissingPosterOnce(t *testing.T) {
	image := "image/png"
	repo := &fakeShowcaseRepo{rows: []repositories.ShowcaseRow{
		{ID: uuid.New(), Title: "clip", OutputMediaKey: "film/a.mp4"},
		{ID: uuid.New(), Title: "still", OutputMediaKey: "showcase/b.png", OutputMediaType: &image},
	}}
	store := &posterStorage{objects: map[string]bool{"film/a.mp4": true, "showcase/b.png": true}}
	f := NewShowcaseFacade(repo, store)
	made := make(chan struct{}, 5)
	WithShowcasePosters(f, store,
		func(context.Context, string) ([]byte, string, error) { return []byte("video"), "video/mp4", nil },
		func(context.Context, []byte) ([]byte, error) { made <- struct{}{}; return []byte("jpg"), nil })

	items, err := f.List(context.Background())
	if err != nil || len(items) != 2 || items[0].Title != "clip" || items[0].ThumbnailURL != nil {
		t.Fatalf("first list: %+v %v", items, err)
	}
	<-made
	deadline := time.Now().Add(2 * time.Second)
	for {
		items, _ = f.List(context.Background())
		if items[0].ThumbnailURL != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("poster never appeared")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if items[1].ThumbnailURL != nil {
		t.Fatal("a still needs no poster")
	}
	if len(made) != 0 {
		t.Fatal("the poster must be made once")
	}
}
