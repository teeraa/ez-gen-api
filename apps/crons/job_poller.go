package crons

import (
	"context"
	"log"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/facade"
	"github.com/ez-gen/ez-gen-api/apps/repositories"
)

// JobPoller polls pending jobs and advances their status via the provider.
type JobPoller struct {
	jobs     repositories.JobRepository
	facade   facade.JobFacade
	interval time.Duration
	batch    int
	recheck  time.Duration
}

func NewJobPoller(
	jobs repositories.JobRepository,
	facade facade.JobFacade,
	interval time.Duration,
	batch int,
) *JobPoller {
	return &JobPoller{
		jobs:     jobs,
		facade:   facade,
		interval: interval,
		batch:    batch,
	}
}

// WithRecheck asks about a job again only after d, for when the provider calls back on completion:
// the callback clears last_polled_at, which makes the job due at once. 0 asks on every tick.
func (p *JobPoller) WithRecheck(d time.Duration) *JobPoller {
	p.recheck = d
	return p
}

// Start runs the poller until ctx is cancelled.
func (p *JobPoller) Start(ctx context.Context) {
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.poll(ctx)
		}
	}
}

func (p *JobPoller) poll(ctx context.Context) {
	jobs, err := p.jobs.ListPendingPoll(ctx, p.batch)
	if err != nil {
		log.Printf("job poller: list pending: %v", err)
		return
	}
	for _, job := range jobs {
		if p.recheck > 0 && job.LastPolledAt != nil && time.Since(*job.LastPolledAt) < p.recheck {
			continue
		}
		j := job
		if err := p.facade.PollAndUpdate(ctx, &j); err != nil {
			log.Printf("job poller: poll job %s: %v", j.ID, err)
		}
	}
}
