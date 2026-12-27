package facade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

// filmSeriesStore keeps a series, its episodes and its export in memory.
type filmSeriesStore struct {
	*filmFakeStore
	episodes []repo.FilmSeriesEpisode
	row      *models.FilmSeriesExport
	job      *models.FilmJob
	status   string
	waits    int
}

func (s *filmSeriesStore) Series(context.Context, string, string) (*models.DirectorSeries, error) {
	return &s.series, nil
}
func (s *filmSeriesStore) SeriesEpisodes(context.Context, string, string) ([]repo.FilmSeriesEpisode, error) {
	return s.episodes, nil
}
func (s *filmSeriesStore) SeriesExport(context.Context, string, string) (*models.FilmSeriesExport, error) {
	return s.row, nil
}
func (s *filmSeriesStore) QueueSeriesExport(_ context.Context, _, _, _, _ string, fn func(*models.DirectorSeries, *models.FilmSeriesExport) ([]byte, *models.FilmJob, error)) error {
	doc, job, e := fn(&s.series, s.row)
	if e != nil {
		return e
	}
	s.row, s.job = &models.FilmSeriesExport{SeriesID: s.series.ID, Document: doc, UpdatedAt: time.Now()}, job
	return nil
}
func (s *filmSeriesStore) write(fn func([]byte) ([]byte, error)) error {
	doc, e := fn(s.row.Document)
	if e == nil {
		s.row.Document = doc
	}
	return e
}
func (s *filmSeriesStore) ProgressSeriesExport(_ context.Context, _ *models.FilmJob, fn func([]byte) ([]byte, error)) error {
	return s.write(fn)
}
func (s *filmSeriesStore) CompleteSeriesExport(_ context.Context, _ *models.FilmJob, status string, fn func([]byte) ([]byte, error)) error {
	s.status = status
	return s.write(fn)
}
func (s *filmSeriesStore) Wait(_ context.Context, j *models.FilmJob, raw []byte, _ time.Time) error {
	j.Output, s.waits = raw, s.waits+1
	return nil
}

func filmSeriesFixture(t *testing.T, sizes [][]string) (*FilmFacade, *filmSeriesStore, *filmFakeMedia) {
	t.Helper()
	fake := &filmFakeStore{finished: map[uuid.UUID]string{}, refunded: map[uuid.UUID]bool{}}
	fake.series = models.DirectorSeries{Resolution: "720p", AspectRatio: "9:16"}
	fake.series.ID = uuid.New()
	store, media := &filmSeriesStore{filmFakeStore: fake}, &filmFakeMedia{uploads: map[string][]byte{}}
	for i, clips := range sizes {
		n, title := i+1, fmt.Sprintf("ep%d", i+1)
		p := models.DirectorProject{EpisodeNumber: &n, EpisodeTitle: &title}
		p.ID = uuid.New()
		d := filmDocument{Shots: []filmShot{}}
		for k, size := range clips {
			sh := filmShot{ID: fmt.Sprintf("%d-%d", i, k), Transition: "cut", Seconds: 1, Dialogue: []filmLine{{Line: fmt.Sprintf("บทพูด %d %d", i+1, k+1)}}}
			if size != "" {
				key := fmt.Sprintf("clip-%d-%d.mp4", i, k)
				path := filepath.Join(t.TempDir(), key)
				if out, e := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=s="+size+":r=24:d=1", "-f", "lavfi", "-i", "sine=f=440:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", path).CombinedOutput(); e != nil {
					t.Fatalf("make clip: %v %s", e, out)
				}
				data, _ := os.ReadFile(path)
				media.uploads[key] = data
				sh.Video = &filmVideo{Status: "succeeded", ClipKey: key, Native: true}
			}
			d.Shots = append(d.Shots, sh)
		}
		raw, _ := json.Marshal(d)
		store.episodes = append(store.episodes, repo.FilmSeriesEpisode{Project: p, Document: raw})
	}
	fetch := func(_ context.Context, u string) ([]byte, string, error) {
		data, ok := media.uploads[strings.TrimPrefix(u, "https://media/")]
		if !ok {
			return nil, "", errors.New("missing " + u)
		}
		return data, "video/mp4", nil
	}
	return NewFilmFacade(store, media, nil, nil, nil, FilmOptions{Processor: videoprocessing.NewFFmpegProcessor(""), VideoFetch: fetch}), store, media
}

func filmSeriesRun(t *testing.T, f *FilmFacade, s *filmSeriesStore) {
	t.Helper()
	for n := 0; s.status == ""; n++ {
		if n > 20 {
			t.Fatal("the job never ends")
		}
		if e := f.seriesExportJob(context.Background(), s.job); e != nil {
			t.Fatal(e)
		}
	}
}

func TestFilmSeriesExportJoinsEveryEpisodeInOrder(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	for name, c := range map[string]struct {
		sizes [][]string
		slice time.Duration
		waits int
	}{
		"one lease":      {[][]string{{"180x320", "180x320"}, {""}, {"180x320", ""}}, time.Minute, 0},
		"several leases": {[][]string{{"180x320"}, {"180x320"}, {"180x320"}}, 0, 3},
		"mixed sizes":    {[][]string{{"180x320"}, {"270x480"}}, time.Minute, 0},
	} {
		t.Run(name, func(t *testing.T) {
			old := filmSeriesExportSlice
			filmSeriesExportSlice = c.slice
			defer func() { filmSeriesExportSlice = old }()
			f, s, media := filmSeriesFixture(t, c.sizes)
			id := s.series.ID.String()
			clips, episodes, skipped := 0, 0, 0
			for _, ep := range c.sizes {
				ready := 0
				for _, size := range ep {
					if size != "" {
						ready++
					}
				}
				if ready > 0 {
					clips, episodes, skipped = clips+ready, episodes+1, skipped+len(ep)-ready
				}
			}
			before, e := f.GetSeriesExport(context.Background(), id, "u")
			if e != nil || before.Export != nil || !before.Available || len(before.Episodes) != len(c.sizes) {
				t.Fatalf("before: %+v %v", before, e)
			}
			queued, e := f.RequestSeriesExport(context.Background(), id, "u", req.FilmExportRequest{IdempotencyKey: uuid.NewString()})
			if e != nil || queued.Export.Status != "queued" || queued.ExportEpisodes != episodes || queued.Export.ClipCount != clips || queued.Export.Skipped != skipped {
				t.Fatalf("queued: %+v %+v %v", queued, queued.Export, e)
			}
			if _, e = f.RequestSeriesExport(context.Background(), id, "u", req.FilmExportRequest{IdempotencyKey: uuid.NewString()}); e == nil {
				t.Fatal("a second request waits for the first")
			}
			filmSeriesRun(t, f, s)
			done, e := f.GetSeriesExport(context.Background(), id, "u")
			if e != nil || s.status != "succeeded" || done.Export.URL == nil || done.Export.SrtURL == nil || done.Export.Stale || done.Export.Progress != 100 {
				t.Fatalf("done: status=%s %+v %v", s.status, done.Export, e)
			}
			if s.waits != c.waits {
				t.Errorf("leases given back %d times, want %d", s.waits, c.waits)
			}
			key := strings.TrimPrefix(*done.Export.URL, "https://media/")
			path := filepath.Join(t.TempDir(), "out.mp4")
			_ = os.WriteFile(path, media.uploads[key], 0o600)
			length, e := videoprocessing.MediaDuration(context.Background(), path)
			if e != nil || math.Abs(length-float64(clips)) > 0.3 {
				t.Errorf("length %.2f, want %d (%v)", length, clips, e)
			}
			srt := string(media.uploads[strings.TrimSuffix(key, ".mp4")+".srt"])
			if got := strings.Count(srt, "บทพูด"); got != clips {
				t.Errorf("subtitles have %d lines, want %d:\n%s", got, clips, srt)
			}
			if last := fmt.Sprintf("00:00:%02d", clips-1); !strings.Contains(srt, last) {
				t.Errorf("the last episode's subtitles are shifted to its place (%s):\n%s", last, srt)
			}

			// A changed episode makes the video stale.
			var d filmDocument
			_ = json.Unmarshal(s.episodes[0].Document, &d)
			d.Shots[0].Video.ClipKey = "other.mp4"
			s.episodes[0].Document, _ = json.Marshal(d)
			if again, _ := f.GetSeriesExport(context.Background(), id, "u"); !again.Export.Stale {
				t.Error("stale after a clip changed")
			}
		})
	}
}

func TestFilmSeriesExportNeedsAClipAndReportsTheEpisodeThatFailed(t *testing.T) {
	t.Parallel()
	f, s, _ := filmSeriesFixture(t, [][]string{{""}})
	id := s.series.ID.String()
	var de *DirectorError
	if _, e := f.RequestSeriesExport(context.Background(), id, "u", req.FilmExportRequest{IdempotencyKey: uuid.NewString()}); !errors.As(e, &de) || de.Code != "VIDEO_INCOMPLETE" {
		t.Fatalf("no clips: %v", e)
	}
	raw, _ := json.Marshal(filmDocument{Shots: []filmShot{{ID: "x", Video: &filmVideo{Status: "succeeded", ClipKey: "gone.mp4"}}}})
	s.episodes[0].Document = raw
	if _, e := f.RequestSeriesExport(context.Background(), id, "u", req.FilmExportRequest{IdempotencyKey: uuid.NewString()}); e != nil {
		t.Fatal(e)
	}
	filmSeriesRun(t, f, s)
	got, _ := f.GetSeriesExport(context.Background(), id, "u")
	if s.status != "failed" || got.Export.FailureMessage == nil || !strings.Contains(*got.Export.FailureMessage, "ตอนที่ 1") {
		t.Fatalf("status=%s %+v", s.status, got.Export)
	}
	// A job that died silently does not lock the series forever.
	var x filmSeriesExport
	_ = json.Unmarshal(s.row.Document, &x)
	x.Status = "processing"
	s.row.Document, _ = json.Marshal(x)
	s.row.UpdatedAt = time.Now().Add(-2 * filmSeriesExportStale)
	if got, _ = f.GetSeriesExport(context.Background(), id, "u"); got.Export.Status != "failed" {
		t.Fatalf("dead job: %+v", got.Export)
	}
}
