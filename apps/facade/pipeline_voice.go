package facade

// สร้างวิดีโอ (studio pipeline) dialogue, spoken the way films speak it (native speech,
// film_worker.go): the line is first spoken with the chosen Voice-menu voice (seed-audio) and sent
// to the video model only as a voice sample (reference audio 1); the model speaks the line itself
// in that timbre and its own audio is kept, so lips and words come from one model.
// Stages: [image → save_character →] voice → video → save_video.
//
// Pipelines made before native speech (voice state without Native) keep the old voice-first dub:
// the line, fitted to the clip, was the dialogue track the video lip-synced to, and the dub stage
// mixed it over the muted clip. That left lips and the pasted line out of time, so new pipelines
// never take it; it stays only so those older pipelines can finish or retry.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

// pipelineVoiceService resolves and speaks Voice-menu voices (implemented by VoiceFacade).
type pipelineVoiceService interface {
	characterVoiceResolver
	SpeakLine(ctx context.Context, userID string, v models.CharacterVoice, text, delivery string) ([]byte, error)
	// available reports whether seed-audio is configured (BYTEPLUS_VOICE_API_KEY).
	available() bool
}

// PipelineVoiceOptions turns on dubbing for the studio pipeline. All fields are required.
type PipelineVoiceOptions struct {
	Voices    pipelineVoiceService
	Processor videoprocessing.VideoProcessor
	// FetchVideo and FetchAudio download stored media from a signed URL.
	FetchVideo func(context.Context, string) ([]byte, string, error)
	FetchAudio func(context.Context, string) ([]byte, string, error)
}

// WithVoice enables dubbing pipeline dialogue with a Voice-menu voice.
func (f *PipelineFacade) WithVoice(o PipelineVoiceOptions) *PipelineFacade {
	f.voice = o
	return f
}

func (f *PipelineFacade) voiceAvailable() bool {
	o := f.voice
	return o.Voices != nil && o.Voices.available() && o.Processor != nil && o.FetchVideo != nil && o.FetchAudio != nil && f.storage != nil
}

// pipelineVoiceModel reports whether a video model can lip-sync to reference audio
// (Seedance 2.x with native audio and reference images).
func pipelineVoiceModel(m modelark.ModelConfig) bool {
	return m.SupportsAudio && m.SupportsRefImage && strings.Contains(m.ProviderModelID, "seedance-2")
}

// pipelineWantsVoice is true when the request names a voice (an empty object means none).
func pipelineWantsVoice(v *models.CharacterVoice) bool { return v != nil && v.VoiceID != "" }

// pipelineVoiceState is stored in studio_pipelines.voice.
type pipelineVoiceState struct {
	// Attempt numbers voice generations; a failed one is refunded and the next retry charges anew.
	Attempt int `json:"attempt,omitempty"`
	// LineKey is the treated line (MP3); At and Seconds place it in the clip.
	LineKey string  `json:"lineKey,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
	At      float64 `json:"at,omitempty"`
	// TrackKey is the dialogue track (the line at its time on silence as long as the clip),
	// sent to the video model as reference audio.
	TrackKey string `json:"trackKey,omitempty"`
	// DubbedKey is the finished clip with the line mixed in; it becomes the Library video.
	DubbedKey string `json:"dubbedKey,omitempty"`
	// Native: LineKey is only a voice sample and the video model speaks the line (no track, no dub).
	Native bool `json:"native,omitempty"`
	// Gender is the gender heard in the voice sample (pitch), named in the video prompt.
	Gender string `json:"gender,omitempty"`
}

// dubbed reports whether the pipeline mixes its line over the clip (pipelines from before native speech).
func (s pipelineVoiceState) dubbed() bool { return !s.Native && s.TrackKey != "" }

func pipelineVoiceRead(p *models.StudioPipeline) pipelineVoiceState {
	var s pipelineVoiceState
	if len(p.Voice) > 0 {
		_ = json.Unmarshal(p.Voice, &s)
	}
	return s
}

func pipelineVoiceWrite(p *models.StudioPipeline, s pipelineVoiceState) {
	p.Voice, _ = json.Marshal(s)
}

// pipelineVoiceFail stops the pipeline at its current stage; the user can retry it.
func pipelineVoiceFail(p *models.StudioPipeline, code, message string) error {
	p.Status = "failed"
	p.FailureCode = &code
	p.FailureMessage = &message
	return nil
}

// pipelineVoiceNote is the performance note the voice model gets (never read aloud).
func pipelineVoiceNote(scene string) string {
	note := "On-camera dialogue in a live-action scene: natural and unhurried, real breaths, spoken to someone in the scene, never a narrator, announcer or advertisement read. No music."
	if s := strings.TrimSpace(scene); s != "" {
		note += " Scene: " + directorTruncate(s, 220)
	}
	return note
}

// speakVoice is the voice stage: it charges the voice, speaks the line once as the character's
// voice sample, stores it and moves on to the video.
func (f *PipelineFacade) speakVoice(c context.Context, p *models.StudioPipeline, frozen pipelineSnapshot) error {
	st := pipelineVoiceRead(p)
	if st.TrackKey != "" || (st.Native && st.LineKey != "") {
		p.Stage = "video"
		return nil
	}
	if !f.voiceAvailable() {
		return pipelineVoiceFail(p, "VOICE_UNAVAILABLE", "ระบบเสียงพากย์ยังไม่พร้อมใช้งาน กรุณาลองใหม่ภายหลัง")
	}
	// Same line in the same voice as an earlier video: reuse its voice sample instead of speaking
	// (and charging) it again.
	if prev := f.reusableVoice(c, p, frozen); prev != nil {
		st.LineKey, st.Seconds, st.Native, st.Gender = prev.LineKey, prev.Seconds, true, prev.Gender
		pipelineVoiceWrite(p, st)
		log.Printf("pipeline: id=%s reuses the voice sample of an earlier video", p.ID)
		p.Stage = "video"
		return nil
	}
	in, user := frozen.Request, p.UserID.String()
	ref := pipelineKey(p, fmt.Sprintf("voice:%d", st.Attempt))
	if e := chargePoints(c, user, pointFeatureVoice, ref, pointPrices.Voice); e != nil {
		return e
	}
	fail := func(code, message string, cause error) error {
		log.Printf("pipeline: id=%s voice attempt %d failed: %v", p.ID, st.Attempt, cause)
		refundPoints(context.WithoutCancel(c), user, pointFeatureVoice, ref)
		st.Attempt++
		pipelineVoiceWrite(p, st)
		return pipelineVoiceFail(p, code, message)
	}
	dir, e := os.MkdirTemp("", "pipeline-voice-*")
	if e != nil {
		return fail("VOICE_FAILED", "สร้างเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่", e)
	}
	defer os.RemoveAll(dir)
	path, seconds, gender, e := f.speakSample(c, user, *frozen.Voice, in.Dialogue, pipelineVoiceNote(in.ScenePrompt), dir)
	switch {
	case errors.Is(e, ErrValidation):
		return fail("VOICE_NOT_FOUND", "ไม่พบเสียงที่เลือก (อาจถูกลบไปแล้ว) กรุณาเลือกเสียงใหม่แล้วสร้างคำขอใหม่", e)
	case errors.Is(e, ErrVoiceRejected):
		return fail("VOICE_REJECTED", "ระบบเสียงไม่รับบทพูดหรือเสียงนี้ กรุณาปรับบทพูดหรือเปลี่ยนเสียงแล้วสร้างคำขอใหม่", e)
	case errors.Is(e, ErrVoiceNotGranted), errors.Is(e, ErrVoiceUnavailable):
		return fail("VOICE_UNAVAILABLE", "ระบบเสียงพากย์ยังไม่พร้อมใช้งาน กรุณาลองใหม่ภายหลัง", e)
	case e != nil:
		return fail("VOICE_FAILED", "สร้างเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่", e)
	}
	line, e := os.ReadFile(path)
	if e != nil {
		return fail("VOICE_FAILED", "สร้างเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่", e)
	}
	key := fmt.Sprintf("studio-pipelines/%s/%s/voice-%d-sample.mp3", user, p.ID, st.Attempt)
	if e = f.storage.Upload(c, key, line, "audio/mpeg"); e != nil {
		return fail("VOICE_FAILED", "บันทึกเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่", e)
	}
	st.LineKey, st.Seconds, st.At, st.TrackKey, st.Native, st.Gender = key, seconds, 0, "", true, gender
	if in.DurationSeconds > 0 && seconds > float64(in.DurationSeconds)-0.5 {
		// The model speaks at its own (usually quicker) pace, so the clip is still made; the line may be rushed or cut.
		log.Printf("pipeline: id=%s voice sample %.1fs is about as long as the %ds clip", p.ID, seconds, in.DurationSeconds)
	}
	pipelineVoiceWrite(p, st)
	p.Stage = "video"
	return nil
}

// speakSample speaks the line once with the production-sound treatment, at its own pace: it is only
// a sample of the voice (the video model speaks the line), so it is never sped up to fit the clip.
// Its length times the end of the speech and its pitch gives the speaker's gender for the prompt
// (0 and "" when ffmpeg cannot tell).
func (f *PipelineFacade) speakSample(c context.Context, user string, v models.CharacterVoice, text, note, dir string) (string, float64, string, error) {
	audio, e := f.voice.Voices.SpeakLine(c, user, v, text, note)
	if e != nil {
		return "", 0, "", e
	}
	raw := filepath.Join(dir, "line-raw.mp3")
	if e = os.WriteFile(raw, audio, 0o600); e != nil {
		return "", 0, "", e
	}
	out := filepath.Join(dir, "line.mp3")
	if e = videoprocessing.TreatDialogueFile(c, raw, out, 1); e != nil {
		// Without ffmpeg filters the raw take is used as it is.
		log.Printf("pipeline: dialogue treatment skipped: %v", e)
		out = raw
	}
	d, e := videoprocessing.AudioDuration(c, out)
	if e != nil {
		// The length is informational only; the sample is still usable.
		log.Printf("pipeline: voice sample length unknown: %v", e)
		d = 0
	}
	gender := ""
	if hz, e := pipelineSamplePitch(c, out); e == nil {
		gender = videoprocessing.PitchGender(hz)
	} else {
		log.Printf("pipeline: voice sample pitch unknown: %v", e)
	}
	return out, math.Round(d*1000) / 1000, gender, nil
}

// pipelineSamplePitch measures a voice sample's median pitch; a variable so tests need no ffmpeg.
var pipelineSamplePitch = videoprocessing.MedianPitch

// pipelineVoiceLookback is how many of the user's latest pipelines are searched for a line to reuse.
const pipelineVoiceLookback = 30

// pipelineSameLine reports whether two pipelines speak the same line with the same voice
// settings, so one's voice sample serves the other unchanged (a sample does not depend on the
// clip length).
func pipelineSameLine(a, b pipelineSnapshot) bool {
	if a.Voice == nil || b.Voice == nil || strings.TrimSpace(a.Request.Dialogue) == "" {
		return false
	}
	va, vb := *a.Voice, *b.Voice
	return strings.TrimSpace(a.Request.Dialogue) == strings.TrimSpace(b.Request.Dialogue) &&
		va.VoiceID == vb.VoiceID && va.Emotion == vb.Emotion && va.Speed == vb.Speed && va.Pitch == vb.Pitch
}

// reusableVoice finds a stored voice sample among the user's recent pipelines that this one can
// use as it is; nil when there is none (or the lookup fails: then the line is simply spoken).
// Only native samples qualify: an older dubbed line may have been sped up to fit its clip.
func (f *PipelineFacade) reusableVoice(c context.Context, p *models.StudioPipeline, frozen pipelineSnapshot) *pipelineVoiceState {
	rows, _, e := f.store.List(c, p.UserID.String(), 1, pipelineVoiceLookback)
	if e != nil {
		return nil
	}
	for i := range rows {
		old := &rows[i]
		if old.ID == p.ID {
			continue
		}
		st := pipelineVoiceRead(old)
		if !st.Native || st.LineKey == "" {
			continue
		}
		var prev pipelineSnapshot
		if json.Unmarshal(old.Inputs, &prev) != nil || !pipelineSameLine(prev, frozen) {
			continue
		}
		return &st
	}
	return nil
}

// dubVideo is the dub stage of pipelines made before native speech: the stored line is mixed over
// the finished clip (clip audio muted, room tone under it) and the result is stored for the Library.
func (f *PipelineFacade) dubVideo(c context.Context, p *models.StudioPipeline, frozen pipelineSnapshot) error {
	st := pipelineVoiceRead(p)
	if st.DubbedKey != "" {
		p.Stage = "save_video"
		return nil
	}
	fail := func(e error) error {
		log.Printf("pipeline: id=%s dub failed: %v", p.ID, e)
		return pipelineVoiceFail(p, "DUB_FAILED", "ผสมเสียงพากย์ลงวิดีโอไม่สำเร็จ กดลองอีกครั้งเพื่อผสมใหม่ (ไม่สร้างวิดีโอใหม่)")
	}
	if !f.voiceAvailable() || st.LineKey == "" || p.VideoJobID == nil {
		return fail(errors.New("dubbing not configured or no line"))
	}
	user := p.UserID.String()
	j, e := f.reader.FindByID(c, p.VideoJobID.String(), user)
	if e != nil {
		return e
	}
	if j.Status != models.JobStatusSucceeded || j.OutputMediaKey == nil || !durableKey(*j.OutputMediaKey) {
		return fail(errors.New("video output not stored"))
	}
	dir, e := os.MkdirTemp("", "pipeline-dub-*")
	if e != nil {
		return fail(e)
	}
	defer os.RemoveAll(dir)
	download := func(key, name string, fetch func(context.Context, string) ([]byte, string, error)) (string, error) {
		u, _, e := f.storage.SignedURL(c, key, 30*time.Minute)
		if e != nil {
			return "", e
		}
		data, _, e := fetch(c, u)
		if e != nil {
			return "", e
		}
		path := filepath.Join(dir, name)
		return path, os.WriteFile(path, data, 0o600)
	}
	clipPath, e := download(*j.OutputMediaKey, "clip.mp4", f.voice.FetchVideo)
	if e != nil {
		return fail(e)
	}
	linePath, e := download(st.LineKey, "line.mp3", f.voice.FetchAudio)
	if e != nil {
		return fail(e)
	}
	length, e := videoprocessing.MediaDuration(c, clipPath)
	if e != nil || length <= 0 {
		return fail(fmt.Errorf("clip length: %v", e))
	}
	// The mixer rejects a track whose TrimEnd passes the file's own length ("audio track 0 invalid
	// source"), so the line is placed by the length of the file actually downloaded, not only by
	// the length stored when it was spoken.
	lineLength, e := videoprocessing.AudioDuration(c, linePath)
	if e != nil || lineLength <= 0 {
		return fail(fmt.Errorf("line %s unreadable (stored %.3fs): %v", st.LineKey, st.Seconds, e))
	}
	tracks := []videoprocessing.AudioTrack{}
	if st.At < length-0.05 {
		seconds := math.Min(math.Min(st.Seconds, lineLength-0.01), length-st.At)
		tracks = append(tracks, videoprocessing.AudioTrack{Path: linePath, TrimEnd: seconds, At: st.At, Volume: 1, FadeOut: math.Min(0.08, seconds/4)})
	}
	// The clip's own sound is muted (the model may still voice the line), so a quiet room tone
	// keeps the clip from dropping into digital silence around the line.
	tone := filepath.Join(dir, "room-tone.wav")
	if e = os.WriteFile(tone, filmRoomTone(length, filmRoomToneDb), 0o600); e == nil {
		tracks = append(tracks, videoprocessing.AudioTrack{Path: tone, TrimEnd: length, Volume: 1, FadeIn: 0.05, FadeOut: 0.05})
	}
	in := frozen.Request
	resolution := "720p"
	if modelark.QualityToResolution(in.Quality) == "1080p" && !in.Draft {
		resolution = "1080p"
	}
	muted := filmDubClipVolume
	data, e := f.voice.Processor.Merge(c, videoprocessing.MergeRequest{
		Clips: []videoprocessing.Clip{{Path: clipPath, Volume: &muted}}, OutputResolution: resolution, OutputAspectRatio: in.AspectRatio,
		AudioVolume: 1, AudioTracks: tracks,
	})
	if e != nil || len(data) == 0 {
		return fail(fmt.Errorf("mix: %v", e))
	}
	key := fmt.Sprintf("studio-pipelines/%s/%s/dubbed-%s.mp4", user, p.ID, j.ID)
	if e = f.storage.Upload(c, key, data, "video/mp4"); e != nil {
		return fail(e)
	}
	st.DubbedKey = key
	pipelineVoiceWrite(p, st)
	p.Stage = "save_video"
	return nil
}
