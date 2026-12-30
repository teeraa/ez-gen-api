package facade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/promptcompiler"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

const (
	filmVideoPoll  = 10 * time.Second
	filmVideoRetry = 30 * time.Second
	// filmBusyRetryWindow is how long a submission refused for rate limiting keeps being retried.
	filmBusyRetryWindow  = 30 * time.Minute
	filmVideoDeadline    = 2 * time.Hour
	filmVideoFetchWindow = 20 * time.Hour
	// A "continue" shot waits this long for the previous shot's clip before it gives up.
	filmDependencyWait = 3 * time.Hour
	// filmMaxAttempts is how many consecutive crashes a job may cause before it is stopped and
	// refunded; filmCrashBackoff (times the attempt) delays the claim after a panic.
	filmMaxAttempts  = 3
	filmCrashBackoff = 30 * time.Second
)

// Tick runs one film job. It returns repo.ErrNotFound when nothing is runnable. A panic in a job
// is recovered: the lease is released so the job is tried again soon, and a job that crashed
// filmMaxAttempts times in a row is stopped and refunded instead of being claimed forever.
// filmWorkerName names this process in job logs: when several API processes share one database,
// the log shows which of them ran (or failed) a job.
var filmWorkerName = func() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s pid=%d", host, os.Getpid())
}()

func (f *FilmFacade) Tick(ctx context.Context) (err error) {
	j, e := f.store.Claim(ctx)
	if e != nil {
		return e
	}
	log.Printf("film: job=%s kind=%s claimed attempts=%d by %s", j.ID, j.Kind, j.Attempts, filmWorkerName)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("film: job=%s kind=%s panic: %v\n%s", j.ID, j.Kind, r, debug.Stack())
			until := time.Now().Add(filmCrashBackoff * time.Duration(j.Attempts+1))
			if e := f.store.Release(context.WithoutCancel(ctx), j, fmt.Sprintf("panic: %v", r), until); e != nil {
				log.Printf("film: job=%s release after panic: %v", j.ID, e)
			}
			err = fmt.Errorf("film job %s panicked: %v", j.ID, r)
		}
	}()
	c, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	switch {
	case j.Attempts > filmMaxAttempts+1:
		// Stopping the job the normal way crashed too: end it without touching its target.
		log.Printf("film: job=%s kind=%s ended after %d crashes", j.ID, j.Kind, j.Attempts)
		return f.store.CompleteEpisode(c, j, "failed", true, func(*models.FilmEpisode) error { return nil })
	case j.Attempts > filmMaxAttempts:
		return f.abandon(c, j)
	}
	return f.run(c, j)
}

// filmRetention is how long idempotency receipts and the snapshots of finished jobs are kept.
const filmRetention = 30 * 24 * time.Hour

// Cleanup removes film data past filmRetention (see FilmRepository.Cleanup).
func (f *FilmFacade) Cleanup(ctx context.Context) error {
	n, e := f.store.Cleanup(ctx, time.Now().Add(-filmRetention))
	if n > 0 {
		log.Printf("film: cleanup touched %d row(s)", n)
	}
	return e
}

// filmAbandonMessage is shown on the element, shot, plan or export of a stopped job.
const filmAbandonMessage = "ระบบทำงานนี้ไม่สำเร็จหลายครั้งติดกันจึงหยุดไว้ กรุณาลองใหม่"

// abandon stops a job that keeps crashing the worker: its target shows a failure and its points
// are refunded, through the same path as an ordinary failure of that kind.
func (f *FilmFacade) abandon(c context.Context, j *models.FilmJob) error {
	last := ""
	if j.LastError != nil {
		last = *j.LastError
	}
	cause := fmt.Errorf("stopped after %d crashes: %s", j.Attempts, last)
	switch j.Kind {
	case "element_image":
		var in filmElementJob
		if json.Unmarshal(j.Snapshot, &in) == nil && in.ElementID != "" {
			return f.elementFail(c, j, in.ElementID, "JOB_ABANDONED", filmAbandonMessage, cause)
		}
	case "shot_video":
		var in filmVideoJob
		if json.Unmarshal(j.Snapshot, &in) == nil && in.ShotID != "" {
			return f.videoFail(c, j, &in, true, "JOB_ABANDONED", filmAbandonMessage, cause)
		}
	case "plan":
		return f.planFail(c, j, filmAbandonMessage, cause)
	case "export":
		return f.exportFail(c, j, filmAbandonMessage, cause)
	case "series_export":
		return f.seriesExportFail(c, j, filmAbandonMessage, cause)
	case "shot_redub":
		var in filmRedubJob
		if json.Unmarshal(j.Snapshot, &in) == nil && in.ShotID != "" {
			return f.redubFail(c, j, &in, filmAbandonMessage, cause)
		}
	}
	log.Printf("film: job=%s kind=%s %v", j.ID, j.Kind, cause)
	return f.store.CompleteEpisode(c, j, "failed", true, func(*models.FilmEpisode) error { return nil })
}

// run dispatches a claimed job to its kind.
func (f *FilmFacade) run(c context.Context, j *models.FilmJob) error {
	switch j.Kind {
	case "element_image":
		return f.elementJob(c, j)
	case "shot_video":
		return f.videoJob(c, j)
	case "plan":
		return f.planJob(c, j)
	case "export":
		return f.exportJob(c, j)
	case "shot_redub":
		return f.redubJob(c, j)
	case "series_export":
		return f.seriesExportJob(c, j)
	}
	return f.store.CompleteEpisode(c, j, "failed", true, func(*models.FilmEpisode) error { return nil })
}

// ---------- Element images ----------

type filmElementState struct {
	ImageKey string `json:"imageKey,omitempty"`
}

func filmImageExt(data []byte) (string, string) {
	kind := http.DetectContentType(data)
	if kind == "image/jpeg" {
		return ".jpg", kind
	}
	return ".png", "image/png"
}

func (f *FilmFacade) elementFail(c context.Context, j *models.FilmJob, elementID, code, message string, cause error) error {
	if cause != nil {
		log.Printf("film: job=%s element=%s failed code=%s: %v", j.ID, elementID, code, cause)
	}
	return f.store.CompleteElement(c, j, elementID, "failed", true, func(el *models.FilmElement) error {
		el.ImageStatus, el.FailureCode, el.FailureMessage = "failed", &code, &message
		return nil
	})
}

func (f *FilmFacade) generate(c context.Context, request modelark.ImageRequest) ([]byte, string, string, error) {
	data, e := f.images.GenerateImage(c, request)
	if e != nil {
		code, message := "IMAGE_GENERATION_FAILED", "สร้างภาพไม่สำเร็จ กรุณาลองใหม่"
		if known, _ := storyDefinitiveImageError(e); known != nil && known.Message != "" {
			code, message = known.Code, known.Message
		}
		return nil, code, message, e
	}
	if !storyValidImage(data) {
		return nil, "IMAGE_INVALID", "ได้ภาพที่ใช้งานไม่ได้ กรุณาลองใหม่", errors.New("invalid image data")
	}
	return data, "", "", nil
}

func (f *FilmFacade) elementJob(c context.Context, j *models.FilmJob) error {
	var in filmElementJob
	if e := json.Unmarshal(j.Snapshot, &in); e != nil {
		return f.elementFail(c, j, "", "INVALID_JOB", "ข้อมูลงานไม่ถูกต้อง", e)
	}
	if _, e := f.store.Element(c, in.ElementID, j.UserID.String()); errors.Is(e, repo.ErrNotFound) {
		return f.store.CompleteElement(c, j, in.ElementID, "cancelled", true, func(*models.FilmElement) error { return nil })
	} else if e != nil {
		return e
	}
	if f.images == nil || f.storage == nil {
		return f.elementFail(c, j, in.ElementID, "IMAGE_UNAVAILABLE", "ระบบสร้างภาพยังไม่พร้อมใช้งาน", nil)
	}
	if e := f.store.MarkElementProcessing(c, j, in.ElementID); e != nil {
		return e
	}
	var state filmElementState
	if len(j.Output) > 0 {
		_ = json.Unmarshal(j.Output, &state)
	}
	base := fmt.Sprintf("film/%s/%s/elements/%s/%s", j.UserID, j.SeriesID, in.ElementID, j.ID)
	source := in.SourceKey
	if in.Mode == "generate" {
		if state.ImageKey == "" {
			size := ImageSize("3:4")
			if in.Kind == "location" {
				size = directorImageSize(in.Ratio)
			}
			data, code, message, e := f.generate(c, modelark.ImageRequest{Model: in.ImageModel, Prompt: filmElementPrompt(in), Size: size})
			if e != nil {
				return f.elementFail(c, j, in.ElementID, code, message, e)
			}
			ext, kind := filmImageExt(data)
			key := base + ext
			if e = f.storage.Upload(c, key, data, kind); e != nil {
				return f.store.Wait(c, j, j.Output, time.Now().Add(filmVideoRetry))
			}
			state.ImageKey = key
			raw, _ := json.Marshal(state)
			if e = f.store.RecordOutput(c, j, raw); e != nil {
				return e
			}
			j.Output = raw
		}
		source = state.ImageKey
	}
	synthetic := ""
	if in.Filmed && in.subject() == filmSubjectHuman {
		u, _, e := f.storage.SignedURL(c, source, time.Hour)
		if e == nil && f.options.ReferenceCheck != nil {
			e = f.options.ReferenceCheck(c, u)
		}
		if e != nil {
			return f.elementFail(c, j, in.ElementID, "REFERENCE_UNAVAILABLE", "เปิดภาพตัวละครไม่ได้ กรุณาลองใหม่", e)
		}
		data, code, message, e := f.generate(c, modelark.ImageRequest{Model: in.ImageModel, Prompt: filmCastingPrompt(in), Size: ImageSize("3:4"), ReferenceURLs: []string{u}})
		if e != nil {
			return f.elementFail(c, j, in.ElementID, code, message, e)
		}
		ext, kind := filmImageExt(data)
		key := base + "-casting" + ext
		if in.Recipe == filmFaceStylized {
			key = base + filmStylizedCastingSuffix + ext
		}
		if e = f.storage.Upload(c, key, data, kind); e != nil {
			return f.store.Wait(c, j, j.Output, time.Now().Add(filmVideoRetry))
		}
		synthetic = key
	}
	// The face of a person is read from its portrait once, so every shot describes the same face.
	// A failure leaves it empty and is logged; the next video request reads it again.
	faceLock, outfitLock, faceRead := "", "", false
	if in.Kind == "character" && in.subject() == filmSubjectHuman && source != "" {
		face, outfit, e := f.describeFace(c, source)
		if e != nil {
			log.Printf("film: job=%s element=%s face description failed: %v", j.ID, in.ElementID, e)
		}
		faceLock, outfitLock, faceRead = face, outfit, e == nil && face != ""
	}
	return f.store.CompleteElement(c, j, in.ElementID, "succeeded", false, func(el *models.FilmElement) error {
		if in.Mode == "generate" {
			key := source
			el.ImageKey = &key
			el.SyntheticKey = nil
		}
		if synthetic != "" {
			el.SyntheticKey = &synthetic
		}
		if faceRead {
			el.FaceLock, el.OutfitLock = faceLock, outfitLock
		} else if in.Mode == "generate" {
			el.FaceLock, el.OutfitLock = "", "" // a new portrait: the old look no longer applies
		}
		el.ImageStatus, el.FailureCode, el.FailureMessage = "succeeded", nil, nil
		return nil
	})
}

// ---------- Shot videos ----------

type filmVideoTask struct {
	// Submitting is recorded before the paid request; an expired lease with it set and no task id
	// means the outcome is unknown, so the request is never sent twice.
	Submitting    bool      `json:"submitting,omitempty"`
	TaskID        string    `json:"taskId,omitempty"`
	SubmittedAt   time.Time `json:"submittedAt,omitempty"`
	Mode          string    `json:"mode,omitempty"`
	FirstFrameKey string    `json:"firstFrameKey,omitempty"`
	// Fallback is set when a realistic last frame was rejected and the shot is re-sent from references.
	Fallback bool `json:"fallback,omitempty"`
	// SetFrameKeys are the scene frames an angle shot was sent with (film_set_frames.go).
	SetFrameKeys  []string `json:"setFrameKeys,omitempty"`
	OwnedVideoKey string   `json:"ownedVideoKey,omitempty"`
	// OwnedRawKey is the clip before dubbing, kept so voices can change later without a new video.
	OwnedRawKey string `json:"ownedRawKey,omitempty"`
	// OwnedLines are the generated dialogue lines stored next to the clip. With voice first they
	// exist before submission, and DialogueKey is the whole dialogue track sent as audio 1.
	OwnedLines  []filmDubLine `json:"ownedLines,omitempty"`
	DialogueKey string        `json:"dialogueKey,omitempty"`
	// SampleKeys (native speech) are the voice samples sent as audio 1..n, one per speaker in order
	// of their first line: all of that speaker's lines in this shot, at least filmVoiceSampleMin
	// long (film_voice.go). Tasks from before them send each speaker's first line instead.
	SampleKeys []string `json:"sampleKeys,omitempty"`
	// AudioRef: the submitted task carries voice audio. NoAudioRef is only set by jobs queued before
	// silent fallbacks were removed (they dub after the video).
	AudioRef   bool `json:"audioRef,omitempty"`
	NoAudioRef bool `json:"noAudioRef,omitempty"`
	// Native: the clip carries the provider's own speech (see filmVideoJob.Native).
	Native bool `json:"native,omitempty"`
	// Ambience: the clip's own audio was kept as scene sound, its speech turned down under the lines.
	Ambience bool `json:"ambience,omitempty"`
	// NativeRetried: a task with voice audio already failed once and was sent again unchanged.
	NativeRetried bool `json:"nativeRetried,omitempty"`
	// CheckedAt is when the provider last said the task is still running. Only set with callbacks;
	// VideoTaskRepository.Wake removes it.
	CheckedAt time.Time `json:"checkedAt,omitzero"`
}

func (f *FilmFacade) videoFail(c context.Context, j *models.FilmJob, in *filmVideoJob, refund bool, code, message string, cause error) error {
	if cause != nil {
		log.Printf("film: job=%s shot=%s failed code=%s refund=%t: %v", j.ID, in.ShotID, code, refund, cause)
	}
	if message == "" {
		message = "สร้างวิดีโอไม่สำเร็จ กรุณาลองใหม่"
	}
	return f.store.CompleteEpisode(c, j, "failed", refund, func(ep *models.FilmEpisode) error {
		return filmUpdateShot(ep, in.ShotID, j.ID.String(), func(v *filmVideo) {
			// A failed edit leaves the clip it was editing in place.
			edit := "แก้ไขวิดีโอไม่สำเร็จ คลิปเดิมยังอยู่ กรุณาปรับคำสั่งแล้วลองใหม่"
			if code == "PROVIDER_OUTPUT_REJECTED" || code == "PROVIDER_IMAGE_REJECTED" || code == "PROVIDER_TEXT_REJECTED" {
				edit = "ผู้ให้บริการไม่อนุญาตผลการแก้ไขนี้ตามนโยบายเนื้อหา คลิปเดิมยังอยู่ กรุณาปรับคำสั่งแล้วลองใหม่"
			}
			if refund {
				edit += " (คืนแต้มแล้ว)"
			}
			if filmEditRestore(v, edit) {
				return
			}
			v.Status, v.Progress, v.FailureCode, v.FailureMessage, v.CanRetry = "failed", 0, &code, &message, true
			if refund {
				v.PointsRefunded = j.Cost
			}
		})
	})
}

// filmUpdateShot changes the video state of a shot only while the job still owns it.
func filmUpdateShot(ep *models.FilmEpisode, shotID, jobID string, fn func(*filmVideo)) error {
	d, e := filmDecode(ep)
	if e != nil {
		return e
	}
	_, sh := filmFindShot(&d, shotID)
	if sh == nil || sh.Video == nil || sh.Video.JobID != jobID {
		return nil
	}
	fn(sh.Video)
	return filmEncode(ep, &d)
}

func (f *FilmFacade) wait(c context.Context, j *models.FilmJob, task *filmVideoTask, after time.Duration) error {
	raw, e := json.Marshal(task)
	if e != nil {
		return e
	}
	return f.store.Wait(c, j, raw, time.Now().Add(after))
}

func (f *FilmFacade) videoJob(c context.Context, j *models.FilmJob) error {
	var in filmVideoJob
	if e := json.Unmarshal(j.Snapshot, &in); e != nil || j.ProjectID == nil {
		return f.store.CompleteEpisode(c, j, "failed", true, func(*models.FilmEpisode) error { return nil })
	}
	var task filmVideoTask
	if len(j.Output) > 0 {
		_ = json.Unmarshal(j.Output, &task)
	}
	_, _, ep, e := f.store.Episode(c, j.ProjectID.String(), j.UserID.String())
	if errors.Is(e, repo.ErrNotFound) {
		return f.store.CompleteEpisode(c, j, "cancelled", task.TaskID == "" && !task.Submitting, func(*models.FilmEpisode) error { return nil })
	}
	if e != nil {
		return e
	}
	d, e := filmDecode(ep)
	if e != nil {
		return e
	}
	i, sh := filmFindShot(&d, in.ShotID)
	if sh == nil || sh.Video == nil || sh.Video.JobID != j.ID.String() {
		return f.store.CompleteEpisode(c, j, "cancelled", task.TaskID == "" && !task.Submitting, func(*models.FilmEpisode) error { return nil })
	}
	if task.OwnedVideoKey != "" {
		return f.storeVideo(c, j, &in, &task, nil, "")
	}
	if task.TaskID == "" {
		if task.Submitting {
			return f.videoFail(c, j, &in, false, "VIDEO_SUBMISSION_UNCERTAIN", "ไม่แน่ใจว่าคำขอสร้างวิดีโอถูกส่งแล้วหรือยัง กรุณาลองสร้างใหม่", nil)
		}
		return f.submitVideo(c, j, &in, &task, &d, i)
	}
	return f.pollVideo(c, j, &in, &task)
}

func (f *FilmFacade) submitVideo(c context.Context, j *models.FilmJob, in *filmVideoJob, task *filmVideoTask, d *filmDocument, index int) error {
	if !f.videoAvailable() {
		return f.videoFail(c, j, in, true, "VIDEO_UNAVAILABLE", "ระบบสร้างวิดีโอยังไม่พร้อมใช้งาน", nil)
	}
	// A finalize keeps its draft's lines; voice first makes them now, before the video.
	if len(task.OwnedLines) == 0 && len(in.Lines) > 0 {
		task.OwnedLines = in.Lines
	}
	audioRef := in.VoiceFirst && len(in.Voices) > 0 && !task.NoAudioRef && in.DraftTaskID == ""
	if audioRef && task.DialogueKey == "" {
		if e := f.prepareDialogue(c, j, in, task); e != nil {
			if errors.Is(e, errFilmDubRetry) && time.Since(in.QueuedAt) <= filmDubRetryWindow {
				log.Printf("film: job=%s shot=%s dialogue retry: %v", j.ID, in.ShotID, e)
				return f.wait(c, j, task, filmVideoRetry)
			}
			return f.videoFail(c, j, in, true, "VOICE_FAILED", "สร้างเสียงพากย์ของตัวละครไม่สำเร็จ กรุณาลองใหม่ หรือเปลี่ยนเสียงของตัวละคร", e)
		}
	}
	audioRef = audioRef && task.DialogueKey != ""
	if in.DubOver && len(in.Voices) > 0 && len(task.OwnedLines) == 0 && in.DraftTaskID == "" {
		// Dub over (continued dialogue shot): the lines are made first only to time the mouths; the
		// clip starts on the previous frame without audio and the lines are mixed over it.
		if e := f.prepareDialogue(c, j, in, task); e != nil {
			if errors.Is(e, errFilmDubRetry) && time.Since(in.QueuedAt) <= filmDubRetryWindow {
				log.Printf("film: job=%s shot=%s dialogue retry: %v", j.ID, in.ShotID, e)
				return f.wait(c, j, task, filmVideoRetry)
			}
			return f.videoFail(c, j, in, true, "VOICE_FAILED", "สร้างเสียงพากย์ของตัวละครไม่สำเร็จ กรุณาลองใหม่ หรือเปลี่ยนเสียงของตัวละคร", e)
		}
	}
	referencePrompt, continuePrompt := in.ReferencePrompt, in.ContinuePrompt
	if !audioRef && in.PlainReferencePrompt != "" {
		referencePrompt, continuePrompt = in.PlainReferencePrompt, in.PlainContinuePrompt
	}
	if audioRef && in.Native && len(task.OwnedLines) > 0 {
		// The lines exist now: say when they are over, so the model does not fill the rest of the
		// shot with words of its own. Skipped when it would push a prompt past the provider limit.
		last := task.OwnedLines[len(task.OwnedLines)-1]
		timing := promptcompiler.SpeechEnd(last.At+last.Seconds, in.Seconds, "everyone is silent, mouths closed")
		if p := referencePrompt + "\n" + timing; filmValidatePrompt(p) == nil {
			referencePrompt = p
		}
		if continuePrompt != "" {
			if p := continuePrompt + "\n" + timing; filmValidatePrompt(p) == nil {
				continuePrompt = p
			}
		}
	}
	if (audioRef || in.DubOver) && !in.Native && len(task.OwnedLines) > 0 {
		// Separate dub (and dub over): the lines exist with their times, so the picture is told exactly when each
		// mouth moves; the same times place the lines in the mix, so lips and voice start together.
		timing := filmDubTiming(task.OwnedLines, in.Seconds)
		if in.Guide {
			timing = filmGuideTiming(task.OwnedLines, in.Seconds)
		}
		if p := referencePrompt + "\n" + timing; filmValidatePrompt(p) == nil {
			referencePrompt = p
		}
		if continuePrompt != "" {
			if p := continuePrompt + "\n" + timing; filmValidatePrompt(p) == nil {
				continuePrompt = p
			}
		}
	}
	// Dialogue shots ask for no provider audio explicitly (the provider speaks lines otherwise).
	request := modelark.CreateTaskRequest{Model: in.ProviderModel, Ratio: in.Ratio, DurationSeconds: int64(in.Seconds), Resolution: in.Resolution, GenerateAudio: in.Audio || in.Guide, NoAudio: !in.Audio && !in.Guide && len(in.Voices) > 0, ReturnLastFrame: true}
	task.Mode = "reference"
	// voiceContinue: a continued shot with voice audio, sent in reference mode (see below).
	voiceContinue := false
	if in.DraftTaskID != "" {
		// Refining a draft: the provider inherits prompt, frames, ratio and duration and rejects resubmission.
		task.Mode = "finalize"
		request = modelark.CreateTaskRequest{Model: in.ProviderModel, Resolution: in.Resolution, ReturnLastFrame: true, Content: []modelark.ContentItem{{Type: modelark.ContentTypeDraftTask, DraftTaskID: in.DraftTaskID}}}
	} else if in.EditKey != "" {
		// Edit mode: the clip is video 1, the shot's element images follow, and the prompt is the edit.
		task.Mode = "edit"
		u, _, e := f.storage.SignedURL(c, in.EditKey, time.Hour)
		if e != nil {
			return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดคลิปเดิมของช็อตนี้ไม่ได้ กรุณาลองใหม่", e)
		}
		request.Content = []modelark.ContentItem{{Type: modelark.ContentTypeText, Text: in.ReferencePrompt}}
		for _, ref := range in.Refs {
			ru, _, e := f.storage.SignedURL(c, ref.Key, time.Hour)
			if e != nil {
				return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดภาพอ้างอิงของ "+ref.Label+" ไม่ได้ กรุณาลองใหม่", e)
			}
			request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeImageURL, URL: ru, Role: modelark.RoleReferenceImage})
		}
		request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeVideoURL, URL: u, Role: modelark.RoleReferenceVideo})
		request.GenerateAudio, request.NoAudio = true, false
		if strings.Contains(in.ProviderModel, "seedance-2-5") {
			// Seedance 2.5 edits keep the clip's ratio and length and must say they are edits.
			request.Ratio, request.DurationSeconds, request.OmniReferenceTaskType = "adaptive", -1, "edit"
		}
	} else if in.Transition == "continue" && !task.Fallback {
		task.Mode = "continue"
		if index < 1 || d.Shots[index-1].ID != in.PrevShotID {
			return f.videoFail(c, j, in, true, "VIDEO_DEPENDENCY_NOT_READY", "ลำดับช็อตเปลี่ยน กรุณาสร้างวิดีโอช็อตนี้ใหม่", nil)
		}
		prev := d.Shots[index-1].Video
		switch {
		case prev != nil && filmActive(prev):
			if time.Since(in.QueuedAt) > filmDependencyWait {
				return f.videoFail(c, j, in, true, "VIDEO_DEPENDENCY_NOT_READY", "รอวิดีโอช็อตก่อนหน้านานเกินไป กรุณาลองใหม่", nil)
			}
			return f.wait(c, j, task, filmVideoPoll)
		case prev == nil || prev.Status != "succeeded" || prev.FrameKey == "":
			return f.videoFail(c, j, in, true, "VIDEO_DEPENDENCY_NOT_READY", "กรุณาสร้างวิดีโอช็อตก่อนหน้าให้สำเร็จก่อน หรือเปลี่ยนช็อตนี้เป็นแบบตัดภาพ", nil)
		}
		u, _, e := f.storage.SignedURL(c, prev.FrameKey, time.Hour)
		if e != nil {
			return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดเฟรมสุดท้ายของช็อตก่อนหน้าไม่ได้ กรุณาลองใหม่", e)
		}
		task.FirstFrameKey = prev.FrameKey
		if audioRef {
			// Voice audio is only accepted next to reference images, never with a first frame (the
			// provider refused every continued shot with dialogue; retested 2026-12-24: http 400
			// "first/last frame content cannot be mixed with reference media content"). Queued shots
			// now dub over instead (filmVideoJob.DubOver); this path serves jobs queued before that, sent
			// in reference mode: the shot's references plus the previous clip's last frame as the
			// final reference image, which the prompt says to start from.
			voiceContinue = true
			frameNo := len(in.Refs) + 1
			prompt := referencePrompt
			if p := prompt + "\n" + filmVoiceContinueLine(frameNo); filmValidatePrompt(p) == nil {
				prompt = p
			}
			request.Content = []modelark.ContentItem{{Type: modelark.ContentTypeText, Text: prompt}}
			for _, ref := range in.Refs {
				ru, _, e := f.storage.SignedURL(c, ref.Key, time.Hour)
				if e == nil && f.options.ReferenceCheck != nil {
					e = f.options.ReferenceCheck(c, ru)
				}
				if e != nil {
					return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดภาพอ้างอิงของ "+ref.Label+" ไม่ได้ กรุณาลองใหม่", e)
				}
				request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeImageURL, URL: ru, Role: modelark.RoleReferenceImage})
			}
			if frameNo <= filmModelMaxReferences(in.ProviderModel) {
				request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeImageURL, URL: u, Role: modelark.RoleReferenceImage})
			}
		} else {
			request.Content = []modelark.ContentItem{{Type: modelark.ContentTypeText, Text: continuePrompt}, {Type: modelark.ContentTypeImageURL, URL: u, Role: modelark.RoleFirstFrame}}
			// Seedance 2.5 locks first-frame tasks to the frame's own ratio (same rule as Director).
			if in.ProviderModel == "dreamina-seedance-2-5-260628" {
				request.Ratio = "adaptive"
			}
		}
	} else {
		prompt, setFrames := referencePrompt, []string{}
		if set := filmSetShots(d, index); in.Transition == "angle" && !task.Fallback && len(set) > 0 {
			if filmActive(set[0].Video) && time.Since(in.QueuedAt) <= filmSetFrameWait {
				return f.wait(c, j, task, filmVideoPoll)
			}
			setFrames = filmSetFrames(d, index, filmModelMaxReferences(in.ProviderModel)-len(in.Refs))
			if len(setFrames) > 0 {
				line := filmSetLine(len(in.Refs)+1, len(setFrames))
				if strings.Contains(prompt, filmSidesLine) {
					line += filmSidesSet
				}
				if p := prompt + "\n" + line; filmValidatePrompt(p) == nil {
					prompt = p
				} else {
					setFrames = nil
				}
			}
			if len(setFrames) == 0 {
				log.Printf("film: job=%s shot=%s angle shot sent without a frame of its scene (previous shot has no clip, or no room)", j.ID, in.ShotID)
			}
		}
		task.SetFrameKeys = setFrames
		request.Content = []modelark.ContentItem{{Type: modelark.ContentTypeText, Text: prompt}}
		for _, ref := range in.Refs {
			u, _, e := f.storage.SignedURL(c, ref.Key, time.Hour)
			if e == nil && f.options.ReferenceCheck != nil {
				e = f.options.ReferenceCheck(c, u)
			}
			if e != nil {
				return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดภาพอ้างอิงของ "+ref.Label+" ไม่ได้ กรุณาลองใหม่", e)
			}
			request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeImageURL, URL: u, Role: modelark.RoleReferenceImage})
		}
		for _, key := range setFrames {
			u, _, e := f.storage.SignedURL(c, key, time.Hour)
			if e != nil {
				return f.videoFail(c, j, in, true, "REFERENCE_UNAVAILABLE", "เปิดเฟรมของช็อตก่อนหน้าไม่ได้ กรุณาลองใหม่", e)
			}
			request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeImageURL, URL: u, Role: modelark.RoleReferenceImage})
		}
	}
	if in.Draft {
		request.Draft, request.Resolution = true, "480p"
	}
	if in.DraftTaskID == "" && in.Filmed {
		request.HumanFaceMode = f.options.VideoHumanFaceMode
	}
	if audioRef {
		u, _, e := f.storage.SignedURL(c, task.DialogueKey, time.Hour)
		if e != nil {
			return f.wait(c, j, task, filmVideoRetry)
		}
		if in.Native && len(task.SampleKeys) > 0 {
			// Native speech: one voice sample per speaker (all their lines here), numbered as in the prompt.
			for _, key := range task.SampleKeys {
				su, _, e := f.storage.SignedURL(c, key, time.Hour)
				if e != nil {
					return f.wait(c, j, task, filmVideoRetry)
				}
				request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeAudioURL, URL: su, Role: modelark.RoleReferenceAudio})
			}
		} else if in.Native {
			// Older tasks: one voice sample per speaker (their first generated line), numbered as in the prompt.
			seen := map[string]bool{}
			for _, l := range task.OwnedLines {
				if seen[l.SpeakerID] {
					continue
				}
				seen[l.SpeakerID] = true
				su, _, e := f.storage.SignedURL(c, l.Key, time.Hour)
				if e != nil {
					return f.wait(c, j, task, filmVideoRetry)
				}
				request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeAudioURL, URL: su, Role: modelark.RoleReferenceAudio})
			}
		} else {
			// The provider lip-syncs to audio 1; its own audio is muted under the dub later anyway.
			request.Content = append(request.Content, modelark.ContentItem{Type: modelark.ContentTypeAudioURL, URL: u, Role: modelark.RoleReferenceAudio})
		}
		request.GenerateAudio, request.NoAudio = true, false
	}
	task.AudioRef = audioRef
	if e := f.store.ProgressEpisode(c, j, func(ep *models.FilmEpisode) error {
		return filmUpdateShot(ep, in.ShotID, j.ID.String(), func(v *filmVideo) { v.Status, v.Progress, v.Mode = "processing", 5, task.Mode })
	}); e != nil {
		return e
	}
	task.Submitting = true
	raw, e := json.Marshal(task)
	if e != nil {
		return e
	}
	if e = f.store.RecordOutput(c, j, raw); e != nil {
		return e
	}
	j.Output = raw
	id, e := f.video.CreateTask(c, request)
	if e != nil {
		diag := modelark.VideoFailureDiagnostic(e)
		code, message := "VIDEO_PROVIDER_ERROR", ""
		var ve *modelark.VideoError
		if errors.As(e, &ve) {
			code, message = ve.Code, ve.Message
		}
		definitive := diag.HTTPStatus >= 400 && diag.HTTPStatus < 500 || errors.Is(e, modelark.ErrNotSubmitted)
		if definitive && task.Mode == "continue" && in.Filmed && code == "PROVIDER_IMAGE_REJECTED" {
			return f.fallback(c, j, in, task)
		}
		if definitive && len(task.SetFrameKeys) > 0 && code == "PROVIDER_IMAGE_REJECTED" {
			log.Printf("film: job=%s shot=%s scene frames refused, sending again without them", j.ID, in.ShotID)
			return f.fallback(c, j, in, task)
		}
		if diag.HTTPStatus == 429 || code == "PROVIDER_RATE_LIMIT" {
			// Rate limited: nothing was created, so the same request is sent again later. Treating it
			// as a refused audio reference silently turned native and voice-first shots into dubs.
			if time.Since(in.QueuedAt) <= filmBusyRetryWindow {
				log.Printf("film: job=%s shot=%s rate limited, retrying: %v", j.ID, in.ShotID, e)
				task.Submitting = false
				return f.wait(c, j, task, filmVideoRetry)
			}
		}
		if code == "PROVIDER_IMAGE_REJECTED" && filmFaceRecipe(f.options.FaceRecipe) == filmFacePortrait && in.Filmed {
			// The portrait recipe sends real-looking faces; say so instead of blaming the voice audio.
			return f.videoFail(c, j, in, true, code, "บริการวิดีโอไม่รับภาพหน้าตัวละครในช็อตนี้ (โหมดทดลองส่งภาพหน้าจริง ไม่ได้สร้างวิดีโอและคืนแต้มแล้ว)", fmt.Errorf("film portrait recipe rejected mode=%s http=%d: %w", task.Mode, diag.HTTPStatus, e))
		}
		if definitive && audioRef {
			// The provider refused the voice audio. Never switch to another speech method silently
			// (that made lips drift without telling anyone): fail, refunded, and say what to change.
			msg := "บริการวิดีโอไม่รับเสียงอ้างอิงของตัวละครในช็อตนี้ (ไม่ได้สร้างวิดีโอและคืนแต้มแล้ว) กรุณาลองใหม่"
			if task.Mode == "continue" && !voiceContinue {
				msg = "บริการวิดีโอไม่รับเสียงอ้างอิงคู่กับช็อตแบบต่อเนื่อง (ไม่ได้สร้างวิดีโอและคืนแต้มแล้ว) กรุณาเปลี่ยนช็อตนี้เป็น \"เปลี่ยนมุมกล้อง (ฉากเดิม)\" หรือ \"เริ่มฉากใหม่\" แล้วลองใหม่"
			}
			return f.videoFail(c, j, in, true, "AUDIO_REFERENCE_REFUSED", msg, fmt.Errorf("film audio reference refused native=%t mode=%s http=%d code=%s param=%s refs=%d detail=%q request=%s: %w", in.Native, task.Mode, diag.HTTPStatus, diag.ProviderCode, diag.Param, len(request.Content)-1, diag.Detail, diag.RequestID, e))
		}
		return f.videoFail(c, j, in, definitive, code, message, fmt.Errorf("film video submit http=%d model=%s mode=%s draft=%t refs=%d detail=%q request=%s: %w", diag.HTTPStatus, in.ProviderModel, task.Mode, in.Draft, len(request.Content)-1, diag.Detail, diag.RequestID, e))
	}
	if id == "" {
		return f.videoFail(c, j, in, false, "VIDEO_PROVIDER_ERROR", "", errors.New("empty task id"))
	}
	task.Submitting, task.TaskID, task.SubmittedAt = false, id, time.Now().UTC()
	if task.Mode == "edit" {
		// Edits that come back looking unchanged are checked against the provider task from here.
		log.Printf("film: job=%s shot=%s edit submitted task=%s model=%s draft=%t refs=%d edit=%q", j.ID, in.ShotID, id, in.ProviderModel, in.Draft, len(in.Refs), in.Edit)
	}
	return f.wait(c, j, task, filmVideoPoll)
}

// fallback re-sends a realistic continuation from references after the provider rejected the
// previous clip's last frame (it contains a realistic face), or an angle shot without its scene
// frames when those were rejected. It runs once per job.
func (f *FilmFacade) fallback(c context.Context, j *models.FilmJob, in *filmVideoJob, task *filmVideoTask) error {
	if task.Fallback {
		return f.videoFail(c, j, in, true, "PROVIDER_IMAGE_REJECTED", "บริการปฏิเสธภาพอ้างอิงของช็อตนี้", nil)
	}
	next := filmVideoTask{Fallback: true, OwnedLines: task.OwnedLines, DialogueKey: task.DialogueKey, SampleKeys: task.SampleKeys, NoAudioRef: task.NoAudioRef}
	return f.wait(c, j, &next, time.Second)
}

func (f *FilmFacade) pollVideo(c context.Context, j *models.FilmJob, in *filmVideoJob, task *filmVideoTask) error {
	if f.video == nil || f.fetcher == nil {
		return f.wait(c, j, task, time.Minute)
	}
	age := time.Since(task.SubmittedAt)
	if age <= filmVideoDeadline && videoCheckedRecently(task.CheckedAt, f.options.VideoRecheck) {
		return f.videoRunning(c, j, in, task, age)
	}
	result, e := f.video.GetTask(c, task.TaskID)
	if e != nil || result == nil {
		if age > filmVideoDeadline {
			return f.videoFail(c, j, in, false, "VIDEO_TIMEOUT", "สร้างวิดีโอนานเกินกำหนด", e)
		}
		return f.wait(c, j, task, filmVideoRetry)
	}
	switch result.Status {
	case modelark.ProviderStatusQueued, modelark.ProviderStatusRunning:
		if age > filmVideoDeadline {
			return f.videoFail(c, j, in, false, "VIDEO_TIMEOUT", "สร้างวิดีโอนานเกินกำหนด", nil)
		}
		if f.options.VideoRecheck > 0 {
			task.CheckedAt = time.Now()
		}
		return f.videoRunning(c, j, in, task, age)
	case modelark.ProviderStatusFailed, modelark.ProviderStatusCancelled, modelark.ProviderStatusExpired:
		if task.Mode == "continue" && in.Filmed && result.ErrorCode == "PROVIDER_IMAGE_REJECTED" {
			return f.fallback(c, j, in, task)
		}
		if len(task.SetFrameKeys) > 0 && result.ErrorCode == "PROVIDER_IMAGE_REJECTED" {
			log.Printf("film: job=%s shot=%s scene frames refused, sending again without them", j.ID, in.ShotID)
			return f.fallback(c, j, in, task)
		}
		if task.AudioRef && !task.NativeRetried && result.Status != modelark.ProviderStatusExpired {
			// A task with voice audio is retried once exactly as it was; it never drops the audio and
			// dubs afterwards on its own (lips would not match). A second failure is reported.
			log.Printf("film: job=%s shot=%s task with voice audio failed (%s), retrying once unchanged", j.ID, in.ShotID, result.ErrorCode)
			next := filmVideoTask{NativeRetried: true, OwnedLines: task.OwnedLines, DialogueKey: task.DialogueKey, SampleKeys: task.SampleKeys, Fallback: task.Fallback}
			return f.wait(c, j, &next, time.Second)
		}
		code, message := "VIDEO_GENERATION_FAILED", "บริการสร้างวิดีโอไม่สำเร็จหรือปฏิเสธเนื้อหาของช็อตนี้ กรุณาปรับคำบรรยายหรือภาพแล้วลองใหม่"
		switch result.ErrorCode {
		case "PROVIDER_OUTPUT_REJECTED", "PROVIDER_IMAGE_REJECTED", "PROVIDER_TEXT_REJECTED":
			code, message = result.ErrorCode, result.ErrorMessage
		}
		if result.Status == modelark.ProviderStatusExpired {
			code, message = "VIDEO_TIMEOUT", "บริการสร้างวิดีโอไม่เสร็จภายในเวลาที่กำหนด กรุณาลองใหม่"
		}
		return f.videoFail(c, j, in, true, code, message, fmt.Errorf("film video task status=%s code=%s", result.Status, result.ErrorCode))
	case modelark.ProviderStatusSucceeded:
		data, kind, e := f.fetcher.Fetch(c, result.VideoURL)
		if e != nil {
			if age > filmVideoFetchWindow {
				return f.videoFail(c, j, in, false, "VIDEO_DOWNLOAD_FAILED", "ดาวน์โหลดวิดีโอไม่สำเร็จ", e)
			}
			return f.wait(c, j, task, filmVideoRetry)
		}
		if !strings.HasPrefix(kind, "video/") || len(data) == 0 {
			return f.videoFail(c, j, in, false, "VIDEO_DOWNLOAD_FAILED", "ได้ไฟล์วิดีโอที่ใช้งานไม่ได้", nil)
		}
		// Dialogue of characters with a bound voice is dubbed into the clip before it is stored; the
		// provider's clip is kept as well, so a voice can change later without a new video.
		// Separate dub: the provider made the scene's sound too; its own copy of the lines is turned
		// down where it heard them, and the rest is kept as the clip's ambience under the dub.
		ambience := false
		if (task.AudioRef || in.Guide) && !in.Native && len(task.OwnedLines) > 0 && f.options.Processor != nil {
			// Lines move to where the clip actually says them; leaked speech elsewhere is turned down.
			aligned, leaks := f.alignLines(c, data, task.OwnedLines, in.Seconds, in.Guide)
			task.OwnedLines = aligned
			data, ambience = f.duckSpeech(c, data, task.OwnedLines, leaks...)
		} else if in.DraftTaskID != "" && in.Audio && !in.Native && len(task.OwnedLines) > 0 && f.options.Processor != nil {
			// Finalizing a separate-dub draft: same motion and timing as the draft, whose lines were
			// already moved onto its lips; keep the scene sound and turn its speech down there too.
			data, ambience = f.duckSpeech(c, data, task.OwnedLines)
		}
		in.Ambience, task.Ambience = ambience, ambience
		undubbed := data
		var spoken []filmDubbed
		// Native speech (or a finalize of a native draft) keeps the provider's audio as the dialogue.
		task.Native = in.Native && (task.AudioRef || in.DraftTaskID != "" || task.Mode == "edit")
		if task.Native {
			task.OwnedLines = nil
		} else if len(task.OwnedLines) > 0 {
			// Lines made before the video (voice first or a finalized draft): mix those, same timing.
			dubbed, e := f.mixStoredLines(c, in, task.OwnedLines, data)
			if e != nil {
				if age <= filmDubRetryWindow {
					log.Printf("film: job=%s shot=%s mix retry: %v", j.ID, in.ShotID, e)
					return f.wait(c, j, task, filmVideoRetry)
				}
				return f.videoFail(c, j, in, true, "VOICE_FAILED", "ผสมเสียงพากย์ไม่สำเร็จ กรุณาลองใหม่", e)
			}
			data = dubbed
		} else if dubbed, lines, e := f.dubClip(c, j.UserID.String(), in, data); e != nil {
			if errors.Is(e, errFilmDubRetry) && age <= filmDubRetryWindow {
				log.Printf("film: job=%s shot=%s dubbing retry: %v", j.ID, in.ShotID, e)
				return f.wait(c, j, task, filmVideoRetry)
			}
			return f.videoFail(c, j, in, true, "VOICE_FAILED", "สร้างเสียงพากย์ของตัวละครไม่สำเร็จ กรุณาลองใหม่ หรือเปลี่ยนเสียงของตัวละคร", e)
		} else {
			data, spoken = dubbed, lines
		}
		key := fmt.Sprintf("film/%s/%s/%s/%s.mp4", j.UserID, *j.ProjectID, in.ShotID, j.ID)
		if len(task.OwnedLines) == 0 && !task.Native {
			stored, e := f.filmStoreLines(c, strings.TrimSuffix(key, ".mp4"), spoken)
			if e != nil {
				return f.wait(c, j, task, filmVideoRetry)
			}
			task.OwnedLines = stored
		}
		rawKey := key
		if len(in.Voices) > 0 && !task.Native {
			rawKey = strings.TrimSuffix(key, ".mp4") + "-raw.mp4"
			if e = f.storage.Upload(c, rawKey, undubbed, "video/mp4"); e != nil {
				return f.wait(c, j, task, filmVideoRetry)
			}
		}
		if e = f.storage.Upload(c, key, data, "video/mp4"); e != nil {
			return f.wait(c, j, task, filmVideoRetry)
		}
		task.OwnedVideoKey, task.OwnedRawKey = key, rawKey
		raw, e := json.Marshal(task)
		if e != nil {
			return e
		}
		if e = f.store.RecordOutput(c, j, raw); e != nil {
			return e
		}
		j.Output = raw
		return f.storeVideo(c, j, in, task, data, result.LastFrameURL)
	}
	return f.videoFail(c, j, in, false, "VIDEO_PROVIDER_ERROR", "", fmt.Errorf("unknown status %s", result.Status))
}

// videoRunning shows the estimated progress of a task that is still being made.
func (f *FilmFacade) videoRunning(c context.Context, j *models.FilmJob, in *filmVideoJob, task *filmVideoTask, age time.Duration) error {
	progress := min(90, 10+int(age.Seconds()*80/120))
	if e := f.store.ProgressEpisode(c, j, func(ep *models.FilmEpisode) error {
		return filmUpdateShot(ep, in.ShotID, j.ID.String(), func(v *filmVideo) { v.Status, v.Progress = "processing", progress })
	}); e != nil {
		return e
	}
	return f.wait(c, j, task, filmVideoPoll)
}

// storeVideo saves the clip's last frame (used by the next "continue" shot) and completes the job.
func (f *FilmFacade) storeVideo(c context.Context, j *models.FilmJob, in *filmVideoJob, task *filmVideoTask, data []byte, frameURL string) error {
	var frame []byte
	if frameURL != "" && f.fetcher != nil {
		frame, _, _ = f.fetcher.Fetch(c, frameURL)
	}
	if !storyValidImage(frame) {
		extractor, ok := f.options.Processor.(videoprocessing.LastFrameExtractor)
		if ok && len(data) == 0 && f.fetcher != nil {
			if u, _, e := f.storage.SignedURL(c, task.OwnedVideoKey, time.Hour); e == nil {
				data, _, _ = f.fetcher.Fetch(c, u)
			}
		}
		if ok && len(data) > 0 {
			frame, _ = extractor.ExtractLastFrame(c, data)
		}
	}
	frameKey := ""
	if storyValidImage(frame) {
		ext, kind := filmImageExt(frame)
		frameKey = strings.TrimSuffix(task.OwnedVideoKey, ".mp4") + "-last" + ext
		if e := f.storage.Upload(c, frameKey, frame, kind); e != nil {
			frameKey = ""
		}
	}
	// A clip without a stored last frame is still usable; only a following "continue" shot needs it.
	return f.store.CompleteEpisode(c, j, "succeeded", false, func(ep *models.FilmEpisode) error {
		d, e := filmDecode(ep)
		if e != nil {
			return e
		}
		_, sh := filmFindShot(&d, in.ShotID)
		if sh == nil || sh.Video == nil || sh.Video.JobID != j.ID.String() {
			return nil
		}
		v := sh.Video
		v.Status, v.Progress, v.ClipKey, v.FrameKey, v.Mode, v.Draft = "succeeded", 100, task.OwnedVideoKey, frameKey, task.Mode, in.Draft
		if task.Mode == "continue" {
			v.SourceFrameKey = task.FirstFrameKey
		}
		if in.Transition == "continue" && in.DraftTaskID == "" {
			v.Start = filmContinueStart(task)
		}
		v.FailureCode, v.FailureMessage, v.CanRetry = nil, nil, false
		v.RawKey, v.VoiceHash, v.Redub, v.Silent, v.Lines, v.Mix = task.OwnedRawKey, filmLinesHash(in.Voices), nil, !in.Audio && !task.AudioRef && !in.Guide, task.OwnedLines, filmMixVersion
		// Moved line positions belonged to the previous clip's lines.
		sh.LineAt = nil
		if v.RawKey == "" && len(in.Voices) == 0 {
			// A job queued before raw clips were kept: an undubbed clip is its own raw clip.
			v.RawKey = task.OwnedVideoKey
		}
		if v.RawKey == "" {
			v.VoiceHash = ""
		}
		if task.Native {
			// The provider spoke the lines: no raw clip to re-dub; a voice change needs a new video.
			v.RawKey, v.VoiceHash, v.Lines, v.Mix, v.Silent = "", filmNoVoices, nil, filmMixVersion, false
		}
		v.Native = task.Native
		v.Ambience = task.Ambience && !task.Native
		// An edit has replaced its clip.
		v.Edit, v.Prev, v.EditFailed = in.Edit, nil, ""
		// Only the newest draft can be finalized; a full clip retires it.
		if in.Draft && task.TaskID != "" {
			if d.Drafts == nil {
				d.Drafts = map[string]filmDraft{}
			}
			d.Drafts[in.ShotID] = filmDraft{TaskID: task.TaskID, Provider: in.ProviderModel, ModelID: in.ModelID, Hash: in.Hash, Seconds: in.Seconds, CreatedAt: task.SubmittedAt, SourceFrameKey: v.SourceFrameKey, Start: v.Start, Silent: !in.Audio && !task.AudioRef && !in.Guide, Lines: task.OwnedLines, Native: task.Native}
		} else {
			delete(d.Drafts, in.ShotID)
		}
		return filmEncode(ep, &d)
	})
}

// filmVoiceContinueLine tells a continued dialogue shot (sent in reference mode) to start from the
// previous clip's last frame, given as reference image n.
const (
	filmStartFrame     = "frame"
	filmStartLoose     = "loose"
	filmStartReference = "reference"
)

// filmContinueStart says how a continued shot's clip began (see filmVideo.Start).
func filmContinueStart(task *filmVideoTask) string {
	switch {
	case task.Fallback || task.Mode != "continue":
		return filmStartReference
	case task.AudioRef:
		return filmStartLoose
	}
	return filmStartFrame
}

func filmVoiceContinueLine(n int) string {
	return fmt.Sprintf("Image %d is not a subject: it is the final frame of the previous shot. This clip starts from exactly that moment, with the same camera framing and angle, the same people in the same places and postures, the same props in the same hands and the same light, and continues it without a jump, reset, cut or new establishing shot. Never mirror or flip it: whoever is on the left of Image %d stays on the left, everyone keeps facing the same way, and the camera keeps the same distance, height and lens (no zoom in or out at the start). Use Image %d only for where everyone is and how the frame looks; identities and costumes come from the other reference images.", n, n, n)
}
