package facade

// Library sounds (Voice menu → เพลง / เอฟเฟกต์เสียง) placed on an episode's film. They are not tied
// to shots: an episode holds a list of them, each placed, cut, faded and levelled like the music
// track. Studio and export only, so they never make a video stale.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

// filmSoundsMax keeps an episode's document and its export's audio mix to a sane size.
const filmSoundsMax = 100

const (
	filmSoundVolume  = 0.8
	filmSoundFadeOut = 0.3
)

// filmSound is one library sound on the film. ID names this placement (the same library sound can be
// used many times); SoundID is the library sound.
type filmSound struct {
	ID      string `json:"id"`
	SoundID string `json:"soundId"`
	Kind    string `json:"kind"`
	filmMusic
}

// filmSoundFinder loads one of the user's library sounds.
type filmSoundFinder func(ctx context.Context, id, userID uuid.UUID) (*models.SoundGeneration, error)

// WithSounds enables placing library sounds on films.
func (f *FilmFacade) WithSounds(find filmSoundFinder) *FilmFacade {
	f.sounds = find
	return f
}

// filmShotSound is how a sound was stored when it belonged to a shot: read only, to move it to the
// episode's list (filmAdoptShotSounds).
type filmShotSound struct {
	ID      string  `json:"id"`
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Seconds float64 `json:"seconds,omitempty"`
	Volume  float64 `json:"volume"`
	At      float64 `json:"at,omitempty"`
	TrimIn  float64 `json:"trimIn,omitempty"`
	Length  float64 `json:"length,omitempty"`
}

// filmShotSpans is where each shot starts on the film and how long it plays, after trims and
// transitions (the web's shotStarts).
func filmShotSpans(d *filmDocument) []filmClipSpan {
	out := make([]filmClipSpan, 0, len(d.Shots))
	end := 0.0
	for i := range d.Shots {
		sh := &d.Shots[i]
		kept := math.Max(1, float64(sh.Seconds)-sh.TrimIn-sh.TrimOut)
		at := end
		if b := filmShotBlend(d, i); b.Name != "" {
			at = math.Max(0, end-filmBlendSeconds(b.Seconds, out[i-1].Kept, kept))
		}
		out = append(out, filmClipSpan{Offset: at, TrimStart: sh.TrimIn, Kept: kept})
		end = at + kept
	}
	return out
}

// filmAdoptShotSounds moves sounds stored on shots to the episode's list, where they were heard. Their
// ids come from the shot, so they stay the same until the document is saved.
func filmAdoptShotSounds(d *filmDocument) {
	var spans []filmClipSpan
	for i := range d.Shots {
		s := d.Shots[i].Sound
		if s == nil {
			continue
		}
		if spans == nil {
			spans = filmShotSpans(d)
		}
		length := s.Length
		if length <= 0 {
			length = math.Max(0.5, spans[i].Kept-s.At)
		}
		if s.Seconds > 0 && length >= s.Seconds-s.TrimIn {
			length = 0
		}
		round := func(v float64) float64 { return math.Round(v*10) / 10 }
		in, out := 0.0, filmSoundFadeOut
		d.Sounds = append(d.Sounds, filmSound{
			ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("film-shot-sound:"+d.Shots[i].ID)).String(), SoundID: s.ID, Kind: s.Kind,
			filmMusic: filmMusic{Key: s.Key, Name: s.Name, Seconds: s.Seconds, Volume: s.Volume, Start: round(math.Max(0, spans[i].Offset+s.At)), TrimIn: round(s.TrimIn), Length: round(length), FadeIn: &in, FadeOut: &out},
		})
		d.Shots[i].Sound = nil
	}
}

func (f *FilmFacade) soundsDTO(c context.Context, d *filmDocument) ([]dto.FilmSound, error) {
	out := make([]dto.FilmSound, 0, len(d.Sounds))
	for i := range d.Sounds {
		s := &d.Sounds[i]
		item := dto.FilmSound{ID: s.ID, SoundID: s.SoundID, Kind: s.Kind, FilmMusic: dto.FilmMusic{Name: s.Name, Seconds: s.Seconds, Volume: s.Volume, Start: s.Start, TrimIn: s.TrimIn, Length: s.Length, FadeIn: s.FadeIn, FadeOut: s.FadeOut}}
		if f.storage != nil {
			u, t, e := signOptional(c, f.storage.SignedURL, s.Key, time.Hour)
			if e != nil {
				return nil, e
			}
			item.URL, item.ExpiresAt = u, t
		}
		out = append(out, item)
	}
	return out, nil
}

// librarySound loads a library sound as a new placement with the default level and fades.
func (f *FilmFacade) librarySound(c context.Context, soundID, user string) (*filmSound, error) {
	if f.sounds == nil {
		return nil, &DirectorError{Status: 503, Code: "SOUNDS_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าคลังเสียง"}
	}
	id, e1 := uuid.Parse(soundID)
	uid, e2 := uuid.Parse(user)
	if e1 != nil || e2 != nil {
		return nil, directorInvalid("soundId")
	}
	s, e := f.sounds(c, id, uid)
	if errors.Is(e, repo.ErrNotFound) {
		return nil, &DirectorError{Status: 404, Code: "SOUND_NOT_FOUND", Message: "ไม่พบเสียงที่เลือก อาจถูกลบไปแล้ว"}
	} else if e != nil {
		return nil, e
	}
	if s.AudioKey == "" {
		return nil, &DirectorError{Status: 409, Code: "SOUND_NOT_READY", Message: "เสียงนี้ยังไม่มีไฟล์"}
	}
	name := directorClipRunes(s.Prompt, 80)
	if name == "" {
		name = "เสียงจากคลัง"
	}
	in, out := 0.0, filmSoundFadeOut
	return &filmSound{ID: uuid.NewString(), SoundID: s.ID.String(), Kind: s.Kind, filmMusic: filmMusic{Key: s.AudioKey, Name: name, Seconds: math.Round(s.Duration*10) / 10, Volume: filmSoundVolume, FadeIn: &in, FadeOut: &out}}, nil
}

// filmReplaceSound puts the picked file in cur's place: same start, level and fades. The cut belonged
// to the old file, and a chosen length stays as far as the new file reaches.
func filmReplaceSound(cur, picked filmSound) filmSound {
	next := cur
	next.SoundID, next.Kind, next.Key, next.Name, next.Seconds, next.TrimIn = picked.SoundID, picked.Kind, picked.Key, picked.Name, picked.Seconds, 0
	if next.Seconds > 0 && next.Length >= next.Seconds {
		next.Length = 0
	}
	return next
}

// SetSound adds a library sound to the film (no TrackID), or changes, replaces or removes one.
func (f *FilmFacade) SetSound(c context.Context, projectID, user string, in req.FilmSoundRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if in.TrackID == "" && (in.SoundID == "" || in.Remove) {
		return dto.FilmEpisode{}, directorInvalid("soundId")
	}
	patch := req.FilmMusicRequest{Volume: in.Volume, Start: in.Start, TrimIn: in.TrimIn, Length: in.Length, FadeIn: in.FadeIn, FadeOut: in.FadeOut}
	if e := filmCheckMusicPatch(patch); e != nil {
		return dto.FilmEpisode{}, e
	}
	var picked *filmSound
	if in.SoundID != "" && !in.Remove {
		var e error
		if picked, e = f.librarySound(c, in.SoundID, user); e != nil {
			return dto.FilmEpisode{}, e
		}
	}
	hash := storyHash(struct {
		Action, Project string
		Input           req.FilmSoundRequest
	}{"film-sound", projectID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, _ *models.DirectorSeries, _ []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if in.TrackID == "" {
			if len(d.Sounds) >= filmSoundsMax {
				return nil, &DirectorError{Status: 422, Code: "VALIDATION_ERROR", Message: fmt.Sprintf("ใส่เสียงประกอบได้สูงสุด %d เสียงต่อตอน", filmSoundsMax)}
			}
			s := *picked
			if e = filmPatchMusic(&s.filmMusic, patch); e != nil {
				return nil, e
			}
			d.Sounds = append(d.Sounds, s)
			return nil, filmEncode(ep, &d)
		}
		at := -1
		for i := range d.Sounds {
			if d.Sounds[i].ID == in.TrackID {
				at = i
			}
		}
		if at < 0 {
			return nil, &DirectorError{Status: 404, Code: "SOUND_TRACK_NOT_FOUND", Message: "ไม่พบเสียงนี้บนไทม์ไลน์ กรุณาโหลดหน้าใหม่"}
		}
		if in.Remove {
			d.Sounds = append(d.Sounds[:at], d.Sounds[at+1:]...)
			return nil, filmEncode(ep, &d)
		}
		if picked != nil {
			d.Sounds[at] = filmReplaceSound(d.Sounds[at], *picked)
		}
		if e = filmPatchMusic(&d.Sounds[at].filmMusic, patch); e != nil {
			return nil, e
		}
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// exportSounds downloads the film's library sounds (each file once) and places them like the music.
func (f *FilmFacade) exportSounds(c context.Context, sounds []filmSound, film float64, dir string) ([]videoprocessing.AudioTrack, error) {
	out := []videoprocessing.AudioTrack{}
	if f.options.MusicFetch == nil {
		return out, nil
	}
	type file struct {
		path    string
		seconds float64
	}
	files := map[string]file{}
	for i := range sounds {
		s := &sounds[i]
		if s.Volume <= 0 || s.Start >= film {
			continue
		}
		have, ok := files[s.Key]
		if !ok {
			u, _, e := f.storage.SignedURL(c, s.Key, 30*time.Minute)
			var data []byte
			if e == nil {
				data, _, e = f.options.MusicFetch(c, u)
			}
			if e != nil {
				return nil, fmt.Errorf("sound %d: %w", i+1, e)
			}
			have.path = filepath.Join(dir, fmt.Sprintf("sound-%03d%s", i, filepath.Ext(s.Key)))
			if e = os.WriteFile(have.path, data, 0o600); e != nil {
				return nil, e
			}
			if have.seconds, e = videoprocessing.AudioDuration(c, have.path); e != nil {
				return nil, fmt.Errorf("sound %d: %w", i+1, e)
			}
			files[s.Key] = have
		}
		if t, ok := filmMusicTrack(&s.filmMusic, have.seconds, film); ok {
			t.Path = have.path
			out = append(out, t)
		}
	}
	return out, nil
}
