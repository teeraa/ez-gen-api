package modelark

// Application-domain types used by the ModelArk service adapter.
// These types are intentionally decoupled from the SDK's generated structs
// so the rest of the application doesn't import provider-specific packages.

type ContentRole string

const (
	RoleFirstFrame     ContentRole = "first_frame"
	RoleLastFrame      ContentRole = "last_frame"
	RoleReferenceImage ContentRole = "reference_image"
	RoleReferenceVideo ContentRole = "reference_video"
	// RoleReferenceAudio drives timing and lip-sync (Seedance 2.x; needs a reference image or video).
	RoleReferenceAudio ContentRole = "reference_audio"
)

type ContentItemType string

const (
	ContentTypeText      ContentItemType = "text"
	ContentTypeImageURL  ContentItemType = "image_url"
	ContentTypeVideoURL  ContentItemType = "video_url"
	ContentTypeAudioURL  ContentItemType = "audio_url"
	ContentTypeDraftTask ContentItemType = "draft_task"
)

type ContentItem struct {
	Type        ContentItemType
	DraftTaskID string
	Text        string // set when Type == "text"
	URL         string // set when Type == "image_url" or "video_url"
	Role        ContentRole
}

// CreateTaskRequest is the application-domain representation of a generation request.
// All fields are validated before reaching this point.
type CreateTaskRequest struct {
	Model   string
	Content []ContentItem
	Ratio   string
	// DurationSeconds is sent when positive; -1 is sent as is (Seedance 2.5 edits keep the
	// edited video's own length).
	DurationSeconds int64
	Resolution      string
	OptimizePrompt  bool
	GenerateAudio   bool
	// NoAudio sends generate_audio=false explicitly: models such as Seedance 2.5 make audio by
	// default, so leaving the field out is not enough to get a silent clip.
	NoAudio             bool
	Watermark           bool
	ReturnLastFrame     bool
	ExpiresAfterSeconds int64
	// HumanFaceMode is passed through as human_face_mode ("strict" | "relaxed") when set.
	HumanFaceMode string
	// OmniReferenceTaskType is sent as omni_reference_task_type ("auto" | "edit" | "extend") when
	// set. Seedance 2.5 needs "edit" with ratio "adaptive" and duration -1 for a video edit; a task
	// that only reads as an edit from its prompt fails after submission instead.
	OmniReferenceTaskType string
	// Draft requests a faster, lower-quality preview render.
	// Only supported by dreamina-seedance-2-5-260628 (violet-realism).
	Draft bool
	// CallbackURL is told about the task's status changes when set (see WithCallback). It contains
	// a secret: never log it.
	CallbackURL string
}

// TaskResult is the application-domain result of a completed task poll.
type TaskResult struct {
	ProviderTaskID string
	Status         ProviderStatus

	VideoURL     string // ephemeral — must be downloaded immediately
	LastFrameURL string // ephemeral — thumbnail

	RevisedPrompt     string
	ErrorCode         string
	ErrorMessage      string
	FailureDiagnostic GenerationFailureDiagnostic

	DurationSeconds int64
	Resolution      string
}

// ProviderStatus mirrors the SDK's TaskStatus constants
// without exposing the SDK type to the rest of the application.
type ProviderStatus string

const (
	ProviderStatusQueued    ProviderStatus = "queued"
	ProviderStatusRunning   ProviderStatus = "running"
	ProviderStatusSucceeded ProviderStatus = "succeeded"
	ProviderStatusFailed    ProviderStatus = "failed"
	ProviderStatusCancelled ProviderStatus = "cancelled"
	// ProviderStatusExpired: the task did not finish within execution_expires_after.
	ProviderStatusExpired ProviderStatus = "expired"
)

// GenerationFailureDiagnostic is the bounded detail retained after a terminal task failure.
type GenerationFailureDiagnostic struct {
	Phase        string `json:"phase"`
	ProviderCode string `json:"providerCode,omitempty"`
}
