package dto

type PipelineDTO struct {
	DraftExpiresAt         *string `json:"draftExpiresAt"`
	FinalUnavailableReason *string `json:"finalUnavailableReason"`
	IsDraft                bool    `json:"isDraft"`
	ModelID                string  `json:"modelId"`
	ModelLabel             string  `json:"modelLabel"`
	AspectRatio            string  `json:"aspectRatio"`
	DurationSeconds        int     `json:"durationSeconds"`
	Quality                string  `json:"quality"`
	CanCreateFinal         bool    `json:"canCreateFinal"`
	SourceDraftID          *string `json:"sourceDraftId"`
	SourceMode             string  `json:"sourceMode"`
	CharacterPrompt        string  `json:"characterPrompt"`
	// Subject is the character's kind used for the video (human/animal/creature); SubjectChosen
	// is true when the user picked it rather than it being detected.
	Subject       string `json:"subject"`
	SubjectChosen bool   `json:"subjectChosen"`
	ScenePrompt   string `json:"scenePrompt"`
	Dialogue      string `json:"dialogue"`
	// Voice is the Voice-menu voice that dubs the dialogue; null when the video model speaks it.
	Voice                      *CharacterVoiceDTO `json:"voice"`
	ID                         string             `json:"id"`
	Status                     string             `json:"status"`
	Stage                      string             `json:"stage"`
	CanRetry                   bool               `json:"canRetry"`
	FailureCode                *string            `json:"failureCode"`
	FailureMessage             *string            `json:"failureMessage"`
	CharacterJobID             *string            `json:"characterJobId"`
	CharacterAssetID           *string            `json:"characterAssetId"`
	VideoJobID                 *string            `json:"videoJobId"`
	VideoAssetID               *string            `json:"videoAssetId"`
	CharacterMediaURL          *string            `json:"characterMediaUrl"`
	CharacterMediaURLExpiresAt *string            `json:"characterMediaUrlExpiresAt"`
	VideoMediaURL              *string            `json:"videoMediaUrl"`
	VideoMediaURLExpiresAt     *string            `json:"videoMediaUrlExpiresAt"`
	CreatedAt                  string             `json:"createdAt"`
	UpdatedAt                  string             `json:"updatedAt"`
	// Edit mode: the latest edit (null before the first), whether the video can be edited now
	// (or why not, for a finished video) and the points one edit costs.
	Edit                  *PipelineEditDTO `json:"edit"`
	CanEdit               bool             `json:"canEdit"`
	EditUnavailableReason *string          `json:"editUnavailableReason"`
	EditPoints            int              `json:"editPoints"`
}

// PipelineEditDTO is the latest edit of a pipeline video; count is how many edits were applied.
type PipelineEditDTO struct {
	Status      string `json:"status"`
	Instruction string `json:"instruction"`
	Message     string `json:"message,omitempty"`
	Count       int    `json:"count"`
}
type PipelineListDTO struct {
	Items []PipelineDTO `json:"items"`
	Total int           `json:"total"`
	Page  int           `json:"page"`
	Limit int           `json:"limit"`
}
type PipelineModelCapabilitiesDTO struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	SupportsDraft bool   `json:"supportsDraft"`
	PipelineCapabilitiesDTO
}

type PipelineCapabilitiesDTO struct {
	Models              []PipelineModelCapabilitiesDTO `json:"models,omitempty"`
	LibraryAspectRatios []string                       `json:"libraryAspectRatios"`
	LibraryDurations    []int                          `json:"libraryDurations"`
	TextEnabled         bool                           `json:"textEnabled"`
	LibraryEnabled      bool                           `json:"libraryEnabled"`
	Enabled             bool                           `json:"enabled"`
	SupportsDialogue    bool                           `json:"supportsDialogue"`
	// SupportsVoice: dialogue can be dubbed with a Voice-menu voice (seed-audio + lip-sync).
	SupportsVoice     bool     `json:"supportsVoice"`
	UnavailableReason *string  `json:"unavailableReason"`
	AspectRatios      []string `json:"aspectRatios"`
	Durations         []int    `json:"durations"`
}

// PipelinePreflightDTO checks a pipeline request without creating anything, so the studio can
// block inputs the create endpoint would reject (lengths, model support, prompt budget).
type PipelinePreflightDTO struct {
	OK bool `json:"ok"`
	// PromptRunes counts the compiled prompt: hidden controls, scene and the spoken-dialogue
	// instruction. With dialogue it must not exceed PromptLimit.
	PromptRunes int `json:"promptRunes"`
	PromptLimit int `json:"promptLimit"`
	// SceneTruncated: without dialogue an overlong prompt is cut, not rejected.
	SceneTruncated bool                     `json:"sceneTruncated"`
	Issues         []PipelinePreflightIssue `json:"issues"`
}

type PipelinePreflightIssue struct {
	Field   string `json:"field"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}
