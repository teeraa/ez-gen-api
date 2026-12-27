package facade

// Film export (ภาพยนตร์ phase 4): merges the episode's shot clips, in order, into one MP4. The
// dialogue becomes timed Thai subtitles: always stored as .srt and .vtt next to the film, and
// burned into the picture on request. Uses the shared FFmpeg processor; Director code is not changed.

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

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/subtitles"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

// The FFmpeg processor merges at most 20 clips per call; longer episodes are merged in batches.
const filmMergeBatch = 20

// filmExportFetchers is how many clips an export downloads at once.
const filmExportFetchers = 4

type filmExport struct {
	Status    string `json:"status"` // queued | processing | succeeded | failed
	Progress  int    `json:"progress"`
	JobID     string `json:"jobId"`
	Key       string `json:"key,omitempty"`
	Source    string `json:"source"` // hash of the clip keys the export is built from
	ClipCount int    `json:"clipCount"`
	Skipped   int    `json:"skipped"`
	Subtitles bool   `json:"subtitles"`
	// Captions: subtitle files were stored next to Key (same name, .srt and .vtt).
	Captions       bool    `json:"captions,omitempty"`
	FailureMessage *string `json:"failureMessage,omitempty"`
}

type filmExportJob struct {
	ClipKeys []string `json:"clipKeys"`
	// Subtitles is the per-clip text of jobs queued before Captions (burned, untimed).
	Subtitles []string `json:"subtitles,omitempty"`
	// Captions match ClipKeys: each clip's dialogue, timed where the lines were generated.
	Captions [][]filmCaption `json:"captions,omitempty"`
	// Burn draws the subtitles into the picture; the subtitle files are stored either way.
	Burn       bool   `json:"burn,omitempty"`
	Resolution string `json:"resolution"`
	Ratio      string `json:"ratio"`
	// Trims match ClipKeys; Music is mixed under the whole film.
	Trims []filmClipTrim `json:"trims,omitempty"`
	Music *filmMusic     `json:"music,omitempty"`
	// Dubs match ClipKeys: a clip whose dialogue lines were moved is mixed again from its raw clip.
	Dubs []*filmExportDub `json:"dubs,omitempty"`
	// Blends match ClipKeys: the transition into each clip (film_blend.go); the first is empty.
	Blends []filmBlend `json:"blends,omitempty"`
	// SoundTracks are the library sounds on the film (film_sound.go).
	SoundTracks []filmSound `json:"soundTracks,omitempty"`
}

// filmExportClips lists the succeeded clips in shot order and the matching subtitle text.
func filmExportClips(d *filmDocument, byID map[string]*models.FilmElement) ([]string, []string, int) {
	keys, subs, skipped := []string{}, []string{}, 0
	for i := range d.Shots {
		v := d.Shots[i].Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			skipped++
			continue
		}
		keys = append(keys, v.ClipKey)
		lines := []string{}
		for _, l := range d.Shots[i].Dialogue {
			lines = append(lines, l.Line)
		}
		subs = append(subs, strings.Join(lines, " "))
	}
	return keys, subs, skipped
}

func filmExportSource(keys []string) string { return storyHash(keys) }

// filmExportResolution is the size an export is made at: the series' resolution, but 720p (the
// smallest the processor makes) when every clip is a 480p draft. Upscaling drafts to 1080p adds
// no detail and made a draft export several times slower (every filter and the encode run on
// 2.25 times the pixels).
func filmExportResolution(d *filmDocument, series string) string {
	drafts, clips := 0, 0
	for i := range d.Shots {
		v := d.Shots[i].Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		clips++
		if v.Draft {
			drafts++
		}
	}
	if clips > 0 && drafts == clips {
		return "720p"
	}
	return series
}

// filmCaption is one dialogue line of an exported clip. Timed lines were generated (dubbed) and
// play at At for Seconds from the clip start; other lines (native speech, clips made before
// lines were kept) only have their text.
type filmCaption struct {
	Text    string  `json:"text"`
	At      float64 `json:"at,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
	Timed   bool    `json:"timed,omitempty"`
}

// filmExportCaptions lists the dialogue of the clips filmExportClips returns, in the same order.
func filmExportCaptions(d *filmDocument) [][]filmCaption {
	out := [][]filmCaption{}
	for i := range d.Shots {
		sh := &d.Shots[i]
		v := sh.Video
		if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
			continue
		}
		lines := []filmCaption{}
		if !v.Native && len(v.Lines) > 0 {
			for _, l := range filmLinePlaces(sh) {
				lines = append(lines, filmCaption{Text: l.Text, At: l.At, Seconds: l.Seconds, Timed: true})
			}
		} else {
			for _, l := range sh.Dialogue {
				lines = append(lines, filmCaption{Text: l.Line})
			}
		}
		out = append(out, lines)
	}
	return out
}

// filmClipSpan places a clip on the film: Offset is where it starts, TrimStart the source second
// it starts from and Kept how long it plays.
type filmClipSpan struct{ Offset, TrimStart, Kept float64 }

// filmCues turns the captions into subtitle cues on the film timeline. A timed line shows while
// it is spoken (cut by the clip's trims); lines without a time share their clip by length after a
// short lead-in. Long lines become several cues of at most two lines (subtitles.Place).
func filmCues(captions [][]filmCaption, spans []filmClipSpan, total float64) []subtitles.Cue {
	cues := []subtitles.Cue{}
	for i, lines := range captions {
		if i >= len(spans) {
			break
		}
		sp := spans[i]
		end := sp.Offset + sp.Kept
		untimed, weight := []filmCaption{}, 0
		for _, l := range lines {
			if strings.TrimSpace(l.Text) == "" {
				continue
			}
			if !l.Timed {
				untimed, weight = append(untimed, l), weight+subtitles.Width(l.Text)+1
				continue
			}
			start := sp.Offset + l.At - sp.TrimStart
			cues = append(cues, subtitles.Place(l.Text, math.Max(start, sp.Offset), math.Min(start+l.Seconds, end))...)
		}
		lead := math.Min(0.3, sp.Kept/10)
		at, room := sp.Offset+lead, sp.Kept-2*lead
		for _, l := range untimed {
			next := at + room*float64(subtitles.Width(l.Text)+1)/float64(weight)
			cues = append(cues, subtitles.Place(l.Text, at, next)...)
			at = next
		}
	}
	return subtitles.Tidy(cues, total)
}

func (f *FilmFacade) RequestExport(c context.Context, projectID, user string, in req.FilmExportRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if f.options.Processor == nil || f.options.VideoFetch == nil || f.storage == nil {
		return dto.FilmEpisode{}, &DirectorError{Status: 503, Code: "EXPORT_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าระบบรวมวิดีโอ"}
	}
	hash := storyHash(struct {
		Action, Project string
		Input           req.FilmExportRequest
	}{"film-export", projectID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, s *models.DirectorSeries, elements []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if d.Export != nil && (d.Export.Status == "queued" || d.Export.Status == "processing") {
			return nil, &DirectorError{Status: 409, Code: "EXPORT_BUSY", Message: "กำลังรวมภาพยนตร์อยู่ กรุณารอสักครู่"}
		}
		keys, _, skipped := filmExportClips(&d, filmElementMap(elements))
		if len(keys) == 0 {
			return nil, &DirectorError{Status: 409, Code: "VIDEO_INCOMPLETE", Message: "ยังไม่มีช็อตที่สร้างวิดีโอเสร็จ กรุณาสร้างวิดีโออย่างน้อย 1 ช็อตก่อน"}
		}
		raw, e := json.Marshal(f.filmExportJobOf(&d, keys, in.Subtitles, filmExportResolution(&d, s.Resolution), s.AspectRatio))
		if e != nil {
			return nil, e
		}
		jobID := uuid.New()
		d.Export = &filmExport{Status: "queued", JobID: jobID.String(), Source: filmExportSourceOf(&d), ClipCount: len(keys), Skipped: skipped, Subtitles: in.Subtitles}
		if e = filmEncode(ep, &d); e != nil {
			return nil, e
		}
		project := ep.ProjectID
		return []models.FilmJob{{ID: jobID, SeriesID: s.ID, ProjectID: &project, Kind: "export", TargetID: "export:" + projectID, Snapshot: raw, Cost: 0}}, nil
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmExportJobOf is everything filmRender needs to make the episode as it is now.
func (f *FilmFacade) filmExportJobOf(d *filmDocument, keys []string, burn bool, resolution, ratio string) filmExportJob {
	music := d.Music
	if music != nil && f.options.MusicFetch == nil {
		music = nil
	}
	return filmExportJob{ClipKeys: keys, Captions: filmExportCaptions(d), Burn: burn, Resolution: resolution, Ratio: ratio, Trims: filmExportTrims(d), Music: music, Dubs: filmExportDubs(d), Blends: filmExportBlends(d), SoundTracks: d.Sounds}
}

func (f *FilmFacade) exportState(c context.Context, j *models.FilmJob, final string, fn func(*filmExport)) error {
	update := func(ep *models.FilmEpisode) error {
		d, e := filmDecode(ep)
		if e != nil {
			return e
		}
		if d.Export == nil || d.Export.JobID != j.ID.String() {
			return nil
		}
		fn(d.Export)
		return filmEncode(ep, &d)
	}
	if final == "" {
		return f.store.ProgressEpisode(c, j, update)
	}
	return f.store.CompleteEpisode(c, j, final, false, update)
}

func (f *FilmFacade) exportFail(c context.Context, j *models.FilmJob, message string, cause error) error {
	if cause != nil {
		log.Printf("film: export job=%s failed: %v", j.ID, cause)
	}
	return f.exportState(c, j, "failed", func(x *filmExport) { x.Status, x.Progress, x.FailureMessage = "failed", 0, &message })
}

func (f *FilmFacade) exportJob(c context.Context, j *models.FilmJob) error {
	var in filmExportJob
	if e := json.Unmarshal(j.Snapshot, &in); e != nil || j.ProjectID == nil || len(in.ClipKeys) == 0 {
		return f.exportFail(c, j, "ข้อมูลงานไม่ถูกต้อง", e)
	}
	if f.options.Processor == nil || f.options.VideoFetch == nil {
		return f.exportFail(c, j, "ยังไม่ได้ตั้งค่าระบบรวมวิดีโอ", nil)
	}
	progress := func(p int) error {
		return f.exportState(c, j, "", func(x *filmExport) { x.Status, x.Progress = "processing", p })
	}
	if e := progress(5); e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "film-export-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	data, cues, _, e := f.filmRender(c, j.ID.String(), &in, dir, progress)
	if e != nil {
		var fail *filmRenderError
		if errors.As(e, &fail) {
			return f.exportFail(c, j, fail.message, fail.cause)
		}
		return e
	}
	if e = progress(90); e != nil {
		return e
	}
	key := fmt.Sprintf("film/%s/%s/export/%s.mp4", j.UserID, *j.ProjectID, j.ID)
	if e = f.storage.Upload(c, key, data, "video/mp4"); e != nil {
		return f.exportFail(c, j, "บันทึกไฟล์ภาพยนตร์ไม่ได้ กรุณาลองใหม่", e)
	}
	if len(cues) > 0 {
		base := strings.TrimSuffix(key, ".mp4")
		if e = f.storage.Upload(c, base+".srt", subtitles.SRT(cues), "application/x-subrip"); e == nil {
			e = f.storage.Upload(c, base+".vtt", subtitles.VTT(cues), "text/vtt")
		}
		if e != nil {
			return f.exportFail(c, j, "บันทึกไฟล์ซับไตเติลไม่ได้ กรุณาลองใหม่", e)
		}
	}
	return f.exportState(c, j, "succeeded", func(x *filmExport) {
		x.Status, x.Progress, x.Key, x.FailureMessage, x.Captions = "succeeded", 100, key, nil, len(cues) > 0
	})
}

// filmRenderError is a render that failed for good, with the message the user sees. Any other
// error of filmRender (a lost lease, no disk) leaves the job to be tried again.
type filmRenderError struct {
	message string
	cause   error
}

func (e *filmRenderError) Error() string { return fmt.Sprintf("%s: %v", e.message, e.cause) }

func filmRenderFail(message string, cause error) error { return &filmRenderError{message, cause} }

// filmRender makes one episode's film in dir: its clips cut, joined and mixed with its music and
// sounds. It returns the MP4, the dialogue cues and the film's length; tag names the job in logs.
func (f *FilmFacade) filmRender(c context.Context, tag string, in *filmExportJob, dir string, progress func(int) error) ([]byte, []subtitles.Cue, float64, error) {
	if in.Captions == nil && len(in.Subtitles) > 0 {
		// Queued before captions: the per-clip text, burned and spread over each clip.
		in.Burn = true
		for _, text := range in.Subtitles {
			in.Captions = append(in.Captions, []filmCaption{{Text: text}})
		}
	}
	captioned := false
	for _, lines := range in.Captions {
		captioned = captioned || len(lines) > 0
	}
	clips := make([]videoprocessing.Clip, 0, len(in.ClipKeys))
	spans := make([]filmClipSpan, 0, len(in.ClipKeys))
	filmLength := 0.0
	// Transitions overlap clips, so every clip's kept length is needed to place them.
	blended := filmBlended(in.Blends)
	sounded := len(in.SoundTracks) > 0
	measure := in.Music != nil || captioned || blended || sounded
	kept := make([]float64, len(in.ClipKeys))
	// Clips are fetched (and old dubbed clips re-mixed) a few at a time: one by one, a long film
	// spent most of its export waiting on downloads.
	fetchErrs := make([]error, len(in.ClipKeys))
	done := make(chan int, len(in.ClipKeys))
	slots := make(chan struct{}, filmExportFetchers)
	for i, key := range in.ClipKeys {
		go func(i int, key string) {
			slots <- struct{}{}
			defer func() { <-slots; done <- i }()
			u, _, e := f.storage.SignedURL(c, key, 30*time.Minute)
			var data []byte
			if e == nil {
				data, _, e = f.options.VideoFetch(c, u)
			}
			if e == nil && i < len(in.Dubs) && in.Dubs[i] != nil {
				data, e = f.exportRedub(c, in.Dubs[i], dir, i, *in)
			}
			if e == nil {
				e = os.WriteFile(filepath.Join(dir, fmt.Sprintf("clip-%03d.mp4", i)), data, 0o600)
			}
			fetchErrs[i] = e
		}(i, key)
	}
	for n := range in.ClipKeys {
		<-done
		if e := progress(5 + (n+1)*45/len(in.ClipKeys)); e != nil {
			// Let the running fetches finish before the temporary folder is removed.
			for k := n + 1; k < len(in.ClipKeys); k++ {
				<-done
			}
			return nil, nil, 0, e
		}
	}
	for i := range in.ClipKeys {
		e := fetchErrs[i]
		path := filepath.Join(dir, fmt.Sprintf("clip-%03d.mp4", i))
		clip := videoprocessing.Clip{Path: path}
		trimmed := i < len(in.Trims) && (in.Trims[i].In > 0 || in.Trims[i].Out > 0)
		if e == nil && (trimmed || measure) {
			var length float64
			if length, e = videoprocessing.MediaDuration(c, path); e == nil {
				var t filmClipTrim
				if i < len(in.Trims) {
					t = in.Trims[i]
				}
				clip.TrimStart, clip.TrimEnd = filmClipWindow(t, length)
				end := clip.TrimEnd
				if end == 0 {
					end = length
				}
				kept[i] = end - clip.TrimStart
			}
		}
		if e != nil {
			return nil, nil, 0, filmRenderFail("โหลดคลิปสำหรับรวมภาพยนตร์ไม่ได้ กรุณาลองใหม่", fmt.Errorf("clip %d: %w", i+1, e))
		}
		clips = append(clips, clip)
	}
	for i := 1; blended && i < len(clips); i++ {
		if i >= len(in.Blends) || in.Blends[i].Name == "" {
			continue
		}
		if s := filmBlendSeconds(in.Blends[i].Seconds, kept[i-1], kept[i]); s > 0 {
			clips[i].Transition, clips[i].TransitionDuration = in.Blends[i].Name, s
		}
	}
	// A transition starts its clip that much before the previous one ends.
	for i := range clips {
		if kept[i] == 0 {
			continue
		}
		offset := math.Max(0, filmLength-clips[i].TransitionDuration)
		spans = append(spans, filmClipSpan{Offset: offset, TrimStart: clips[i].TrimStart, Kept: kept[i]})
		filmLength = offset + kept[i]
	}
	if e := progress(55); e != nil {
		return nil, nil, 0, e
	}
	music, e := f.exportMusic(c, in.Music, dir, filmLength)
	if e != nil {
		return nil, nil, 0, filmRenderFail("โหลดเพลงประกอบไม่ได้ กรุณาลองใหม่", e)
	}
	sfx, e := f.exportSounds(c, in.SoundTracks, filmLength, dir)
	if e != nil {
		return nil, nil, 0, filmRenderFail("โหลดเสียงประกอบจากคลังไม่ได้ กรุณาลองใหม่", e)
	}
	cues := filmCues(in.Captions, spans, filmLength)
	burn := ""
	if len(cues) > 0 && in.Burn {
		burn = filepath.Join(dir, "film.srt")
		if e = os.WriteFile(burn, subtitles.SRT(cues), 0o600); e != nil {
			return nil, nil, 0, e
		}
	}
	// With mastering the music is mixed in the master pass, ducked under dialogue.
	mergeMusic := music
	mastered := f.options.Master != nil && len(music) > 0
	if mastered {
		mergeMusic = nil
	}
	// Library sounds are placed effects, mixed with the clips (never ducked like the music bed).
	mergeTracks := append(append([]videoprocessing.AudioTrack{}, sfx...), mergeMusic...)
	var data []byte
	joined := false
	if burn == "" {
		data, joined = f.exportJoin(c, tag, clips, mergeTracks, dir)
	}
	if joined {
		// The clips' own picture, untouched.
	} else if len(clips) <= filmMergeBatch {
		data, e = f.options.Processor.Merge(c, videoprocessing.MergeRequest{Clips: clips, OutputResolution: in.Resolution, OutputAspectRatio: in.Ratio, AudioVolume: 1, AudioTracks: mergeTracks, Subtitles: burn, Fast: true})
	} else {
		parts := []videoprocessing.Clip{}
		for start := 0; start < len(clips) && e == nil; start += filmMergeBatch {
			end := min(start+filmMergeBatch, len(clips))
			var part []byte
			// A batch starts with a plain clip; the transition into it joins the batches below.
			batch := append([]videoprocessing.Clip(nil), clips[start:end]...)
			batch[0].Transition, batch[0].TransitionDuration = "", 0
			part, e = f.options.Processor.Merge(c, videoprocessing.MergeRequest{Clips: batch, OutputResolution: in.Resolution, OutputAspectRatio: in.Ratio, AudioVolume: 1, Fast: true})
			if e == nil {
				path := filepath.Join(dir, fmt.Sprintf("part-%02d.mp4", start/filmMergeBatch))
				if e = os.WriteFile(path, part, 0o600); e == nil {
					parts = append(parts, videoprocessing.Clip{Path: path, Transition: clips[start].Transition, TransitionDuration: clips[start].TransitionDuration})
				}
			}
		}
		if e == nil {
			data, e = f.options.Processor.Merge(c, videoprocessing.MergeRequest{Clips: parts, OutputResolution: in.Resolution, OutputAspectRatio: in.Ratio, AudioVolume: 1, AudioTracks: mergeTracks, Subtitles: burn, Fast: true})
		}
	}
	if e != nil || len(data) == 0 {
		return nil, nil, 0, filmRenderFail("รวมภาพยนตร์ไม่สำเร็จ กรุณาลองใหม่", fmt.Errorf("merge %d clips: %v", len(clips), e))
	}
	if mastered {
		if e = progress(80); e != nil {
			return nil, nil, 0, e
		}
		if data, e = f.masterExport(c, dir, data, music); e != nil {
			return nil, nil, 0, filmRenderFail("ปรับระดับเสียงภาพยนตร์ไม่สำเร็จ กรุณาลองใหม่", e)
		}
	}
	return data, cues, filmLength, nil
}

// filmJoin is replaced in tests so they need no ffmpeg.
var filmJoin = videoprocessing.JoinCopy

// exportJoin joins the clips as they are, without encoding the picture. It reports false when
// something in the film needs the picture encoded (trims, transitions, clips of different sizes),
// so the export merges it instead.
func (f *FilmFacade) exportJoin(c context.Context, tag string, clips []videoprocessing.Clip, tracks []videoprocessing.AudioTrack, dir string) ([]byte, bool) {
	path := filepath.Join(dir, "joined.mp4")
	e := filmJoin(c, clips, tracks, path)
	var data []byte
	if e == nil {
		data, e = os.ReadFile(path)
	}
	if e != nil {
		log.Printf("film: export job=%s encodes the picture: %v", tag, e)
		return nil, false
	}
	return data, len(data) > 0
}

// masterExport runs the audio master (Options.Master) over the merged film.
func (f *FilmFacade) masterExport(c context.Context, dir string, merged []byte, music []videoprocessing.AudioTrack) ([]byte, error) {
	src, dst := filepath.Join(dir, "merged.mp4"), filepath.Join(dir, "mastered.mp4")
	if e := os.WriteFile(src, merged, 0o600); e != nil {
		return nil, e
	}
	var bed *videoprocessing.AudioTrack
	if len(music) > 0 {
		bed = &music[0]
	}
	if e := f.options.Master(c, src, dst, bed); e != nil {
		return nil, fmt.Errorf("master: %w", e)
	}
	return os.ReadFile(dst)
}

// exportMusic downloads the music track and places it under the whole film with a short fade-out.
func (f *FilmFacade) exportMusic(c context.Context, m *filmMusic, dir string, length float64) ([]videoprocessing.AudioTrack, error) {
	if m == nil || f.options.MusicFetch == nil || length <= 0 {
		return nil, nil
	}
	u, _, e := f.storage.SignedURL(c, m.Key, 30*time.Minute)
	var data []byte
	if e == nil {
		data, _, e = f.options.MusicFetch(c, u)
	}
	if e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "music"+filepath.Ext(m.Key))
	if e = os.WriteFile(path, data, 0o600); e != nil {
		return nil, e
	}
	seconds, e := videoprocessing.AudioDuration(c, path)
	if e != nil {
		return nil, e
	}
	track, ok := filmMusicTrack(m, seconds, length)
	if !ok {
		return nil, nil
	}
	track.Path = path
	return []videoprocessing.AudioTrack{track}, nil
}

// exportRedub mixes a clip's dialogue lines at their moved places over its raw clip.
func (f *FilmFacade) exportRedub(c context.Context, x *filmExportDub, dir string, n int, in filmExportJob) ([]byte, error) {
	if f.options.MusicFetch == nil || f.options.Processor == nil {
		return nil, fmt.Errorf("audio fetch not configured")
	}
	fetch := func(key string, get func(context.Context, string) ([]byte, string, error)) ([]byte, error) {
		u, _, e := f.storage.SignedURL(c, key, 30*time.Minute)
		if e != nil {
			return nil, e
		}
		data, _, e := get(c, u)
		return data, e
	}
	raw, e := fetch(x.RawKey, f.options.VideoFetch)
	if e != nil {
		return nil, fmt.Errorf("raw clip: %w", e)
	}
	rawPath := filepath.Join(dir, fmt.Sprintf("raw-%03d.mp4", n))
	if e = os.WriteFile(rawPath, raw, 0o600); e != nil {
		return nil, e
	}
	length, e := videoprocessing.MediaDuration(c, rawPath)
	if e != nil {
		return nil, e
	}
	lines := []filmDubbed{}
	for k, l := range x.Lines {
		audio, e := fetch(l.Key, f.options.MusicFetch)
		if e != nil {
			return nil, fmt.Errorf("line %d: %w", k, e)
		}
		path := filepath.Join(dir, fmt.Sprintf("line-%03d-%02d.mp3", n, k))
		if e = os.WriteFile(path, audio, 0o600); e != nil {
			return nil, e
		}
		// A line moved near the end is cut at the clip end; one past it is dropped.
		if l.At >= length-0.05 {
			continue
		}
		l.Seconds = min(l.Seconds, length-l.At)
		lines = append(lines, filmDubbed{filmDubLine: l, Path: path})
	}
	if len(lines) == 0 {
		return raw, nil
	}
	// Only the sound changes: keep the raw clip's picture as it is when it can be copied.
	volume, mixed := filmLineClipVolume(x.Ambience), filepath.Join(dir, fmt.Sprintf("mixed-%03d.mp4", n))
	if e = filmJoin(c, []videoprocessing.Clip{{Path: rawPath, Volume: &volume}}, filmLineTracks(c, rawPath, lines), mixed); e == nil {
		return os.ReadFile(mixed)
	}
	log.Printf("film: export clip %d encodes the picture for its lines: %v", n+1, e)
	// The re-mixed clip is encoded again by the merge: a quick encode at the export's size.
	return f.mixLines(c, rawPath, lines, in.Resolution, in.Ratio, false, x.Ambience, true)
}

// filmMusicFades are the fades of a song that plays for play seconds. Unset ones are automatic: a
// short fade-in when the song starts part-way, and up to 2 s out at its end. Fades longer than the
// song together are shortened in proportion.
func filmMusicFades(m *filmMusic, from, play float64) (float64, float64) {
	in, out := 0.0, min(2, play/4)
	if from > 0 {
		in = min(0.5, play/4)
	}
	if m.FadeIn != nil {
		in = *m.FadeIn
	}
	if m.FadeOut != nil {
		out = *m.FadeOut
	}
	if in+out > play {
		scale := play / (in + out)
		in, out = in*scale, out*scale
	}
	return in, out
}

// filmMusicTrack cuts the song to its trimmed span and to the film, with its fades.
func filmMusicTrack(m *filmMusic, seconds, film float64) (videoprocessing.AudioTrack, bool) {
	from := min(max(0, m.TrimIn), seconds)
	play := seconds - from
	if m.Length > 0 {
		play = min(play, m.Length)
	}
	play = min(play, film-m.Start)
	if play < 0.1 {
		return videoprocessing.AudioTrack{}, false
	}
	t := videoprocessing.AudioTrack{TrimStart: from, TrimEnd: from + play, At: m.Start, Volume: m.Volume}
	t.FadeIn, t.FadeOut = filmMusicFades(m, from, play)
	return t, true
}
