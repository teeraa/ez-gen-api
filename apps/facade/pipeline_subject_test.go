package facade

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

// Short Thai person words also describe animals; they only make a person when they come first, while
// clear person words (or "เป็น" + a short one) near the start still win over an animal nickname.
func TestDetectSubjectShortThaiWordsKeepAnimals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ spec, want string }{
		{"แมวสาวขนสีส้ม ตาสีเขียว", filmSubjectAnimal},
		{"แมวส้มอ้วนที่คนในบ้านรักมาก", filmSubjectAnimal},
		{"แมวเด็กตัวเล็ก ขนฟู", filmSubjectAnimal},
		{"หมาหนุ่มพันธุ์ชิบะ", filmSubjectAnimal},
		{"นกเป็นคนขี้อาย อายุ 25", filmSubjectHuman},
		{"นกเป็นผู้หญิงอายุ 25 ผมยาวสีดำ", filmSubjectHuman},
		{"คนขี่ม้าสีขาว", filmSubjectHuman},
	} {
		if got := filmDetectSubject(c.spec); got != c.want {
			t.Errorf("filmDetectSubject(%q) = %q, want %q", c.spec, got, c.want)
		}
	}
	if _, ok := filmFindSubject("ผมยาวสีดำ ใส่เสื้อยืดสีขาว"); ok {
		t.Fatal("no subject word must report not found")
	}
}

func TestPipelineResolveSubject(t *testing.T) {
	t.Parallel()
	if got := pipelineResolveSubject("animal", "Thai man, 30"); got != filmSubjectAnimal {
		t.Fatalf("the user's choice wins: %q", got)
	}
	if got := pipelineResolveSubject("", "", "ตัวละครสังเคราะห์", "แมวดำตาสีทอง"); got != filmSubjectAnimal {
		t.Fatalf("later texts are tried when earlier ones say nothing: %q", got)
	}
	if got := pipelineResolveSubject("", "", ""); got != filmSubjectHuman {
		t.Fatalf("nothing found is a person: %q", got)
	}
	legacy := pipelineSnapshot{}
	legacy.Request.CharacterPrompt = "แมวดำ"
	if legacy.subject() != filmSubjectAnimal {
		t.Fatal("a snapshot without a frozen subject detects it from the prompt")
	}
}

// A library cat has no character prompt in the request; its stored prompt decides the subject, so
// the video gets the animal treatment instead of the human one.
func TestPipelineLibraryCatStaysAnimal(t *testing.T) {
	f, m, _, video, user, in := pipelineFixture(t)
	id := seedLibraryCharacter(m, user)
	m.as[id.String()].Prompt = "แมวส้มอ้วน ขนฟู ตาสีเขียว"
	in.ReferenceImageID = ""
	in.CharacterAssetID = id.String()
	in.CharacterPrompt = ""
	out, err := f.Create(context.Background(), user, in)
	if err != nil || out.Subject != filmSubjectAnimal || out.SubjectChosen {
		t.Fatalf("library subject %+v %v", out, err)
	}
	runPipelineTicks(t, f, 4)
	if video.calls != 1 || video.seen.subject != filmSubjectAnimal {
		t.Fatalf("video subject %q", video.seen.subject)
	}
}

// A chosen subject reaches both the reference image and the video, whatever the prompt says.
func TestPipelineChosenSubjectReachesImageAndVideo(t *testing.T) {
	f, _, images, video, user, in := pipelineFixture(t)
	in.Subject = "animal"
	out, err := f.Create(context.Background(), user, in)
	if err != nil || out.Subject != filmSubjectAnimal || !out.SubjectChosen {
		t.Fatalf("chosen subject %+v %v", out, err)
	}
	runPipelineTicks(t, f, 6)
	if images.seen.Subject != filmSubjectAnimal || video.seen.subject != filmSubjectAnimal {
		t.Fatalf("image %q video %q", images.seen.Subject, video.seen.subject)
	}
	bad := in
	bad.Subject = "robot"
	bad.IdempotencyKey = uuid.NewString()
	if _, err = f.Create(context.Background(), user, bad); err == nil {
		t.Fatal("an unknown subject must be rejected")
	}
}

func pipelineVoiceFixtureRow(t *testing.T, user string, asset uuid.UUID, st pipelineVoiceState) *models.StudioPipeline {
	t.Helper()
	model, _ := modelark.ProviderModel("dreamina-seedance-2-0-fast-260128")
	snap := pipelineSnapshot{SourceMode: "library", Voice: &models.CharacterVoice{VoiceID: "v1", Emotion: "ปกติ"}, VideoModel: model}
	snap.Request.CharacterAssetID = asset.String()
	snap.Request.ScenePrompt = "ยิ้มทักทาย"
	snap.Request.Dialogue = "สวัสดีค่ะ"
	snap.Request.DurationSeconds = 5
	snap.Request.AspectRatio = "9:16"
	raw, _ := json.Marshal(snap)
	p := &models.StudioPipeline{Base: models.Base{ID: uuid.New()}, UserID: uuid.MustParse(user), IdempotencyKey: uuid.NewString(), Inputs: raw, Status: "queued", Stage: "video", CharacterAssetID: &asset}
	pipelineVoiceWrite(p, st)
	return p
}

// A native pipeline sends its line only as a voice sample and keeps the model's speech: no dub stage.
func TestPipelineNativeVoiceSendsSampleAndSkipsDub(t *testing.T) {
	f, m, _, video, user, _ := pipelineFixture(t)
	m.p = pipelineVoiceFixtureRow(t, user, uuid.New(), pipelineVoiceState{LineKey: "sample.mp3", Seconds: 1.8, Native: true})
	runPipelineTicks(t, f, 4)
	if video.seen.voiceSampleKey != "sample.mp3" || video.seen.dialogueAudioKey != "" {
		t.Fatalf("native video input sample=%q track=%q", video.seen.voiceSampleKey, video.seen.dialogueAudioKey)
	}
	if m.p.Status != "succeeded" || pipelineVoiceRead(m.p).DubbedKey != "" {
		t.Fatalf("native pipeline must finish without a dub: status=%s stage=%s", m.p.Status, m.p.Stage)
	}
}

// A pipeline made before native speech keeps its dub track and goes on to the dub stage.
func TestPipelineLegacyDubbedVoiceKeepsDubStage(t *testing.T) {
	f, m, _, video, user, _ := pipelineFixture(t)
	m.p = pipelineVoiceFixtureRow(t, user, uuid.New(), pipelineVoiceState{LineKey: "line.mp3", TrackKey: "dialogue.wav", Seconds: 1.8, At: 0.4})
	runPipelineTicks(t, f, 3)
	if video.seen.dialogueAudioKey != "dialogue.wav" || video.seen.voiceSampleKey != "" {
		t.Fatalf("legacy video input sample=%q track=%q", video.seen.voiceSampleKey, video.seen.dialogueAudioKey)
	}
	if m.p.Stage != "dub" {
		t.Fatalf("legacy pipeline must reach the dub stage, at %s (%s)", m.p.Stage, m.p.Status)
	}
}
