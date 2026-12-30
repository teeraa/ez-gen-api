package crons

import (
	"context"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/repositories"
)

type pollerJobs struct {
	repositories.JobRepository
	jobs []models.VideoGenerationJob
}

func (p pollerJobs) ListPendingPoll(context.Context, int) ([]models.VideoGenerationJob, error) {
	return p.jobs, nil
}

type pollerFacade struct {
	facade.JobFacade
	polled int
}

func (p *pollerFacade) PollAndUpdate(context.Context, *models.VideoGenerationJob) error {
	p.polled++
	return nil
}

func TestJobPollerRecheck(t *testing.T) {
	recent, old := time.Now().Add(-5*time.Second), time.Now().Add(-2*time.Minute)
	jobs := pollerJobs{jobs: []models.VideoGenerationJob{{}, {LastPolledAt: &old}, {LastPolledAt: &recent}}}
	for recheck, want := range map[time.Duration]int{0: 3, time.Minute: 2} {
		f := &pollerFacade{}
		NewJobPoller(jobs, f, time.Second, 20).WithRecheck(recheck).poll(context.Background())
		if f.polled != want {
			t.Errorf("recheck %s: polled %d, want %d", recheck, f.polled, want)
		}
	}
}
