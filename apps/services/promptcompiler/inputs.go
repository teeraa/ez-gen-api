package promptcompiler

import "github.com/ez-gen/ez-gen-api/apps/models"

const PipelineCinematicVideoVersion = "pipeline-cinematic-live-action-v7"
const PipelineFilmedHumanVideoVersion = "pipeline-filmed-human-v8"

// FilmedLook selects video-only material and photographic direction for a synthetic scene reference.
type FilmedLook string

const (
	FilmedLookNatural   FilmedLook = "natural"
	FilmedLookCinematic FilmedLook = "cinematic"
)

// Inputs holds all creative sources passed into the compiler.
// Every field is optional; the compiler degrades gracefully when absent.
type Inputs struct {
	FilmedLook               FilmedLook
	PipelineRenderingVersion string
	// Subject is the pipeline character's kind ("animal"/"creature"/"human"/""). An animal or
	// creature gets a non-human reference treatment so the video keeps it as the real subject
	// instead of casting it as a person.
	Subject  string
	Dialogue string
	// DialogueAudio: the dialogue is already spoken in reference audio 1 (a dubbed voice track),
	// so the video lip-syncs to it instead of voicing the line itself.
	DialogueAudio bool
	// VoiceSample: reference audio 1 is only a sample of the character's voice (native speech, as
	// films do): the video model speaks the line itself in that timbre, so lips and words come
	// from one model. Takes precedence over DialogueAudio.
	VoiceSample bool
	// SpeechSeconds is the measured length of the voice sample (0 = unknown) and ClipSeconds the
	// clip length: together they say when the speech must be over, so the model does not fill the
	// rest of the clip with words of its own.
	SpeechSeconds float64
	ClipSeconds   int
	// VoiceGender is the gender heard in the voice sample ("male"/"female"/"" unknown).
	VoiceGender string
	// Characters featured in the scene, in billing order (at most 3).
	Characters []CharacterInputs
	// Style profile to draw visual/tone tokens from.
	Style *StyleInputs
	// Scene-specific instructions that override profile defaults.
	Scene *SceneInputs
	// Tags from ALL sources already resolved to their full structs.
	Tags []models.DNATag
	// Reference assets ordered by role priority (first_frame takes precedence).
	Assets []AssetRef
	// The model selected for generation — used to validate parameter support.
	ModelID string
	// Quality string ("standard" | "high") passed through to resolution mapping.
	Quality string
}

// CharacterInputs is a flattened view of a CharacterProfile at the moment of compilation.
// Populated from the live profile; stored in the effective-inputs snapshot.
type CharacterInputs struct {
	ProfileID        string
	ProfileVersion   int
	Name             string
	Appearance       string
	Hairstyle        string
	Clothing         string
	Accessories      string
	DefiningFeatures string
	ConsistencyNotes string
}

// StyleInputs is a flattened view of a StyleProfile.
type StyleInputs struct {
	ProfileID      string
	Name           string
	VisualStyle    string
	ColorPalette   string
	Lighting       string
	Mood           string
	CameraLanguage string
	QualityNotes   string
}

// SceneInputs holds scene-level instructions and per-scene overrides.
type SceneInputs struct {
	SceneID         string
	Description     string
	ActionOverride  string // replaces inherited action
	CameraOverride  string // overrides camera from style profile
	SettingOverride string // overrides environment from style profile
}

// AssetRef is a lightweight pointer to a reference asset.
type AssetRef struct {
	UploadID   string
	StorageKey string
	Role       string // 'reference' | 'first_frame' | 'last_frame' | 'keyframe'
	MimeType   string
	// PreserveScene retains composition and environment for a complete scene reference.
	PreserveScene bool
	// PoseCasting marks a characters-only reference on a neutral background: identity and pose
	// come from the image, environment from the text.
	PoseCasting bool
}
