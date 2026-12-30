package facade

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/storage"
	"github.com/google/uuid"
)

type goneFileStorage struct {
	mediaStorage
	asked *atomic.Int32
}

func (s goneFileStorage) SignedURL(_ context.Context, key string, _ time.Duration) (string, time.Time, error) {
	if s.asked != nil {
		s.asked.Add(1)
	}
	if key == "gone.mp4" {
		return "", time.Time{}, storage.ErrObjectNotFound
	}
	return "https://files.test/" + key, time.Now().Add(time.Hour), nil
}

type listedAssets struct {
	repo.StudioRepository
	keys map[string]string
}

func (s listedAssets) Asset(_ context.Context, id, _ string) (*models.LibraryAsset, error) {
	key := s.keys[id]
	return &models.LibraryAsset{StorageKey: &key}, nil
}

// One old job whose file was removed from storage used to fail the whole list.
func TestPipelineListSurvivesMissingFile(t *testing.T) {
	user, gone, kept := uuid.New(), uuid.New(), uuid.New()
	rows := make([]models.StudioPipeline, 2)
	for i, asset := range []*uuid.UUID{&gone, &kept} {
		rows[i] = models.StudioPipeline{UserID: user, Status: "succeeded", Stage: "done", Inputs: []byte("{}"), VideoAssetID: asset}
		rows[i].ID = uuid.New()
	}
	f := &PipelineFacade{store: voiceReuseStore{rows: rows}, storage: goneFileStorage{}, assets: listedAssets{keys: map[string]string{gone.String(): "gone.mp4", kept.String(): "kept.mp4"}}}
	d, e := f.List(context.Background(), user.String(), 1, 20)
	if e != nil {
		t.Fatal(e)
	}
	if len(d.Items) != 2 || d.Items[0].ID != rows[0].ID.String() || d.Items[0].VideoMediaURL != nil || d.Items[1].VideoMediaURL == nil {
		t.Fatalf("%+v", d.Items)
	}
}

// relatedStore gives a page's files at once; asking for them one by one fails the test.
type relatedStore struct {
	voiceReuseStore
	assets []models.LibraryAsset
	calls  *int
}

func (s relatedStore) Related(_ context.Context, _ string, _, assets []uuid.UUID) ([]models.VideoGenerationJob, []models.LibraryAsset, error) {
	*s.calls++
	return nil, s.assets, nil
}

func TestPipelineListReadsRelatedOnceAndForgetsGoneFiles(t *testing.T) {
	user, gone, kept := uuid.New(), "gone.mp4", "kept.mp4"
	rows, assets := make([]models.StudioPipeline, 6), make([]models.LibraryAsset, 6)
	for i := range rows {
		assets[i].ID, assets[i].StorageKey = uuid.New(), &kept
		if i%2 == 0 {
			assets[i].StorageKey = &gone
		}
		rows[i] = models.StudioPipeline{UserID: user, Status: "succeeded", Stage: "done", Inputs: []byte("{}"), VideoAssetID: &assets[i].ID}
		rows[i].ID = uuid.New()
	}
	calls, asked := 0, &atomic.Int32{}
	// assets is nil: reading a file on its own would panic.
	f := NewPipelineFacade(relatedStore{voiceReuseStore{rows: rows}, assets, &calls}, nil, nil, nil, nil, nil, nil, goneFileStorage{asked: asked}, true)
	for range 2 {
		d, e := f.List(context.Background(), user.String(), 1, 20)
		if e != nil || d.Items[0].VideoMediaURL != nil || d.Items[1].VideoMediaURL == nil {
			t.Fatalf("%v %+v", e, d)
		}
	}
	if calls != 2 {
		t.Fatalf("%d reads for two pages", calls)
	}
	first := asked.Swap(0)
	if _, e := f.List(context.Background(), user.String(), 1, 20); e != nil {
		t.Fatal(e)
	}
	if n := asked.Load(); n != 3 || first < 7 {
		t.Fatalf("a gone file is asked for again: %d links asked", n)
	}
}
