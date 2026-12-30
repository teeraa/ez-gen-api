package facade

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

type fakeWaker struct {
	mu    sync.Mutex
	calls []bool
}

func (w *fakeWaker) Wake(_ context.Context, _ string, finished bool) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, finished)
	return 1, nil
}

func (w *fakeWaker) seen() []bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]bool(nil), w.calls...)
}

func TestVideoCallbackWakesOnEveryPass(t *testing.T) {
	for _, tc := range []struct {
		status   string
		calls    int
		finished bool
	}{{"queued", 0, false}, {"unheard-of", 0, false}, {"running", 2, false}, {"succeeded", 2, true}, {"failed", 2, true}, {"expired", 2, true}} {
		w := &fakeWaker{}
		f := NewVideoCallbackFacade(w)
		f.passes = []time.Duration{0, 30 * time.Millisecond}
		// The provider repeats a callback it thinks was lost; a repeat adds no work.
		if !f.Notify("cgt-1", tc.status) || !f.Notify("cgt-1", tc.status) {
			t.Fatalf("%s: refused", tc.status)
		}
		time.Sleep(150 * time.Millisecond)
		got := w.seen()
		if len(got) != tc.calls || tc.calls > 0 && got[0] != tc.finished {
			t.Errorf("%s: wakes %v", tc.status, got)
		}
	}
	f := NewVideoCallbackFacade(&fakeWaker{})
	for _, id := range []string{"", `a"b`, "a b", "../x"} {
		if f.Notify(id, "succeeded") {
			t.Errorf("task id %q accepted", id)
		}
	}
}

type countingArk struct {
	filmSetArk
	gets int
}

func (a *countingArk) GetTask(context.Context, string) (*modelark.TaskResult, error) {
	a.gets++
	return &a.result, nil
}

func filmPollFixture(o FilmOptions) (*FilmFacade, *filmSetStore, *countingArk, *models.FilmJob, *filmVideoJob) {
	fake := &filmFakeStore{finished: map[uuid.UUID]string{}, refunded: map[uuid.UUID]bool{}}
	fake.project.ID = uuid.New()
	store, ark := &filmSetStore{filmFakeStore: fake}, &countingArk{}
	project := fake.project.ID
	job := &models.FilmJob{ID: uuid.New(), UserID: uuid.New(), ProjectID: &project, Kind: "shot_video", Cost: 20}
	raw, _ := json.Marshal(filmDocument{Shots: []filmShot{{ID: "a", Transition: "cut", Video: &filmVideo{Status: "processing", JobID: job.ID.String()}}}})
	fake.episode = models.FilmEpisode{ProjectID: project, Document: raw}
	return NewFilmFacade(store, &filmFakeMedia{uploads: map[string][]byte{}}, nil, ark, filmSetFetcher{}, o), store, ark, job, &filmVideoJob{ShotID: "a"}
}

func TestFilmAsksTheProviderLessOftenWithCallbacks(t *testing.T) {
	run := func(recheck time.Duration) (int, filmVideoTask) {
		f, store, ark, job, in := filmPollFixture(FilmOptions{VideoRecheck: recheck})
		ark.result = modelark.TaskResult{Status: modelark.ProviderStatusRunning}
		task := filmVideoTask{TaskID: "cgt-1", SubmittedAt: time.Now().Add(-30 * time.Second)}
		for range 3 {
			if e := f.pollVideo(context.Background(), job, in, &task); e != nil {
				t.Fatal(e)
			}
			task = filmVideoTask{}
			if e := json.Unmarshal(store.output, &task); e != nil {
				t.Fatal(e)
			}
		}
		if store.waits != 3 {
			t.Fatalf("every poll still updates progress and waits: %d", store.waits)
		}
		return ark.gets, task
	}
	if gets, task := run(0); gets != 3 || !task.CheckedAt.IsZero() {
		t.Fatalf("without callbacks nothing changes: gets=%d checked=%v", gets, task.CheckedAt)
	}
	if gets, task := run(time.Minute); gets != 1 || task.CheckedAt.IsZero() {
		t.Fatalf("with callbacks: gets=%d checked=%v", gets, task.CheckedAt)
	}

	// A check that is due, and a task past its deadline, always ask.
	for _, task := range []filmVideoTask{
		{TaskID: "cgt-1", SubmittedAt: time.Now().Add(-5 * time.Minute), CheckedAt: time.Now().Add(-2 * time.Minute)},
		{TaskID: "cgt-1", SubmittedAt: time.Now().Add(-filmVideoDeadline - time.Minute), CheckedAt: time.Now()},
	} {
		f, _, ark, job, in := filmPollFixture(FilmOptions{VideoRecheck: time.Minute})
		ark.result = modelark.TaskResult{Status: modelark.ProviderStatusRunning}
		if e := f.pollVideo(context.Background(), job, in, &task); e != nil || ark.gets != 1 {
			t.Fatalf("gets=%d err=%v", ark.gets, e)
		}
	}
}

func TestFilmExpiredTaskFailsWithRefund(t *testing.T) {
	f, store, ark, job, in := filmPollFixture(FilmOptions{})
	ark.result = modelark.TaskResult{Status: modelark.ProviderStatusExpired, ErrorCode: "PROVIDER_GENERATION_FAILED"}
	// Not sent again on its own, unlike a refused task with voice audio.
	task := filmVideoTask{TaskID: "cgt-1", SubmittedAt: time.Now(), AudioRef: true}
	if e := f.pollVideo(context.Background(), job, in, &task); e != nil {
		t.Fatal(e)
	}
	if store.finished[job.ID] != "failed" || !store.refunded[job.ID] || store.waits != 0 {
		t.Fatalf("status=%s refunded=%t waits=%d", store.finished[job.ID], store.refunded[job.ID], store.waits)
	}
}
