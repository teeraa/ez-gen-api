package facade

// Whole-series export (ภาพยนตร์): every episode, in episode order, as one MP4. Each episode is
// rendered exactly as its own export (cuts, transitions, music, sounds, dialogue) from its current
// clips, then the episodes are joined with a hard cut. A long series takes longer than one job
// lease, so finished episodes are stored and the job goes on in its next lease.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/subtitles"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

const (
	// filmSeriesExportMaxClips bounds one export's work and the size of its file.
	filmSeriesExportMaxClips = 400
	// filmSeriesExportStale frees a series whose export job died without reporting it.
	filmSeriesExportStale = time.Hour
)

// filmSeriesExportSlice is how long one lease renders before it stores what it has and lets go
// (Tick stops a job after 10 minutes).
var filmSeriesExportSlice = 4 * time.Minute

type filmSeriesExport struct {
	filmExport
	Episodes int `json:"episodes"`
}

type filmSeriesExportEpisode struct {
	No   int           `json:"no"`
	Film filmExportJob `json:"film"`
}

type filmSeriesExportJob struct {
	Episodes   []filmSeriesExportEpisode `json:"episodes"`
	Resolution string                    `json:"resolution"`
	Ratio      string                    `json:"ratio"`
}

// filmSeriesPart is a rendered episode; Key is empty while the file is only on this worker's disk.
type filmSeriesPart struct {
	Key     string          `json:"key"`
	Seconds float64         `json:"seconds"`
	Cues    []subtitles.Cue `json:"cues,omitempty"`
	path    string
}

type filmSeriesExportState struct {
	Parts []filmSeriesPart `json:"parts"`
}

// filmSeriesDoc is an episode of the series with its decoded document.
type filmSeriesDoc struct {
	project models.DirectorProject
	doc     filmDocument
	keys    []string
	skipped int
	drafts  int
}

func (x *filmSeriesDoc) no(i int) int {
	if x.project.EpisodeNumber != nil {
		return *x.project.EpisodeNumber
	}
	return i + 1
}

func (f *FilmFacade) seriesDocs(c context.Context, seriesID, user string) ([]filmSeriesDoc, error) {
	eps, e := f.store.SeriesEpisodes(c, seriesID, user)
	if e != nil {
		return nil, e
	}
	out := make([]filmSeriesDoc, 0, len(eps))
	for _, ep := range eps {
		x := filmSeriesDoc{project: ep.Project}
		if x.doc, e = filmDecode(&models.FilmEpisode{Document: ep.Document}); e != nil {
			return nil, e
		}
		x.keys, _, x.skipped = filmExportClips(&x.doc, nil)
		for i := range x.doc.Shots {
			if v := x.doc.Shots[i].Video; v != nil && v.Status == "succeeded" && v.ClipKey != "" && v.Draft {
				x.drafts++
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// filmSeriesExportSource identifies what a series export is built from: the episodes that have
// clips, in order, each as its own export identifies it.
func filmSeriesExportSource(docs []filmSeriesDoc) string {
	parts := []string{}
	for i := range docs {
		if len(docs[i].keys) > 0 {
			parts = append(parts, docs[i].project.ID.String()+":"+filmExportSourceOf(&docs[i].doc))
		}
	}
	return storyHash(parts)
}

// filmSeriesExportResolution is one size for every episode: the series', or 720p when every clip
// of the series is a 480p draft (see filmExportResolution).
func filmSeriesExportResolution(docs []filmSeriesDoc, series string) string {
	clips, drafts := 0, 0
	for _, x := range docs {
		clips, drafts = clips+len(x.keys), drafts+x.drafts
	}
	if clips > 0 && clips == drafts {
		return "720p"
	}
	return series
}

func filmSeriesExportOf(row *models.FilmSeriesExport) (*filmSeriesExport, error) {
	if row == nil {
		return nil, nil
	}
	var x filmSeriesExport
	if e := json.Unmarshal(row.Document, &x); e != nil {
		return nil, e
	}
	if (x.Status == "queued" || x.Status == "processing") && time.Since(row.UpdatedAt) > filmSeriesExportStale {
		message := filmAbandonMessage
		x.Status, x.Progress, x.FailureMessage = "failed", 0, &message
	}
	return &x, nil
}

// signExport fills an export's download links.
func (f *FilmFacade) signExport(c context.Context, ex *dto.FilmExport, key string, captions bool) error {
	if key == "" || f.storage == nil {
		return nil
	}
	u, t, e := signOptional(c, f.storage.SignedURL, key, time.Hour)
	if e != nil {
		return e
	}
	ex.URL, ex.ExpiresAt = u, t
	if !captions || u == nil {
		return nil
	}
	base := strings.TrimSuffix(key, ".mp4")
	if ex.SrtURL, _, e = signOptional(c, f.storage.SignedURL, base+".srt", time.Hour); e != nil {
		return e
	}
	ex.VttURL, _, e = signOptional(c, f.storage.SignedURL, base+".vtt", time.Hour)
	return e
}

func (f *FilmFacade) seriesExportAvailable() bool {
	return f.options.Processor != nil && f.options.VideoFetch != nil && f.storage != nil
}

// GetSeriesExport reports the series' latest export and what each episode would bring to a new one.
func (f *FilmFacade) GetSeriesExport(c context.Context, seriesID, user string) (dto.FilmSeriesExport, error) {
	out := dto.FilmSeriesExport{Available: f.seriesExportAvailable(), Episodes: []dto.FilmSeriesExportEpisode{}}
	if !filmUUID(seriesID) {
		return out, ErrFilmNotFound
	}
	if _, e := f.store.Series(c, seriesID, user); e != nil {
		return out, filmStoreError(e)
	}
	docs, e := f.seriesDocs(c, seriesID, user)
	if e != nil {
		return out, e
	}
	for i := range docs {
		x := &docs[i]
		no := x.no(i)
		out.Episodes = append(out.Episodes, dto.FilmSeriesExportEpisode{ProjectID: x.project.ID.String(), EpisodeNumber: &no, EpisodeTitle: x.project.EpisodeTitle, Shots: len(x.doc.Shots), Ready: len(x.keys), Drafts: x.drafts})
	}
	row, e := f.store.SeriesExport(c, seriesID, user)
	if e != nil {
		return out, e
	}
	x, e := filmSeriesExportOf(row)
	if e != nil || x == nil {
		return out, e
	}
	out.ExportEpisodes = x.Episodes
	out.Export = &dto.FilmExport{Status: x.Status, Progress: x.Progress, ClipCount: x.ClipCount, Skipped: x.Skipped, Subtitles: x.Subtitles, FailureMessage: x.FailureMessage, Stale: x.Status == "succeeded" && x.Source != filmSeriesExportSource(docs)}
	return out, f.signExport(c, out.Export, x.Key, x.Captions)
}

// RequestSeriesExport queues one video of every episode that has at least one finished clip.
func (f *FilmFacade) RequestSeriesExport(c context.Context, seriesID, user string, in req.FilmExportRequest) (dto.FilmSeriesExport, error) {
	if !filmUUID(seriesID) {
		return dto.FilmSeriesExport{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmSeriesExport{}, directorInvalid("idempotencyKey")
	}
	if !f.seriesExportAvailable() {
		return dto.FilmSeriesExport{}, &DirectorError{Status: 503, Code: "EXPORT_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าระบบรวมวิดีโอ"}
	}
	docs, e := f.seriesDocs(c, seriesID, user)
	if e != nil {
		return dto.FilmSeriesExport{}, e
	}
	hash := storyHash(struct {
		Action, Series string
		Input          req.FilmExportRequest
	}{"film-series-export", seriesID, in})
	e = f.store.QueueSeriesExport(c, seriesID, user, in.IdempotencyKey, hash, func(s *models.DirectorSeries, row *models.FilmSeriesExport) ([]byte, *models.FilmJob, error) {
		current, e := filmSeriesExportOf(row)
		if e != nil {
			return nil, nil, e
		}
		if current != nil && (current.Status == "queued" || current.Status == "processing") {
			return nil, nil, &DirectorError{Status: 409, Code: "EXPORT_BUSY", Message: "กำลังรวมทุกตอนอยู่ กรุณารอสักครู่"}
		}
		job := filmSeriesExportJob{Resolution: filmSeriesExportResolution(docs, s.Resolution), Ratio: s.AspectRatio}
		next := filmSeriesExport{filmExport: filmExport{Status: "queued", Source: filmSeriesExportSource(docs), Subtitles: in.Subtitles}}
		for i := range docs {
			x := &docs[i]
			if len(x.keys) == 0 {
				continue
			}
			next.ClipCount, next.Skipped, next.Episodes = next.ClipCount+len(x.keys), next.Skipped+x.skipped, next.Episodes+1
			job.Episodes = append(job.Episodes, filmSeriesExportEpisode{No: x.no(i), Film: f.filmExportJobOf(&x.doc, x.keys, in.Subtitles, job.Resolution, job.Ratio)})
		}
		if len(job.Episodes) == 0 {
			return nil, nil, &DirectorError{Status: 409, Code: "VIDEO_INCOMPLETE", Message: "ยังไม่มีตอนที่สร้างวิดีโอเสร็จ กรุณาสร้างวิดีโออย่างน้อย 1 ช็อตก่อน"}
		}
		if next.ClipCount > filmSeriesExportMaxClips {
			return nil, nil, &DirectorError{Status: 409, Code: "SERIES_TOO_LONG", Message: fmt.Sprintf("เรื่องนี้มี %d คลิป รวมครั้งเดียวได้ไม่เกิน %d คลิป", next.ClipCount, filmSeriesExportMaxClips)}
		}
		jobID := uuid.New()
		next.JobID = jobID.String()
		snapshot, e := json.Marshal(job)
		if e != nil {
			return nil, nil, e
		}
		doc, e := json.Marshal(next)
		return doc, &models.FilmJob{ID: jobID, SeriesID: s.ID, Kind: "series_export", TargetID: "series-export:" + seriesID, Snapshot: snapshot}, e
	})
	if e != nil {
		return dto.FilmSeriesExport{}, filmStoreError(e)
	}
	return f.GetSeriesExport(c, seriesID, user)
}

// filmStoreError maps a missing row to the film's own not-found error.
func filmStoreError(e error) error {
	if errors.Is(e, repo.ErrNotFound) {
		return ErrFilmNotFound
	}
	return e
}

func (f *FilmFacade) seriesExportState(c context.Context, j *models.FilmJob, final string, fn func(*filmSeriesExport)) error {
	update := func(doc []byte) ([]byte, error) {
		var x filmSeriesExport
		if e := json.Unmarshal(doc, &x); e != nil {
			return nil, e
		}
		if x.JobID != j.ID.String() {
			return doc, nil
		}
		fn(&x)
		return json.Marshal(x)
	}
	if final == "" {
		return f.store.ProgressSeriesExport(c, j, update)
	}
	return f.store.CompleteSeriesExport(c, j, final, update)
}

func (f *FilmFacade) seriesExportFail(c context.Context, j *models.FilmJob, message string, cause error) error {
	if cause != nil {
		log.Printf("film: series export job=%s failed: %v", j.ID, cause)
	}
	return f.seriesExportState(c, j, "failed", func(x *filmSeriesExport) { x.Status, x.Progress, x.FailureMessage = "failed", 0, &message })
}

func (f *FilmFacade) seriesExportJob(c context.Context, j *models.FilmJob) error {
	var in filmSeriesExportJob
	if e := json.Unmarshal(j.Snapshot, &in); e != nil || len(in.Episodes) == 0 {
		return f.seriesExportFail(c, j, "ข้อมูลงานไม่ถูกต้อง", e)
	}
	if !f.seriesExportAvailable() {
		return f.seriesExportFail(c, j, "ยังไม่ได้ตั้งค่าระบบรวมวิดีโอ", nil)
	}
	var state filmSeriesExportState
	if len(j.Output) > 0 {
		if e := json.Unmarshal(j.Output, &state); e != nil || len(state.Parts) > len(in.Episodes) {
			return f.seriesExportFail(c, j, "ข้อมูลงานไม่ถูกต้อง", e)
		}
	}
	dir, e := os.MkdirTemp("", "film-series-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	progress := func(p int) error {
		return f.seriesExportState(c, j, "", func(x *filmSeriesExport) { x.Status, x.Progress = "processing", max(x.Progress, p) })
	}
	started, fresh := time.Now(), 0
	// The episodes take 2-85 %, joining and storing the rest.
	at := func(i, p int) int { return 2 + (i*100+p)*83/(len(in.Episodes)*100) }
	for i := len(state.Parts); i < len(in.Episodes); i++ {
		if fresh > 0 && time.Since(started) > filmSeriesExportSlice {
			return f.seriesExportPark(c, j, &state)
		}
		if e = progress(at(i, 0)); e != nil {
			return e
		}
		sub := filepath.Join(dir, fmt.Sprintf("ep-%03d", i))
		if e = os.MkdirAll(sub, 0o700); e != nil {
			return e
		}
		data, cues, _, e := f.filmRender(c, fmt.Sprintf("%s/ep%d", j.ID, in.Episodes[i].No), &in.Episodes[i].Film, sub, func(p int) error { return progress(at(i, p)) })
		if e != nil {
			var fail *filmRenderError
			if errors.As(e, &fail) {
				return f.seriesExportFail(c, j, fmt.Sprintf("ตอนที่ %d: %s", in.Episodes[i].No, fail.message), fail.cause)
			}
			return e
		}
		path := filepath.Join(dir, fmt.Sprintf("part-%03d.mp4", i))
		if e = os.WriteFile(path, data, 0o600); e != nil {
			return e
		}
		_ = os.RemoveAll(sub)
		seconds, e := videoprocessing.MediaDuration(c, path)
		if e != nil {
			return f.seriesExportFail(c, j, fmt.Sprintf("ตอนที่ %d: รวมภาพยนตร์ไม่สำเร็จ กรุณาลองใหม่", in.Episodes[i].No), e)
		}
		state.Parts = append(state.Parts, filmSeriesPart{Seconds: seconds, Cues: cues, path: path})
		fresh++
	}
	if fresh > 0 && time.Since(started) > filmSeriesExportSlice {
		// Joining gets a whole lease of its own.
		return f.seriesExportPark(c, j, &state)
	}
	if e = progress(86); e != nil {
		return e
	}
	clips, cues, offset := make([]videoprocessing.Clip, len(state.Parts)), []subtitles.Cue{}, 0.0
	for i := range state.Parts {
		p := &state.Parts[i]
		if p.path == "" {
			p.path = filepath.Join(dir, fmt.Sprintf("part-%03d.mp4", i))
			u, _, e := f.storage.SignedURL(c, p.Key, 30*time.Minute)
			var data []byte
			if e == nil {
				data, _, e = f.options.VideoFetch(c, u)
			}
			if e == nil {
				e = os.WriteFile(p.path, data, 0o600)
			}
			if e != nil {
				return f.seriesExportFail(c, j, "โหลดตอนที่รวมไว้ไม่ได้ กรุณาลองใหม่", fmt.Errorf("part %d: %w", i+1, e))
			}
		}
		clips[i] = videoprocessing.Clip{Path: p.path}
		for _, q := range p.Cues {
			cues = append(cues, subtitles.Cue{Start: q.Start + offset, End: q.End + offset, Text: q.Text})
		}
		offset += p.Seconds
	}
	data, e := f.joinEpisodes(c, j, clips, in.Resolution, in.Ratio, dir)
	if e != nil || len(data) == 0 {
		return f.seriesExportFail(c, j, "ต่อทุกตอนเป็นวิดีโอเดียวไม่สำเร็จ กรุณาลองใหม่", fmt.Errorf("join %d episodes: %v", len(clips), e))
	}
	if e = progress(95); e != nil {
		return e
	}
	key := fmt.Sprintf("film/%s/series/%s/export/%s.mp4", j.UserID, j.SeriesID, j.ID)
	if e = f.storage.Upload(c, key, data, "video/mp4"); e != nil {
		return f.seriesExportFail(c, j, fmt.Sprintf("บันทึกวิดีโอรวมไม่ได้ (ไฟล์ขนาด %d MB) กรุณาลองใหม่", len(data)>>20), e)
	}
	if len(cues) > 0 {
		base := strings.TrimSuffix(key, ".mp4")
		if e = f.storage.Upload(c, base+".srt", subtitles.SRT(cues), "application/x-subrip"); e == nil {
			e = f.storage.Upload(c, base+".vtt", subtitles.VTT(cues), "text/vtt")
		}
		if e != nil {
			return f.seriesExportFail(c, j, "บันทึกไฟล์ซับไตเติลไม่ได้ กรุณาลองใหม่", e)
		}
	}
	return f.seriesExportState(c, j, "succeeded", func(x *filmSeriesExport) {
		x.Status, x.Progress, x.Key, x.FailureMessage, x.Captions = "succeeded", 100, key, nil, len(cues) > 0
	})
}

// seriesExportPark stores the episodes rendered so far and lets the next lease go on from them.
func (f *FilmFacade) seriesExportPark(c context.Context, j *models.FilmJob, state *filmSeriesExportState) error {
	for i := range state.Parts {
		p := &state.Parts[i]
		if p.Key != "" {
			continue
		}
		data, e := os.ReadFile(p.path)
		if e != nil {
			return e
		}
		key := fmt.Sprintf("film/%s/series/%s/export/%s-part-%03d.mp4", j.UserID, j.SeriesID, j.ID, i)
		if e = f.storage.Upload(c, key, data, "video/mp4"); e != nil {
			return f.seriesExportFail(c, j, "บันทึกไฟล์ภาพยนตร์ไม่ได้ กรุณาลองใหม่", e)
		}
		p.Key = key
	}
	raw, e := json.Marshal(state)
	if e != nil {
		return e
	}
	return f.store.Wait(c, j, raw, time.Now())
}

// joinEpisodes puts the episodes one after another: the picture as it is when they were encoded
// alike, otherwise encoded again at one size (a draft episode next to a 1080p one).
func (f *FilmFacade) joinEpisodes(c context.Context, j *models.FilmJob, clips []videoprocessing.Clip, resolution, ratio, dir string) ([]byte, error) {
	if len(clips) == 1 {
		return os.ReadFile(clips[0].Path)
	}
	if data, ok := f.exportJoin(c, j.ID.String(), clips, nil, dir); ok {
		return data, nil
	}
	merge := func(part []videoprocessing.Clip) ([]byte, error) {
		return f.options.Processor.Merge(c, videoprocessing.MergeRequest{Clips: part, OutputResolution: resolution, OutputAspectRatio: ratio, AudioVolume: 1, Fast: true})
	}
	if len(clips) <= filmMergeBatch {
		return merge(clips)
	}
	parts := []videoprocessing.Clip{}
	for start := 0; start < len(clips); start += filmMergeBatch {
		data, e := merge(clips[start:min(start+filmMergeBatch, len(clips))])
		if e != nil {
			return nil, e
		}
		path := filepath.Join(dir, fmt.Sprintf("group-%02d.mp4", start/filmMergeBatch))
		if e = os.WriteFile(path, data, 0o600); e != nil {
			return nil, e
		}
		parts = append(parts, videoprocessing.Clip{Path: path})
	}
	if data, ok := f.exportJoin(c, j.ID.String(), parts, nil, dir); ok {
		return data, nil
	}
	return merge(parts)
}
