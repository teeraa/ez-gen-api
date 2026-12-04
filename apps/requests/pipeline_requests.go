package requests

type CreatePipelineRequest struct {
	Draft            bool   `json:"draft,omitempty"`
	ReferenceImageID string `json:"referenceImageId" validate:"omitempty,uuid4"`
	CharacterAssetID string `json:"characterAssetId,omitempty" validate:"omitempty,uuid"`
	CharacterPrompt  string `json:"characterPrompt" validate:"max=2000"`
	// Subject is what the character is: "human", "animal" or "creature". Empty detects it from the
	// character prompt (or, for a library character, its stored prompt, description and name).
	Subject         string `json:"subject,omitempty" validate:"omitempty,oneof=human animal creature"`
	ScenePrompt     string `json:"scenePrompt" validate:"required,min=1,max=2000"`
	Dialogue        string `json:"dialogue" validate:"max=1000"`
	VisualStyle     string `json:"visualStyle" validate:"omitempty,oneof=cinematic_realistic 3d_animation anime illustration clay"`
	AspectRatio     string `json:"aspectRatio" validate:"omitempty,oneof=16:9 9:16 1:1 4:3 3:4"`
	DurationSeconds int    `json:"durationSeconds" validate:"omitempty,min=4,max=15"`
	ModelID         string `json:"modelId" validate:"omitempty,oneof=violet-motion-2 violet-cinema violet-fast violet-realism violet-classic"`
	Quality         string `json:"quality" validate:"omitempty,oneof=standard high"`
	IdempotencyKey  string `json:"idempotencyKey" validate:"required,uuid4"`
	// Voice speaks the dialogue in a Voice-menu voice (seed-audio), as films do: the line is spoken
	// first and sent to the video model only as a voice sample; the model speaks the line itself in
	// that timbre, so lips and words come from one model. Requires dialogue.
	Voice *CharacterVoiceRequest `json:"voice,omitempty"`
}

type FinalizePipelineRequest struct {
	IdempotencyKey string `json:"idempotencyKey" validate:"required,uuid4"`
}

// EditPipelineRequest edits a finished pipeline video (edit mode); the result replaces the video.
type EditPipelineRequest struct {
	Instruction    string `json:"instruction" validate:"required,min=1,max=1000"`
	IdempotencyKey string `json:"idempotencyKey" validate:"required,uuid4"`
}
