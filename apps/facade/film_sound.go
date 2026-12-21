package facade

// Shot sound from the sound library (Voice menu → เพลง / เอฟเฟกต์เสียง): a saved sound effect or
// music file placed under one shot. Like trims it is studio-only: the studio plays it with the
// shot and the export mixes it under the clip, so it never makes the video stale.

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

// filmShotSoundsMax keeps the export's mix inside the processor's 20 audio tracks (music is one).
const filmShotSoundsMax = 16

const filmShotSoundVolume = 0.8

type filmShotSound struct {
	ID      string  `json:"id"`
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Seconds float64 `json:"seconds,omitempty"`
	Volume  float64 `json:"volume"`
}

// filmSoundFinder loads one of the user's library sounds.
type filmSoundFinder func(ctx context.Context, id, userID uuid.UUID) (*models.SoundGeneration, error)

// WithSounds enables placing library sounds under shots.
func (f *FilmFacade) WithSounds(find filmSoundFinder) *FilmFacade {
	f.sounds = find
	return f
}

func (f *FilmFacade) shotSoundDTO(c context.Context, s *filmShotSound) (*dto.FilmShotSound, error) {
	if s == nil {
		return nil, nil
	}
	out := &dto.FilmShotSound{ID: s.ID, Name: s.Name, Kind: s.Kind, Seconds: s.Seconds, Volume: s.Volume}
	if f.storage != nil {
		u, t, e := signOptional(c, f.storage.SignedURL, s.Key, time.Hour)
		if e != nil {
			return nil, e
		}
		out.URL, out.ExpiresAt = u, t
	}
	return out, nil
}

// SetShotSound puts a library sound under a shot, changes its volume, or (Remove) takes it away.
func (f *FilmFacade) SetShotSound(c context.Context, projectID, shotID, user string, in req.FilmShotSoundRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) || !filmUUID(shotID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if in.Volume != nil && (math.IsNaN(*in.Volume) || *in.Volume < 0 || *in.Volume > 1) {
		return dto.FilmEpisode{}, directorInvalid("volume")
	}
	if !in.Remove && in.SoundID == "" && in.Volume == nil {
		return dto.FilmEpisode{}, directorInvalid("soundId")
	}
	var picked *filmShotSound
	if !in.Remove && in.SoundID != "" {
		if f.sounds == nil {
			return dto.FilmEpisode{}, &DirectorError{Status: 503, Code: "SOUNDS_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าคลังเสียง"}
		}
		id, e1 := uuid.Parse(in.SoundID)
		uid, e2 := uuid.Parse(user)
		if e1 != nil || e2 != nil {
			return dto.FilmEpisode{}, directorInvalid("soundId")
		}
		s, e := f.sounds(c, id, uid)
		if errors.Is(e, repo.ErrNotFound) {
			return dto.FilmEpisode{}, &DirectorError{Status: 404, Code: "SOUND_NOT_FOUND", Message: "ไม่พบเสียงที่เลือก อาจถูกลบไปแล้ว"}
		} else if e != nil {
			return dto.FilmEpisode{}, e
		}
		if s.AudioKey == "" {
			return dto.FilmEpisode{}, &DirectorError{Status: 409, Code: "SOUND_NOT_READY", Message: "เสียงนี้ยังไม่มีไฟล์"}
		}
		name := directorClipRunes(s.Prompt, 80)
		if name == "" {
			name = "เสียงจากคลัง"
		}
		picked = &filmShotSound{ID: s.ID.String(), Key: s.AudioKey, Name: name, Kind: s.Kind, Seconds: math.Round(s.Duration*10) / 10, Volume: filmShotSoundVolume}
	}
	hash := storyHash(struct {
		Action, Project, Shot string
		Input                 req.FilmShotSoundRequest
	}{"film-shot-sound", projectID, shotID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, _ *models.DirectorSeries, _ []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		_, sh := filmFindShot(&d, shotID)
		if sh == nil {
			return nil, &DirectorError{Status: 404, Code: "SHOT_NOT_FOUND", Message: "ไม่พบช็อตนี้ กรุณาโหลดหน้าใหม่"}
		}
		switch {
		case in.Remove:
			sh.Sound = nil
		case picked != nil:
			if sh.Sound == nil {
				used := 0
				for i := range d.Shots {
					if d.Shots[i].Sound != nil {
						used++
					}
				}
				if used >= filmShotSoundsMax {
					return nil, &DirectorError{Status: 422, Code: "VALIDATION_ERROR", Message: fmt.Sprintf("ใส่เสียงจากคลังได้สูงสุด %d ช็อตต่อตอน", filmShotSoundsMax)}
				}
			} else {
				picked.Volume = sh.Sound.Volume
			}
			if in.Volume != nil {
				picked.Volume = math.Round(*in.Volume*100) / 100
			}
			sh.Sound = picked
		default:
			if sh.Sound == nil {
				return nil, &DirectorError{Status: 409, Code: "NO_SOUND", Message: "ช็อตนี้ยังไม่มีเสียงจากคลัง"}
			}
			sh.Sound.Volume = math.Round(*in.Volume*100) / 100
		}
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmExportSound is a shot's library sound as the export mixes it.
type filmExportSound struct {
	Key    string  `json:"key"`
	Volume float64 `json:"volume"`
}

// filmExportSounds matches filmExportClips: each exported clip's library sound, or nil.
func filmExportSounds(d *filmDocument) []*filmExportSound {
	out := []*filmExportSound{}
	for i := range d.Shots {
		v := d.Shots[i].Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		var s *filmExportSound
		if x := d.Shots[i].Sound; x != nil && x.Key != "" {
			s = &filmExportSound{Key: x.Key, Volume: x.Volume}
		}
		out = append(out, s)
	}
	return out
}

func filmHasSounds(sounds []*filmExportSound) bool {
	for _, s := range sounds {
		if s != nil {
			return true
		}
	}
	return false
}

// exportSounds downloads the clips' library sounds and places each under its clip, cut to the
// clip's length with a short fade-out.
func (f *FilmFacade) exportSounds(c context.Context, sounds []*filmExportSound, spans []filmClipSpan, dir string) ([]videoprocessing.AudioTrack, error) {
	out := []videoprocessing.AudioTrack{}
	if f.options.MusicFetch == nil {
		return out, nil
	}
	for i, s := range sounds {
		if s == nil || i >= len(spans) || s.Volume <= 0 {
			continue
		}
		u, _, e := f.storage.SignedURL(c, s.Key, 30*time.Minute)
		var data []byte
		if e == nil {
			data, _, e = f.options.MusicFetch(c, u)
		}
		if e != nil {
			return nil, fmt.Errorf("sound %d: %w", i+1, e)
		}
		path := filepath.Join(dir, fmt.Sprintf("sound-%03d%s", i, filepath.Ext(s.Key)))
		if e = os.WriteFile(path, data, 0o600); e != nil {
			return nil, e
		}
		seconds, e := videoprocessing.AudioDuration(c, path)
		if e != nil {
			return nil, fmt.Errorf("sound %d: %w", i+1, e)
		}
		end := math.Min(seconds, spans[i].Kept)
		if end < 0.1 {
			continue
		}
		out = append(out, videoprocessing.AudioTrack{Path: path, TrimEnd: end, At: spans[i].Offset, Volume: math.Min(1, s.Volume), FadeOut: math.Min(0.3, end/4)})
	}
	return out, nil
}
