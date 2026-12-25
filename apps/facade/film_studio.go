package facade

// Film studio edits: trims at a shot clip's start/end and one music track under the whole film.
// Neither touches a clip itself, so neither makes a video stale; both change the export.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

const (
	// FilmMusicMaxBytes bounds an uploaded music file.
	FilmMusicMaxBytes   = 30 << 20
	filmMusicMaxSeconds = 20 * 60
	filmMusicVolume     = 0.35
	// A trimmed clip keeps at least this many seconds.
	filmMinKept = 1.0
)

type filmMusic struct {
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
	Volume  float64 `json:"volume"`
	// Start places the music on the film timeline (seconds after trims).
	Start float64 `json:"start,omitempty"`
	// TrimIn skips the first seconds of the song; Length cuts how long it plays (0 = to the song's end).
	TrimIn float64 `json:"trimIn,omitempty"`
	Length float64 `json:"length,omitempty"`
	// FadeIn and FadeOut are seconds, 0 = none; nil = automatic (see filmMusicFades).
	FadeIn  *float64 `json:"fadeIn,omitempty"`
	FadeOut *float64 `json:"fadeOut,omitempty"`
}

// filmMusicFadeMax is the longest fade the audio processor takes.
const filmMusicFadeMax = 10.0

type filmClipTrim struct {
	In  float64 `json:"in,omitempty"`
	Out float64 `json:"out,omitempty"`
}

// filmTrim validates and rounds a shot's trims to 0.1 s; at least filmMinKept seconds remain.
func filmTrim(in, out float64, seconds int) (float64, float64, bool) {
	if math.IsNaN(in) || math.IsNaN(out) || math.IsInf(in, 0) || math.IsInf(out, 0) || in < 0 || out < 0 {
		return 0, 0, false
	}
	in, out = math.Round(in*10)/10, math.Round(out*10)/10
	if in+out > float64(seconds)-filmMinKept+1e-9 {
		return 0, 0, false
	}
	return in, out, true
}

// filmLineAt validates moved dubbed-line positions (seconds from the clip start), rounded to 0.1.
func filmLineAt(in []float64, seconds int) ([]float64, bool) {
	if len(in) == 0 {
		return nil, true
	}
	if len(in) > filmMaxLines {
		return nil, false
	}
	out := make([]float64, len(in))
	for i, at := range in {
		if math.IsNaN(at) || math.IsInf(at, 0) || at < 0 || at > float64(seconds) {
			return nil, false
		}
		// Lines are placed to the millisecond (lip sync is judged by the frame).
		out[i] = math.Round(at*1000) / 1000
	}
	return out, true
}

// filmLinePlaces are a clip's dubbed lines at their current places: moved ones at LineAt.
func filmLinePlaces(sh *filmShot) []filmDubLine {
	v := sh.Video
	if v == nil {
		return nil
	}
	out := append([]filmDubLine(nil), v.Lines...)
	if len(sh.LineAt) == len(out) {
		for i := range out {
			out[i].At = sh.LineAt[i]
		}
	}
	return out
}

// filmExportDub is a clip the export mixes again from its raw clip because its lines were moved.
type filmExportDub struct {
	RawKey string        `json:"rawKey"`
	Lines  []filmDubLine `json:"lines"`
	// Ambience: the raw clip's audio is scene sound kept under the lines.
	Ambience bool `json:"ambience,omitempty"`
}

// filmExportDubs matches filmExportClips: nil for clips used as they are.
func filmExportDubs(d *filmDocument) []*filmExportDub {
	out := []*filmExportDub{}
	for i := range d.Shots {
		sh := &d.Shots[i]
		v := sh.Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		// Clips are mixed again when their lines were moved or their mix kept the clip's own audio.
		moved := len(sh.LineAt) > 0 && len(sh.LineAt) == len(v.Lines)
		if len(v.Lines) == 0 || v.RawKey == "" || !moved && v.Mix >= filmMixVersion {
			out = append(out, nil)
			continue
		}
		out = append(out, &filmExportDub{RawKey: v.RawKey, Lines: filmLinePlaces(sh), Ambience: v.Ambience})
	}
	return out
}

// filmExportTrims lists the trims of the clips filmExportClips returns, in the same order.
func filmExportTrims(d *filmDocument) []filmClipTrim {
	out := []filmClipTrim{}
	for i := range d.Shots {
		v := d.Shots[i].Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		t := filmClipTrim{In: d.Shots[i].TrimIn, Out: d.Shots[i].TrimOut}
		if v.Start == filmStartFrame && t.In < filmContinueSkip {
			// The clip's first frame is the previous clip's last one: shown twice, the join hitches.
			t.In = filmContinueSkip
		}
		out = append(out, t)
	}
	return out
}

// filmContinueSkip is one frame at 24 fps: what an exact continuation skips at its start.
const filmContinueSkip = 1.0 / 24

// filmExportSourceOf identifies what an export is built from: the clips, plus trims and music once
// either is used (an episode with neither keeps the hash older exports were stored with).
func filmExportSourceOf(d *filmDocument) string {
	base := filmExportSourceBase(d)
	// Transitions join the hash only when used, so exports without them keep their hash.
	blends := filmExportBlends(d)
	switch {
	case len(d.Sounds) > 0:
		return storyHash(struct {
			Base   string
			Blends []filmBlend
			Sounds []filmSound
		}{base, blends, d.Sounds})
	case filmBlended(blends):
		return storyHash(struct {
			Base   string
			Blends []filmBlend
		}{base, blends})
	}
	return base
}

func filmExportSourceBase(d *filmDocument) string {
	keys, _, _ := filmExportClips(d, nil)
	trims := filmExportTrims(d)
	trimmed := false
	for _, t := range trims {
		trimmed = trimmed || t.In > 0 || t.Out > 0
	}
	dubs := filmExportDubs(d)
	moved := false
	for _, x := range dubs {
		moved = moved || x != nil
	}
	if !trimmed && d.Music == nil && !moved {
		return filmExportSource(keys)
	}
	if !moved {
		return storyHash(struct {
			Keys  []string
			Trims []filmClipTrim
			Music *filmMusic
		}{keys, trims, d.Music})
	}
	return storyHash(struct {
		Keys  []string
		Trims []filmClipTrim
		Music *filmMusic
		Dubs  []*filmExportDub
	}{keys, trims, d.Music, dubs})
}

// filmClipWindow turns a shot's trims into the processor's trim window for a clip of `duration`.
func filmClipWindow(t filmClipTrim, duration float64) (float64, float64) {
	if t.In <= 0 && t.Out <= 0 {
		return 0, 0
	}
	start := math.Min(t.In, math.Max(0, duration-filmMinKept))
	end := duration - t.Out
	if end < start+filmMinKept/2 {
		end = math.Min(duration, start+filmMinKept/2)
	}
	if t.Out <= 0 {
		end = 0
	}
	return start, end
}

func (f *FilmFacade) musicAvailable() bool {
	return f.storage != nil && f.options.MusicFetch != nil
}

// SetMusic stores an uploaded audio file as the episode's music track (replacing any previous one).
func (f *FilmFacade) SetMusic(c context.Context, projectID, user, key, name string, data []byte) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(key) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if !f.musicAvailable() {
		return dto.FilmEpisode{}, &DirectorError{Status: 503, Code: "MUSIC_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าระบบเพลงประกอบ"}
	}
	if len(data) == 0 || len(data) > FilmMusicMaxBytes {
		return dto.FilmEpisode{}, directorInvalid("file")
	}
	ext, kind := filmAudioKind(data)
	if ext == "" {
		return dto.FilmEpisode{}, &DirectorError{Status: 422, Code: "VALIDATION_ERROR", Message: "รองรับไฟล์เพลง MP3, WAV หรือ M4A เท่านั้น"}
	}
	if _, _, _, e := f.store.Episode(c, projectID, user); e != nil {
		return dto.FilmEpisode{}, e
	}
	name = strings.Join(strings.Fields(strings.TrimSuffix(name, filepath.Ext(name))), " ")
	if name == "" || !utf8.ValidString(name) {
		name = "เพลงประกอบ"
	}
	name = directorClipRunes(name, 80)
	seconds, e := filmAudioSeconds(c, data, ext)
	if e != nil || seconds > filmMusicMaxSeconds {
		return dto.FilmEpisode{}, &DirectorError{Status: 422, Code: "VALIDATION_ERROR", Message: "อ่านไฟล์เพลงไม่ได้ หรือยาวเกิน 20 นาที"}
	}
	hash := storyHash(struct {
		Action, Project, Name string
		Size                  int
	}{"film-music", projectID, name, len(data)})
	storeKey := fmt.Sprintf("film/%s/%s/music/%s%s", user, projectID, uuid.NewString(), ext)
	if e = f.storage.Upload(c, storeKey, data, kind); e != nil {
		return dto.FilmEpisode{}, e
	}
	_, e = f.store.ChangeEpisode(c, projectID, user, key, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, _ *models.DirectorSeries, _ []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		volume := filmMusicVolume
		if d.Music != nil {
			volume = d.Music.Volume
		}
		d.Music = &filmMusic{Key: storeKey, Name: name, Seconds: math.Round(seconds*10) / 10, Volume: volume}
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmCheckMusicPatch checks the values of a music (or library sound) change.
func filmCheckMusicPatch(in req.FilmMusicRequest) error {
	if in.Volume != nil && (math.IsNaN(*in.Volume) || *in.Volume < 0 || *in.Volume > 1) {
		return directorInvalid("volume")
	}
	if in.Start != nil && (math.IsNaN(*in.Start) || *in.Start < 0 || *in.Start > float64(filmTotalMax)) {
		return directorInvalid("start")
	}
	if in.TrimIn != nil && (math.IsNaN(*in.TrimIn) || *in.TrimIn < 0 || *in.TrimIn > filmMusicMaxSeconds) {
		return directorInvalid("trimIn")
	}
	if in.Length != nil && (math.IsNaN(*in.Length) || *in.Length < 0 || *in.Length > filmMusicMaxSeconds) {
		return directorInvalid("length")
	}
	if in.FadeIn != nil && (math.IsNaN(*in.FadeIn) || *in.FadeIn < 0 || *in.FadeIn > filmMusicFadeMax) {
		return directorInvalid("fadeIn")
	}
	if in.FadeOut != nil && (math.IsNaN(*in.FadeOut) || *in.FadeOut < 0 || *in.FadeOut > filmMusicFadeMax) {
		return directorInvalid("fadeOut")
	}
	return nil
}

// filmPatchMusic applies a checked change to a track; places, cuts and fades are kept to 0.1 s.
func filmPatchMusic(m *filmMusic, in req.FilmMusicRequest) error {
	if in.Volume != nil {
		m.Volume = math.Round(*in.Volume*100) / 100
	}
	if in.Start != nil {
		m.Start = math.Round(*in.Start*10) / 10
	}
	if in.TrimIn != nil {
		m.TrimIn = math.Round(*in.TrimIn*10) / 10
	}
	if in.Length != nil {
		m.Length = math.Round(*in.Length*10) / 10
	}
	if in.FadeIn != nil {
		v := math.Round(*in.FadeIn*10) / 10
		m.FadeIn = &v
	}
	if in.FadeOut != nil {
		v := math.Round(*in.FadeOut*10) / 10
		m.FadeOut = &v
	}
	// At least half a second of the song stays audible.
	if m.TrimIn > 0 && m.Seconds > 0 && m.TrimIn > m.Seconds-0.5 {
		return directorInvalid("trimIn")
	}
	if m.Length > 0 && m.Length < 0.5 {
		return directorInvalid("length")
	}
	return nil
}

// UpdateMusic changes the music volume, place, cut or fades, or removes the track.
func (f *FilmFacade) UpdateMusic(c context.Context, projectID, user string, in req.FilmMusicRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if !in.Remove && in.Volume == nil && in.Start == nil && in.TrimIn == nil && in.Length == nil && in.FadeIn == nil && in.FadeOut == nil {
		return dto.FilmEpisode{}, directorInvalid("volume")
	}
	if e := filmCheckMusicPatch(in); e != nil {
		return dto.FilmEpisode{}, e
	}
	hash := storyHash(struct {
		Action, Project string
		Input           req.FilmMusicRequest
	}{"film-music-update", projectID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, _ *models.DirectorSeries, _ []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if d.Music == nil {
			return nil, &DirectorError{Status: 409, Code: "NO_MUSIC", Message: "ตอนนี้ยังไม่มีเพลงประกอบ"}
		}
		switch {
		case in.Remove:
			d.Music = nil
		default:
			if e = filmPatchMusic(d.Music, in); e != nil {
				return nil, e
			}
		}
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmAudioKind accepts MP3, WAV and M4A/AAC; it returns the file extension and content type.
func filmAudioKind(data []byte) (string, string) {
	if len(data) > 8 && string(data[4:8]) == "ftyp" {
		return ".m4a", "audio/mp4"
	}
	switch kind := http.DetectContentType(data); {
	case kind == "audio/mpeg":
		return ".mp3", kind
	case kind == "audio/wave" || kind == "audio/wav" || kind == "audio/x-wav":
		return ".wav", "audio/wav"
	case kind == "audio/aac":
		return ".aac", kind
	}
	return "", ""
}

func filmAudioSeconds(c context.Context, data []byte, ext string) (float64, error) {
	dir, e := os.MkdirTemp("", "film-music-*")
	if e != nil {
		return 0, e
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "music"+ext)
	if e = os.WriteFile(path, data, 0o600); e != nil {
		return 0, e
	}
	return videoprocessing.AudioDuration(c, path)
}
