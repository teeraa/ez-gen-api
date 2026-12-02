package crons

import (
	"context"
	"github.com/ez-gen/ez-gen-api/apps/facade"
	"time"
)

type VideoEditorWorker struct {
	facade   *facade.VideoEditorFacade
	interval time.Duration
}

func NewVideoEditorWorker(f *facade.VideoEditorFacade, interval time.Duration) *VideoEditorWorker {
	return &VideoEditorWorker{facade: f, interval: interval}
}
func (w *VideoEditorWorker) Start(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = w.facade.ProcessNext(ctx)
		}
	}
}
