package facade

// Voice menu music (เพลงประกอบ) and sound effects (เอฟเฟกต์เสียง), made with seed-audio-1.0 from a
// written description. seed-audio has no duration setting, so the length is asked for in the
// prompt and longer results are cut to it with a short fade-out.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/seedaudio"
	"github.com/google/uuid"
)

const (
	soundMaxPromptRunes = 500
	soundMinSeconds     = 3
	soundMaxSeconds     = seedaudio.MaxOutputSecond
	pointFeatureSound   = "sound"
)

type soundRepository interface {
	FindSoundByRequest(context.Context, uuid.UUID, uuid.UUID) (*models.SoundGeneration, error)
	CreateSound(context.Context, *models.SoundGeneration) error
	ListSounds(context.Context, uuid.UUID, string, int, int) ([]models.SoundGeneration, int64, error)
	DeleteSound(context.Context, uuid.UUID, uuid.UUID) error
}

// Labels are what the UI shows; Prompt is what the model reads.
var musicGenres = []struct{ Label, Prompt string }{
	{"ซีเนมาติก", "cinematic orchestral film score"},
	{"ป๊อป", "modern pop instrumental"},
	{"โลไฟ", "lo-fi hip hop beat, warm and dusty"},
	{"อิเล็กทรอนิกส์", "electronic synth music"},
	{"อะคูสติก", "acoustic guitar and light percussion"},
	{"ไทยร่วมสมัย", "contemporary Thai instrumental with traditional Thai instruments such as ranat and khim blended with modern production"},
}

var musicMoods = []struct{ Label, Prompt string }{
	{"มีพลัง", "energetic and driving"},
	{"ผ่อนคลาย", "calm and relaxing"},
	{"ลึกลับ", "mysterious and suspenseful"},
	{"อบอุ่น", "warm and heartfelt"},
	{"ตื่นเต้น", "exciting and tense, building intensity"},
	{"เศร้า", "sad and melancholic"},
	{"สนุกสนาน", "playful and fun"},
}

func soundLabelPrompt(list []struct{ Label, Prompt string }, label string) (string, bool) {
	for _, x := range list {
		if x.Label == label {
			return x.Prompt, true
		}
	}
	return "", false
}

// WithSounds turns on music and sound effects; without it those routes answer "unavailable".
func (f *VoiceFacade) WithSounds(r soundRepository) *VoiceFacade {
	f.sounds = r
	return f
}

func (f *VoiceFacade) soundAvailable() bool { return f.available() && f.sounds != nil }

func (f *VoiceFacade) soundCapabilities(out *dto.VoiceCapabilitiesDTO) {
	out.SoundAvailable, out.SoundMaxChars, out.SoundMaxSeconds = f.soundAvailable(), soundMaxPromptRunes, soundMaxSeconds
	out.MusicGenres, out.MusicMoods = []string{}, []string{}
	for _, g := range musicGenres {
		out.MusicGenres = append(out.MusicGenres, g.Label)
	}
	for _, m := range musicMoods {
		out.MusicMoods = append(out.MusicMoods, m.Label)
	}
}

type SoundInput struct {
	RequestID string `json:"requestId"`
	Kind      string `json:"kind"`
	Prompt    string `json:"prompt"`
	Genre     string `json:"genre"`
	Mood      string `json:"mood"`
	Seconds   int    `json:"seconds"`
}

func normalizeSoundInput(in SoundInput) (SoundInput, uuid.UUID, bool) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Prompt = strings.Join(strings.Fields(in.Prompt), " ")
	in.Genre, in.Mood = strings.TrimSpace(in.Genre), strings.TrimSpace(in.Mood)
	rid, e := uuid.Parse(in.RequestID)
	n := utf8.RuneCountInString(in.Prompt)
	ok := e == nil && n >= 2 && n <= soundMaxPromptRunes && utf8.ValidString(in.Prompt) && in.Seconds >= soundMinSeconds && in.Seconds <= soundMaxSeconds
	switch in.Kind {
	case "music":
		_, g := soundLabelPrompt(musicGenres, in.Genre)
		_, m := soundLabelPrompt(musicMoods, in.Mood)
		ok = ok && (in.Genre == "" || g) && (in.Mood == "" || m)
	case "sfx":
		in.Genre, in.Mood = "", ""
	default:
		ok = false
	}
	return in, rid, ok
}

// soundPrompt describes the track to seed-audio. The user's words are quoted as a description so
// the model does not read them aloud.
func soundPrompt(in SoundInput) string {
	var b strings.Builder
	if in.Kind == "music" {
		b.WriteString("Generate instrumental background music only. No vocals, no singing, no humming, no speech, no narration, no spoken words of any kind.\n")
		if g, _ := soundLabelPrompt(musicGenres, in.Genre); g != "" {
			b.WriteString("Style: " + g + ".\n")
		}
		if m, _ := soundLabelPrompt(musicMoods, in.Mood); m != "" {
			b.WriteString("Mood: " + m + ".\n")
		}
		fmt.Fprintf(&b, "Length: about %d seconds, with a clear beginning and a natural ending; suitable as a film or video soundtrack under dialogue.\n", in.Seconds)
		b.WriteString("Music description (describes the music; never read it aloud): " + in.Prompt)
		return b.String()
	}
	b.WriteString("Generate a realistic sound effect / ambience recording only. No speech, no narration, no spoken words, no music unless the description asks for it.\n")
	fmt.Fprintf(&b, "Length: about %d seconds.\n", in.Seconds)
	b.WriteString("Sound description (describes the sound; never read it aloud): " + in.Prompt)
	return b.String()
}

// fitSound is replaced in tests so they need no ffmpeg.
var fitSound = seedaudio.FitLength

// GenerateSound makes music or a sound effect and saves it. created is false when the requestId
// was already used, in which case the first result is returned unchanged.
func (f *VoiceFacade) GenerateSound(ctx context.Context, userID string, raw SoundInput) (dto.SoundGenerationDTO, bool, error) {
	uid, e := uuid.Parse(userID)
	if e != nil {
		return dto.SoundGenerationDTO{}, false, ErrUnauthorized
	}
	in, rid, ok := normalizeSoundInput(raw)
	if !ok {
		return dto.SoundGenerationDTO{}, false, ErrValidation
	}
	if !f.soundAvailable() {
		return dto.SoundGenerationDTO{}, false, ErrVoiceUnavailable
	}
	if prior, e := f.sounds.FindSoundByRequest(ctx, uid, rid); e == nil {
		return f.replaySound(ctx, prior, in)
	} else if !errors.Is(e, repo.ErrNotFound) {
		return dto.SoundGenerationDTO{}, false, e
	}

	pointRef := userID + ":" + rid.String()
	paid, e := chargePointsNew(ctx, userID, pointFeatureSound, pointRef, pointPrices.Voice)
	if e != nil {
		return dto.SoundGenerationDTO{}, false, e
	}
	saved := false
	defer func() {
		if paid && !saved {
			refundPoints(ctx, userID, pointFeatureSound, pointRef)
		}
	}()
	out, e := f.gen.Generate(ctx, seedaudio.Request{TextPrompt: soundPrompt(in), Audio: seedaudio.AudioConfig{Format: "mp3", SampleRate: 44100}})
	if e != nil {
		log.Printf("sound: user=%s kind=%s generate failed: %v", uid, in.Kind, e)
		switch {
		case errors.Is(e, seedaudio.ErrNotGranted):
			return dto.SoundGenerationDTO{}, false, ErrVoiceNotGranted
		case errors.Is(e, seedaudio.ErrRejected):
			return dto.SoundGenerationDTO{}, false, ErrVoiceRejected
		}
		return dto.SoundGenerationDTO{}, false, ErrVoiceFailed
	}
	if len(out.Audio) == 0 {
		return dto.SoundGenerationDTO{}, false, ErrVoiceFailed
	}
	audio, seconds, _ := fitSound(ctx, out.Audio, float64(in.Seconds), out.Duration)

	id := uuid.New()
	key := fmt.Sprintf("sound/%s/%s.mp3", uid, id)
	if e := f.storage.Upload(ctx, key, audio, "audio/mpeg"); e != nil {
		log.Printf("sound: user=%s upload failed: %v", uid, e)
		return dto.SoundGenerationDTO{}, false, ErrVoiceStorage
	}
	row := &models.SoundGeneration{Base: models.Base{ID: id}, UserID: uid, RequestID: rid, Kind: in.Kind, Model: seedaudio.Model,
		Prompt: in.Prompt, Genre: in.Genre, Mood: in.Mood, TargetSeconds: in.Seconds, AudioKey: key, SizeBytes: int64(len(audio)),
		Duration: math.Round(math.Max(0, seconds)*100) / 100}
	if e := f.sounds.CreateSound(ctx, row); e != nil {
		if errors.Is(e, repo.ErrConflict) {
			if prior, e2 := f.sounds.FindSoundByRequest(ctx, uid, rid); e2 == nil {
				return f.replaySound(ctx, prior, in)
			}
		}
		return dto.SoundGenerationDTO{}, false, e
	}
	saved = true
	d, e := f.soundDTO(ctx, row)
	return d, true, e
}

func (f *VoiceFacade) replaySound(ctx context.Context, prior *models.SoundGeneration, in SoundInput) (dto.SoundGenerationDTO, bool, error) {
	if prior.Kind != in.Kind || prior.Prompt != in.Prompt || prior.Genre != in.Genre || prior.Mood != in.Mood || prior.TargetSeconds != in.Seconds {
		return dto.SoundGenerationDTO{}, false, ErrConflict
	}
	d, e := f.soundDTO(ctx, prior)
	return d, false, e
}

func (f *VoiceFacade) ListSounds(ctx context.Context, userID, kind string, page, limit int) (dto.SoundGenerationListDTO, error) {
	uid, e := uuid.Parse(userID)
	if e != nil {
		return dto.SoundGenerationListDTO{}, ErrUnauthorized
	}
	if kind != "music" && kind != "sfx" {
		return dto.SoundGenerationListDTO{}, ErrValidation
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > voiceListMax {
		limit = 20
	}
	out := dto.SoundGenerationListDTO{Items: []dto.SoundGenerationDTO{}, Page: page, Limit: limit}
	if f.sounds == nil {
		return out, nil
	}
	rows, total, e := f.sounds.ListSounds(ctx, uid, kind, limit, (page-1)*limit)
	if e != nil {
		return dto.SoundGenerationListDTO{}, e
	}
	out.Total = total
	for i := range rows {
		d, e := f.soundDTO(ctx, &rows[i])
		if e != nil {
			return dto.SoundGenerationListDTO{}, e
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

func (f *VoiceFacade) DeleteSound(ctx context.Context, userID, id string) error {
	uid, e := uuid.Parse(userID)
	if e != nil {
		return ErrUnauthorized
	}
	sid, e := uuid.Parse(id)
	if e != nil || f.sounds == nil {
		return ErrNotFound
	}
	if e := f.sounds.DeleteSound(ctx, sid, uid); e != nil {
		if errors.Is(e, repo.ErrNotFound) {
			return ErrNotFound
		}
		return e
	}
	return nil
}

func soundFileName(row *models.SoundGeneration) string {
	label := "เอฟเฟกต์เสียง"
	if row.Kind == "music" {
		label = "เพลงประกอบ"
	}
	return fmt.Sprintf("%s-%s.mp3", label, row.CreatedAt.In(marketplaceZone).Format("20060102-1504"))
}

func (f *VoiceFacade) soundDTO(ctx context.Context, row *models.SoundGeneration) (dto.SoundGenerationDTO, error) {
	d := dto.SoundGenerationDTO{ID: row.ID.String(), Kind: row.Kind, Prompt: row.Prompt, Genre: row.Genre, Mood: row.Mood,
		TargetSeconds: row.TargetSeconds, Duration: row.Duration, SizeBytes: row.SizeBytes, CreatedAt: row.CreatedAt}
	if f.storage == nil {
		return d, ErrVoiceStorage
	}
	u, exp, e := f.storage.SignedURL(ctx, row.AudioKey, voiceSignTTL)
	if e != nil {
		return d, ErrVoiceStorage
	}
	dl, _, e := f.storage.SignedDownloadURL(ctx, row.AudioKey, voiceSignTTL, soundFileName(row))
	if e != nil {
		return d, ErrVoiceStorage
	}
	d.AudioURL, d.DownloadURL, d.ExpiresAt = u, dl, &exp
	return d, nil
}
