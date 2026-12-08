package requests

// TikTokCallbackRequest carries what TikTok put on the redirect URL.
type TikTokCallbackRequest struct {
	Code  string `json:"code"  validate:"required,max=2048"`
	State string `json:"state" validate:"required,max=512"`
}

// TikTokSendRequest picks how a clip goes to TikTok. Mode 'inbox' (default) sends a draft; 'direct'
// posts it with the metadata the creator set on the Post to TikTok screen.
type TikTokSendRequest struct {
	Mode         string `json:"mode"         validate:"omitempty,oneof=inbox direct"`
	Title        string `json:"title"        validate:"max=4000"`
	PrivacyLevel string `json:"privacyLevel" validate:"omitempty,oneof=PUBLIC_TO_EVERYONE MUTUAL_FOLLOW_FRIENDS FOLLOWER_OF_CREATOR SELF_ONLY"`
	AllowComment bool   `json:"allowComment"`
	AllowDuet    bool   `json:"allowDuet"`
	AllowStitch  bool   `json:"allowStitch"`
	BrandOrganic bool   `json:"brandOrganic"`
	BrandContent bool   `json:"brandContent"`
}
