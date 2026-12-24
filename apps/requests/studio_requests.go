package requests

type AuthRequest struct {
	Email       string `json:"email" validate:"required,email,max=254"`
	Password    string `json:"password" validate:"required,min=10,max=72"`
	DisplayName string `json:"displayName" validate:"max=100"`
}

// GoogleSignInRequest finishes a Google sign-in: the code Google returned, and the PKCE verifier and
// nonce the web server made for this attempt.
type GoogleSignInRequest struct {
	Code         string `json:"code" validate:"required,max=2048"`
	CodeVerifier string `json:"codeVerifier" validate:"required,min=43,max=128"`
	Nonce        string `json:"nonce" validate:"required,min=16,max=128"`
}

// FacebookSignInRequest finishes a Facebook sign-in with the code Facebook returned.
type FacebookSignInRequest struct {
	Code string `json:"code" validate:"required,max=2048"`
}
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword" validate:"required,min=10,max=72"`
	NewPassword     string `json:"newPassword" validate:"required,min=10,max=72"`
}
type CreateAssetRequest struct {
	Name        string  `json:"name" validate:"required,min=1,max=100"`
	AssetType   string  `json:"assetType" validate:"required,oneof=character location prop costume style"`
	Description string  `json:"description" validate:"max=2000"`
	Prompt      string  `json:"prompt" validate:"max=2000"`
	Scope       string  `json:"scope" validate:"required,oneof=personal"`
	JobID       *string `json:"jobId" validate:"omitempty,uuid4"`
	UploadID    *string `json:"uploadId" validate:"omitempty,uuid4"`
}
type UpdateAssetRequest struct {
	Name        *string `json:"name" validate:"omitempty,min=1,max=100"`
	Description *string `json:"description" validate:"omitempty,max=2000"`
	// Voice binds a voice to a character asset; {"voiceId":""} with no templateId removes it.
	Voice *CharacterVoiceRequest `json:"voice"`
}

// CharacterVoiceRequest picks a Voice-menu voice (preset id or own profile id) with its settings,
// or copies all of them from one of the caller's voice generations (templateId wins).
type CharacterVoiceRequest struct {
	VoiceID    string  `json:"voiceId"`
	Emotion    string  `json:"emotion"`
	Speed      float64 `json:"speed"`
	Pitch      int     `json:"pitch"`
	TemplateID string  `json:"templateId"`
}
type CreateImageRequest struct {
	Category         string  `json:"category" validate:"omitempty,oneof=character product"`
	VisualStyle      string  `json:"visualStyle" validate:"omitempty,oneof=auto cinematic_realistic 3d_animation anime illustration clay"`
	Mood             string  `json:"mood" validate:"omitempty,oneof=neutral warm confident mysterious serious energetic"`
	DesignFormat     string  `json:"designFormat" validate:"omitempty,oneof=full_body turnaround portrait"`
	Prompt           string  `json:"prompt" validate:"required,min=1,max=2000"`
	AspectRatio      string  `json:"aspectRatio" validate:"required,oneof=1:1 3:4 4:3 16:9 9:16"`
	ReferenceImageID *string `json:"referenceImageId" validate:"omitempty,uuid4"`
	IdempotencyKey   string  `json:"idempotencyKey" validate:"required,uuid4"`
	// Subject is what a character is: "human", "animal" or "creature"; "auto" or empty detects it
	// from the prompt. The video pipeline sets its frozen subject here as well.
	Subject string `json:"subject,omitempty" validate:"omitempty,oneof=auto human animal creature"`
}
