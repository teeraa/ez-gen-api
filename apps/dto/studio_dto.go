package dto

type UserDTO struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Plan        string `json:"plan"`
	Role        string `json:"role"`
	// HasPassword is false for accounts that only sign in with Google or Facebook.
	HasPassword bool `json:"hasPassword"`
}

// AuthOptionsDTO is what the sign-in pages offer; Google and Facebook are nil and TurnstileSiteKey
// empty when they are not set up.
type AuthOptionsDTO struct {
	PasswordSignup   bool                `json:"passwordSignup"`
	Google           *GoogleOptionsDTO   `json:"google"`
	Facebook         *FacebookOptionsDTO `json:"facebook"`
	TurnstileSiteKey string              `json:"turnstileSiteKey"`
}
type GoogleOptionsDTO struct {
	ClientID    string `json:"clientId"`
	RedirectURL string `json:"redirectUrl"`
}
type FacebookOptionsDTO struct {
	AppID       string `json:"appId"`
	RedirectURL string `json:"redirectUrl"`
}
type AuthDTO struct {
	AccessToken string  `json:"accessToken"`
	ExpiresAt   string  `json:"expiresAt"`
	User        UserDTO `json:"user"`
}
type AssetDTO struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	AssetType      string  `json:"assetType"`
	Description    string  `json:"description"`
	Prompt         string  `json:"prompt"`
	Scope          string  `json:"scope"`
	ProjectID      *string `json:"projectId"`
	UploadID       *string `json:"uploadId"`
	JobID          *string `json:"jobId"`
	MediaURL       *string `json:"mediaUrl"`
	MediaExpiresAt *string `json:"mediaExpiresAt"`
	Status         string  `json:"status"`
	Version        int     `json:"version"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
	// Voice is set only on characters that have one.
	Voice *CharacterVoiceDTO `json:"voice"`
}
type AssetListDTO struct {
	Items []AssetDTO `json:"items"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
	Limit int        `json:"limit"`
}
type ImageCapabilitiesDTO struct {
	SupportsCharacterReferenceImage     bool     `json:"supportsCharacterReferenceImage"`
	CharacterReferenceMode              string   `json:"characterReferenceMode"`
	CharacterReferenceUnavailableReason *string  `json:"characterReferenceUnavailableReason"`
	Categories                          []string `json:"categories"`
	Enabled                             bool     `json:"enabled"`
	Model                               string   `json:"model"`
	AspectRatios                        []string `json:"aspectRatios"`
	SupportsReferenceImage              bool     `json:"supportsReferenceImage"`
	UnavailableReason                   *string  `json:"unavailableReason"`
	// PointsPerImage is what one image costs; 0 = free.
	PointsPerImage int `json:"pointsPerImage"`
}
