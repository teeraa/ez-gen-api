package facade_open_api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests/request_open_api"
	"github.com/google/uuid"
)

// voiceReuseStore serves List only; the reuse lookup needs nothing else.
type voiceReuseStore struct {
	pipelineStore
	rows []models.StudioPipeline
}

func (s voiceReuseStore) List(context.Context, string, int, int) ([]models.StudioPipeline, int64, error) {
	return s.rows, int64(len(s.rows)), nil
}

func voiceReuseSnapshot(dialogue string, seconds int, voice string, speed float64) pipelineSnapshot {
	return pipelineSnapshot{
		Request: req.CreatePipelineRequest{ScenePrompt: "ฉาก", Dialogue: dialogue, DurationSeconds: seconds},
		Voice:   &models.CharacterVoice{VoiceID: voice, Emotion: "ปกติ", Speed: speed},
	}
}

func voiceReuseRow(t *testing.T, user uuid.UUID, snap pipelineSnapshot, st pipelineVoiceState) models.StudioPipeline {
	t.Helper()
	p := models.StudioPipeline{UserID: user}
	p.ID = uuid.New()
	raw, e := json.Marshal(snap)
	if e != nil {
		t.Fatal(e)
	}
	p.Inputs = raw
	pipelineVoiceWrite(&p, st)
	return p
}

func TestPipelineReusesDubbedLineOfSameLineAndVoice(t *testing.T) {
	user := uuid.New()
	done := pipelineVoiceState{LineKey: "old-line.mp3", TrackKey: "old-dialogue.wav", Seconds: 2.4, At: 0.6}
	store := voiceReuseStore{rows: []models.StudioPipeline{
		// Another clip length, another voice, a line never spoken, then the match.
		voiceReuseRow(t, user, voiceReuseSnapshot("สวัสดีค่ะ", 8, "v1", 1), done),
		voiceReuseRow(t, user, voiceReuseSnapshot("สวัสดีค่ะ", 5, "v2", 1), done),
		voiceReuseRow(t, user, voiceReuseSnapshot("สวัสดีค่ะ", 5, "v1", 1), pipelineVoiceState{}),
		voiceReuseRow(t, user, voiceReuseSnapshot(" สวัสดีค่ะ ", 5, "v1", 1), done),
	}}
	f := &PipelineFacade{store: store}
	p := &models.StudioPipeline{UserID: user}
	p.ID = uuid.New()

	got := f.reusableVoice(context.Background(), p, voiceReuseSnapshot("สวัสดีค่ะ", 5, "v1", 1))
	if got == nil || got.LineKey != "old-line.mp3" || got.TrackKey != "old-dialogue.wav" || got.At != 0.6 {
		t.Fatalf("reused %+v", got)
	}
	if f.reusableVoice(context.Background(), p, voiceReuseSnapshot("สวัสดีค่ะ", 5, "v1", 1.2)) != nil {
		t.Fatal("a different speed must speak the line again")
	}
	if f.reusableVoice(context.Background(), p, voiceReuseSnapshot("ลาก่อน", 5, "v1", 1)) != nil {
		t.Fatal("a different line must be spoken again")
	}
}
