package facade

// Film (ภาพยนตร์) — isolated from Director. Elements (characters, locations, props) belong to a
// film series; each shot video is generated straight from element reference images
// (reference-to-video) or, for "continue" shots, from the previous clip's last frame.
// Realistic/cinematic characters are referenced through a faceless costume image (synthetic
// first, realistic in the video), because the video provider rejects realistic face references.
// Director code is only called, never changed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
	"github.com/google/uuid"
)

const (
	filmNameMax     = 80
	filmSpecMax     = 1200
	filmActionMax   = 2000
	filmCameraMax   = 300
	filmBlockingMax = 600
	// A multi-shot clip holds 2..filmMaxCuts cuts, each with its own camera and action.
	filmMaxCuts       = 8
	filmCutCameraMax  = 200
	filmCutActionMax  = 500
	filmAudioMax      = 600
	filmLineMax       = 300
	filmDeliveryMax   = 120
	filmMaxLines      = 6
	filmMaxShots      = 40
	filmMaxCharacters = 10
	filmMaxProps      = 3
	// filmMaxReferences is Seedance 2.0's reference-image limit, the default for models without a
	// known limit (filmModelMaxReferences).
	filmMaxReferences = 9
	// filmMaxSeconds is the longest shot any model makes (Seedance 2.5: 30 s); each model's own
	// range is checked when its video is requested. filmPlanMaxSeconds keeps planned shots short.
	filmMaxSeconds     = 30
	filmPlanMaxSeconds = 15
	filmMinSeconds     = 4
	filmTotalMax       = 600
	filmDefaultModel   = "seedance-2-5"
)

var (
	ErrFilmNotFound    = repo.ErrNotFound
	ErrFilmIdempotency = repo.ErrFilmIdempotency
	ErrFilmDuplicate   = repo.ErrFilmDuplicate
	ErrFilmAdmission   = repo.ErrConflict
)

type filmStore interface {
	Series(context.Context, string, string) (*models.DirectorSeries, error)
	Elements(context.Context, string, string) ([]models.FilmElement, error)
	Element(context.Context, string, string) (*models.FilmElement, error)
	Episode(context.Context, string, string) (*models.DirectorProject, *models.DirectorSeries, *models.FilmEpisode, error)
	CreateElement(context.Context, *models.FilmElement, string, string, func(*models.FilmElement, repo.FilmAssetLoader) error) (*models.FilmElement, error)
	ChangeElement(context.Context, string, string, string, string, func(*models.FilmElement, *models.DirectorSeries, repo.FilmAssetLoader) ([]models.FilmJob, error)) (*models.FilmElement, error)
	ChangeEpisode(context.Context, string, string, string, string, func(*models.FilmEpisode, *models.DirectorProject, *models.DirectorSeries, []models.FilmElement) ([]models.FilmJob, error)) (*models.FilmEpisode, error)
	Claim(context.Context) (*models.FilmJob, error)
	RecordOutput(context.Context, *models.FilmJob, []byte) error
	Wait(context.Context, *models.FilmJob, []byte, time.Time) error
	Release(context.Context, *models.FilmJob, string, time.Time) error
	Cleanup(context.Context, time.Time) (int64, error)
	CompleteElement(context.Context, *models.FilmJob, string, string, bool, func(*models.FilmElement) error) error
	CompleteEpisode(context.Context, *models.FilmJob, string, bool, func(*models.FilmEpisode) error) error
	EpisodeVersion(c context.Context, projectID, user string) (string, error)
	ProgressEpisode(context.Context, *models.FilmJob, func(*models.FilmEpisode) error) error
	CompletePlan(context.Context, *models.FilmJob, func(*models.FilmEpisode, []models.FilmElement, *models.DirectorSeries) ([]models.FilmElement, error)) error
	MarkElementProcessing(context.Context, *models.FilmJob, string) error
	SetFaceLock(c context.Context, elementID, user, imageKey, face, outfit string) error
	SeriesEpisodes(c context.Context, seriesID, user string) ([]repo.FilmSeriesEpisode, error)
	Balance(context.Context, string) (int64, error)
	SeriesExport(c context.Context, seriesID, user string) (*models.FilmSeriesExport, error)
	QueueSeriesExport(c context.Context, seriesID, user, key, hash string, fn func(*models.DirectorSeries, *models.FilmSeriesExport) ([]byte, *models.FilmJob, error)) error
	ProgressSeriesExport(context.Context, *models.FilmJob, func([]byte) ([]byte, error)) error
	CompleteSeriesExport(context.Context, *models.FilmJob, string, func([]byte) ([]byte, error)) error
}

type FilmOptions struct {
	Enabled      bool
	ImageModel   string
	ImagePoints  int
	VideoPoints  int // price of five seconds of video
	DraftPoints  int // price of five seconds of a 480p draft; 0 turns drafts off
	VideoEnabled bool
	// VideoRecheck is how often a running video task is asked about when the provider calls back
	// on completion; 0 (no callbacks) asks on every poll.
	VideoRecheck time.Duration
	// ReferenceCheck confirms a signed URL is downloadable before it is sent to a provider.
	ReferenceCheck func(context.Context, string) error
	// Processor extracts a clip's last frame when the provider does not return one.
	Processor videoprocessing.VideoProcessor
	// FaceDescriber reads the face of a person character's portrait into FaceLock when its
	// realistic/cinematic reference is prepared (with ImageFetch). Nil leaves FaceLock empty.
	FaceDescriber DirectorLookDescriber
	ImageFetch    func(context.Context, string) ([]byte, string, error)
	// FaceRecipe is the reference sent for person characters in realistic/cinematic films:
	// "" or "faceless", "stylized" or "portrait" (film_face.go).
	FaceRecipe string
	// VideoHumanFaceMode is sent to Seedance as human_face_mode when set ("strict" | "relaxed").
	VideoHumanFaceMode string
	// Analyzer plans stories and shots from the chat (Director's configured story planner).
	Analyzer      modelark.StoryFlowAnalyzer
	AnalysisModel string
	PlanPoints    int
	// DirectorAgent plans whole episodes in stages (story, shots per scene, story audit) instead
	// of one call (film_director.go).
	DirectorAgent bool
	// DirectorAudit adds the director's story audit after the shots (one more call).
	DirectorAudit bool
	// Translator and TranslateModel render shot directions in Thai for the studio and Thai edits
	// back in English (FILM_TRANSLATE_PROVIDER / FILM_TRANSLATE_MODEL); nil uses Analyzer, an empty
	// model AnalysisModel.
	Translator     modelark.StoryFlowAnalyzer
	TranslateModel string
	// VideoFetch downloads stored clips for export.
	VideoFetch func(context.Context, string) ([]byte, string, error)
	// VoiceFirst generates dubbed lines before the video and sends them as reference audio so lips
	// follow them; a provider rejection falls back to dubbing after the video.
	VoiceFirst bool
	// MusicFetch downloads the stored music track for export.
	MusicFetch func(context.Context, string) ([]byte, string, error)
	// Master finishes the exported film's audio: the music bed ducked under dialogue and the
	// mix normalized to delivery loudness (videoprocessing.MasterAudio). Nil keeps the old
	// export: music mixed flat by the merge and no loudness normalization.
	Master func(ctx context.Context, src, dst string, music *videoprocessing.AudioTrack) error
}

type FilmFacade struct {
	store   filmStore
	storage mediaStorage
	images  modelark.ImageGenerator
	video   modelark.Client
	fetcher mediaFetcher
	options FilmOptions
	voices  filmVoiceService
	skills  filmSkillFinder
	sounds  filmSoundFinder
	events  *filmEvents
}

// WithCharacterVoices enables binding Voice-menu voices to character elements and dubbing
// their dialogue into shot clips.
func (f *FilmFacade) WithCharacterVoices(r filmVoiceService) *FilmFacade {
	f.voices = r
	return f
}

// filmVoice resolves an element voice request outside the element transaction.
func (f *FilmFacade) filmVoice(c context.Context, user string, in *req.CharacterVoiceRequest) ([]byte, error) {
	if f.voices == nil {
		return nil, directorInvalid("voice")
	}
	v, e := f.voices.ResolveCharacterVoice(c, user, *in)
	if errors.Is(e, ErrValidation) {
		return nil, directorInvalid("voice")
	} else if e != nil {
		return nil, e
	}
	return models.EncodeCharacterVoice(v), nil
}

func NewFilmFacade(s filmStore, st mediaStorage, i modelark.ImageGenerator, v modelark.Client, fe mediaFetcher, o FilmOptions) *FilmFacade {
	events := newFilmEvents()
	return &FilmFacade{store: filmEventStore{s, events}, storage: st, images: i, video: v, fetcher: fe, options: o, events: events}
}

func (f *FilmFacade) videoAvailable() bool {
	return f.options.VideoEnabled && f.video != nil && f.fetcher != nil
}

// ---------- Episode document ----------

type filmLine struct {
	SpeakerID string `json:"speakerId"`
	Line      string `json:"line"`
	Delivery  string `json:"delivery,omitempty"`
	// Emotion is a Voice-menu emotion for this line; empty uses the speaker's voice setting.
	Emotion string `json:"emotion,omitempty"`
	// At is the planned start of the line, in seconds from the clip start (0 = placed automatically).
	At float64 `json:"at,omitempty"`
}

type filmVideo struct {
	Status         string  `json:"status"`
	Progress       int     `json:"progress"`
	JobID          string  `json:"jobId,omitempty"`
	Hash           string  `json:"hash,omitempty"`
	ModelID        string  `json:"modelId,omitempty"`
	Seconds        int     `json:"seconds,omitempty"`
	Mode           string  `json:"mode,omitempty"`
	ClipKey        string  `json:"clipKey,omitempty"`
	FrameKey       string  `json:"frameKey,omitempty"`
	PointsCharged  int     `json:"pointsCharged,omitempty"`
	PointsRefunded int     `json:"pointsRefunded,omitempty"`
	Draft          bool    `json:"draft,omitempty"`
	FailureCode    *string `json:"failureCode,omitempty"`
	FailureMessage *string `json:"failureMessage,omitempty"`
	CanRetry       bool    `json:"canRetry,omitempty"`

	// SourceFrameKey is the previous clip's last frame a "continue" clip started on; a new previous
	// clip makes this one stale because the cut no longer matches.
	SourceFrameKey string `json:"sourceFrameKey,omitempty"`
	// Start says how a "continue" clip really began: filmStartFrame (on the previous clip's last
	// frame), filmStartLoose (that frame only as a reference image, for shots with voice audio) or
	// filmStartReference (the frame was refused and the clip was made from references alone).
	Start string `json:"start,omitempty"`

	// RawKey is the provider's clip before dubbing; ClipKey is RawKey plus the voices of VoiceHash.
	// Both are empty on clips made before dubbing was kept apart ("legacy").
	RawKey    string     `json:"rawKey,omitempty"`
	VoiceHash string     `json:"voiceHash,omitempty"`
	Redub     *filmRedub `json:"redub,omitempty"`
	// Silent clips were made without provider audio, so dubbed lines cannot double the provider's speech.
	Silent bool `json:"silent,omitempty"`
	// Lines are the dialogue audio dubbed into ClipKey, kept apart so the studio can play and move them.
	Lines []filmDubLine `json:"lines,omitempty"`
	// Mix is the filmMixVersion ClipKey was mixed with; older mixes are redone from RawKey on export.
	Mix int `json:"mix,omitempty"`
	// Native: the clip's dialogue was spoken by the video model itself (lips and voice from one model).
	Native bool `json:"native,omitempty"`
	// Ambience: RawKey's audio is the scene's own sound (ambience and effects) with the provider's
	// speech turned down under the lines it was lip-synced to; mixes keep it at full volume.
	Ambience bool `json:"ambience,omitempty"`
	// Edit is the instruction of the latest edit (mode "edit"); Prev is the clip an edit in progress
	// replaces, put back if the edit fails, with EditFailed saying why.
	Edit       string     `json:"edit,omitempty"`
	Prev       *filmVideo `json:"prev,omitempty"`
	EditFailed string     `json:"editFailed,omitempty"`
	// DubDialogue is the shot's dialogue when a separately dubbed clip (voice-first, not native)
	// was queued; Hash was taken with it. Such a clip stays fresh when only the dialogue changes:
	// the lines are re-dubbed over RawKey instead of making a new video (film_redub.go).
	DubDialogue []filmLine `json:"dubDialogue,omitempty"`
}

// filmCut is one segment of a shot's timeline (English camera and one clear action): a hard cut
// to a new angle inside one generated clip, or (Same) a timed beat of the same camera.
type filmCut struct {
	Camera string `json:"camera"`
	Action string `json:"action"`
	// From/To (seconds from the clip start) time the segment; both zero = untimed, equal parts.
	From float64 `json:"from,omitempty"`
	To   float64 `json:"to,omitempty"`
	// Same keeps the previous segment's camera with no cut (a timed beat of one continuous
	// shot); otherwise the segment is a hard cut to a new angle.
	Same bool `json:"same,omitempty"`
}

type filmShot struct {
	ID           string     `json:"id"`
	Seconds      int        `json:"seconds"`
	Transition   string     `json:"transition"`
	CharacterIDs []string   `json:"characterIds"`
	LocationID   string     `json:"locationId,omitempty"`
	PropIDs      []string   `json:"propIds"`
	Action       string     `json:"action"`
	Camera       string     `json:"camera"`
	Dialogue     []filmLine `json:"dialogue"`
	Audio        string     `json:"audio,omitempty"`
	// Blocking is where every visible character is and how (frame side, sitting/standing, facing),
	// in English; it is written into the video prompt so positions and posture hold across cuts.
	Blocking string `json:"blocking,omitempty"`
	// Cuts make the clip a multi-shot sequence rendered with hard cuts inside one generation, so a
	// trailer, fight or montage cuts every 1-3 s although every generated clip is at least 4 s.
	Cuts []filmCut `json:"cuts,omitempty"`
	// TrimIn/TrimOut are studio cuts at the clip's start/end; they never make the video stale.
	TrimIn  float64 `json:"trimIn,omitempty"`
	TrimOut float64 `json:"trimOut,omitempty"`
	// LineAt moves the video's dubbed lines (same order as Video.Lines), in seconds from the clip
	// start; studio-only like trims, so it never makes the video stale.
	LineAt []float64 `json:"lineAt,omitempty"`
	// Blend is the edit effect joining the previous clip to this one (film_blend.go): studio and
	// export only, so it never makes the video stale.
	Blend        string  `json:"blend,omitempty"`
	BlendSeconds float64 `json:"blendSeconds,omitempty"`
	// Sound is a library sound from when sounds belonged to shots; filmDecode moves it to Sounds.
	Sound *filmShotSound `json:"sound,omitempty"`
	Video *filmVideo     `json:"video,omitempty"`
}

type filmDocument struct {
	Shots         []filmShot     `json:"shots"`
	Story         *filmStory     `json:"story,omitempty"`
	Messages      []filmMessage  `json:"messages,omitempty"`
	Plan          *filmPlanState `json:"plan,omitempty"`
	TargetSeconds int            `json:"targetSeconds,omitempty"`
	Export        *filmExport    `json:"export,omitempty"`
	Music         *filmMusic     `json:"music,omitempty"`
	// Sounds are the library sounds on the film (film_sound.go).
	Sounds []filmSound `json:"sounds,omitempty"`
	// Drafts holds each shot's latest successful draft task, kept apart from the shot's video so a
	// failed finalize can be retried. Provider task ids stay server-side.
	Drafts map[string]filmDraft `json:"drafts,omitempty"`
	// Outline is the latest story outline of an episode without shots (JSON from the assistant);
	// approving it plans the shots from it.
	Outline string `json:"outline,omitempty"`
	// Arc is the episode's story map (film_arc.go): the story from this episode on and how many
	// beats it tells, so the next episode continues from the first beat not told yet.
	Arc *filmArc `json:"arc,omitempty"`
	// Pending is an assistant edit waiting for the user's confirmation (phase 6).
	Pending *filmPendingEdit `json:"pending,omitempty"`
	// Skills are the film skills chosen for this episode (film_skills.go); every plan applies them.
	Skills []filmSkill `json:"skills,omitempty"`
	// Scenes is the scene bible (film_scenes.go): one entry per scene, written with the shots.
	Scenes []filmScene `json:"scenes,omitempty"`
	// Blend is the default transition between shots (film_blend.go); nil = hard cuts.
	Blend *filmBlend `json:"blend,omitempty"`
}

type filmDraft struct {
	TaskID    string    `json:"taskId"`
	Provider  string    `json:"provider"`
	ModelID   string    `json:"modelId"`
	Hash      string    `json:"hash"`
	Seconds   int       `json:"seconds"`
	CreatedAt time.Time `json:"createdAt"`

	// SourceFrameKey carries a continuation draft's starting frame over to its full clip.
	SourceFrameKey string `json:"sourceFrameKey,omitempty"`
	// Start carries how the continuation draft began (filmVideo.Start) over to its full clip.
	Start string `json:"start,omitempty"`
	// Silent drafts were made without provider audio; the full clip inherits that.
	Silent bool `json:"silent,omitempty"`
	// Lines are the draft's dubbed lines; its full clip keeps them, so the lips stay in sync.
	Lines []filmDubLine `json:"lines,omitempty"`
	// Native drafts carry the provider's own speech; the full clip inherits it.
	Native bool `json:"native,omitempty"`
}

// filmDraftAllowed: a draft can only be finalized at 1080p, so a 720p series makes its clips at
// 720p directly instead (a draft would end as a 1080p clip it did not ask for).
func filmDraftAllowed(resolution string) bool { return resolution == "1080p" }

// filmFinalResolution is the resolution a draft is finalized at.
func filmFinalResolution(m modelark.ModelConfig) string {
	return directorVideoResolution("1080p", m)
}

// filmHashTransition: a new scene and a new angle are made the same way (from the references), so
// moving a shot between them keeps its clip; only "continue" starts from another clip's frame.
func filmHashTransition(t string) string {
	if t == "angle" {
		return "cut"
	}
	return t
}

// filmSourceChanged reports whether a continuation clip started on a frame that is no longer the
// previous shot's last frame (the previous shot was regenerated, removed or reordered).
func filmSourceChanged(shots []filmShot, i int) bool {
	v := shots[i].Video
	if v == nil || v.Status != "succeeded" || v.SourceFrameKey == "" {
		return false
	}
	if i == 0 || shots[i].Transition != "continue" {
		return true
	}
	prev := shots[i-1].Video
	return prev == nil || prev.FrameKey != v.SourceFrameKey
}

// filmFinalizable reports whether a shot's draft can still be refined into the full clip.
func filmFinalizable(d *filmDocument, sh *filmShot, hash string) (filmDraft, bool) {
	draft, ok := d.Drafts[sh.ID]
	if !ok || draft.TaskID == "" || draft.Hash != hash || draft.Seconds != sh.Seconds || filmActive(sh.Video) {
		return draft, false
	}
	return draft, time.Now().Before(modelark.DraftExpiresAt(draft.CreatedAt))
}

func filmDecode(ep *models.FilmEpisode) (filmDocument, error) {
	d := filmDocument{Shots: []filmShot{}}
	if len(ep.Document) > 0 {
		if e := json.Unmarshal(ep.Document, &d); e != nil {
			return d, e
		}
	}
	if d.Shots == nil {
		d.Shots = []filmShot{}
	}
	filmAdoptShotSounds(&d)
	return d, nil
}

func filmEncode(ep *models.FilmEpisode, d *filmDocument) error {
	b, e := json.Marshal(d)
	if e == nil {
		ep.Document = b
	}
	return e
}

func filmFindShot(d *filmDocument, id string) (int, *filmShot) {
	for i := range d.Shots {
		if d.Shots[i].ID == id {
			return i, &d.Shots[i]
		}
	}
	return -1, nil
}

func filmActive(v *filmVideo) bool {
	return v != nil && (v.Status == "queued" || v.Status == "processing")
}

func filmFilmed(style string) bool { return style == "realistic" || style == "cinematic" }

// filmShotHash covers everything that shapes a shot's video, including the referenced elements'
// text and images, so a clip becomes stale when any of them changes. Voices are not part of it:
// they are dubbed over the clip and can change without a new video (filmVoiceStatus).
func filmShotHash(sh *filmShot, elements map[string]*models.FilmElement, style string) string {
	type ref struct{ ID, Name, Spec, Image, Synthetic string }
	refs := []ref{}
	ids := append(append(append([]string{}, sh.CharacterIDs...), sh.LocationID), sh.PropIDs...)
	for _, id := range ids {
		if el, ok := elements[id]; ok {
			refs = append(refs, ref{el.ID.String(), el.Name, el.Spec, filmString(el.ImageKey), filmString(el.SyntheticKey)})
		}
	}
	base := storyHash(struct {
		Seconds                    int
		Transition, Action, Camera string
		Audio, Style               string
		Dialogue                   []filmLine
		Refs                       []ref
	}{sh.Seconds, filmHashTransition(sh.Transition), sh.Action, sh.Camera, sh.Audio, style, sh.Dialogue, refs})
	// Shots without blocking or cuts keep the hash they had before those fields existed.
	if sh.Blocking != "" {
		base = storyHash(struct{ Base, Blocking string }{base, sh.Blocking})
	}
	// Animal and creature casts change the prompt; people keep the hash they had before subjects.
	subjects := []string{}
	for _, id := range sh.CharacterIDs {
		if el, ok := elements[id]; ok && !filmHumanCharacter(el) {
			subjects = append(subjects, id+":"+filmSubjectOf(el))
		}
	}
	if len(subjects) > 0 {
		base = storyHash(struct {
			Base     string
			Subjects []string
		}{base, subjects})
	}
	if len(sh.Cuts) > 0 {
		base = storyHash(struct {
			Base string
			Cuts []filmCut
		}{base, sh.Cuts})
	}
	return base
}

// filmCutsFrom cleans a shot's cuts instead of refusing the save: segments without an action are
// dropped, over-long camera or action text is clipped to its limit, segments past filmMaxCuts are
// left out, and fewer than 2 segments mean one continuous shot (no cuts). Their times are fitted to
// the shot's seconds (filmFitCutTimes). A planner answer or a translation that broke one of these
// rules used to block saving the whole episode ("ช็อตย่อยในคลิปไม่ถูกต้อง").
func filmCutsFrom(in []req.FilmCutRequest, seconds int) ([]filmCut, bool) {
	out := make([]filmCut, 0, len(in))
	for _, c := range in {
		action := directorClipRunes(strings.TrimSpace(c.Action), filmCutActionMax)
		if action == "" || len(out) == filmMaxCuts {
			continue
		}
		out = append(out, filmCut{Camera: directorClipRunes(strings.TrimSpace(c.Camera), filmCutCameraMax), Action: action, From: c.From, To: c.To, Same: c.Same && len(out) > 0})
	}
	if len(out) < 2 {
		return nil, true
	}
	return filmFitCutTimes(out, seconds), true
}

func filmCutsDTO(cuts []filmCut) []dto.FilmCut {
	out := make([]dto.FilmCut, 0, len(cuts))
	for _, c := range cuts {
		out = append(out, dto.FilmCut{Camera: c.Camera, Action: c.Action, From: c.From, To: c.To, Same: c.Same})
	}
	return out
}

func filmCutRequests(cuts []filmCut) []req.FilmCutRequest {
	if len(cuts) == 0 {
		return nil
	}
	out := make([]req.FilmCutRequest, 0, len(cuts))
	for _, c := range cuts {
		out = append(out, req.FilmCutRequest{Camera: c.Camera, Action: c.Action, From: c.From, To: c.To, Same: c.Same})
	}
	return out
}

func filmString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func filmElementMap(items []models.FilmElement) map[string]*models.FilmElement {
	out := map[string]*models.FilmElement{}
	for i := range items {
		out[items[i].ID.String()] = &items[i]
	}
	return out
}

// filmPrepared reports whether an element has the reference image a shot video uses.
func filmPrepared(el *models.FilmElement, filmed bool) bool {
	if filmed && filmHumanCharacter(el) {
		return el.SyntheticKey != nil && *el.SyntheticKey != ""
	}
	return el.ImageKey != nil && *el.ImageKey != ""
}

// filmReferenceKey is the stored image sent to the video provider for an element.
func filmReferenceKey(el *models.FilmElement, filmed bool) string {
	if filmed && filmHumanCharacter(el) {
		return filmString(el.SyntheticKey)
	}
	return filmString(el.ImageKey)
}

func filmBound(s string, min, max int) bool {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= min && n <= max
}

func filmUUID(id string) bool { _, e := uuid.Parse(id); return e == nil }

// ---------- Elements ----------

func (f *FilmFacade) ListElements(c context.Context, seriesID, user string) (dto.FilmElementList, error) {
	out := dto.FilmElementList{Items: []dto.FilmElement{}}
	if !filmUUID(seriesID) {
		return out, ErrFilmNotFound
	}
	s, e := f.store.Series(c, seriesID, user)
	if e != nil {
		return out, e
	}
	items, e := f.store.Elements(c, seriesID, user)
	if e != nil {
		return out, e
	}
	for i := range items {
		el, e := f.presentElement(c, &items[i], filmFilmed(s.Style))
		if e != nil {
			return out, e
		}
		out.Items = append(out.Items, el)
	}
	return out, nil
}

func (f *FilmFacade) presentElement(c context.Context, el *models.FilmElement, filmed bool) (dto.FilmElement, error) {
	out := dto.FilmElement{ID: el.ID.String(), SeriesID: el.SeriesID.String(), Kind: el.Kind, Name: el.Name, Spec: el.Spec, Subject: filmSubjectOf(el), SubjectAuto: el.Kind == "character" && el.Subject == "", Revision: el.Revision, ImageStatus: el.ImageStatus, Prepared: f.prepared(el, filmed), FaceLock: el.FaceLock, OutfitLock: el.OutfitLock, UpdatedAt: el.UpdatedAt.UTC()}
	if el.Kind == "character" {
		out.Voice = characterVoiceView(el.Voice)
	}
	out.FailureCode, out.FailureMessage, out.CanRetry = el.FailureCode, el.FailureMessage, el.ImageStatus == "failed"
	if key := filmString(el.ImageKey); key != "" && f.storage != nil {
		u, t, e := signOptional(c, f.storage.SignedURL, key, time.Hour)
		if e != nil {
			return out, e
		}
		out.ImageURL, out.ImageExpiresAt = u, t
		if u == nil && el.ImageStatus == "succeeded" {
			// The picture was removed from storage: the element needs a new one before any shot.
			code, msg := "IMAGE_MISSING", "ไฟล์ภาพนี้ไม่อยู่ในที่เก็บไฟล์แล้ว กรุณาสร้างภาพใหม่"
			out.ImageStatus, out.FailureCode, out.FailureMessage, out.CanRetry, out.Prepared = "failed", &code, &msg, true, false
		}
	}
	if key := filmString(el.SyntheticKey); key != "" && filmed && filmHumanCharacter(el) && f.storage != nil {
		u, _, e := signOptional(c, f.storage.SignedURL, key, time.Hour)
		if e != nil {
			return out, e
		}
		out.SyntheticURL = u
		if u == nil {
			// The video reference (made from the portrait) was removed: prepare it again.
			out.Prepared = false
		}
	}
	return out, nil
}

var filmAssetKinds = map[string]string{"character": "character", "location": "location", "prop": "prop"}

func (f *FilmFacade) CreateElement(c context.Context, seriesID, user string, in req.FilmElementRequest) (dto.FilmElement, error) {
	if !filmUUID(seriesID) {
		return dto.FilmElement{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmElement{}, directorInvalid("idempotencyKey")
	}
	if in.Kind == nil || filmAssetKinds[*in.Kind] == "" {
		return dto.FilmElement{}, directorInvalid("kind")
	}
	if in.Name == nil || !filmBound(*in.Name, 1, filmNameMax) {
		return dto.FilmElement{}, directorInvalid("name")
	}
	spec := ""
	if in.Spec != nil {
		spec = strings.TrimSpace(*in.Spec)
	}
	if !filmBound(spec, 0, filmSpecMax) {
		return dto.FilmElement{}, directorInvalid("spec")
	}
	subject := ""
	if in.Subject != nil {
		if *in.Kind != "character" || !filmSubjects[*in.Subject] {
			return dto.FilmElement{}, directorInvalid("subject")
		}
		subject = *in.Subject
	}
	owner, e := uuid.Parse(user)
	if e != nil {
		return dto.FilmElement{}, ErrFilmNotFound
	}
	s, e := f.store.Series(c, seriesID, user)
	if e != nil {
		return dto.FilmElement{}, e
	}
	var voice []byte
	if in.Voice != nil {
		if *in.Kind != "character" {
			return dto.FilmElement{}, directorInvalid("voice")
		}
		if voice, e = f.filmVoice(c, user, in.Voice); e != nil {
			return dto.FilmElement{}, e
		}
	}
	now := time.Now().UTC()
	el := &models.FilmElement{Base: models.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, UserID: owner, SeriesID: s.ID, Kind: *in.Kind, Name: strings.TrimSpace(*in.Name), Spec: spec, Subject: subject, ImageStatus: "idle", Revision: 1, Voice: voice}
	hash := storyHash(struct {
		Action, Series string
		Input          req.FilmElementRequest
	}{"film-element-create", seriesID, in})
	el, e = f.store.CreateElement(c, el, in.IdempotencyKey, hash, func(el *models.FilmElement, load repo.FilmAssetLoader) error {
		if in.AssetID == nil {
			return nil
		}
		if !filmUUID(*in.AssetID) {
			return directorInvalid("assetId")
		}
		a, e := load(*in.AssetID)
		if e != nil || a.AssetType != filmAssetKinds[el.Kind] || a.StorageKey == nil || *a.StorageKey == "" {
			return directorInvalid("assetId")
		}
		key := *a.StorageKey
		el.ImageKey, el.ImageStatus = &key, "succeeded"
		// A character imported from the library keeps its voice unless the request chose one.
		if in.Voice == nil && el.Kind == "character" {
			el.Voice = a.Voice
		}
		return nil
	})
	if e != nil {
		return dto.FilmElement{}, e
	}
	filmed := filmFilmed(s.Style)
	if filmed && filmHumanCharacter(el) && filmString(el.ImageKey) != "" && filmString(el.SyntheticKey) == "" {
		// A person picked from the library already has its picture: its realistic reference is
		// prepared from it right away (the same paid step as the "prepare" button), so it never
		// has to be generated again. A refusal (points, busy) leaves the button for later.
		key := uuid.NewSHA1(uuid.NameSpaceOID, []byte("film-element-prepare:"+in.IdempotencyKey)).String()
		out, e := f.RequestElementImage(c, el.ID.String(), user, req.FilmElementImageRequest{Mode: "prepare", IdempotencyKey: key})
		if e == nil {
			return out, nil
		}
		log.Printf("film: element=%s library prepare not started: %v", el.ID, e)
	}
	return f.presentElement(c, el, filmed)
}

func (f *FilmFacade) UpdateElement(c context.Context, id, user string, in req.FilmElementRequest) (dto.FilmElement, error) {
	if !filmUUID(id) {
		return dto.FilmElement{}, ErrFilmNotFound
	}
	if in.Revision == nil {
		return dto.FilmElement{}, directorInvalid("revision")
	}
	if in.Kind != nil || in.AssetID != nil {
		return dto.FilmElement{}, directorInvalid("request")
	}
	var voice []byte
	if in.Voice != nil {
		var e error
		if voice, e = f.filmVoice(c, user, in.Voice); e != nil {
			return dto.FilmElement{}, e
		}
	}
	filmed := false
	el, e := f.store.ChangeElement(c, id, user, "", "", func(el *models.FilmElement, s *models.DirectorSeries, _ repo.FilmAssetLoader) ([]models.FilmJob, error) {
		filmed = filmFilmed(s.Style)
		if *in.Revision != el.Revision {
			return nil, &DirectorError{Status: 409, Code: "REVISION_CONFLICT", Message: "มีการแก้ไขจากอีกแท็บ กรุณาโหลดข้อมูลล่าสุด", CurrentRevision: directorPointer(el.Revision)}
		}
		changed := false
		if in.Name != nil {
			if !filmBound(*in.Name, 1, filmNameMax) {
				return nil, directorInvalid("name")
			}
			el.Name, changed = strings.TrimSpace(*in.Name), true
		}
		if in.Spec != nil {
			if !filmBound(*in.Spec, 0, filmSpecMax) {
				return nil, directorInvalid("spec")
			}
			el.Spec, changed = strings.TrimSpace(*in.Spec), true
		}
		if in.Subject != nil && *in.Subject != el.Subject {
			if el.Kind != "character" || !filmSubjects[*in.Subject] {
				return nil, directorInvalid("subject")
			}
			el.Subject, changed = *in.Subject, true
		}
		if in.Voice != nil {
			if el.Kind != "character" {
				return nil, directorInvalid("voice")
			}
			el.Voice, changed = voice, true
		}
		if changed {
			el.Revision++
		}
		return nil, nil
	})
	if e != nil {
		return dto.FilmElement{}, e
	}
	return f.presentElement(c, el, filmed)
}

func (f *FilmFacade) DeleteElement(c context.Context, id, user string) error {
	if !filmUUID(id) {
		return ErrFilmNotFound
	}
	_, e := f.store.ChangeElement(c, id, user, "", "", func(el *models.FilmElement, _ *models.DirectorSeries, _ repo.FilmAssetLoader) ([]models.FilmJob, error) {
		if el.ImageStatus == "processing" {
			return nil, &DirectorError{Status: 409, Code: "ELEMENT_BUSY", Message: "กำลังสร้างภาพขององค์ประกอบนี้ กรุณารอให้เสร็จก่อนลบ"}
		}
		el.DeletedAt.Time, el.DeletedAt.Valid = time.Now(), true
		return nil, nil
	})
	return e
}

// filmElementJob is the frozen input of an element image job.
type filmElementJob struct {
	ElementID string `json:"elementId"`
	Mode      string `json:"mode"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Spec      string `json:"spec"`
	// Subject is the character's effective subject; "" in jobs queued before it existed.
	Subject    string `json:"subject,omitempty"`
	Style      string `json:"style"`
	Ratio      string `json:"ratio"`
	Filmed     bool   `json:"filmed"`
	SourceKey  string `json:"sourceKey,omitempty"`
	ImageModel string `json:"imageModel"`
	// Recipe is the face recipe the reference is prepared with ("" = faceless).
	Recipe string `json:"recipe,omitempty"`
}

func (f *FilmFacade) RequestElementImage(c context.Context, id, user string, in req.FilmElementImageRequest) (dto.FilmElement, error) {
	if !filmUUID(id) {
		return dto.FilmElement{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmElement{}, directorInvalid("idempotencyKey")
	}
	mode := in.Mode
	if mode == "" {
		mode = "generate"
	}
	if mode != "generate" && mode != "prepare" {
		return dto.FilmElement{}, directorInvalid("mode")
	}
	if !f.options.Enabled || f.images == nil || f.options.ImageModel == "" {
		return dto.FilmElement{}, &DirectorError{Status: 503, Code: "IMAGE_UNAVAILABLE", Message: "ระบบสร้างภาพยังไม่พร้อมใช้งาน"}
	}
	filmed := false
	hash := storyHash(struct {
		Action, Element string
		Input           req.FilmElementImageRequest
	}{"film-element-image", id, in})
	el, e := f.store.ChangeElement(c, id, user, in.IdempotencyKey, hash, func(el *models.FilmElement, s *models.DirectorSeries, _ repo.FilmAssetLoader) ([]models.FilmJob, error) {
		filmed = filmFilmed(s.Style)
		if el.ImageStatus == "queued" || el.ImageStatus == "processing" {
			return nil, &DirectorError{Status: 409, Code: "ELEMENT_BUSY", Message: "กำลังสร้างภาพขององค์ประกอบนี้อยู่"}
		}
		snap := filmElementJob{ElementID: el.ID.String(), Mode: mode, Kind: el.Kind, Name: el.Name, Spec: el.Spec, Subject: filmSubjectOf(el), Style: s.Style, Ratio: s.AspectRatio, Filmed: filmed, ImageModel: f.options.ImageModel, Recipe: filmFaceRecipe(f.options.FaceRecipe)}
		calls := 1
		if mode == "prepare" {
			if !filmed || !filmHumanCharacter(el) || filmString(el.ImageKey) == "" {
				return nil, directorInvalid("mode")
			}
			snap.SourceKey = *el.ImageKey
		} else if filmed && filmHumanCharacter(el) {
			calls = 2 // portrait, then the faceless costume reference
		}
		raw, e := json.Marshal(snap)
		if e != nil {
			return nil, e
		}
		el.ImageStatus, el.FailureCode, el.FailureMessage = "queued", nil, nil
		return []models.FilmJob{{ID: uuid.New(), SeriesID: s.ID, Kind: "element_image", TargetID: "element:" + el.ID.String(), Snapshot: raw, Cost: f.options.ImagePoints * calls}}, nil
	})
	if e != nil {
		return dto.FilmElement{}, e
	}
	return f.presentElement(c, el, filmed)
}

// ---------- Episodes ----------

func (f *FilmFacade) GetEpisode(c context.Context, projectID, user string) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	p, s, ep, e := f.store.Episode(c, projectID, user)
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	elements, e := f.store.Elements(c, s.ID.String(), user)
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	balance, e := f.store.Balance(c, user)
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.presentEpisode(c, p, s, ep, elements, balance)
}

// filmModelLabel names a video model for people, e.g. "seedance-2-0-fast" → "Seedance 2.0 Fast".
func filmModelLabel(id string) string {
	parts := strings.Split(id, "-")
	if len(parts) < 3 {
		return id
	}
	label := strings.ToUpper(parts[0][:1]) + parts[0][1:] + " " + parts[1] + "." + parts[2]
	for _, p := range parts[3:] {
		if p != "" {
			label += " " + strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return label
}

func filmVideoModels(drafts bool) []dto.FilmVideoModel {
	out := []dto.FilmVideoModel{}
	for _, m := range directorVideoModels {
		cfg, ok := modelark.ProviderModel(m.Provider)
		if !ok || !cfg.SupportsRefImage {
			continue
		}
		out = append(out, dto.FilmVideoModel{ID: m.ID, Label: filmModelLabel(m.ID), MinSeconds: max(cfg.MinDuration, filmMinSeconds), MaxSeconds: min(cfg.MaxDuration, filmMaxSeconds), Audio: cfg.SupportsAudio, Default: m.ID == filmDefaultModel, Draft: drafts && cfg.SupportsDraft()})
	}
	return out
}

func (f *FilmFacade) presentEpisode(c context.Context, p *models.DirectorProject, s *models.DirectorSeries, ep *models.FilmEpisode, elements []models.FilmElement, balance int64) (dto.FilmEpisode, error) {
	d, e := filmDecode(ep)
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	filmed := filmFilmed(s.Style)
	out := dto.FilmEpisode{ProjectID: p.ID.String(), SeriesID: s.ID.String(), EpisodeNumber: p.EpisodeNumber, EpisodeTitle: p.EpisodeTitle, Revision: ep.Revision, Style: s.Style, AspectRatio: s.AspectRatio, Resolution: s.Resolution, Filmed: filmed, Shots: []dto.FilmShot{}, Elements: []dto.FilmElement{}, VideoModels: filmVideoModels(f.options.DraftPoints > 0 && filmDraftAllowed(s.Resolution)), ImagePoints: f.options.ImagePoints, VideoPointsPer5s: f.options.VideoPoints, DraftPointsPer5s: f.options.DraftPoints, Balance: balance, PlanPoints: f.options.PlanPoints, PlanAvailable: f.options.Analyzer != nil && f.options.AnalysisModel != "", TargetSeconds: d.TargetSeconds, Messages: []dto.FilmMessage{}}
	if d.Story != nil {
		out.Story = &dto.FilmStory{Title: d.Story.Title, Logline: d.Story.Logline, Synopsis: d.Story.Synopsis, Theme: d.Story.Theme, Want: d.Story.Want, Obstacle: d.Story.Obstacle, Stakes: d.Story.Stakes, Turn: d.Story.Turn, Ending: d.Story.Ending}
	}
	for _, m := range d.Messages {
		msg := dto.FilmMessage{Role: m.Role, Text: m.Text, ShotID: m.ShotID, Target: m.Target, At: m.At, Outline: m.Outline}
		if m.Card != "" {
			var card dto.FilmOutlineCard
			if json.Unmarshal([]byte(m.Card), &card) == nil {
				msg.OutlineCard = &card
			}
		}
		out.Messages = append(out.Messages, msg)
	}
	if d.Plan != nil {
		out.Plan = &dto.FilmPlan{Status: d.Plan.Status, ShotID: d.Plan.ShotID, Target: d.Plan.Target, FailureMessage: d.Plan.FailureMessage, Phase: d.Plan.Phase}
	}
	out.Pending = filmPendingDTO(d.Pending)
	out.Blend = filmBlendDTO(d.Blend)
	out.Skills = filmSkillsDTO(&d)
	out.SkillsAvailable = f.skills != nil
	out.ExportAvailable = f.options.Processor != nil && f.options.VideoFetch != nil
	out.RedubAvailable = f.redubAvailable()
	if m := d.Music; m != nil {
		out.Music = &dto.FilmMusic{Name: m.Name, Seconds: m.Seconds, Volume: m.Volume, Start: m.Start, TrimIn: m.TrimIn, Length: m.Length, FadeIn: m.FadeIn, FadeOut: m.FadeOut}
		if f.storage != nil {
			u, t, e := signOptional(c, f.storage.SignedURL, m.Key, time.Hour)
			if e != nil {
				return out, e
			}
			out.Music.URL, out.Music.ExpiresAt = u, t
		}
	}
	if out.Sounds, e = f.soundsDTO(c, &d); e != nil {
		return out, e
	}
	if x := d.Export; x != nil {
		ex := &dto.FilmExport{Status: x.Status, Progress: x.Progress, ClipCount: x.ClipCount, Skipped: x.Skipped, Subtitles: x.Subtitles, FailureMessage: x.FailureMessage, Stale: x.Status == "succeeded" && x.Source != filmExportSourceOf(&d)}
		if e := f.signExport(c, ex, x.Key, x.Captions); e != nil {
			return out, e
		}
		out.Export = ex
	}
	byID := filmElementMap(elements)
	for i := range elements {
		el, e := f.presentElement(c, &elements[i], filmed)
		if e != nil {
			return out, e
		}
		out.Elements = append(out.Elements, el)
	}
	start := 0
	for i := range d.Shots {
		sh := &d.Shots[i]
		lines := make([]dto.FilmLine, 0, len(sh.Dialogue))
		for _, l := range sh.Dialogue {
			lines = append(lines, dto.FilmLine{SpeakerID: l.SpeakerID, Line: l.Line, Delivery: l.Delivery, Emotion: l.Emotion, At: l.At})
		}
		item := dto.FilmShot{ID: sh.ID, Index: i, Seconds: sh.Seconds, Start: start, Transition: sh.Transition, CharacterIDs: filmNonNil(sh.CharacterIDs), LocationID: sh.LocationID, PropIDs: filmNonNil(sh.PropIDs), Action: sh.Action, Camera: sh.Camera, Dialogue: lines, Audio: sh.Audio, Blocking: sh.Blocking, Cuts: filmCutsDTO(sh.Cuts), TrimIn: sh.TrimIn, TrimOut: sh.TrimOut, LineAt: sh.LineAt, Blend: sh.Blend, BlendSeconds: sh.BlendSeconds}
		start += sh.Seconds
		if v := sh.Video; v != nil {
			hash := filmShotHash(sh, byID, s.Style)
			fresh := filmVideoFresh(v, sh, byID, s.Style)
			// A clip whose dubbed lines play over the provider's own speech needs a new (silent) video.
			overlap := v.Status == "succeeded" && filmVoiceOverlap(v, sh, byID, s.Style)
			video := &dto.FilmShotVideo{Status: v.Status, Progress: v.Progress, ModelID: v.ModelID, Seconds: v.Seconds, Mode: v.Mode, PointsCharged: v.PointsCharged, PointsRefunded: v.PointsRefunded, Stale: v.Status == "succeeded" && (!fresh || overlap || filmSourceChanged(d.Shots, i)), Draft: v.Draft, Speech: filmSpeechLabel(v), Start: v.Start}
			video.Voice = filmVoiceStatus(v, sh, byID, s.Style)
			if video.Voice == "failed" && v.Redub != nil {
				video.VoiceMessage = v.Redub.FailureMessage
			}
			if fresh && (video.Voice == "outdated" || video.Voice == "failed") {
				out.RedubShots++
				out.RedubPoints += filmVoicePoints(filmVoiceLines(sh, byID))
			}
			draft, finalizable := filmFinalizable(&d, sh, hash)
			video.CanFinalize = finalizable && filmDraftDubbable(draft, sh, byID)
			video.CanFinalize = video.CanFinalize && f.options.DraftPoints > 0
			video.FailureCode, video.FailureMessage, video.CanRetry = v.FailureCode, v.FailureMessage, v.CanRetry
			f.presentEdit(video, v)
			clip := v.ClipKey
			if clip == "" && v.Prev != nil {
				// An edit in progress keeps showing the clip it replaces.
				clip = v.Prev.ClipKey
			}
			if clip != "" && f.storage != nil {
				u, t, e := signOptional(c, f.storage.SignedURL, clip, time.Hour)
				if e != nil {
					return out, e
				}
				video.URL, video.ExpiresAt = u, t
				if u == nil && video.Status == "succeeded" {
					// The clip was removed from storage: show it as failed so it can be made again.
					code, msg := "VIDEO_MISSING", "ไฟล์คลิปนี้ไม่อยู่ในที่เก็บไฟล์แล้ว กรุณาสร้างใหม่"
					video.Status, video.FailureCode, video.FailureMessage, video.CanRetry = "failed", &code, &msg, true
				}
			}
			video.Lines = []dto.FilmDubLine{}
			if len(v.Lines) > 0 && v.RawKey != "" && f.storage != nil {
				u, _, e := signOptional(c, f.storage.SignedURL, v.RawKey, time.Hour)
				if e != nil {
					return out, e
				}
				video.RawURL, video.Ambience = u, v.Ambience
				for _, l := range v.Lines {
					lu, _, e := signOptional(c, f.storage.SignedURL, l.Key, time.Hour)
					if e != nil {
						return out, e
					}
					if lu == nil {
						continue
					}
					video.Lines = append(video.Lines, dto.FilmDubLine{SpeakerID: l.SpeakerID, Text: l.Text, URL: *lu, Seconds: l.Seconds, At: l.At})
				}
			}
			item.Video = video
		}
		out.Shots = append(out.Shots, item)
	}
	out.TotalSeconds = start
	return out, nil
}

// filmShotInvalid names the shot and what is wrong, so the user can find it without guessing.
func filmShotInvalid(scene, shot int, field, msg string) error {
	return &StoryFlowValidationError{Field: field, Message: filmPosLabel(scene, shot) + ": " + msg}
}

func filmNonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// filmValidateShots turns a full shot list into the stored form, keeping the video state of
// shots that keep their id. Shots with a running video may not change or disappear.
// filmModelMaxReferences is how many reference images a video model takes in one request:
// Seedance 2.5 takes 30, 2.5 flash 10, the 2.0 series 9.
func filmModelMaxReferences(providerModel string) int {
	switch {
	case strings.Contains(providerModel, "seedance-2-5-flash"):
		return 10
	case strings.Contains(providerModel, "seedance-2-5"):
		return 30
	}
	return filmMaxReferences
}

func filmValidateShots(in []req.FilmShotRequest, current []filmShot, elements map[string]*models.FilmElement, style string) ([]filmShot, error) {
	if len(in) > filmMaxShots {
		return nil, &StoryFlowValidationError{Field: "shots", Message: fmt.Sprintf("หนึ่งตอนมีได้ไม่เกิน %d ช็อต", filmMaxShots)}
	}
	old := map[string]*filmShot{}
	for i := range current {
		old[current[i].ID] = &current[i]
	}
	kind := func(id, want string) bool { el, ok := elements[id]; return ok && el.Kind == want }
	seen, out, total := map[string]bool{}, make([]filmShot, 0, len(in)), 0
	scene, inScene := 0, 0
	for i, r := range in {
		if i == 0 || r.Transition == "" || r.Transition == "cut" {
			scene, inScene = scene+1, 0
		}
		inScene++
		bad := func(field, msg string) error { return filmShotInvalid(scene, inScene, field, msg) }
		sh := filmShot{ID: r.ID, Seconds: r.Seconds, Transition: r.Transition, CharacterIDs: filmNonNil(r.CharacterIDs), LocationID: strings.TrimSpace(r.LocationID), PropIDs: filmNonNil(r.PropIDs), Action: strings.TrimSpace(r.Action), Camera: strings.TrimSpace(r.Camera), Audio: strings.TrimSpace(r.Audio), Blocking: strings.TrimSpace(r.Blocking), Dialogue: []filmLine{}}
		if sh.ID == "" {
			sh.ID = uuid.NewString()
		} else if old[sh.ID] == nil || seen[sh.ID] {
			return nil, bad("shots.id", "ช็อตนี้ไม่ตรงกับข้อมูลล่าสุด กรุณาโหลดหน้าใหม่")
		}
		seen[sh.ID] = true
		// Names cut short by a model ("@ปั้" for @ปั้น) are written in full; text that did not
		// change keeps its hash, so a clip made from it never turns stale by this.
		prevShot := old[sh.ID]
		fix := func(now, before string) string {
			if prevShot != nil && now == before {
				return now
			}
			return filmFixMentions(now, elements)
		}
		if prevShot != nil {
			sh.Action, sh.Camera, sh.Audio, sh.Blocking = fix(sh.Action, prevShot.Action), fix(sh.Camera, prevShot.Camera), fix(sh.Audio, prevShot.Audio), fix(sh.Blocking, prevShot.Blocking)
		} else {
			sh.Action, sh.Camera, sh.Audio, sh.Blocking = fix(sh.Action, ""), fix(sh.Camera, ""), fix(sh.Audio, ""), fix(sh.Blocking, "")
		}
		if sh.Seconds < filmMinSeconds || sh.Seconds > filmMaxSeconds {
			return nil, bad("shots.seconds", fmt.Sprintf("ความยาวต้องอยู่ระหว่าง %d–%d วินาที", filmMinSeconds, filmMaxSeconds))
		}
		var ok bool
		if sh.TrimIn, sh.TrimOut, ok = filmTrim(r.TrimIn, r.TrimOut, sh.Seconds); !ok {
			return nil, bad("shots.trim", "ช่วงตัดหัว/ท้ายคลิปยาวเกินความยาวช็อต")
		}
		if sh.LineAt, ok = filmLineAt(r.LineAt, sh.Seconds); !ok {
			return nil, bad("shots.lineAt", "ตำแหน่งบทพูดบนไทม์ไลน์เกินความยาวช็อต")
		}
		if sh.Blend, sh.BlendSeconds, ok = filmCleanBlend(r.Blend, r.BlendSeconds, true); !ok {
			return nil, bad("shots.blend", fmt.Sprintf("เอฟเฟกต์รอยต่อไม่ถูกต้อง (ยาว %.1f–%.0f วินาที)", filmBlendMinSeconds, filmBlendMaxSeconds))
		}
		if i == 0 {
			// Nothing comes before the first shot.
			sh.Blend, sh.BlendSeconds = "", 0
		}
		total += sh.Seconds
		if sh.Transition == "" {
			sh.Transition = "cut"
		}
		// "angle" is a new camera angle inside the same scene: its own clip, built from the references.
		if i == 0 && sh.Transition == "angle" {
			sh.Transition = "cut"
		}
		if (sh.Transition != "cut" && sh.Transition != "angle" && sh.Transition != "continue") || (i == 0 && sh.Transition == "continue") {
			return nil, bad("shots.transition", "การต่อช็อตไม่ถูกต้อง (ช็อตแรกต่อเนื่องจากช็อตก่อนหน้าไม่ได้)")
		}
		if len(sh.CharacterIDs) > filmMaxCharacters || len(sh.PropIDs) > filmMaxProps {
			return nil, bad("shots.references", fmt.Sprintf("ใส่ตัวละครได้ไม่เกิน %d ตัว และพร็อพไม่เกิน %d ชิ้น", filmMaxCharacters, filmMaxProps))
		}
		// A deleted element leaves its id in the shots that used it, where the studio cannot show
		// or unselect it: such ids are dropped (a character the text still names as @name comes
		// back below once an element of that name exists again), and repeats are dropped too.
		gone := func(id string) bool { return elements[id] == nil }
		dup := map[string]bool{}
		chars := make([]string, 0, len(sh.CharacterIDs))
		for _, id := range sh.CharacterIDs {
			if gone(id) || dup[id] {
				continue
			}
			if !kind(id, "character") {
				return nil, bad("shots.characterIds", "มีตัวละครที่ถูกลบไปแล้วหรือเลือกซ้ำ")
			}
			dup[id] = true
			chars = append(chars, id)
		}
		sh.CharacterIDs = chars
		props := make([]string, 0, len(sh.PropIDs))
		for _, id := range sh.PropIDs {
			if !gone(id) {
				props = append(props, id)
			}
		}
		sh.PropIDs = props
		if sh.LocationID != "" && gone(sh.LocationID) {
			sh.LocationID = ""
		}
		// Characters the text names as @name get their reference too (a shot being made keeps its
		// list: changing it would stale the clip in progress).
		var mentioned []string
		if prev := old[sh.ID]; prev == nil || !filmActive(prev.Video) {
			mentioned = filmAttachMentioned(&sh, elements)
			for _, id := range mentioned {
				dup[id] = true
			}
		}
		for _, id := range sh.PropIDs {
			if !kind(id, "prop") || dup[id] {
				return nil, bad("shots.propIds", "มีพร็อพที่ถูกลบไปแล้วหรือเลือกซ้ำ")
			}
			dup[id] = true
		}
		if sh.LocationID != "" && !kind(sh.LocationID, "location") {
			return nil, bad("shots.locationId", "สถานที่ที่เลือกถูกลบไปแล้ว")
		}
		if sh.Action == "" {
			return nil, bad("shots.action", "ยังไม่ได้ใส่สิ่งที่เกิดขึ้นในช็อต")
		}
		if !filmBound(sh.Action, 1, filmActionMax) {
			return nil, bad("shots.action", fmt.Sprintf("สิ่งที่เกิดขึ้นยาวเกิน %d ตัวอักษร", filmActionMax))
		}
		if !filmBound(sh.Camera, 0, filmCameraMax) {
			return nil, bad("shots.camera", fmt.Sprintf("มุมกล้องยาวเกิน %d ตัวอักษร", filmCameraMax))
		}
		if !filmBound(sh.Audio, 0, filmAudioMax) {
			return nil, bad("shots.camera", fmt.Sprintf("เสียงประกอบยาวเกิน %d ตัวอักษร", filmAudioMax))
		}
		if !filmBound(sh.Blocking, 0, filmBlockingMax) {
			return nil, bad("shots.camera", fmt.Sprintf("ตำแหน่งตัวละครยาวเกิน %d ตัวอักษร", filmBlockingMax))
		}
		if sh.Cuts, ok = filmCutsFrom(r.Cuts, sh.Seconds); !ok {
			return nil, bad("shots.cuts", "ช็อตย่อยในคลิปไม่ถูกต้อง (2–8 ช็อตย่อย และทุกช็อตย่อยต้องมีสิ่งที่เกิดขึ้น)")
		}
		for k := range sh.Cuts {
			before := filmCut{}
			if prevShot != nil && k < len(prevShot.Cuts) {
				before = prevShot.Cuts[k]
			}
			sh.Cuts[k].Camera, sh.Cuts[k].Action = fix(sh.Cuts[k].Camera, before.Camera), fix(sh.Cuts[k].Action, before.Action)
		}
		if len(r.Dialogue) > filmMaxLines {
			return nil, bad("shots.dialogue", fmt.Sprintf("บทพูดได้ไม่เกิน %d บรรทัด", filmMaxLines))
		}
		for k, l := range r.Dialogue {
			lineNo := fmt.Sprintf("บทพูดบรรทัดที่ %d", k+1)
			line := filmLine{SpeakerID: l.SpeakerID, Line: strings.TrimSpace(l.Line), Delivery: strings.TrimSpace(l.Delivery), Emotion: strings.TrimSpace(l.Emotion), At: filmLineStart(l.At, sh.Seconds)}
			if _, ok := voiceEmotionPrompt(line.Emotion); line.Emotion != "" && !ok {
				return nil, bad("shots.dialogue.emotion", lineNo+": อารมณ์ที่เลือกไม่รองรับ")
			}
			switch {
			case gone(line.SpeakerID) && len(mentioned) == 1:
				// The speaker was deleted and the text's @name brought back one character (the one
				// made again under that name): the line is theirs.
				line.SpeakerID = mentioned[0]
			case gone(line.SpeakerID) && len(sh.CharacterIDs) == 1:
				// The speaker was deleted and one character is left: the line is theirs.
				line.SpeakerID = sh.CharacterIDs[0]
			case gone(line.SpeakerID):
				return nil, bad("shots.dialogue", lineNo+": ผู้พูดถูกลบไปแล้ว กรุณาเลือกผู้พูดใหม่ในแท็บตัวละครและบทพูด")
			case !dup[line.SpeakerID] || !kind(line.SpeakerID, "character"):
				return nil, bad("shots.dialogue", lineNo+": ผู้พูดไม่ได้อยู่ในตัวละครของช็อตนี้")
			case line.Line == "":
				return nil, bad("shots.dialogue", lineNo+": ยังไม่ได้ใส่ข้อความ")
			case !filmBound(line.Line, 1, filmLineMax):
				return nil, bad("shots.dialogue", fmt.Sprintf("%s: ข้อความยาวเกิน %d ตัวอักษร", lineNo, filmLineMax))
			case !filmBound(line.Delivery, 0, filmDeliveryMax):
				return nil, bad("shots.dialogue", fmt.Sprintf("%s: น้ำเสียงยาวเกิน %d ตัวอักษร", lineNo, filmDeliveryMax))
			}
			sh.Dialogue = append(sh.Dialogue, line)
		}
		if prev := old[sh.ID]; prev != nil {
			filmBackfillDubDialogue(prev, elements, style)
			sh.Video = prev.Video
			if filmActive(prev.Video) && filmShotHash(prev, elements, style) != filmShotHash(&sh, elements, style) {
				return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "ช็อตนี้กำลังสร้างวิดีโอ กรุณารอให้เสร็จก่อนแก้"}
			}
		}
		out = append(out, sh)
	}
	if total > filmTotalMax {
		return nil, &StoryFlowValidationError{Field: "shots.seconds", Message: fmt.Sprintf("ความยาวรวมทั้งตอนเกิน %d วินาที", filmTotalMax)}
	}
	for id, prev := range old {
		if !seen[id] && filmActive(prev.Video) {
			return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "ช็อตที่กำลังสร้างวิดีโอลบไม่ได้ กรุณารอให้เสร็จก่อน"}
		}
	}
	return out, nil
}

func (f *FilmFacade) SaveShots(c context.Context, projectID, user string, in req.FilmShotsRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if in.IdempotencyKey != "" && !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	hash := ""
	if in.IdempotencyKey != "" {
		hash = storyHash(struct {
			Action, Project string
			Input           req.FilmShotsRequest
		}{"film-shots", projectID, in})
	}
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, s *models.DirectorSeries, elements []models.FilmElement) ([]models.FilmJob, error) {
		if in.Revision != ep.Revision {
			return nil, &DirectorError{Status: 409, Code: "REVISION_CONFLICT", Message: "มีการแก้ไขจากอีกแท็บ กรุณาโหลดข้อมูลล่าสุด", CurrentRevision: directorPointer(ep.Revision)}
		}
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		shots, e := filmValidateShots(in.Shots, d.Shots, filmElementMap(elements), s.Style)
		if e != nil {
			return nil, e
		}
		d.Shots = shots
		// Hand edits move positions: an assistant edit waiting for confirmation no longer applies.
		d.Pending = nil
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

// filmRef is one reference image of a shot, in the order the prompt labels them (Image 1, 2, ...).
type filmRef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// filmVideoJob is the frozen input of a shot video job.
type filmVideoJob struct {
	ShotID          string    `json:"shotId"`
	Hash            string    `json:"hash"`
	ModelID         string    `json:"modelId"`
	ProviderModel   string    `json:"providerModel"`
	Ratio           string    `json:"ratio"`
	Resolution      string    `json:"resolution"`
	Seconds         int       `json:"seconds"`
	Filmed          bool      `json:"filmed"`
	Transition      string    `json:"transition"`
	PrevShotID      string    `json:"prevShotId,omitempty"`
	ReferencePrompt string    `json:"referencePrompt"`
	ContinuePrompt  string    `json:"continuePrompt,omitempty"`
	Refs            []filmRef `json:"refs"`
	Audio           bool      `json:"audio"`
	Draft           bool      `json:"draft,omitempty"`
	// DraftTaskID refines that draft into the full clip; the provider reuses its prompt and frames.
	DraftTaskID string    `json:"draftTaskId,omitempty"`
	QueuedAt    time.Time `json:"queuedAt"`
	// Voices are dialogue lines dubbed with the speakers' bound voices after the clip returns.
	Voices []filmVoiceLine `json:"voices,omitempty"`
	// VoiceFirst sends the generated lines as reference audio (audio 1) so the lips follow them;
	// Plain* are the prompts used when the provider rejects the audio reference.
	VoiceFirst           bool   `json:"voiceFirst,omitempty"`
	PlainReferencePrompt string `json:"plainReferencePrompt,omitempty"`
	PlainContinuePrompt  string `json:"plainContinuePrompt,omitempty"`
	// Ambience (set while a job runs, never queued): the clip's own audio is scene sound to keep.
	Ambience bool `json:"-"`
	// Lines are already generated lines to reuse (a finalize keeps its draft's lines and timing).
	Lines []filmDubLine `json:"lines,omitempty"`
	// Native (experimental): the provider speaks the lines itself, with each speaker's generated
	// line as a voice-timbre sample, and its own audio is kept (no dub over it).
	Native bool `json:"native,omitempty"`
	// DubOver: a continued shot with dialogue. The provider takes no audio next to a first frame,
	// so the clip starts on the previous frame without a voice reference and the lines (made first, their
	// times in the prompt) are mixed over it, whatever the episode's speech mode.
	DubOver bool `json:"dubOver,omitempty"`
	// Guide (with DubOver): the provider says the lines itself, so the lips form the real words; the
	// lines are then moved onto its speech, which is turned down under them. Jobs queued before it
	// were made silent.
	Guide bool `json:"guide,omitempty"`
	// Edit and EditKey (edit mode): the instruction and the clip edited (reference video 1).
	Edit    string `json:"edit,omitempty"`
	EditKey string `json:"editKey,omitempty"`
	// Undubbed is the clip as dubClip left it under the lines (its sound turned down for them).
	Undubbed []byte `json:"-"`
}

func filmVideoCost(points, seconds int) int {
	return (points*seconds + 4) / 5
}

func (f *FilmFacade) RequestVideo(c context.Context, projectID, shotID, user string, in req.FilmVideoRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	if !f.options.Enabled || !f.videoAvailable() {
		return dto.FilmEpisode{}, &DirectorError{Status: 503, Code: "VIDEO_UNAVAILABLE", Message: "ระบบสร้างวิดีโอยังไม่พร้อมใช้งาน"}
	}
	modelID := in.ModelID
	if modelID == "" {
		modelID = filmDefaultModel
	}
	model, ok := directorVideoModel(modelID)
	if !ok || !model.SupportsRefImage {
		return dto.FilmEpisode{}, directorInvalid("modelId")
	}
	if in.Speech != "" && in.Speech != "dub" && in.Speech != "native" {
		return dto.FilmEpisode{}, directorInvalid("speech")
	}
	// Every person in the shot gets a face lock before its prompt is written.
	if e := f.lockShotFaces(c, projectID, shotID, user); e != nil {
		return dto.FilmEpisode{}, e
	}
	if strings.TrimSpace(in.Edit) != "" {
		return f.requestEdit(c, projectID, shotID, user, in)
	}
	if in.Draft && in.Finalize {
		return dto.FilmEpisode{}, directorInvalid("draft")
	}
	if (in.Draft || in.Finalize) && (!model.SupportsDraft() || f.options.DraftPoints <= 0) {
		return dto.FilmEpisode{}, &DirectorError{Status: 422, Code: "DRAFT_NOT_SUPPORTED", Message: "โมเดลนี้ไม่รองรับโหมด draft"}
	}
	hash := storyHash(struct {
		Action, Project, Shot string
		Input                 req.FilmVideoRequest
	}{"film-video", projectID, shotID, in})
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, s *models.DirectorSeries, elements []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		i, sh := filmFindShot(&d, shotID)
		if sh == nil {
			return nil, ErrFilmNotFound
		}
		if filmActive(sh.Video) {
			return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "ช็อตนี้กำลังสร้างวิดีโออยู่"}
		}
		if sh.Seconds < model.MinDuration || sh.Seconds > model.MaxDuration {
			return nil, directorInvalid("seconds")
		}
		// A finalize keeps its draft's speech; a new clip must have dialogue that fits (film_dialogue.go).
		if !in.Finalize {
			if e := filmDialogueCheck(sh); e != nil {
				return nil, e
			}
		}
		filmed := filmFilmed(s.Style)
		byID := filmElementMap(elements)
		if in.Draft && !filmDraftAllowed(s.Resolution) {
			return nil, &DirectorError{Status: 422, Code: "DRAFT_NOT_SUPPORTED", Message: "draft ใช้ได้เฉพาะเรื่องที่ตั้งความละเอียด 1080p เพราะ draft ทำเป็นตัวเต็มได้แค่ 1080p"}
		}
		if in.Finalize {
			// The provider inherits prompt, frames, ratio and duration from the draft, so element and
			// dependency checks already passed when the draft was made.
			draft, ok := filmFinalizable(&d, sh, filmShotHash(sh, byID, s.Style))
			if !ok || draft.Provider != model.ProviderModelID || !filmDraftDubbable(draft, sh, byID) {
				return nil, &DirectorError{Status: 409, Code: "DRAFT_NOT_AVAILABLE", Message: "ไม่มี draft ล่าสุดของช็อตนี้ให้ทำเป็นตัวเต็ม กรุณาสร้าง draft ใหม่"}
			}
			// A draft is always finalized at 1080p (the provider's draft480p → final1080p refinement, as in
			// Director), whatever the series resolution; models that top out at 720p stay at 720p.
			snap := filmVideoJob{ShotID: sh.ID, Hash: draft.Hash, ModelID: draft.ModelID, ProviderModel: draft.Provider, Ratio: s.AspectRatio, Resolution: filmFinalResolution(model), Seconds: sh.Seconds, Filmed: filmed, Transition: sh.Transition, DraftTaskID: draft.TaskID, Audio: !draft.Silent, QueuedAt: time.Now().UTC(), Voices: f.filmDubLines(sh, byID), Lines: draft.Lines}
			if draft.Native {
				// The draft's own speech is the dialogue: nothing is dubbed or charged for voices.
				snap.Native, snap.Voices, snap.Lines, snap.Audio = true, nil, nil, true
			}
			raw, e := json.Marshal(snap)
			if e != nil {
				return nil, e
			}
			jobID := uuid.New()
			cost := filmVideoCost(f.options.VideoPoints, sh.Seconds) + filmVoicePoints(snap.Voices)
			sh.Video = &filmVideo{Status: "queued", JobID: jobID.String(), Hash: snap.Hash, ModelID: snap.ModelID, Seconds: sh.Seconds, Mode: "finalize", PointsCharged: cost, SourceFrameKey: draft.SourceFrameKey, Start: draft.Start}
			if len(draft.Lines) > 0 && !draft.Native {
				// The draft matched the shot as it is now (filmFinalizable), dialogue included.
				sh.Video.DubDialogue = filmCopyLines(sh.Dialogue)
			}
			if e = filmEncode(ep, &d); e != nil {
				return nil, e
			}
			project := ep.ProjectID
			return []models.FilmJob{{ID: jobID, SeriesID: s.ID, ProjectID: &project, Kind: "shot_video", TargetID: "shot:" + sh.ID, Snapshot: raw, Cost: cost}}, nil
		}
		// Shots saved before mentions were attached get their named characters now (stored too).
		filmAttachMentioned(sh, byID)
		cast, location, props := []*models.FilmElement{}, (*models.FilmElement)(nil), []*models.FilmElement{}
		for _, id := range sh.CharacterIDs {
			cast = append(cast, byID[id])
		}
		if sh.LocationID != "" {
			location = byID[sh.LocationID]
		}
		for _, id := range sh.PropIDs {
			props = append(props, byID[id])
		}
		all := append(append(append([]*models.FilmElement{}, cast...), location), props...)
		for _, el := range all {
			if el == nil {
				continue
			}
			if !f.prepared(el, filmed) {
				msg := "องค์ประกอบ “" + el.Name + "” ยังไม่มีภาพอ้างอิง กรุณาสร้างภาพก่อน"
				if filmed && filmHumanCharacter(el) && filmString(el.ImageKey) != "" {
					msg = "ตัวละคร “" + el.Name + "” ยังไม่ได้เตรียมภาพสำหรับโหมดสมจริง กรุณากดเตรียมภาพก่อน"
				}
				return nil, &DirectorError{Status: 409, Code: "ELEMENT_NOT_READY", Message: msg}
			}
		}
		for _, el := range cast {
			if el == nil {
				return nil, &DirectorError{Status: 409, Code: "ELEMENT_NOT_READY", Message: "มีตัวละครในช็อตนี้ที่ถูกลบไปแล้ว กรุณาแก้ช็อตก่อน"}
			}
		}
		for _, el := range props {
			if el == nil {
				return nil, &DirectorError{Status: 409, Code: "ELEMENT_NOT_READY", Message: "มีของในช็อตนี้ที่ถูกลบไปแล้ว กรุณาแก้ช็อตก่อน"}
			}
		}
		if sh.LocationID != "" && location == nil {
			return nil, &DirectorError{Status: 409, Code: "ELEMENT_NOT_READY", Message: "สถานที่ของช็อตนี้ถูกลบไปแล้ว กรุณาแก้ช็อตก่อน"}
		}
		brief := filmBrief{Shot: sh, Cast: cast, Location: location, Props: props, Style: s.Style, Filmed: filmed, Scene: filmSceneAt(&d, i), Provider: model.ProviderModelID, FaceRecipe: filmFaceRecipe(f.options.FaceRecipe)}
		if sh.Transition == "angle" && i > 0 {
			brief.After = filmShotTail(d.Shots[i-1].Action)
			brief.Positions = filmScenePositions(&d, i)
		}
		dub := f.filmDubLines(sh, byID)
		for _, l := range dub {
			if brief.Dubbed == nil {
				brief.Dubbed = map[string]bool{}
			}
			brief.Dubbed[l.SpeakerID] = true
		}
		brief.Guide = sh.Transition == "continue" && i > 0 && len(dub) > 0 && model.SupportsAudio
		if sh.Transition == "continue" && i > 0 {
			listed := map[string]bool{}
			for _, id := range sh.CharacterIDs {
				listed[id] = true
			}
			for _, id := range d.Shots[i-1].CharacterIDs {
				if el := byID[id]; el != nil && !listed[id] {
					brief.InFrame = append(brief.InFrame, el)
				}
			}
		}
		refs := filmReferences(&brief)
		limit := filmModelMaxReferences(model.ProviderModelID)
		if len(refs) > limit {
			return nil, &DirectorError{Status: 409, Code: "TOO_MANY_REFERENCES", Message: fmt.Sprintf("ช็อตนี้ใช้ภาพอ้างอิง %d ภาพ (ตัวละคร สถานที่และของ) แต่ %s รับได้ %d ภาพ กรุณาเลือก Seedance 2.5 หรือลดองค์ประกอบในช็อต", len(refs), filmModelLabel(modelID), limit)}
		}
		dubOver := sh.Transition == "continue" && i > 0 && len(dub) > 0
		// Shots with dubbed lines are made without provider audio: the provider voices dialogue even
		// when told not to, and its speech would play over the dubbed voices.
		snap := filmVideoJob{ShotID: sh.ID, Hash: filmShotHash(sh, byID, s.Style), ModelID: directorCanonicalVideoModel(modelID), ProviderModel: model.ProviderModelID, Ratio: s.AspectRatio, Resolution: directorVideoResolution(s.Resolution, model), Seconds: sh.Seconds, Filmed: filmed, Transition: sh.Transition, ReferencePrompt: filmReferencePrompt(&brief), Refs: refs, Audio: model.SupportsAudio && (len(sh.Dialogue) > 0 || sh.Audio != "") && len(dub) == 0, Draft: in.Draft, QueuedAt: time.Now().UTC(), Voices: dub}
		if sh.Transition == "continue" && i > 0 {
			snap.PrevShotID = d.Shots[i-1].ID
			snap.ContinuePrompt = filmContinuePrompt(&brief)
		}
		snap.DubOver, snap.Guide = dubOver, brief.Guide
		if f.options.VoiceFirst && len(dub) > 0 && !dubOver {
			// Voice first: the lines are generated before the video and sent as audio 1.
			snap.PlainReferencePrompt, snap.PlainContinuePrompt = snap.ReferencePrompt, snap.ContinuePrompt
			brief.AudioRef, brief.Native = true, in.Speech == "native"
			snap.VoiceFirst, snap.Native, snap.ReferencePrompt = true, brief.Native, filmReferencePrompt(&brief)
			if snap.ContinuePrompt != "" {
				snap.ContinuePrompt = filmContinuePrompt(&brief)
			}
		}
		if in.Speech == "native" && len(dub) > 0 && !snap.Native && !dubOver {
			// Never fall back to another speech method silently.
			return nil, &DirectorError{Status: 409, Code: "NATIVE_SPEECH_UNAVAILABLE", Message: "ระบบยังไม่เปิดโหมดเสียงในตัว ยังสร้างช็อตที่มีบทพูดไม่ได้"}
		}
		// Long directions (action, camera, cuts, blocking, scene notes, element specs) used to refuse
		// the shot; they are shortened step by step instead until the prompt fits.
		if !filmPromptsFit(&snap, 0) {
			full := filmPromptRunes(&snap)
			for brief.Squeeze = 1; brief.Squeeze <= filmSqueezeMax; brief.Squeeze++ {
				filmBuildPrompts(&snap, brief, sh.Transition == "continue" && i > 0)
				if filmPromptsFit(&snap, filmPromptRoom) {
					break
				}
			}
			if !filmPromptsFit(&snap, 0) {
				log.Printf("film: shot %s prompt too long even shortened: %d runes (%d as written); %s", sh.ID, filmPromptRunes(&snap), full, filmPromptParts(sh, &brief))
				return nil, &DirectorError{Status: 400, Code: "VIDEO_PROMPT_TOO_LONG", Message: fmt.Sprintf("รายละเอียด%sยาวเกินขีดจำกัดแม้ย่อแล้ว กรุณาย่อ%s", filmPositionLabel(&d, i), filmPromptLongest(sh))}
			}
			log.Printf("film: shot %s prompt shortened (level %d): %d → %d runes", sh.ID, brief.Squeeze, full, filmPromptRunes(&snap))
		}
		raw, e := json.Marshal(snap)
		if e != nil {
			return nil, e
		}
		jobID := uuid.New()
		cost := filmVideoCost(f.options.VideoPoints, sh.Seconds)
		if in.Draft {
			cost = filmVideoCost(f.options.DraftPoints, sh.Seconds)
		}
		cost += filmVoicePoints(snap.Voices)
		mode := "reference"
		if sh.Transition == "continue" {
			mode = "continue"
		}
		sh.Video = &filmVideo{Status: "queued", JobID: jobID.String(), Hash: snap.Hash, ModelID: snap.ModelID, Seconds: sh.Seconds, Mode: mode, PointsCharged: cost, Draft: in.Draft}
		if (snap.VoiceFirst || snap.DubOver) && !snap.Native && len(snap.Voices) > 0 {
			sh.Video.DubDialogue = filmCopyLines(sh.Dialogue)
		}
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

// filmSpeechLabel says how a finished clip's dialogue was made: "native" (spoken by the video
// model), "dub" (generated lines mixed over the clip) or "" (no dubbed dialogue).
func filmSpeechLabel(v *filmVideo) string {
	switch {
	case v.Native:
		return "native"
	case len(v.Lines) > 0:
		return "dub"
	}
	return ""
}
