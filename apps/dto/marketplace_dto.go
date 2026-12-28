package dto

type MarketplaceShopDTO struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Category       string  `json:"category"`
	LogoUploadID   *string `json:"logoUploadId"`
	LogoURL        *string `json:"logoUrl"`
	Phone          string  `json:"phone"`
	Email          string  `json:"email"`
	LineID         string  `json:"lineId"`
	Website        string  `json:"website"`
	Address        string  `json:"address"`
	BrandTone      string  `json:"brandTone"`
	TargetAudience string  `json:"targetAudience"`
	TiktokShopURL  string  `json:"tiktokShopUrl"`
	ShopeeURL      string  `json:"shopeeUrl"`
	LazadaURL      string  `json:"lazadaUrl"`
	Status         string  `json:"status"`
	Kind           string  `json:"kind"`
	ProductCount   int64   `json:"productCount"`
	// Trends is filled on the single-shop read only.
	Trends    *MarketplaceTrendsDTO `json:"trends"`
	CreatedAt string                `json:"createdAt"`
	UpdatedAt string                `json:"updatedAt"`
}

type MarketplaceShopListDTO struct {
	Items []MarketplaceShopDTO `json:"items"`
	Total int64                `json:"total"`
	Page  int                  `json:"page"`
	Limit int                  `json:"limit"`
}

type MarketplaceImageDTO struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type MarketplaceProductDTO struct {
	ID            string                `json:"id"`
	ShopID        string                `json:"shopId"`
	ShopName      string                `json:"shopName,omitempty"`
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	SellingPoints string                `json:"sellingPoints"`
	Category      string                `json:"category"`
	SKU           string                `json:"sku"`
	Price         float64               `json:"price"`
	Stock         int                   `json:"stock"`
	Status        string                `json:"status"`
	Images        []MarketplaceImageDTO `json:"images"`
	TiktokShopURL string                `json:"tiktokShopUrl"`
	ShopeeURL     string                `json:"shopeeUrl"`
	LazadaURL     string                `json:"lazadaUrl"`
	// SourceType is where the data comes from ("manual_import": typed in by the user, unverified).
	SourceType string `json:"sourceType"`
	// Affiliate products only: the platform the merchant sells on, its page, the merchant, the
	// commission the user was told (%, null = unknown), when the price was last checked and the
	// program's promotion terms. Links are filled on the single-product read.
	AffiliatePlatform string                        `json:"affiliatePlatform"`
	ProductURL        string                        `json:"productUrl"`
	SourceShop        string                        `json:"sourceShop"`
	CommissionRate    *float64                      `json:"commissionRate"`
	PriceCheckedAt    *string                       `json:"priceCheckedAt"`
	TermsNote         string                        `json:"termsNote"`
	Links             []MarketplaceAffiliateLinkDTO `json:"links,omitempty"`
	// ShopKind is the kind of the product's shop ('seller' or 'affiliate'); single-product read.
	ShopKind string `json:"shopKind,omitempty"`
	// Sales over the last 30 days and the number of linked contents; list reads only.
	RecentUnits   int64   `json:"recentUnits"`
	RecentRevenue float64 `json:"recentRevenue"`
	ContentCount  int64   `json:"contentCount"`
	// Suggestion is filled on the single-product read only.
	Suggestion *MarketplaceSuggestionDTO `json:"suggestion"`
	CreatedAt  string                    `json:"createdAt"`
	UpdatedAt  string                    `json:"updatedAt"`
}

type MarketplaceProductListDTO struct {
	Items []MarketplaceProductDTO `json:"items"`
	Total int64                   `json:"total"`
	Page  int                     `json:"page"`
	Limit int                     `json:"limit"`
}

type MarketplaceContentDTO struct {
	ID        string  `json:"id"`
	ProductID string  `json:"productId"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	Brief     string  `json:"brief"`
	RefType   string  `json:"refType"`
	RefID     *string `json:"refId"`
	CreatedAt string  `json:"createdAt"`
	// Clip is set for a promo clip made from product photos (refType "video_job").
	Clip *MarketplaceClipDTO `json:"clip,omitempty"`
}

// MarketplaceClipDTO is the live state of a promo clip's video job.
type MarketplaceClipDTO struct {
	JobID                     string             `json:"jobId"`
	Status                    string             `json:"status"`
	Progress                  int                `json:"progress"`
	EstimatedSecondsRemaining *int               `json:"estimatedSecondsRemaining"`
	IsDraft                   bool               `json:"isDraft"`
	Finalized                 bool               `json:"finalized"`
	VideoURL                  string             `json:"videoUrl,omitempty"`
	ThumbnailURL              string             `json:"thumbnailUrl,omitempty"`
	ErrorMessage              string             `json:"errorMessage,omitempty"`
	Style                     string             `json:"style"`
	StyleLabel                string             `json:"styleLabel"`
	Scene                     string             `json:"scene"`
	Voiceover                 string             `json:"voiceover"`
	AspectRatio               string             `json:"aspectRatio"`
	DurationSeconds           int                `json:"durationSeconds"`
	ImageCount                int                `json:"imageCount"`
	ImageIDs                  []string           `json:"imageIds,omitempty"`
	Actor                     string             `json:"actor"`
	Speaker                   string             `json:"speaker"`
	ActorDescription          string             `json:"actorDescription"`
	Voice                     *CharacterVoiceDTO `json:"voice"`
}

type MarketplacePromoStyleDTO struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// MarketplacePromoOptionsDTO tells the promo clip form what the server offers.
type MarketplacePromoOptionsDTO struct {
	Available       bool                       `json:"available"`
	ScriptAvailable bool                       `json:"scriptAvailable"`
	MaxImages       int                        `json:"maxImages"`
	MinSeconds      int                        `json:"minSeconds"`
	MaxSeconds      int                        `json:"maxSeconds"`
	AspectRatios    []string                   `json:"aspectRatios"`
	VideoPoints     int                        `json:"videoPoints"`
	DraftPoints     int                        `json:"draftPoints"`
	VoiceAvailable  bool                       `json:"voiceAvailable"`
	VoicePoints     int                        `json:"voicePoints"`
	Styles          []MarketplacePromoStyleDTO `json:"styles"`
}

// MarketplacePromoScriptDTO is a drafted promo script; AI is false for the no-model template.
// MarketplaceRuleHitDTO is one risky phrase found in promo copy.
type MarketplaceRuleHitDTO struct {
	RuleID     string `json:"ruleId"`
	Level      string `json:"level"` // must | warn
	Where      string `json:"where"` // voiceover | scene
	Match      string `json:"match"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

type MarketplacePromoCheckDTO struct {
	Hits     []MarketplaceRuleHitDTO `json:"hits"`
	Blocked  bool                    `json:"blocked"`
	OwnVoice bool                    `json:"ownVoice"`
	// VoiceGender is "male", "female" or "" for the chosen voice.
	VoiceGender string `json:"voiceGender"`
}

type MarketplacePromoScriptDTO struct {
	Speaker          string                  `json:"speaker"`
	Hits             []MarketplaceRuleHitDTO `json:"hits"`
	Scene            string                  `json:"scene"`
	Voiceover        string                  `json:"voiceover"`
	Actor            string                  `json:"actor"`
	ActorDescription string                  `json:"actorDescription"`
	AI               bool                    `json:"ai"`
}

type MarketplaceContentListDTO struct {
	Items []MarketplaceContentDTO `json:"items"`
}

type MarketplacePublishListDTO struct {
	Items []MarketplacePublishDTO `json:"items"`
}

type MarketplacePublishDTO struct {
	ID        string  `json:"id"`
	ProductID string  `json:"productId"`
	ContentID *string `json:"contentId"`
	Platform  string  `json:"platform"`
	Caption   string  `json:"caption"`
	PostURL   string  `json:"postUrl"`
	PostedOn  string  `json:"postedOn"`
	LinkID    *string `json:"linkId"`
	CreatedAt string  `json:"createdAt"`
}

type MarketplaceSaleDTO struct {
	ID       string  `json:"id"`
	Platform string  `json:"platform"`
	Date     string  `json:"date"`
	Units    int     `json:"units"`
	Orders   int     `json:"orders"`
	Revenue  float64 `json:"revenue"`
}

type MarketplaceSalesTotalDTO struct {
	Platform string  `json:"platform,omitempty"`
	Units    int64   `json:"units"`
	Orders   int64   `json:"orders"`
	Revenue  float64 `json:"revenue"`
}

type MarketplaceSalesDTO struct {
	Days       int                        `json:"days"`
	From       string                     `json:"from"`
	To         string                     `json:"to"`
	Total      MarketplaceSalesTotalDTO   `json:"total"`
	ByPlatform []MarketplaceSalesTotalDTO `json:"byPlatform"`
	Rows       []MarketplaceSaleDTO       `json:"rows"`
}

type MarketplaceAdAngleDTO struct {
	Format  string   `json:"format"`
	Fit     string   `json:"fit"`
	Title   string   `json:"title"`
	Why     string   `json:"why"`
	Hook    string   `json:"hook"`
	Outline []string `json:"outline"`
}

// MarketplaceAffiliateLinkDTO is one of a creator's tracking links for a product.
type MarketplaceAffiliateLinkDTO struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
	Platform  string `json:"platform"`
	URL       string `json:"url"`
	Label     string `json:"label"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

// MarketplacePostCaptionDTO is a caption for posting a clip on one platform. Full is what to paste:
// caption, hashtags and the disclosure lines (always added by the server). Checklist is what to
// switch on while posting. AI is false for the no-model template.
type MarketplacePostCaptionDTO struct {
	Platform   string                  `json:"platform"`
	Caption    string                  `json:"caption"`
	Hashtags   []string                `json:"hashtags"`
	Disclosure string                  `json:"disclosure"`
	Full       string                  `json:"full"`
	Checklist  []string                `json:"checklist"`
	Hits       []MarketplaceRuleHitDTO `json:"hits"`
	AI         bool                    `json:"ai"`
}

type MarketplaceCaptionDTO struct {
	Platform string `json:"platform"`
	Caption  string `json:"caption"`
}

// MarketplaceSuggestionDTO is model output, stored verbatim after sanitising.
type MarketplaceSuggestionDTO struct {
	SimilarProducts []string                `json:"similarProducts"`
	Angles          []MarketplaceAdAngleDTO `json:"angles"`
	Captions        []MarketplaceCaptionDTO `json:"captions"`
	Hashtags        []string                `json:"hashtags"`
	GeneratedAt     string                  `json:"generatedAt"`
}

type MarketplaceTrendItemDTO struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Why         string `json:"why"`
	ContentIdea string `json:"contentIdea"`
}

// MarketplaceTrendsDTO comes from the model's general knowledge, not live marketplace data.
type MarketplaceTrendsDTO struct {
	Items       []MarketplaceTrendItemDTO `json:"items"`
	GeneratedAt string                    `json:"generatedAt"`
}
