package facade

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

func TestFilmGuidePromptHasTheLinesSaidAloud(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmShot{ID: "s", Seconds: 8, Transition: "continue", CharacterIDs: []string{hero}, LocationID: camp, Action: "He speaks.", Dialogue: []filmLine{{SpeakerID: hero, Line: "พ่อผมยืมเงิน", At: 0.8}}}
	b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "cinematic", Filmed: true, Dubbed: map[string]bool{hero: true}, Guide: true}
	p := filmContinuePrompt(b)
	for _, want := range []string{"really say their lines aloud", "(starting at 0.8 s) says", "พ่อผมยืมเงิน"} {
		if !strings.Contains(p, want) {
			t.Errorf("guide prompt lacks %q", want)
		}
	}
	for _, bad := range []string{"generate NO voice", "no audible human speech", "audio 1", "Audio 1"} {
		if strings.Contains(p, bad) {
			t.Errorf("guide prompt must not say %q", bad)
		}
	}
	if strings.Count(p, "พ่อผมยืมเงิน") != 1 {
		t.Error("the line is written once")
	}
	if got := filmGuideTiming([]filmDubLine{{At: 0.8, Seconds: 3}}, 8); !strings.Contains(got, "line 1 from 0.8 to 3.8 s") || strings.Contains(got, "audio 1") {
		t.Errorf("timing = %s", got)
	}
}

func TestFilmSpeechStartPicksTheNearestStretch(t *testing.T) {
	t.Parallel()
	speech := []videoprocessing.DuckSpan{{From: 0.3, To: 2}, {From: 4.6, To: 7}}
	if at, ok := filmSpeechStart(speech, 0.8, 0, 3); !ok || at < 0.39 || at > 0.41 {
		t.Errorf("first line at %.2f %t", at, ok)
	}
	if at, ok := filmSpeechStart(speech, 5, 3.4, 6.5); !ok || at < 4.69 || at > 4.71 {
		t.Errorf("second line at %.2f %t", at, ok)
	}
	if _, ok := filmSpeechStart(speech, 9, 8, 9.5); ok {
		t.Error("no speech in the window keeps the planned place")
	}
}

func TestFilmContinuedDialogueShotIsSpokenOnTheFirstFrame(t *testing.T) {
	t.Parallel()
	for _, guide := range []bool{true, false} {
		fake := &filmFakeStore{finished: map[uuid.UUID]string{}, refunded: map[uuid.UUID]bool{}}
		fake.project.ID = uuid.New()
		store, ark := &filmSetStore{filmFakeStore: fake}, &filmSetArk{}
		f := NewFilmFacade(store, &filmFakeMedia{uploads: map[string][]byte{}}, nil, ark, filmSetFetcher{}, FilmOptions{VideoEnabled: true})
		project := fake.project.ID
		job := &models.FilmJob{ID: uuid.New(), UserID: uuid.New(), ProjectID: &project, Kind: "shot_video"}
		raw, _ := json.Marshal(filmDocument{Shots: []filmShot{
			{ID: "a", Transition: "cut", Video: &filmVideo{Status: "succeeded", FrameKey: "a.png"}},
			{ID: "b", Transition: "continue", Video: &filmVideo{Status: "queued", JobID: job.ID.String()}},
		}})
		fake.episode = models.FilmEpisode{ProjectID: project, Document: raw}
		job.Snapshot, _ = json.Marshal(filmVideoJob{ShotID: "b", PrevShotID: "a", ProviderModel: "dreamina-seedance-2-5-260628", Ratio: "9:16", Resolution: "1080p", Seconds: 8, Transition: "continue", ContinuePrompt: "PROMPT", QueuedAt: time.Now(),
			DubOver: true, Guide: guide, Voices: []filmVoiceLine{{}}, Lines: []filmDubLine{{SpeakerID: "x", At: 0.8, Seconds: 3}}})
		if e := f.videoJob(context.Background(), job); e != nil {
			t.Fatal(e)
		}
		if len(ark.seen.Content) != 2 || ark.seen.Content[1].Role != modelark.RoleFirstFrame {
			t.Fatalf("only the first frame is sent: %+v", ark.seen.Content)
		}
		if ark.seen.GenerateAudio != guide || ark.seen.NoAudio == guide {
			t.Errorf("guide=%t: generateAudio=%t noAudio=%t", guide, ark.seen.GenerateAudio, ark.seen.NoAudio)
		}
		if strings.Contains(ark.seen.Content[0].Text, "of audio 1") == guide {
			t.Errorf("guide=%t: timing text: %s", guide, ark.seen.Content[0].Text)
		}
	}
}
