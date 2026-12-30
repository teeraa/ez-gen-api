package facade

import (
	"context"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/storage"
	"github.com/google/uuid"
)

type goneFileStorage struct{ mediaStorage }

func (goneFileStorage) SignedURL(_ context.Context, key string, _ time.Duration) (string, time.Time, error) {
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
