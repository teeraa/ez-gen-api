package facade

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

type filmToneVoices struct {
	filmFakeVoices
	audio []byte
}

func (v *filmToneVoices) SpeakLineAs(context.Context, string, models.CharacterVoice, string, string, []byte) ([]byte, error) {
	return v.audio, nil
}

// A clip whose scene sound was cut to silence for its first take gets it back with a new take.
func TestFilmRedubFillsTheHolesUnderTheVoice(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		if b, e := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, b)
		}
	}
	clip, line := filepath.Join(dir, "c.mp4"), filepath.Join(dir, "l.mp3")
	run("-f", "lavfi", "-i", "color=s=64x64:d=6:r=24", "-f", "lavfi", "-i", "anoisesrc=d=6:c=pink:a=0.03:r=48000:seed=3", "-af", "volume='1-between(t,2,3.5)':eval=frame", "-c:v", "libx264", "-c:a", "aac", clip)
	run("-f", "lavfi", "-i", "sine=f=220:d=2.4:r=48000", "-af", "volume=2", line)
	data, _ := os.ReadFile(clip)
	voice, _ := os.ReadFile(line)
	project := uuid.New()
	job := models.FilmJob{ID: uuid.New(), Kind: "shot_redub", ProjectID: &project}
	speaker := uuid.NewString()
	in := filmRedubJob{ShotID: uuid.NewString(), RawKey: "old-raw.mp4", VoiceHash: "h", Seconds: 6, Ambience: true, QueuedAt: time.Now(),
		Voices: []filmVoiceLine{{SpeakerID: speaker, Text: "x", At: 2, Voice: models.CharacterVoice{VoiceID: "v"}}}}
	job.Snapshot, _ = json.Marshal(in)
	d := filmDocument{Shots: []filmShot{{ID: in.ShotID, Seconds: 6, Video: &filmVideo{Status: "succeeded", ClipKey: "c", RawKey: in.RawKey, Ambience: true, Redub: &filmRedub{Status: "queued", JobID: job.ID.String()}}}}}
	store := &filmFakeStore{finished: map[uuid.UUID]string{}, refunded: map[uuid.UUID]bool{}}
	if e := filmEncode(&store.episode, &d); e != nil {
		t.Fatal(e)
	}
	media := &filmFakeMedia{uploads: map[string][]byte{}}
	f := &FilmFacade{store: store, storage: media, voices: &filmToneVoices{audio: voice}}
	f.options.Processor = &filmFakeMixer{}
	f.options.VideoFetch = func(context.Context, string) ([]byte, string, error) { return data, "video/mp4", nil }
	if e := f.redubJob(context.Background(), &job); e != nil || store.finished[job.ID] != "succeeded" {
		t.Fatal(e, store.finished)
	}
	got, _ := filmDecode(&store.episode)
	v := got.Shots[0].Video
	raw := media.uploads[v.RawKey]
	if v.RawKey == in.RawKey || !strings.HasSuffix(v.RawKey, "-raw.mp4") || len(raw) == 0 || v.Redub != nil {
		t.Fatalf("the new take has its own scene sound: %+v", v)
	}
	out := filepath.Join(dir, "raw.mp4")
	_ = os.WriteFile(out, raw, 0o600)
	db, e := videoprocessing.AudioEnvelope(context.Background(), out, 0.1)
	if e != nil {
		t.Fatal(e)
	}
	for i := 2; i < 57 && i < len(db); i++ {
		if db[i] < -58 {
			t.Errorf("silent at %.1fs (%.0f dB)", float64(i)/10, db[i])
		}
	}
}
