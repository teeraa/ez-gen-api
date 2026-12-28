package facade

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/promptcompiler"
	"github.com/google/uuid"
)

// fakeMarketplaceJobs records job requests and replays the same job for a repeated idempotency key,
// as the real job facade does.
type fakeMarketplaceJobs struct {
	inputs []CreateJobInput
	byKey  map[string]string
	jobs   map[string]*dto.JobDTO
}

func newFakeMarketplaceJobs() *fakeMarketplaceJobs {
	return &fakeMarketplaceJobs{byKey: map[string]string{}, jobs: map[string]*dto.JobDTO{}}
}

func (j *fakeMarketplaceJobs) CreateJob(_ context.Context, _ string, in CreateJobInput) (*dto.CreateJobResponseDTO, error) {
	if id, ok := j.byKey[*in.IdempotencyKey]; ok {
		return &dto.CreateJobResponseDTO{JobID: id}, nil
	}
	j.inputs = append(j.inputs, in)
	id := uuid.NewString()
	j.byKey[*in.IdempotencyKey] = id
	j.jobs[id] = &dto.JobDTO{JobID: id, Status: "queued", IsDraft: in.Draft}
	return &dto.CreateJobResponseDTO{JobID: id}, nil
}

func (j *fakeMarketplaceJobs) GetJob(_ context.Context, id, _ string) (*dto.JobDTO, error) {
	if job, ok := j.jobs[id]; ok {
		return job, nil
	}
	return nil, ErrNotFound
}

// fakePromoVoices stands in for the Voice menu (seed-audio) and storage.
type fakePromoVoices struct {
	spoken   []string
	note     string
	uploads  map[string][]byte
	speakErr error
}

func (v *fakePromoVoices) ResolveCharacterVoice(_ context.Context, _ string, in req.CharacterVoiceRequest) (*models.CharacterVoice, error) {
	if in.VoiceID == "missing" {
		return nil, ErrValidation
	}
	return &models.CharacterVoice{VoiceID: in.VoiceID, VoiceName: "นารา", Kind: "preset"}, nil
}

func (v *fakePromoVoices) SpeakLine(_ context.Context, _ string, _ models.CharacterVoice, text, delivery string) ([]byte, error) {
	if v.speakErr != nil {
		return nil, v.speakErr
	}
	v.spoken, v.note = append(v.spoken, text), delivery
	return []byte("mp3"), nil
}

func (v *fakePromoVoices) available() bool { return true }

func (v *fakePromoVoices) VoiceGender(_ context.Context, _ string, cv models.CharacterVoice) string {
	return map[string]string{"krit": "male", "nara": "female"}[cv.VoiceID]
}

func (v *fakePromoVoices) Upload(_ context.Context, key string, data []byte, _ string) error {
	v.uploads[key] = data
	return nil
}

func newPromoFixture(t *testing.T) (*marketplaceFixture, *fakeMarketplaceJobs, *dto.MarketplaceProductDTO) {
	t.Helper()
	fx := newMarketplaceFixture()
	jobs := newFakeMarketplaceJobs()
	fx.facade.options.Jobs = jobs
	voices := &fakePromoVoices{uploads: map[string][]byte{}}
	fx.facade.options.Voice = MarketplaceVoiceOptions{Voices: voices, Storage: voices}
	track := promoVoiceTrack
	promoVoiceTrack = func(_ context.Context, take promoVoiceTake, _ int) ([]byte, error) {
		return append([]byte("track-"), take.Audio...), nil
	}
	t.Cleanup(func() { promoVoiceTrack = track })
	shopID, _ := fx.shopAndProduct(t)
	a, b := fx.upload(t, "image/png"), fx.upload(t, "image/jpeg")
	p, err := fx.facade.CreateProduct(context.Background(), shopID, fx.user, MarketplaceProductInput{Name: "ขวดน้ำเก็บความเย็น", SellingPoints: "เย็นนาน 24 ชม.", ImageUploadIDs: []string{a, b}})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	return fx, jobs, p
}

func TestMarketplacePromoClipUsesProductPhotosAsReferences(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	extra := fx.upload(t, "image/webp")
	in := MarketplacePromoClipInput{Style: "showcase", Scene: "ช็อต 1: ขวดหมุนบนโต๊ะ", Voiceover: "เย็นทั้งวัน กดตะกร้าเลย", Voice: &req.CharacterVoiceRequest{VoiceID: "nara"},
		Actor: "human", ActorDescription: "สาวออฟฟิศ",
		ImageIDs: []string{p.Images[1].ID, p.Images[0].ID}, UploadIDs: []string{extra}, Draft: true, IdempotencyKey: uuid.NewString()}
	c, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in)
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	if len(jobs.inputs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs.inputs))
	}
	job := jobs.inputs[0]
	want := []string{"uploads/" + p.Images[1].ID, "uploads/" + p.Images[0].ID, "uploads/" + extra}
	if strings.Join(job.productRefKeys, ",") != strings.Join(want, ",") {
		t.Fatalf("reference order: got %v want %v", job.productRefKeys, want)
	}
	if job.subject != promptcompiler.SubjectProduct || job.Mode != "image_image" || job.ModelID != marketplacePromoModel || !job.Draft || job.AspectRatio != "9:16" || job.DurationSeconds != 15 || job.Quality != "standard" {
		t.Fatalf("unexpected job input: %+v", job)
	}
	// The narrator is mixed in afterwards, so the words themselves stay out of the prompt.
	if strings.Contains(job.Prompt, "เย็นทั้งวัน กดตะกร้าเลย") || !strings.Contains(job.Prompt, "ช็อต 1: ขวดหมุนบนโต๊ะ") ||
		!strings.Contains(job.Prompt, "A finished Thai voice-over is added afterwards") || strings.Contains(job.Prompt, "Audio 1") || !strings.Contains(job.Prompt, `Real use`) || !strings.Contains(job.Prompt, `"สาวออฟฟิศ"`) {
		t.Fatalf("prompt misses scene, voice-over, speech-free audio or real use: %s", job.Prompt)
	}
	// A narrator's voice-over is spoken once with the chosen voice and mixed over the clip as it is.
	if job.voiceOverlayKey == "" || job.voiceSampleKey != "" || job.voiceOverlayAt != promoVoiceOverlayAt || job.Dialogue != "" || c.Clip.Voice == nil || c.Clip.Voice.VoiceName != "นารา" || c.Clip.Actor != "human" {
		t.Fatalf("voice-over not wired: overlay=%q sample=%q dialogue=%q clip=%+v", job.voiceOverlayKey, job.voiceSampleKey, job.Dialogue, c.Clip)
	}
	if c.Kind != "promo_video" || c.RefType != "video_job" || c.Clip == nil || c.Clip.JobID != *c.RefID || c.Clip.ImageCount != 3 || len(c.Clip.ImageIDs) != 2 || c.Clip.ImageIDs[0] != p.Images[1].ID || c.Clip.Style != "showcase" {
		t.Fatalf("unexpected content: %+v clip=%+v", c, c.Clip)
	}

	// A retry with the same key is the same clip, not a second job, voice or content.
	again, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in)
	if err != nil || again.ID != c.ID || len(jobs.inputs) != 1 || len(fx.repo.contents) != 1 || len(fx.facade.options.Voice.Voices.(*fakePromoVoices).spoken) != 1 {
		t.Fatalf("replay made a new clip: %v %+v jobs=%d contents=%d", err, again, len(jobs.inputs), len(fx.repo.contents))
	}
}

func TestMarketplacePromoClipValidation(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	base := func() MarketplacePromoClipInput {
		return MarketplacePromoClipInput{Style: "unboxing", Scene: "แกะกล่อง", ImageIDs: []string{p.Images[0].ID}, IdempotencyKey: uuid.NewString()}
	}
	cases := map[string]func(*MarketplacePromoClipInput){
		"no images":       func(in *MarketplacePromoClipInput) { in.ImageIDs = nil },
		"unknown image":   func(in *MarketplacePromoClipInput) { in.ImageIDs = []string{uuid.NewString()} },
		"duplicate image": func(in *MarketplacePromoClipInput) { in.ImageIDs = []string{p.Images[0].ID, p.Images[0].ID} },
		"unknown style":   func(in *MarketplacePromoClipInput) { in.Style = "anime" },
		"blank scene":     func(in *MarketplacePromoClipInput) { in.Scene = "  " },
		"bad ratio":       func(in *MarketplacePromoClipInput) { in.AspectRatio = "4:3" },
		"too long":        func(in *MarketplacePromoClipInput) { in.DurationSeconds = 31 },
		"too many images": func(in *MarketplacePromoClipInput) {
			in.UploadIDs = []string{fx.upload(t, "image/png"), fx.upload(t, "image/png"), fx.upload(t, "image/png"), fx.upload(t, "image/png"), fx.upload(t, "image/png"), fx.upload(t, "image/png")}
		},
		"bad idempotency": func(in *MarketplacePromoClipInput) { in.IdempotencyKey = "x" },
		"unknown actor":   func(in *MarketplacePromoClipInput) { in.Actor = "robot" },
		"unknown voice": func(in *MarketplacePromoClipInput) {
			in.Voiceover = "สวัสดี"
			in.Voice = &req.CharacterVoiceRequest{VoiceID: "missing"}
		},
		"other user upload": func(in *MarketplacePromoClipInput) { in.UploadIDs = []string{uuid.NewString()} },
	}
	for name, mutate := range cases {
		in := base()
		mutate(&in)
		if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); !errors.Is(err, ErrValidation) {
			t.Fatalf("%s: want ErrValidation, got %v", name, err)
		}
	}
	noVoice := base()
	noVoice.Voiceover = "สวัสดี"
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, noVoice); !errors.Is(err, ErrMarketplaceVoiceRequired) {
		t.Fatalf("voice-over without a voice: want ErrMarketplaceVoiceRequired, got %v", err)
	}
	failing := base()
	failing.Voiceover, failing.Voice = "สวัสดี", &req.CharacterVoiceRequest{VoiceID: "nara"}
	fx.facade.options.Voice.Voices.(*fakePromoVoices).speakErr = ErrVoiceRejected
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, failing); !errors.Is(err, ErrVoiceRejected) {
		t.Fatalf("rejected voice: want ErrVoiceRejected, got %v", err)
	}
	fx.facade.options.Voice.Voices.(*fakePromoVoices).speakErr = nil
	audio := fx.upload(t, "audio/mpeg")
	in := base()
	in.UploadIDs = []string{audio}
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); !errors.Is(err, ErrInvalidFileType) {
		t.Fatalf("audio upload: want ErrInvalidFileType, got %v", err)
	}
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, uuid.NewString(), base()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other user's product: want ErrNotFound, got %v", err)
	}
	if len(jobs.inputs) != 0 {
		t.Fatalf("rejected requests started %d jobs", len(jobs.inputs))
	}
	fx.facade.options.Jobs = nil
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, base()); !errors.Is(err, ErrMarketplacePromoUnavailable) {
		t.Fatalf("no video jobs: want ErrMarketplacePromoUnavailable, got %v", err)
	}
}

func TestMarketplacePromoClipFinalize(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	c, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, MarketplacePromoClipInput{Style: "lifestyle", Scene: "ใช้งานจริง", ImageIDs: []string{p.Images[0].ID}, Draft: true, IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatalf("create clip: %v", err)
	}
	key := uuid.NewString()
	if _, err := fx.facade.FinalizePromoClip(ctx, c.ID, fx.user, key); !errors.Is(err, ErrConflict) {
		t.Fatalf("unfinished draft: want ErrConflict, got %v", err)
	}
	draftID := *c.RefID
	jobs.jobs[draftID].Status = string(models.JobStatusSucceeded)
	final, err := fx.facade.FinalizePromoClip(ctx, c.ID, fx.user, key)
	if err != nil {
		t.Fatalf("finalize: %v", err)
	}
	refine := jobs.inputs[len(jobs.inputs)-1]
	if refine.draftSourceJobID != draftID || refine.Quality != "high" || refine.Draft || len(refine.productRefKeys) != 0 || refine.Prompt != jobs.inputs[0].Prompt {
		t.Fatalf("unexpected refine input: %+v", refine)
	}
	if *final.RefID == draftID || final.Clip == nil || !final.Clip.Finalized || final.Clip.IsDraft {
		t.Fatalf("content not moved to the final job: %+v clip=%+v", final, final.Clip)
	}
	again, err := fx.facade.FinalizePromoClip(ctx, c.ID, fx.user, key)
	if err != nil || *again.RefID != *final.RefID {
		t.Fatalf("finalize replay: %v %+v", err, again)
	}
	if _, err := fx.facade.FinalizePromoClip(ctx, c.ID, fx.user, uuid.NewString()); !errors.Is(err, ErrConflict) {
		t.Fatalf("finalize twice: want ErrConflict, got %v", err)
	}
}

func TestMarketplacePromoScript(t *testing.T) {
	fx, _, p := newPromoFixture(t)
	ctx := context.Background()
	fx.ai.reply = "```json\n{\"actor\":\"animal\",\"actorDescription\":\"แมวส้ม\",\"scene\":\"ช็อต 1: เปิดฝาขวด\\nช็อต 2: เทน้ำแข็ง\",\"voiceover\":\"  เย็นจัด   ทั้งวัน \"}\n```"
	out, err := fx.facade.PromoScript(ctx, p.ID, fx.user, MarketplacePromoScriptInput{Style: "problem_solution", DurationSeconds: 15})
	if err != nil {
		t.Fatalf("script: %v", err)
	}
	if !out.AI || out.Voiceover != "เย็นจัด ทั้งวัน" || !strings.HasPrefix(out.Scene, "ช็อต 1") || out.Actor != "animal" || out.ActorDescription != "แมวส้ม" {
		t.Fatalf("unexpected script: %+v", out)
	}
	if !strings.Contains(fx.ai.prompt, "ขวดน้ำเก็บความเย็น") || !strings.Contains(fx.ai.prompt, "ปัญหา → ทางแก้") {
		t.Fatalf("prompt misses product or style: %s", fx.ai.prompt)
	}
	fx.ai.reply = "no json"
	if _, err := fx.facade.PromoScript(ctx, p.ID, fx.user, MarketplacePromoScriptInput{Style: "showcase"}); !errors.Is(err, ErrMarketplaceAIFailed) {
		t.Fatalf("bad reply: want ErrMarketplaceAIFailed, got %v", err)
	}
	fx.facade.options.Analyzer = nil
	tpl, err := fx.facade.PromoScript(ctx, p.ID, fx.user, MarketplacePromoScriptInput{Style: "showcase"})
	if err != nil || tpl.AI || !strings.Contains(tpl.Scene, "ขวดน้ำเก็บความเย็น") {
		t.Fatalf("template script: %v %+v", err, tpl)
	}
}

func TestProductReferenceControls(t *testing.T) {
	in := promptcompiler.Inputs{Subject: promptcompiler.SubjectProduct, ModelID: marketplacePromoModel, Quality: "standard", Scene: &promptcompiler.SceneInputs{Description: "promo"},
		Assets: []promptcompiler.AssetRef{{StorageKey: "a.png", Role: "reference", MimeType: "image/png"}, {StorageKey: "b.jpg", Role: "reference", MimeType: "image/jpeg"}}}
	res, err := promptcompiler.Compile(in, modelark.ModelConfig{ProviderModelID: "dreamina-seedance-2-5-260628", SupportsAudio: true, SupportsRefImage: true, SupportsImgVideo: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, want := range []string{"Image 1: photo of the real product", "Image 2: photo of the real product", "product advertisement"} {
		if !strings.Contains(res.CompiledPrompt, want) {
			t.Fatalf("prompt misses %q: %s", want, res.CompiledPrompt)
		}
	}
	if strings.Contains(res.CompiledPrompt, "character") || len(res.ContentItems) != 3 || res.ContentItems[1].Role != modelark.RoleReferenceImage {
		t.Fatalf("product treated as a character or refs missing: %s %+v", res.CompiledPrompt, res.ContentItems)
	}
}

func TestMarketplacePromoAnimalActor(t *testing.T) {
	got := marketplacePromoActorDirection("animal", "แมวส้ม")
	if !strings.Contains(got, "real animal") || !strings.Contains(got, "never a person") || !strings.Contains(got, `"แมวส้ม"`) {
		t.Fatalf("animal direction: %s", got)
	}
	if marketplacePromoActorDirection("", "x") != "" {
		t.Fatal("no actor must add no direction")
	}
}

func TestMarketplacePromoRulesAndSpeaker(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	voice := &req.CharacterVoiceRequest{VoiceID: "nara"}
	base := func() MarketplacePromoClipInput {
		return MarketplacePromoClipInput{Style: "ugc_review", Scene: "ช็อต 1: ถือขวดยิ้มให้กล้อง", Voiceover: "ขวดนี้เก็บเย็นดี กดตะกร้าดูรายละเอียดได้เลย", Voice: voice,
			Actor: "human", ActorDescription: "สาวออฟฟิศ", Speaker: "actor", ImageIDs: []string{p.Images[0].ID}, IdempotencyKey: uuid.NewString()}
	}
	risky := base()
	risky.Voiceover = "ส่วนตัวใช้ทุกวัน เย็นที่สุดในโลก"
	_, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, risky)
	var rule *MarketplaceRuleError
	if !errors.As(err, &rule) || !errors.Is(err, ErrMarketplaceRuleMust) || len(rule.Hits) < 2 {
		t.Fatalf("risky voice-over: want MarketplaceRuleError with hits, got %v", err)
	}
	if len(jobs.inputs) != 0 || len(fx.facade.options.Voice.Voices.(*fakePromoVoices).spoken) != 0 {
		t.Fatal("a blocked clip must not speak or render anything")
	}
	animal := base()
	animal.Actor = "animal"
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, animal); !errors.Is(err, ErrValidation) {
		t.Fatalf("an animal cannot speak the lines: want ErrValidation, got %v", err)
	}
	c, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, base())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	job := jobs.inputs[0]
	if !strings.Contains(job.Prompt, "lip-syncs to it exactly") || strings.Contains(job.Prompt, "voice sample") || strings.Contains(job.Prompt, "off-screen Thai narrator") {
		t.Fatalf("actor speaker prompt: %s", job.Prompt)
	}
	if v := fx.facade.options.Voice.Voices.(*fakePromoVoices); !strings.Contains(v.note, "phone camera") || c.Clip.Speaker != "actor" {
		t.Fatalf("actor voice note %q speaker %q", v.note, c.Clip.Speaker)
	}
	check, err := fx.facade.PromoCheck(ctx, p.ID, fx.user, MarketplacePromoCheckInput{Voiceover: "เย็นนาน 24 ชม. รีบกดเลย"})
	if err != nil || check.Blocked || len(check.Hits) != 1 || check.Hits[0].RuleID != "urgency-pressure" {
		t.Fatalf("check: %v %+v", err, check)
	}
}

func TestMarketplacePromoVoiceMustMatchWordsAndSpeaker(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	in := MarketplacePromoClipInput{Style: "lifestyle", Scene: "ช็อต 1: เดินในบ้าน", Voiceover: "พื้นนุ่ม ใส่สบาย กดตะกร้าดูรายละเอียดได้เลยค่ะ", Voice: &req.CharacterVoiceRequest{VoiceID: "krit"},
		Actor: "human", ActorDescription: "ผู้หญิงวัยทำงาน", Speaker: "actor", ImageIDs: []string{p.Images[0].ID}, IdempotencyKey: uuid.NewString()}
	_, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in)
	var rule *MarketplaceRuleError
	if !errors.As(err, &rule) {
		t.Fatalf("male voice with ค่ะ and a woman speaking: want MarketplaceRuleError, got %v", err)
	}
	got := map[string]bool{}
	for _, h := range rule.Hits {
		got[h.RuleID] = true
	}
	if !got["voice-particle"] || !got["voice-speaker"] || len(jobs.inputs) != 0 {
		t.Fatalf("want particle and speaker hits, got %+v", rule.Hits)
	}
	in.Voiceover, in.ActorDescription, in.IdempotencyKey = "พื้นนุ่ม ใส่สบาย กดตะกร้าดูรายละเอียดได้เลยครับ", "ผู้ชายวัยทำงาน", uuid.NewString()
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); err != nil {
		t.Fatalf("matching voice: %v", err)
	}
	if !strings.Contains(jobs.inputs[0].Prompt, "is a man, matching the voice in audio 1") {
		t.Fatalf("prompt must name the speaker's gender: %s", jobs.inputs[0].Prompt)
	}
	if voiceGenderOf("Thai woman in her late twenties") != "female" || voiceGenderOf("ชาย · หนักแน่น") != "male" || voiceGenderOf("เสียงแม่นยำ") != "" {
		t.Fatal("voiceGenderOf misread a description")
	}
}

func TestFitPromoImageBytes(t *testing.T) {
	encode := func(w, h int) []byte {
		var buf bytes.Buffer
		_ = png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)))
		return buf.Bytes()
	}
	if _, ok, err := fitPromoImageBytes(encode(593, 327)); err != nil || ok {
		t.Fatalf("a photo within limits must be kept: ok=%v err=%v", ok, err)
	}
	for _, size := range [][2]int{{222, 221}, {1200, 300}, {200, 900}} {
		out, ok, err := fitPromoImageBytes(encode(size[0], size[1]))
		if err != nil || !ok {
			t.Fatalf("%v: want a fitted copy, got ok=%v err=%v", size, ok, err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || format != "jpeg" || !promoImageFits(cfg.Width, cfg.Height) {
			t.Fatalf("%v: fitted copy %dx%d %s still out of limits (%v)", size, cfg.Width, cfg.Height, format, err)
		}
	}
}

func TestMarketplacePromoSpeechTimingAndLength(t *testing.T) {
	fx, jobs, p := newPromoFixture(t)
	ctx := context.Background()
	measured := 6.2
	old := promoTreatVoice
	heard := ""
	promoTreatVoice = func(_ context.Context, raw []byte, _ float64) promoVoiceTake {
		return promoVoiceTake{Audio: append([]byte("treated-"), raw...), Seconds: measured, Gender: heard}
	}
	t.Cleanup(func() { promoTreatVoice = old })
	in := MarketplacePromoClipInput{Style: "showcase", Scene: "ช็อต 1: ขวดบนโต๊ะ", Voiceover: "ขวดเก็บเย็น พกง่าย กดตะกร้าเลย", Voice: &req.CharacterVoiceRequest{VoiceID: "nara"},
		Speaker: "narrator", ImageIDs: []string{p.Images[0].ID}, DurationSeconds: 10, AspectRatio: "9:16", IdempotencyKey: uuid.NewString()}
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); err != nil {
		t.Fatalf("create: %v", err)
	}
	prompt := jobs.inputs[0].Prompt
	if v := fx.facade.options.Voice.Voices.(*fakePromoVoices); string(v.uploads[jobs.inputs[0].voiceOverlayKey]) != "treated-mp3" {
		t.Fatalf("the mixed-in voice-over must be the treated take, got %q", v.uploads[jobs.inputs[0].voiceOverlayKey])
	}
	// The clip itself carries no speech (the take is mixed in afterwards), so nothing in the prompt
	// asks the model to speak the words.
	for _, bad := range []string{"กดตะกร้าเลย", "off-screen Thai narrator", "Audio 1"} {
		if strings.Contains(prompt, bad) {
			t.Fatalf("narrator prompt must not ask for speech (%q): %s", bad, prompt)
		}
	}
	if !strings.Contains(prompt, "[Physics & Motion Consistency]") || !strings.Contains(prompt, "Product physics: the product keeps its exact shape") {
		t.Fatalf("promo prompt must carry the physics rules: %s", prompt)
	}
	if !strings.Contains(prompt, "no speech at all") || !strings.Contains(prompt, "background music bed kept low") {
		t.Fatalf("narrator clip must ask for sound effects and a low music bed only: %s", prompt)
	}
	measured = 9.6
	in.IdempotencyKey = uuid.NewString()
	_, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in)
	var long *MarketplaceVoiceLengthError
	if !errors.As(err, &long) || !errors.Is(err, ErrMarketplaceVoiceTooLong) || long.Limit != 9.2 || len(jobs.inputs) != 1 {
		t.Fatalf("a 9.6 s line in a 10 s clip: want MarketplaceVoiceLengthError and no job, got %v", err)
	}
	// A voice named without a gender ("bankkooo") that sounds male: the heard gender is named in the
	// prompt, and a female particle in the words is refused after the sample is spoken.
	measured, heard = 6, "male"
	in.IdempotencyKey = uuid.NewString()
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); err != nil {
		t.Fatalf("create with a heard male voice: %v", err)
	}
	if got := jobs.inputs[len(jobs.inputs)-1]; got.voiceOverlayKey == "" {
		t.Fatalf("a heard male voice must still be mixed in: %+v", got)
	}
	in.IdempotencyKey, in.Voiceover = uuid.NewString(), "ขวดเก็บเย็น พกง่าย กดตะกร้าเลยค่ะ"
	before := len(jobs.inputs)
	if _, err := fx.facade.CreatePromoClip(ctx, p.ID, fx.user, in); !errors.Is(err, ErrMarketplaceRuleMust) || len(jobs.inputs) != before {
		t.Fatalf("female particle with a heard male voice: want rule error and no job, got %v", err)
	}
}
