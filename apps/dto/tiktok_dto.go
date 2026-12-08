package dto

// TikTokAccountDTO is the user's TikTok connection as the studio shows it.
type TikTokAccountDTO struct {
	// Configured is false when the server has no TikTok app credentials.
	Configured  bool     `json:"configured"`
	Connected   bool     `json:"connected"`
	DisplayName string   `json:"displayName,omitempty"`
	AvatarURL   string   `json:"avatarUrl,omitempty"`
	Scopes      []string `json:"scopes"`
	// CanDraft: the account granted video.upload, so clips can go to its inbox.
	CanDraft bool `json:"canDraft"`
	// CanDirect: the account granted video.publish, so clips can be posted straight to the profile.
	CanDirect bool `json:"canDirect"`
	// NeedsReconnect: the refresh token has expired; the user must connect again.
	NeedsReconnect bool `json:"needsReconnect"`
}

type TikTokConnectDTO struct {
	URL string `json:"url"`
}

// TikTokPostDTO is one clip sent to TikTok. State is the simplified view:
// sending (still on its way), inbox (waiting in the creator's TikTok inbox), posted, failed.
type TikTokPostDTO struct {
	ID         string `json:"id"`
	ContentID  string `json:"contentId"`
	Mode       string `json:"mode"`
	Status     string `json:"status"`
	State      string `json:"state"`
	FailReason string `json:"failReason,omitempty"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// TikTokCreatorDTO is creator_info for the Post to TikTok screen: who it posts as, the privacy
// options to offer (no default), which interactions are switched off and the longest video.
type TikTokCreatorDTO struct {
	Nickname            string   `json:"nickname"`
	Username            string   `json:"username"`
	AvatarURL           string   `json:"avatarUrl"`
	PrivacyLevelOptions []string `json:"privacyLevelOptions"`
	CommentDisabled     bool     `json:"commentDisabled"`
	DuetDisabled        bool     `json:"duetDisabled"`
	StitchDisabled      bool     `json:"stitchDisabled"`
	MaxVideoSeconds     int      `json:"maxVideoSeconds"`
}
