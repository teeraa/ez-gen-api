package facade

// ภาพยนตร์ edit mode: a shot's finished clip is edited with Seedance 2.x video edit and the
// edited clip replaces it, the same way สร้างวิดีโอ edits (pipeline_edit.go). The clip goes back as
// reference video 1 with the shot's element images, and the prompt is the user's instruction plus
// what must stay the same. While the edit runs the shot keeps showing the clip (Prev); a failed edit
// puts it back with the reason (EditFailed) and refunds. The edit keeps the clip's hash, so an edit
// never makes a stale clip look current or the other way round.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/google/uuid"
)

const (
	// filmEditMaxRunes bounds an edit instruction.
	filmEditMaxRunes = 1000
	// filmEditMinSeconds: Seedance edits reference videos of 4–30 s.
	filmEditMinSeconds = 4
)

// filmEditModel reports whether a video model can edit a clip (Seedance 2.x video reference).
func filmEditModel(m modelark.ModelConfig) bool {
	return m.SupportsRefImage && strings.Contains(m.ProviderModelID, "seedance-2")
}

// filmEditCost is an edit's price: BytePlus bills the input clip as well as the output, about 1.2x
// a new clip of the same length, so an edit costs a quarter more than making the clip (rounded up).
func filmEditCost(perFive, seconds int) int {
	base := filmVideoCost(perFive, seconds)
	return (base*5 + 3) / 4
}

// filmEditPoints is what editing this clip costs (a draft is edited as a draft).
func (f *FilmFacade) filmEditPoints(v *filmVideo) int {
	if v.Draft {
		return filmEditCost(f.options.DraftPoints, v.Seconds)
	}
	return filmEditCost(f.options.VideoPoints, v.Seconds)
}

// filmEditUnavailable is why a shot's clip cannot be edited now ("" when it can).
func (f *FilmFacade) filmEditUnavailable(v *filmVideo) string {
	switch {
	case v == nil || filmActive(v):
		return "รอให้วิดีโอของช็อตนี้เสร็จก่อนแล้วจึงแก้ไข"
	case v.Status != "succeeded" || v.ClipKey == "":
		return "ช็อตนี้ยังไม่มีวิดีโอให้แก้ไข"
	case v.Seconds < filmEditMinSeconds:
		return fmt.Sprintf("แก้ไขได้เฉพาะคลิปยาวตั้งแต่ %d วินาที", filmEditMinSeconds)
	}
	m, ok := directorVideoModel(v.ModelID)
	if !ok || !filmEditModel(m) {
		return "โมเดลของคลิปนี้แก้ไขวิดีโอไม่ได้ (ต้องเป็น Seedance 2.x)"
	}
	return ""
}

// presentEdit adds the edit state of a shot's clip to its DTO.
func (f *FilmFacade) presentEdit(out *dto.FilmShotVideo, v *filmVideo) {
	out.Edit = v.Edit
	if v.EditFailed != "" {
		msg := v.EditFailed
		out.EditFailed = &msg
	}
	if !f.options.Enabled || !f.videoAvailable() {
		return
	}
	out.EditPoints = f.filmEditPoints(v)
	out.CanEdit = f.filmEditUnavailable(v) == ""
}

// filmEditPrompt follows the Seedance edit guide: an edit keyword ("edit the video", "modify"), the
// change in the user's words, and what stays the same; the images keep the cast, place and props.
func filmEditPrompt(instruction string, refs []filmRef) string {
	quoted, _ := json.Marshal(strings.TrimSpace(instruction))
	var b strings.Builder
	b.WriteString("Edit the video Video 1: modify it as the user asks, in the user's words: ")
	b.Write(quoted)
	b.WriteString(". Apply only this change, and apply it fully: it is required and takes priority over keeping Video 1 the same.\n")
	// "Keep the actions" made the model keep the very motion a choreography edit asks to change
	// (a swing still cutting the air after "every strike must hit the other blade").
	b.WriteString("If the change is about movement, action or choreography (how characters move, strike, hit, block or react), re-animate those movements so the change shows every time it applies, from the first frame to the last, even where that changes the original motion or its timing; contact asked for must visibly connect, with no near misses.\n")
	b.WriteString("Keep everything else from Video 1 unchanged: the same characters and how they look, the setting, the camera framing and movement, the cuts, the lighting and visual style, and the same dialogue, voices and sound, unless the change asks otherwise.\n")
	for n, r := range refs {
		fmt.Fprintf(&b, "Image %d is the appearance reference of %s; keep it consistent.\n", n+1, r.Label)
	}
	b.WriteString("Output the whole edited video with the same length and pacing as Video 1. No subtitles, no captions, no watermark.")
	return b.String()
}

// requestEdit queues an edit of a shot's finished clip (RequestVideo with Edit set).
func (f *FilmFacade) requestEdit(c context.Context, projectID, shotID, user string, in req.FilmVideoRequest) (dto.FilmEpisode, error) {
	instruction := strings.TrimSpace(in.Edit)
	if utf8.RuneCountInString(instruction) > filmEditMaxRunes {
		return dto.FilmEpisode{}, &DirectorError{Status: 400, Code: "VALIDATION_ERROR", Message: fmt.Sprintf("คำสั่งแก้ไขยาวเกิน %d ตัวอักษร", filmEditMaxRunes)}
	}
	if in.Finalize || in.Draft {
		return dto.FilmEpisode{}, directorInvalid("edit")
	}
	in.Edit = instruction
	hash := storyHash(struct {
		Action, Project, Shot string
		Input                 req.FilmVideoRequest
	}{"film-video-edit", projectID, shotID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, s *models.DirectorSeries, elements []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		_, sh := filmFindShot(&d, shotID)
		if sh == nil {
			return nil, ErrFilmNotFound
		}
		if reason := f.filmEditUnavailable(sh.Video); reason != "" {
			return nil, &DirectorError{Status: 409, Code: "EDIT_UNAVAILABLE", Message: reason}
		}
		prev := *sh.Video
		prev.Prev, prev.EditFailed = nil, ""
		model, _ := directorVideoModel(prev.ModelID)
		// The shot's element images keep the edited clip's cast, place and props; elements without a
		// ready image (or deleted since) are left out rather than blocking the edit.
		filmed := filmFilmed(s.Style)
		byID := filmElementMap(elements)
		brief := filmBrief{Shot: sh, Style: s.Style, Filmed: filmed, FaceRecipe: filmFaceRecipe(f.options.FaceRecipe)}
		for _, id := range sh.CharacterIDs {
			if el := byID[id]; el != nil && f.prepared(el, filmed) {
				brief.Cast = append(brief.Cast, el)
			}
		}
		if el := byID[sh.LocationID]; sh.LocationID != "" && el != nil && f.prepared(el, filmed) {
			brief.Location = el
		}
		for _, id := range sh.PropIDs {
			if el := byID[id]; el != nil && f.prepared(el, filmed) {
				brief.Props = append(brief.Props, el)
			}
		}
		filmAddMentioned(&brief, instruction, elements, filmed)
		refs := filmMentionLabels(filmReferences(&brief), instruction)
		if limit := filmModelMaxReferences(model.ProviderModelID); len(refs) > limit {
			refs = refs[:limit]
		}
		prompt := filmEditPrompt(instruction, refs)
		if filmValidatePrompt(prompt) != nil {
			return nil, &DirectorError{Status: 400, Code: "VIDEO_PROMPT_TOO_LONG", Message: "คำสั่งแก้ไขยาวเกินขีดจำกัด กรุณาย่อข้อความ"}
		}
		// The edit keeps the clip's sound (the provider's own audio, from video 1), so nothing is
		// dubbed afterwards; a clip with dialogue is marked as speaking natively.
		snap := filmVideoJob{ShotID: sh.ID, Hash: prev.Hash, ModelID: prev.ModelID, ProviderModel: model.ProviderModelID, Ratio: s.AspectRatio, Resolution: directorVideoResolution(s.Resolution, model), Seconds: prev.Seconds, Filmed: filmed, Transition: sh.Transition, ReferencePrompt: prompt, Refs: refs, Audio: true, Draft: prev.Draft, QueuedAt: time.Now().UTC(), Native: prev.Native || len(sh.Dialogue) > 0, Edit: instruction, EditKey: prev.ClipKey}
		raw, e := json.Marshal(snap)
		if e != nil {
			return nil, e
		}
		jobID := uuid.New()
		cost := f.filmEditPoints(&prev)
		sh.Video = &filmVideo{Status: "queued", JobID: jobID.String(), Hash: prev.Hash, ModelID: prev.ModelID, Seconds: prev.Seconds, Mode: "edit", PointsCharged: cost, Draft: prev.Draft, SourceFrameKey: prev.SourceFrameKey, Edit: instruction, Prev: &prev, DubDialogue: prev.DubDialogue}
		if e = filmEncode(ep, &d); e != nil {
			return nil, e
		}
		project := ep.ProjectID
		return []models.FilmJob{{ID: jobID, SeriesID: s.ID, ProjectID: &project, Kind: "shot_video", TargetID: "shot:" + sh.ID, Snapshot: raw, Cost: cost}}, nil
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmEditRestore puts back the clip an edit was replacing, with the reason the edit failed.
func filmEditRestore(v *filmVideo, message string) bool {
	if v.Mode != "edit" || v.Prev == nil {
		return false
	}
	restored := *v.Prev
	restored.Prev, restored.EditFailed = nil, message
	*v = restored
	return true
}

// filmMentioned reports whether an edit instruction names an element as "@name" (the edit box's
// picker) or "#name" (how chat names a location).
func filmMentioned(instruction string, el *models.FilmElement) bool {
	return el.Name != "" && (strings.Contains(instruction, "@"+el.Name) || strings.Contains(instruction, "#"+el.Name))
}

// filmAddMentioned adds the ready elements an edit names that the shot does not use yet, so the
// model gets their look too ("put @Mei in the background"). A second location goes in as a prop
// reference: a shot has one location slot.
func filmAddMentioned(b *filmBrief, instruction string, elements []models.FilmElement, filmed bool) {
	have := map[uuid.UUID]bool{}
	for _, el := range b.Cast {
		have[el.ID] = true
	}
	if b.Location != nil {
		have[b.Location.ID] = true
	}
	for _, el := range b.Props {
		have[el.ID] = true
	}
	for i := range elements {
		el := &elements[i]
		if have[el.ID] || !filmMentioned(instruction, el) || !filmPrepared(el, filmed) || filmStaleStylized(el, filmed, b.FaceRecipe) {
			continue
		}
		have[el.ID] = true
		switch {
		case el.Kind == "character":
			b.Cast = append(b.Cast, el)
		case el.Kind == "location" && b.Location == nil:
			b.Location = el
		default:
			b.Props = append(b.Props, el)
		}
	}
}

// filmMentionLabels names each reference image the way the instruction does ("@ปราสาท" rather
// than "#ปราสาท"), so the prompt's "Image N is ..." lines match the user's words.
func filmMentionLabels(refs []filmRef, instruction string) []filmRef {
	for i, r := range refs {
		name := strings.TrimPrefix(strings.TrimPrefix(r.Label, "@"), "#")
		if r.Label != "@"+name && strings.Contains(instruction, "@"+name) {
			refs[i].Label = "@" + name
		}
	}
	return refs
}
