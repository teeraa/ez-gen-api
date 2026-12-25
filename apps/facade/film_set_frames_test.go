package facade

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

func TestFilmSetShotsStayInsideTheScene(t *testing.T) {
	t.Parallel()
	shot := func(id, transition, place string) filmShot {
		return filmShot{ID: id, Transition: transition, LocationID: place, Video: &filmVideo{Status: "succeeded", FrameKey: id + ".png"}}
	}
	d := &filmDocument{Shots: []filmShot{shot("a", "cut", "x"), shot("b", "cut", "y"), shot("c", "angle", "y"), shot("d", "continue", "y"), shot("e", "angle", "y"), shot("f", "angle", "z")}}
	for i, want := range []string{"", "", "b.png", "", "d.png,b.png", ""} {
		if got := strings.Join(filmSetFrames(d, i, 5), ","); got != want {
			t.Errorf("shot %d: frames %q, want %q", i, got, want)
		}
	}
	if got := filmSetFrames(d, 4, 1); len(got) != 1 || got[0] != "d.png" {
		t.Errorf("with room for one image the previous shot wins: %v", got)
	}
	d.Shots[3].Video.Status = "failed"
	if got := filmSetFrames(d, 4, 5); len(got) != 0 {
		t.Errorf("the opening alone is not sent: %v", got)
	}
}

type filmSetStore struct {
	*filmFakeStore
	output []byte
	waits  int
}

func (s *filmSetStore) Wait(_ context.Context, _ *models.FilmJob, raw []byte, _ time.Time) error {
	s.output, s.waits = raw, s.waits+1
	return nil
}
func (s *filmSetStore) RecordOutput(context.Context, *models.FilmJob, []byte) error { return nil }

type filmSetArk struct {
	pipelineRecordingArk
	result modelark.TaskResult
}

func (a *filmSetArk) GetTask(context.Context, string) (*modelark.TaskResult, error) {
	return &a.result, nil
}

type filmSetFetcher struct{}

func (filmSetFetcher) Fetch(context.Context, string) ([]byte, string, error) { return nil, "", nil }

func TestFilmAngleShotIsSentWithFramesOfItsScene(t *testing.T) {
	t.Parallel()
	fake := &filmFakeStore{finished: map[uuid.UUID]string{}, refunded: map[uuid.UUID]bool{}}
	fake.project.ID = uuid.New()
	store, ark := &filmSetStore{filmFakeStore: fake}, &filmSetArk{}
	f := NewFilmFacade(store, &filmFakeMedia{uploads: map[string][]byte{}}, nil, ark, filmSetFetcher{}, FilmOptions{VideoEnabled: true})
	project := fake.project.ID
	job := &models.FilmJob{ID: uuid.New(), UserID: uuid.New(), ProjectID: &project, Kind: "shot_video"}
	in := filmVideoJob{ShotID: "c", ProviderModel: "dreamina-seedance-2-5-260628", Ratio: "9:16", Resolution: "1080p", Seconds: 5, Filmed: true, Transition: "angle", ReferencePrompt: "PROMPT", Refs: []filmRef{{Key: "hero.png", Label: "@A"}, {Key: "place.png", Label: "#B"}}, QueuedAt: time.Now()}
	doc := func(prev string) {
		raw, _ := json.Marshal(filmDocument{Shots: []filmShot{
			{ID: "a", Transition: "cut", Video: &filmVideo{Status: "succeeded", FrameKey: "a.png"}},
			{ID: "b", Transition: "angle", Video: &filmVideo{Status: prev, FrameKey: "b.png"}},
			{ID: "c", Transition: "angle", Video: &filmVideo{Status: "queued", JobID: job.ID.String()}},
		}})
		fake.episode = models.FilmEpisode{ProjectID: project, Document: raw}
	}
	run := func() filmVideoTask {
		t.Helper()
		job.Snapshot, _ = json.Marshal(in)
		job.Output = store.output
		if e := f.videoJob(context.Background(), job); e != nil {
			t.Fatal(e)
		}
		var task filmVideoTask
		_ = json.Unmarshal(store.output, &task)
		return task
	}
	images := func() string {
		out := []string{}
		for _, c := range ark.seen.Content[1:] {
			if c.Role != modelark.RoleReferenceImage {
				t.Fatalf("scene frames are references, never a first frame: %+v", c)
			}
			out = append(out, strings.TrimPrefix(c.URL, "https://media/"))
		}
		return strings.Join(out, ",")
	}

	doc("processing")
	if run(); ark.calls != 0 || store.waits != 1 {
		t.Fatalf("waits for the previous shot: calls=%d waits=%d", ark.calls, store.waits)
	}

	doc("succeeded")
	task := run()
	if got := images(); got != "hero.png,place.png,b.png,a.png" {
		t.Fatalf("images = %s", got)
	}
	for _, want := range []string{"PROMPT", "[Same set] Images 3 and 4 are not subjects", "Image 3 is the last moment of the previous shot", "Image 4 is from the scene's opening shot", "Only the camera has moved"} {
		if !strings.Contains(ark.seen.Content[0].Text, want) {
			t.Fatalf("prompt lacks %q: %s", want, ark.seen.Content[0].Text)
		}
	}
	if task.TaskID == "" || len(task.SetFrameKeys) != 2 {
		t.Fatalf("task = %+v", task)
	}

	// The provider refuses the frames: one more try without them, then a normal failure.
	ark.result = modelark.TaskResult{Status: modelark.ProviderStatusFailed, ErrorCode: "PROVIDER_IMAGE_REJECTED"}
	if task = run(); !task.Fallback || task.TaskID != "" {
		t.Fatalf("falls back once: %+v", task)
	}
	run()
	if got := images(); got != "hero.png,place.png" || ark.seen.Content[0].Text != "PROMPT" {
		t.Fatalf("fallback sends the plain references: %s", got)
	}
	run()
	if ark.calls != 2 || fake.finished[job.ID] != "failed" || !fake.refunded[job.ID] {
		t.Fatalf("a second refusal fails and refunds: calls=%d status=%s", ark.calls, fake.finished[job.ID])
	}

	// A previous shot without a clip does not block or fail the angle shot.
	store.output = nil
	doc("failed")
	run()
	if got := images(); got != "hero.png,place.png" {
		t.Fatalf("no clip, no frame: %s", got)
	}
}
