package facade

import (
	"context"
	"log"
	"regexp"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

type videoTaskWaker interface {
	Wake(ctx context.Context, taskID string, finished bool) (int64, error)
}

// videoCallbackPasses are when the waiting job is woken after a callback. One pass is not enough:
// the callback can arrive before the task id is stored, or while a worker is saving "still running".
var videoCallbackPasses = []time.Duration{0, 3 * time.Second, 10 * time.Second}

var videoCallbackTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// VideoCallbackFacade turns the provider's callbacks into an early status check. The callback is
// only a hint: workers still read the result from the provider with our own key, so a forged or
// repeated callback cannot change a job, its files or its points.
type VideoCallbackFacade struct {
	tasks    videoTaskWaker
	passes   []time.Duration
	inFlight sync.Map
}

func NewVideoCallbackFacade(tasks videoTaskWaker) *VideoCallbackFacade {
	return &VideoCallbackFacade{tasks: tasks, passes: videoCallbackPasses}
}

// Notify returns at once (the provider allows five seconds) and wakes the job in the background.
// A wake lost to a restart is covered by the scheduled check. False means the callback is malformed.
func (f *VideoCallbackFacade) Notify(taskID, status string) bool {
	if !videoCallbackTaskID.MatchString(taskID) {
		return false
	}
	finished := false
	switch modelark.ProviderStatus(status) {
	case modelark.ProviderStatusSucceeded, modelark.ProviderStatusFailed, modelark.ProviderStatusCancelled, modelark.ProviderStatusExpired:
		finished = true
	case modelark.ProviderStatusRunning:
	default:
		return true
	}
	key := taskID + "/" + status
	if _, busy := f.inFlight.LoadOrStore(key, true); busy {
		return true
	}
	go func() {
		defer f.inFlight.Delete(key)
		start := time.Now()
		for i, at := range f.passes {
			time.Sleep(time.Until(start.Add(at)))
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			n, e := f.tasks.Wake(ctx, taskID, finished)
			cancel()
			if e != nil {
				log.Printf("[ark] callback status=%s pass=%d: %v", status, i+1, e)
			} else if n > 0 {
				log.Printf("[ark] callback status=%s pass=%d woke=%d", status, i+1, n)
			}
		}
	}()
	return true
}

// videoCheckedRecently reports whether the provider was asked about a running task less than
// recheck ago. recheck is 0 without callbacks: every poll asks.
func videoCheckedRecently(checkedAt time.Time, recheck time.Duration) bool {
	return recheck > 0 && !checkedAt.IsZero() && time.Since(checkedAt) < recheck
}
