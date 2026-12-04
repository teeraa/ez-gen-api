package facade

// สร้างวิดีโอ edit mode: a finished video is edited with Seedance 2.x video edit. The clip (the
// provider's own output, which input moderation trusts) goes back as reference video 1 with the
// character image as image 1 and the user's instruction as the prompt; the edited clip then
// replaces the video in place: the same Library asset points at the new file and the pipeline's
// video job becomes the edit job (so a draft can still be finalized from its edited version).
// Stages: edit → save_edit → done. A failed edit leaves the video as it was and the pipeline
// succeeded; only the edit state carries the failure.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

// pipelineEditMaxRunes bounds an edit instruction.
const pipelineEditMaxRunes = 1000

// pipelineEditState is stored in studio_pipelines.edit.
type pipelineEditState struct {
	// Key is the idempotency key of the current edit request; Attempt numbers edit requests.
	Key         string `json:"key,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	// JobID is the current edit's video job; Status is queued/processing/succeeded/failed.
	JobID   string `json:"jobId,omitempty"`
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	// History lists applied edits, oldest first, with the file each one replaced.
	History []pipelineEditEntry `json:"history,omitempty"`
}

// pipelineEditEntry is one applied edit.
type pipelineEditEntry struct {
	Instruction string    `json:"instruction"`
	JobID       string    `json:"jobId"`
	PrevJobID   string    `json:"prevJobId,omitempty"`
	PrevKey     string    `json:"prevKey,omitempty"`
	At          time.Time `json:"at"`
}

func pipelineEditRead(p *models.StudioPipeline) pipelineEditState {
	var s pipelineEditState
	if len(p.Edit) > 0 {
		_ = json.Unmarshal(p.Edit, &s)
	}
	return s
}

func pipelineEditWrite(p *models.StudioPipeline, s pipelineEditState) {
	p.Edit, _ = json.Marshal(s)
}

// pipelineEditModel reports whether a video model can edit a video (Seedance 2.x video reference).
func pipelineEditModel(m modelark.ModelConfig) bool {
	return m.SupportsRefImage && strings.Contains(m.ProviderModelID, "seedance-2")
}

// pipelineEditPrice is the points one edit costs: an edit is billed by BytePlus for the input
// clip as well as the output, so it has its own price (falling back to a new video's price).
func pipelineEditPrice(draft bool) int {
	if draft {
		if pointPrices.VideoEditDraft > 0 {
			return pointPrices.VideoEditDraft
		}
		return pointPrices.VideoDraft
	}
	if pointPrices.VideoEdit > 0 {
		return pointPrices.VideoEdit
	}
	return pointPrices.Video
}

// pipelineEditPrompt follows the Seedance 2.0 edit guide: name the change clearly and say what
// stays the same. The instruction is the user's words, quoted, in any language.
func pipelineEditPrompt(instruction, subject string) string {
	quoted, _ := json.Marshal(strings.TrimSpace(instruction))
	var b strings.Builder
	// Seedance 2.5 reads the task as an edit only with words such as "edit the video", "add",
	// "remove" or "modify/replace/change" in the prompt.
	b.WriteString("Edit the video Video 1: modify it as the user asks, in the user's words: ")
	b.Write(quoted)
	b.WriteString(". Apply only this change.\n")
	b.WriteString("Keep everything else from Video 1 unchanged: the same characters and how they look, the setting, the camera framing and movement, the timing and actions, the lighting and visual style, and the same dialogue, voice and sound, unless the change asks otherwise.\n")
	b.WriteString("Image 1 is the appearance reference of the main character; keep the character consistent with it.\n")
	if subjectIsNonHuman(subject) {
		noun := filmSubjectNoun(subject)
		fmt.Fprintf(&b, "The main character is a real %s and stays one: never a person, a person in a costume or mascot suit, and no human face or hands.\n", noun)
	}
	b.WriteString("Output the whole edited video with the same length and pacing as Video 1. No subtitles, no captions, no watermark.")
	return b.String()
}

func subjectIsNonHuman(subject string) bool {
	return subject == filmSubjectAnimal || subject == filmSubjectCreature
}

// editUnavailable is why the pipeline cannot be edited now ("" when it can).
func (f *PipelineFacade) editUnavailable(p *models.StudioPipeline, frozen pipelineSnapshot) string {
	switch {
	case !f.videoEnabled:
		return "ระบบสร้างวิดีโอยังไม่พร้อมใช้งาน"
	case p.Status == "queued" || p.Status == "processing":
		return "รอให้งานนี้เสร็จก่อนแล้วจึงแก้ไข"
	case p.Status != "succeeded" || p.VideoJobID == nil || p.VideoAssetID == nil:
		return "ยังไม่มีวิดีโอที่สร้างสำเร็จให้แก้ไข"
	case p.CharacterAssetID == nil:
		return "ไม่พบตัวละครของวิดีโอนี้ จึงแก้ไขไม่ได้"
	case !pipelineEditModel(frozen.VideoModel):
		return "โมเดลของวิดีโอนี้แก้ไขวิดีโอไม่ได้ (ต้องเป็น Seedance 2.x)"
	}
	return ""
}

// Edit queues an edit of a finished video. Replaying the same idempotency key returns the pipeline.
func (f *PipelineFacade) Edit(c context.Context, id, user string, in req.EditPipelineRequest) (*dto.PipelineDTO, error) {
	if _, e := uuid.Parse(in.IdempotencyKey); e != nil {
		return nil, pipelineValidation("idempotencyKey", "invalid_uuid", "รหัสคำขอไม่ถูกต้อง กรุณาลองใหม่")
	}
	instruction := strings.TrimSpace(in.Instruction)
	if instruction == "" {
		return nil, pipelineValidation("instruction", "required", "กรุณาพิมพ์สิ่งที่ต้องการแก้ในวิดีโอ")
	}
	if utf8.RuneCountInString(instruction) > pipelineEditMaxRunes {
		return nil, pipelineValidation("instruction", "too_long", fmt.Sprintf("คำสั่งแก้ไขยาวเกิน %d ตัวอักษร", pipelineEditMaxRunes))
	}
	p, e := f.store.Get(c, id, user)
	if e != nil {
		return nil, mapRepoErr(e)
	}
	st := pipelineEditRead(p)
	if st.Key == in.IdempotencyKey {
		if st.Instruction != instruction {
			return nil, ErrIdempotencyMismatch
		}
		return f.view(c, p)
	}
	var frozen pipelineSnapshot
	if json.Unmarshal(p.Inputs, &frozen) != nil {
		return nil, ErrValidation
	}
	if reason := f.editUnavailable(p, frozen); reason != "" {
		return nil, pipelineValidation("instruction", "unavailable", reason)
	}
	next := pipelineEditState{Key: in.IdempotencyKey, Attempt: st.Attempt + 1, Instruction: instruction, Status: "queued", History: st.History}
	raw, e := json.Marshal(next)
	if e != nil {
		return nil, e
	}
	if e = f.store.StartEdit(c, id, user, raw); e != nil {
		if errors.Is(e, repo.ErrConflict) {
			return nil, pipelineValidation("instruction", "unavailable", "ตอนนี้แก้ไขไม่ได้: งานนี้กำลังทำงาน หรือมีงานค้างครบจำนวนแล้ว กรุณารอสักครู่")
		}
		return nil, mapRepoErr(e)
	}
	return f.Get(c, id, user)
}

// editFail ends an edit without touching the video: the pipeline stays succeeded.
func editFail(p *models.StudioPipeline, st pipelineEditState, message string) error {
	st.Status, st.Message = "failed", message
	pipelineEditWrite(p, st)
	p.Stage, p.Status, p.FailureCode, p.FailureMessage = "done", "succeeded", nil, nil
	return nil
}

// advanceEdit is the edit stage: it submits the edit job, then waits for it.
func (f *PipelineFacade) advanceEdit(c context.Context, p *models.StudioPipeline, frozen pipelineSnapshot) error {
	st := pipelineEditRead(p)
	user, in := p.UserID.String(), frozen.Request
	if st.JobID == "" {
		if p.CharacterAssetID == nil || p.VideoJobID == nil {
			return editFail(p, st, "ไม่พบวิดีโอหรือตัวละครเดิม จึงแก้ไขไม่ได้")
		}
		src, e := f.reader.FindByID(c, p.VideoJobID.String(), user)
		if e != nil || src.Status != models.JobStatusSucceeded || src.OutputMediaKey == nil || !durableKey(*src.OutputMediaKey) {
			return editFail(p, st, "เปิดวิดีโอเดิมไม่ได้ จึงแก้ไขไม่ได้")
		}
		key := pipelineKey(p, fmt.Sprintf("edit:%d", st.Attempt))
		asset := p.CharacterAssetID.String()
		input := CreateJobInput{pipelineRenderingVersion: frozen.RenderingVersion, subject: frozen.subject(), PinnedModel: &frozen.VideoModel, Draft: in.Draft, Prompt: in.ScenePrompt, Dialogue: in.Dialogue, ReferenceAssetID: &asset, Mode: "image_image", ModelID: in.ModelID, AspectRatio: in.AspectRatio, DurationSeconds: in.DurationSeconds, Quality: in.Quality, IdempotencyKey: &key, editVideoKey: *src.OutputMediaKey, editInstruction: st.Instruction}
		j, e := f.jobs.CreateJob(c, user, input)
		if e != nil {
			old, lookup := f.reader.FindByIdempotencyKey(c, key, user)
			switch {
			case lookup == nil:
				st.JobID = old.ID.String()
			case errors.Is(e, ErrRateLimit):
				return e
			default:
				if _, ok := IsInsufficientPoints(e); ok {
					return editFail(p, st, insufficientPointsMessage)
				}
				return editFail(p, st, "ส่งคำขอแก้ไขวิดีโอไม่สำเร็จ กรุณาลองใหม่")
			}
		} else {
			st.JobID = j.JobID
		}
		st.Status = "processing"
		pipelineEditWrite(p, st)
		return nil
	}
	j, e := f.reader.FindByID(c, st.JobID, user)
	if e != nil {
		if errors.Is(e, repo.ErrNotFound) {
			return editFail(p, st, "ไม่พบงานแก้ไขวิดีโอ กรุณาลองใหม่")
		}
		return e
	}
	switch j.Status {
	case models.JobStatusSucceeded:
		p.Stage = "save_edit"
	case models.JobStatusFailed, models.JobStatusCancelled:
		message := "แก้ไขวิดีโอไม่สำเร็จ วิดีโอเดิมยังอยู่ (คืนแต้มแล้ว) กรุณาปรับคำสั่งแล้วลองใหม่"
		switch strValOrDefault(j.FailureCode, "") {
		case "PROVIDER_OUTPUT_REJECTED", "PROVIDER_IMAGE_REJECTED", "PROVIDER_TEXT_REJECTED":
			message = "ผู้ให้บริการไม่อนุญาตผลการแก้ไขนี้ตามนโยบายเนื้อหา วิดีโอเดิมยังอยู่ กรุณาปรับคำสั่งแล้วลองใหม่"
		case "WORKER_INTERRUPTED", "SUBMISSION_INTERRUPTED", "PROVIDER_TIMEOUT", "PROVIDER_ERROR":
			message = "ยังยืนยันผลการแก้ไขไม่ได้ วิดีโอเดิมยังอยู่ กรุณาลองใหม่ภายหลัง"
		}
		return editFail(p, st, message)
	}
	return nil
}

// saveEdit is the save_edit stage: the video asset now points at the edited clip.
func (f *PipelineFacade) saveEdit(c context.Context, p *models.StudioPipeline) error {
	st := pipelineEditRead(p)
	user := p.UserID.String()
	j, e := f.reader.FindByID(c, st.JobID, user)
	if e != nil {
		return e
	}
	if j.Status != models.JobStatusSucceeded || j.OutputMediaKey == nil || !durableKey(*j.OutputMediaKey) || j.OutputMediaType == nil || *j.OutputMediaType != "video" {
		return editFail(p, st, "ได้ไฟล์วิดีโอที่แก้ไขแล้วใช้งานไม่ได้ วิดีโอเดิมยังอยู่ กรุณาลองใหม่")
	}
	if p.VideoAssetID == nil {
		return editFail(p, st, "ไม่พบวิดีโอเดิมในคลัง")
	}
	prevKey := ""
	if a, e := f.assets.Asset(c, p.VideoAssetID.String(), user); e == nil && a.StorageKey != nil {
		prevKey = *a.StorageKey
	}
	if e = f.store.ReplaceAsset(c, p.VideoAssetID.String(), user, j.ID, *j.OutputMediaKey, *j.OutputMediaType); e != nil {
		if errors.Is(e, repo.ErrNotFound) {
			return editFail(p, st, "วิดีโอเดิมถูกลบออกจากคลังแล้ว จึงแทนที่ไม่ได้")
		}
		return e
	}
	prevJob := ""
	if p.VideoJobID != nil && *p.VideoJobID != j.ID {
		prevJob = p.VideoJobID.String()
	}
	if prevJob != "" || len(st.History) == 0 || st.History[len(st.History)-1].JobID != j.ID.String() {
		st.History = append(st.History, pipelineEditEntry{Instruction: st.Instruction, JobID: j.ID.String(), PrevJobID: prevJob, PrevKey: prevKey, At: time.Now().UTC()})
	}
	st.Status, st.Message = "succeeded", ""
	pipelineEditWrite(p, st)
	p.VideoJobID = &j.ID
	p.Stage, p.Status = "done", "succeeded"
	return nil
}

// editView is the edit part of the pipeline DTO.
func (f *PipelineFacade) editView(d *dto.PipelineDTO, p *models.StudioPipeline, frozen pipelineSnapshot) {
	st := pipelineEditRead(p)
	if st.Key != "" {
		d.Edit = &dto.PipelineEditDTO{Status: st.Status, Instruction: st.Instruction, Message: st.Message, Count: len(st.History)}
	}
	d.EditPoints = pipelineEditPrice(frozen.Request.Draft)
	if reason := f.editUnavailable(p, frozen); reason == "" {
		d.CanEdit = true
	} else if p.Status == "succeeded" {
		d.EditUnavailableReason = &reason
	}
}
