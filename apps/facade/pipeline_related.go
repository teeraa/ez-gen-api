package facade

import (
	"context"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
)

// pipelineRelated reads what a page of pipelines points at in a few queries.
type pipelineRelated interface {
	Related(c context.Context, user string, jobIDs, assetIDs []uuid.UUID) ([]models.VideoGenerationJob, []models.LibraryAsset, error)
}

// relatedJobs and relatedAssets answer from what was read already; the rest does not exist.
type relatedJobs struct {
	pipelineJobReader
	rows map[string]*models.VideoGenerationJob
}

func (r relatedJobs) FindByID(_ context.Context, id, _ string) (*models.VideoGenerationJob, error) {
	if j := r.rows[id]; j != nil {
		return j, nil
	}
	return nil, repo.ErrNotFound
}

type relatedAssets struct {
	repo.StudioRepository
	rows map[string]*models.LibraryAsset
}

func (r relatedAssets) Asset(_ context.Context, id, _ string) (*models.LibraryAsset, error) {
	if a := r.rows[id]; a != nil {
		return a, nil
	}
	return nil, repo.ErrNotFound
}

// withRelated returns a facade whose view of the rows needs no more queries.
func (f *PipelineFacade) withRelated(c context.Context, user string, rows []models.StudioPipeline) (*PipelineFacade, error) {
	store, ok := f.store.(pipelineRelated)
	if !ok || len(rows) == 0 {
		return f, nil
	}
	var jobIDs, assetIDs []uuid.UUID
	for _, p := range rows {
		for _, id := range []*uuid.UUID{p.CharacterJobID, p.VideoJobID} {
			if id != nil {
				jobIDs = append(jobIDs, *id)
			}
		}
		for _, id := range []*uuid.UUID{p.CharacterAssetID, p.VideoAssetID} {
			if id != nil {
				assetIDs = append(assetIDs, *id)
			}
		}
	}
	jobs, assets, e := store.Related(c, user, jobIDs, assetIDs)
	if e != nil {
		return nil, e
	}
	loaded := *f
	byJob, byAsset := make(map[string]*models.VideoGenerationJob, len(jobs)), make(map[string]*models.LibraryAsset, len(assets))
	for i := range jobs {
		byJob[jobs[i].ID.String()] = &jobs[i]
	}
	for i := range assets {
		byAsset[assets[i].ID.String()] = &assets[i]
	}
	loaded.reader, loaded.assets = relatedJobs{f.reader, byJob}, relatedAssets{f.assets, byAsset}
	return &loaded, nil
}

// goneFiles remembers files storage said it does not have, so that every view of an old job does
// not ask again. For a while only: a restored file shows up by itself.
type goneFiles struct {
	mu   sync.Mutex
	keys map[string]time.Time
}

const goneFilesFor = 10 * time.Minute

func (g *goneFiles) has(key string, now time.Time) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	at, ok := g.keys[key]
	return ok && now.Sub(at) < goneFilesFor
}

func (g *goneFiles) add(key string, now time.Time) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.keys == nil || len(g.keys) >= 5000 {
		g.keys = map[string]time.Time{}
	}
	g.keys[key] = now
}
