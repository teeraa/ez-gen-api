package facade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/storage"
	"github.com/ez-gen/ez-gen-api/apps/utils"
)

// BytePlus signs output URLs for 24h; past that a download can never succeed.
var errInvalidVideoOutput = errors.New("invalid provider video output")

// errVoiceOverlayFailed: the clip came back but its voice-over could not be mixed in. The job
// fails visibly rather than saving the clip without the voice the user paid for.
var errVoiceOverlayFailed = errors.New("voice-over could not be mixed into the clip")

// voiceOverlay is a finished voice-over mixed over a clip's own sound when the clip is saved
// (stored in the job's effective inputs, so a finalized draft carries it over).
type voiceOverlay struct {
	Key string  `json:"key"`
	At  float64 `json:"at"`
	// Replace drops the clip's own sound: the people in it lip-sync to this voice. Such a voice is
	// stored as "voiceReplace", not as a flag on "voiceOverlay": every API process on the database
	// polls jobs, and one from before the flag ignored it and played both voices at once.
	Replace bool `json:"-"`
}

func newVoiceOverlay(key string, at float64) *voiceOverlay {
	if key == "" {
		return nil
	}
	return &voiceOverlay{Key: key, At: at}
}

// jobVoiceOverlay reads a job's voice-over, nil when it has none.
func jobVoiceOverlay(job *models.VideoGenerationJob) *voiceOverlay {
	var snap struct {
		VoiceOverlay *voiceOverlay `json:"voiceOverlay"`
		VoiceReplace *voiceOverlay `json:"voiceReplace"`
	}
	if len(job.EffectiveInputs) == 0 || json.Unmarshal(job.EffectiveInputs, &snap) != nil {
		return nil
	}
	if v := snap.VoiceReplace; v != nil && v.Key != "" {
		v.Replace = true
		return v
	}
	if snap.VoiceOverlay == nil || snap.VoiceOverlay.Key == "" {
		return nil
	}
	return snap.VoiceOverlay
}

// voiceOverlayMaxBytes bounds a stored voice-over read back for mixing (a 30 s MP3 is well under 1 MB).
const voiceOverlayMaxBytes = 20 << 20

var voiceOverlayHTTP = &http.Client{Timeout: 2 * time.Minute}

// readStoredVoice reads a voice-over back from our own storage. The provider fetcher only
// accepts BytePlus hosts, so it cannot read a Supabase link.
func readStoredVoice(ctx context.Context, store mediaStorage, key string) ([]byte, error) {
	u, _, err := store.SignedURL(ctx, key, 10*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("sign voice-over: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("voice-over request: %w", err)
	}
	res, err := voiceOverlayHTTP.Do(req)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err // the url.Error carries the signed link; keep it out of the logs
		}
		return nil, fmt.Errorf("download voice-over: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download voice-over: status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, voiceOverlayMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > voiceOverlayMaxBytes {
		return nil, fmt.Errorf("download voice-over: unusable body (%d bytes): %v", len(data), err)
	}
	return data, nil
}

// overlayJobVoice mixes the job's voice-over into the clip at path and returns the new video.
// A voice that cannot be downloaded is retried on the next poll; a mix that ffmpeg refuses fails
// the job (errVoiceOverlayFailed).
var overlayJobVoice = func(f *jobFacade, ctx context.Context, job *models.VideoGenerationJob, path string, v *voiceOverlay) ([]byte, error) {
	audio, err := readStoredVoice(ctx, f.storage, v.Key)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "violet-voice-overlay-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	voice, out := filepath.Join(dir, "voice"+filepath.Ext(v.Key)), filepath.Join(dir, "voiced.mp4")
	if err := os.WriteFile(voice, audio, 0o600); err != nil {
		return nil, err
	}
	if err := videoprocessing.OverlayVoice(ctx, path, voice, out, v.At, v.Replace); err != nil {
		log.Printf("[voice-overlay] job=%s: %v", job.ID, err)
		return nil, errVoiceOverlayFailed
	}
	return os.ReadFile(out)
}

const providerOutputLifetime = 24 * time.Hour

const signedURLTTL = time.Hour

type mediaStorage interface {
	Upload(ctx context.Context, key string, data []byte, contentType string) error
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
}

type modelRegistry interface {
	Lookup(internalID string) (modelark.ModelConfig, bool)
}

type mediaFetcher interface {
	Fetch(ctx context.Context, rawURL string) ([]byte, string, error)
}

// persistOutputs copies provider output into application storage. The thumbnail is
// best-effort: losing it must not block the video from being saved.
func (f *jobFacade) persistOutputs(ctx context.Context, job *models.VideoGenerationJob, videoURL, thumbURL string) (string, *string, error) {
	if videoURL == "" {
		return "", nil, fmt.Errorf("provider returned no video url")
	}
	userID, jobID := job.UserID.String(), job.ID.String()

	// Make the scratch file before downloading: a broken local disk must not cost a provider
	// download on every poll, because TOS links have a download quota (UrlQuotaExceed).
	if e := utils.EnsureTempDir(); e != nil {
		return "", nil, fmt.Errorf("scratch dir: %w", e)
	}
	tmp, e := os.CreateTemp("", "violet-provider-video-*.mp4")
	if e != nil {
		return "", nil, fmt.Errorf("scratch file: %w", e)
	}
	defer os.Remove(tmp.Name())
	data, contentType, err := f.fetcher.Fetch(ctx, videoURL)
	if err != nil {
		tmp.Close()
		return "", nil, fmt.Errorf("download video: %w", err)
	}
	if _, e = tmp.Write(data); e != nil {
		tmp.Close()
		return "", nil, e
	}
	tmp.Close()
	durationMs, e := videoprocessing.ProbeVideo(ctx, tmp.Name())
	if e != nil {
		return "", nil, fmt.Errorf("%w: %v", errInvalidVideoOutput, e)
	}
	duration := int(durationMs)
	job.OutputDurationMs = &duration
	if !strings.HasPrefix(contentType, "video/") {
		contentType = "video/mp4"
	}
	if v := jobVoiceOverlay(job); v != nil {
		// The clip carries only its own sound; the voice-over is the exact take the user chose.
		voiced, err := overlayJobVoice(f, ctx, job, tmp.Name(), v)
		if err != nil {
			return "", nil, err
		}
		data, contentType = voiced, "video/mp4"
	}
	mediaKey := storage.KeyForOutput(userID, jobID, storage.ExtForContentType(contentType, "mp4"))
	if err := f.storage.Upload(ctx, mediaKey, data, contentType); err != nil {
		return "", nil, fmt.Errorf("upload video: %w", err)
	}

	if thumbURL == "" {
		return mediaKey, nil, nil
	}
	thumb, thumbType, err := f.fetcher.Fetch(ctx, thumbURL)
	if err != nil {
		log.Printf("[storage] job=%s thumbnail download skipped: %v", jobID, err)
		return mediaKey, nil, nil
	}
	if !strings.HasPrefix(thumbType, "image/") {
		thumbType = "image/png"
	}
	thumbKey := storage.KeyForThumbnail(userID, jobID, storage.ExtForContentType(thumbType, "png"))
	if err := f.storage.Upload(ctx, thumbKey, thumb, thumbType); err != nil {
		log.Printf("[storage] job=%s thumbnail upload skipped: %v", jobID, err)
		return mediaKey, nil, nil
	}
	return mediaKey, &thumbKey, nil
}

func (f *jobFacade) BackfillOutputs(ctx context.Context, limit int) (int, error) {
	jobs, err := f.jobs.ListUnpersistedOutputs(ctx, limit)
	if err != nil {
		return 0, fmt.Errorf("backfill outputs: %w", err)
	}
	stored := 0
	for i := range jobs {
		job := &jobs[i]
		thumbURL := ""
		if job.OutputThumbKey != nil && isProviderURL(*job.OutputThumbKey) {
			thumbURL = *job.OutputThumbKey
		}
		mediaKey, thumbKey, err := f.persistOutputs(ctx, job, *job.OutputMediaKey, thumbURL)
		if err != nil {
			log.Printf("[storage] backfill job=%s failed: %v", job.ID, err)
			continue
		}
		if err := f.jobs.UpdateOutputKeys(ctx, job.ID.String(), mediaKey, thumbKey); err != nil {
			log.Printf("[storage] backfill job=%s update keys: %v", job.ID, err)
			continue
		}
		stored++
	}
	return stored, nil
}

func (f *jobFacade) attachResult(ctx context.Context, job *models.VideoGenerationJob, out *dto.JobDTO) {
	if job.Status != models.JobStatusSucceeded || job.OutputMediaKey == nil {
		return
	}
	mediaURL, expiresAt, err := f.resolveMediaURL(ctx, *job.OutputMediaKey)
	if err != nil {
		log.Printf("[storage] job=%s sign media url: %v", job.ID, err)
		return
	}
	out.Result = &dto.JobResult{
		MediaURL:  mediaURL,
		MediaType: strValOrDefault(job.OutputMediaType, "video"),
	}
	if !expiresAt.IsZero() {
		s := expiresAt.UTC().Format(time.RFC3339)
		out.Result.ExpiresAt = &s
	}
	if job.OutputThumbKey != nil {
		if thumbURL, _, err := f.resolveMediaURL(ctx, *job.OutputThumbKey); err == nil {
			out.Result.ThumbnailURL = thumbURL
		}
	}
}

// resolveMediaURL passes through provider URLs on rows written before outputs were
// persisted, so those jobs stay playable until the backfill moves them.
func (f *jobFacade) resolveMediaURL(ctx context.Context, key string) (string, time.Time, error) {
	return resolveMediaURL(ctx, f.storage, key)
}

func resolveMediaURL(ctx context.Context, store mediaStorage, key string) (string, time.Time, error) {
	if isProviderURL(key) {
		return key, time.Time{}, nil
	}
	return store.SignedURL(ctx, key, signedURLTTL)
}

func isProviderURL(key string) bool {
	return strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://")
}

func frameMimeType(key string) string {
	path := key
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	switch {
	case strings.HasSuffix(path, ".jpg"), strings.HasSuffix(path, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(path, ".webp"):
		return "image/webp"
	default:
		return "image/png"
	}
}
