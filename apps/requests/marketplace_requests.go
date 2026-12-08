package requests

type MarketplaceListQuery struct {
	Q      string `query:"q"      validate:"max=100"`
	Status string `query:"status" validate:"omitempty,oneof=active draft archived"`
}

// MarketplaceShopRequest is used for both create and full-replace update.
type MarketplaceShopRequest struct {
	Name           string  `json:"name"           validate:"required,max=80"`
	Description    string  `json:"description"    validate:"max=1000"`
	Category       string  `json:"category"       validate:"max=60"`
	LogoUploadID   *string `json:"logoUploadId"   validate:"omitempty,uuid"`
	Phone          string  `json:"phone"          validate:"max=30"`
	Email          string  `json:"email"          validate:"omitempty,email,max=120"`
	LineID         string  `json:"lineId"         validate:"max=60"`
	Website        string  `json:"website"        validate:"max=500"`
	Address        string  `json:"address"        validate:"max=500"`
	BrandTone      string  `json:"brandTone"      validate:"max=300"`
	TargetAudience string  `json:"targetAudience" validate:"max=300"`
	TiktokShopURL  string  `json:"tiktokShopUrl"  validate:"max=500"`
	ShopeeURL      string  `json:"shopeeUrl"      validate:"max=500"`
	LazadaURL      string  `json:"lazadaUrl"      validate:"max=500"`
	Status         string  `json:"status"         validate:"omitempty,oneof=active inactive"`
	// Kind is read on create only ('seller' by default); a shop's kind never changes.
	Kind string `json:"kind" validate:"omitempty,oneof=seller affiliate"`
}

// MarketplaceProductRequest is used for both create and full-replace update.
// ImageUploadIDs is the full ordered image list: ids already on the product are kept, new ones are attached.
type MarketplaceProductRequest struct {
	Name           string   `json:"name"           validate:"required,max=120"`
	Description    string   `json:"description"    validate:"max=2000"`
	SellingPoints  string   `json:"sellingPoints"  validate:"max=1000"`
	Category       string   `json:"category"       validate:"max=60"`
	SKU            string   `json:"sku"            validate:"max=60"`
	Price          float64  `json:"price"          validate:"gte=0,lte=100000000"`
	Stock          int      `json:"stock"          validate:"gte=0,lte=100000000"`
	Status         string   `json:"status"         validate:"omitempty,oneof=active draft archived"`
	ImageUploadIDs []string `json:"imageUploadIds" validate:"max=6,unique,dive,uuid"`
	TiktokShopURL  string   `json:"tiktokShopUrl"  validate:"max=500"`
	ShopeeURL      string   `json:"shopeeUrl"      validate:"max=500"`
	LazadaURL      string   `json:"lazadaUrl"      validate:"max=500"`
	// Affiliate shops only: where the merchant sells it, its page, the merchant, the commission the
	// user was told (%, null = unknown) and promotion terms. affiliateUrl (+ label) is read on create
	// only and becomes the first affiliate link.
	AffiliatePlatform  string   `json:"affiliatePlatform"  validate:"omitempty,oneof=tiktok_shop shopee lazada"`
	ProductURL         string   `json:"productUrl"         validate:"max=500"`
	SourceShop         string   `json:"sourceShop"         validate:"max=120"`
	CommissionRate     *float64 `json:"commissionRate"     validate:"omitempty,gte=0,lte=100"`
	TermsNote          string   `json:"termsNote"          validate:"max=1000"`
	AffiliateURL       string   `json:"affiliateUrl"       validate:"max=500"`
	AffiliateLinkLabel string   `json:"affiliateLinkLabel" validate:"max=60"`
}

// MarketplaceLinkRequest adds an affiliate link to a product of an affiliate shop.
type MarketplaceLinkRequest struct {
	Platform string `json:"platform" validate:"required,oneof=tiktok_shop shopee lazada"`
	URL      string `json:"url"      validate:"required,max=500"`
	Label    string `json:"label"    validate:"max=60"`
}

type MarketplaceContentRequest struct {
	Kind    string  `json:"kind"    validate:"required,oneof=promo_video short_film"`
	Title   string  `json:"title"   validate:"required,max=120"`
	Brief   string  `json:"brief"   validate:"max=4000"`
	RefType string  `json:"refType" validate:"omitempty,oneof=director_series film_series"`
	RefID   *string `json:"refId"   validate:"omitempty,uuid"`
}

// MarketplacePostCaptionRequest asks for a caption to post a product's clip on one platform.
type MarketplacePostCaptionRequest struct {
	Platform  string  `json:"platform"  validate:"required,oneof=tiktok_shop shopee lazada"`
	ContentID *string `json:"contentId" validate:"omitempty,uuid"`
}

// MarketplacePromoScriptRequest asks for a drafted promo clip script.
type MarketplacePromoScriptRequest struct {
	Style           string `json:"style"           validate:"required,oneof=showcase ugc_review problem_solution unboxing lifestyle"`
	DurationSeconds int    `json:"durationSeconds" validate:"omitempty,min=5,max=30"`
}

// MarketplacePromoClipRequest makes a promo clip from product photos (imageIds) and photos attached
// for this clip only (uploadIds); 1 to 6 in total.
type MarketplacePromoClipRequest struct {
	Title            string                 `json:"title"           validate:"max=120"`
	Style            string                 `json:"style"           validate:"required,oneof=showcase ugc_review problem_solution unboxing lifestyle"`
	Scene            string                 `json:"scene"           validate:"required,max=2000"`
	Voiceover        string                 `json:"voiceover"       validate:"max=300"`
	Actor            string                 `json:"actor"            validate:"omitempty,oneof=human animal"`
	ActorDescription string                 `json:"actorDescription" validate:"max=200"`
	Speaker          string                 `json:"speaker"          validate:"omitempty,oneof=narrator actor"`
	Voice            *CharacterVoiceRequest `json:"voice,omitempty"`
	ImageIDs         []string               `json:"imageIds"        validate:"max=6,unique,dive,uuid"`
	UploadIDs        []string               `json:"uploadIds"       validate:"max=6,unique,dive,uuid"`
	AspectRatio      string                 `json:"aspectRatio"     validate:"omitempty,oneof=9:16 1:1 16:9"`
	DurationSeconds  int                    `json:"durationSeconds" validate:"omitempty,min=5,max=30"`
	Draft            bool                   `json:"draft"`
	IdempotencyKey   string                 `json:"idempotencyKey"  validate:"required,uuid"`
}

// MarketplacePromoCheckRequest runs the risky-claim rules on draft promo copy.
type MarketplacePromoCheckRequest struct {
	Scene            string                 `json:"scene"     validate:"max=2000"`
	Voiceover        string                 `json:"voiceover" validate:"max=300"`
	Speaker          string                 `json:"speaker"          validate:"omitempty,oneof=narrator actor"`
	Actor            string                 `json:"actor"            validate:"omitempty,oneof=human animal"`
	ActorDescription string                 `json:"actorDescription" validate:"max=200"`
	Voice            *CharacterVoiceRequest `json:"voice,omitempty"`
}

type MarketplaceFinalizeClipRequest struct {
	IdempotencyKey string `json:"idempotencyKey" validate:"required,uuid"`
}

type MarketplacePublishRequest struct {
	ContentID *string `json:"contentId" validate:"omitempty,uuid"`
	Platform  string  `json:"platform"  validate:"required,oneof=tiktok_shop shopee lazada"`
	Caption   string  `json:"caption"   validate:"max=2200"`
	PostURL   string  `json:"postUrl"   validate:"max=500"`
	PostedOn  string  `json:"postedOn"  validate:"required,len=10"`
	// LinkID is the affiliate link the post used (affiliate products).
	LinkID *string `json:"linkId" validate:"omitempty,uuid"`
}

type MarketplaceSaleRow struct {
	Platform string  `json:"platform" validate:"required,oneof=tiktok_shop shopee lazada"`
	Date     string  `json:"date"     validate:"required,len=10"`
	Units    int     `json:"units"    validate:"gte=0,lte=10000000"`
	Orders   int     `json:"orders"   validate:"gte=0,lte=10000000"`
	Revenue  float64 `json:"revenue"  validate:"gte=0,lte=100000000000"`
}

// MarketplaceSalesRequest upserts one figure per platform and day; a CSV import sends many rows.
type MarketplaceSalesRequest struct {
	Rows []MarketplaceSaleRow `json:"rows" validate:"required,min=1,max=400,dive"`
}
