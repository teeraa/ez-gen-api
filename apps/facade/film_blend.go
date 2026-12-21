package facade

// Shot transitions (เอฟเฟกต์รอยต่อระหว่างช็อต) for the film studio and export. They are edit
// effects only: an FFmpeg xfade that blends one clip into the next, so they never change how a
// clip is generated. This is separate from filmShot.Transition (cut/angle/continue), which
// decides how a shot's clip is made.
//
// An episode has a default (filmDocument.Blend) for every join; a shot can override the join
// into it (filmShot.Blend: "" follows the default, "none" is a hard cut). The default skips
// "continue" shots: they start on the previous clip's last frame, so a blend there would double
// the picture.

import (
	"context"
	"math"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

const (
	filmBlendNone           = "none"
	filmBlendDefaultSeconds = 0.5
	filmBlendMinSeconds     = 0.2
	filmBlendMaxSeconds     = 2.0
)

// filmBlend is one join effect: an xfade name and how long the two clips overlap.
type filmBlend struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

// filmCleanBlend checks a requested effect. name "" (and for a shot, "none") carries no seconds;
// seconds 0 means the default length.
func filmCleanBlend(name string, seconds float64, shot bool) (string, float64, bool) {
	if name == "" || (shot && name == filmBlendNone) {
		return name, 0, true
	}
	if !videoprocessing.IsTransition(name) || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return "", 0, false
	}
	if seconds == 0 {
		seconds = filmBlendDefaultSeconds
	}
	if seconds < filmBlendMinSeconds || seconds > filmBlendMaxSeconds {
		return "", 0, false
	}
	return name, math.Round(seconds*10) / 10, true
}

// filmShotBlend is the effect that joins shot i to the clip before it ("" = hard cut).
func filmShotBlend(d *filmDocument, i int) filmBlend {
	if i <= 0 || i >= len(d.Shots) {
		return filmBlend{}
	}
	sh := &d.Shots[i]
	switch {
	case sh.Blend == filmBlendNone:
		return filmBlend{}
	case sh.Blend != "":
		s := sh.BlendSeconds
		if s == 0 {
			s = filmBlendDefaultSeconds
		}
		return filmBlend{Name: sh.Blend, Seconds: s}
	case d.Blend != nil && d.Blend.Name != "" && sh.Transition != "continue":
		return *d.Blend
	}
	return filmBlend{}
}

// filmExportBlends matches filmExportClips: the effect into each exported clip. A shot without a
// clip is left out of the film, so the next clip joins the one before the gap with its own effect.
func filmExportBlends(d *filmDocument) []filmBlend {
	out := []filmBlend{}
	for i := range d.Shots {
		v := d.Shots[i].Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		b := filmBlend{}
		if len(out) > 0 {
			b = filmShotBlend(d, i)
		}
		out = append(out, b)
	}
	return out
}

func filmBlended(blends []filmBlend) bool {
	for _, b := range blends {
		if b.Name != "" {
			return true
		}
	}
	return false
}

// filmBlendSeconds fits an effect between two clips: at most half of either (so the joins on both
// sides of a clip never meet, as the processor requires), and dropped when that leaves too little.
func filmBlendSeconds(want, before, after float64) float64 {
	s := math.Min(want, math.Min(before, after)/2)
	s = math.Floor(s*100) / 100
	if s < 0.1 {
		return 0
	}
	return s
}

func filmBlendDTO(b *filmBlend) *dto.FilmBlend {
	if b == nil || b.Name == "" {
		return nil
	}
	return &dto.FilmBlend{Name: b.Name, Seconds: b.Seconds}
}

// SetBlend sets the episode's default shot transition; an empty name removes it. ResetShots also
// clears every shot's own choice so the default applies to all joins.
func (f *FilmFacade) SetBlend(c context.Context, projectID, user string, in req.FilmBlendRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	name, seconds, ok := filmCleanBlend(in.Name, in.Seconds, false)
	if !ok {
		return dto.FilmEpisode{}, directorInvalid("name")
	}
	hash := storyHash(struct {
		Action, Project string
		Input           req.FilmBlendRequest
	}{"film-blend", projectID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, _ *models.DirectorSeries, _ []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		d.Blend = nil
		if name != "" {
			d.Blend = &filmBlend{Name: name, Seconds: seconds}
		}
		if in.ResetShots {
			for i := range d.Shots {
				d.Shots[i].Blend, d.Shots[i].BlendSeconds = "", 0
			}
		}
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}
