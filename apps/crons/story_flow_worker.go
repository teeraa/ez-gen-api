package crons

import (
	"context"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"time"
)

type StoryFlowWorker struct {
	facade *facade.StoryFlowFacade
}

func NewStoryFlowWorker(f *facade.StoryFlowFacade) *StoryFlowWorker {
	return &StoryFlowWorker{f}
}
func (w *StoryFlowWorker) Start(c context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Done():
			return
		case <-ticker.C:
			_ = w.facade.Tick(c)
		}
	}
}
