package dto

// ShowcaseItemDTO is served without authentication on the landing page.
type ShowcaseItemDTO struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Slot         string  `json:"slot"`      // reel | editor | character | product
	MediaType    string  `json:"mediaType"` // e.g. video/mp4 or image/png
	Subtitle     *string `json:"subtitle"`
	MediaURL     string  `json:"mediaUrl"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	AspectRatio  string  `json:"aspectRatio"`
	Duration     int     `json:"duration"`
	ExpiresAt    string  `json:"expiresAt"`
}

// ShowcaseAdminItemDTO is one landing-page item in the admin menu (หน้า Home).
type ShowcaseAdminItemDTO struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	Slot     string  `json:"slot"`
	// Source: job | film_clip | upload.
	Source    string `json:"source"`
	SortOrder int    `json:"sortOrder"`
	IsActive  bool   `json:"isActive"`
	// Servable is false when the source can no longer be shown (deleted, unshared, unfinished):
	// such an item stays hidden from the landing page even while active.
	Servable     bool    `json:"servable"`
	MediaType    string  `json:"mediaType"` // video | image
	MediaURL     *string `json:"mediaUrl"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	AspectRatio  string  `json:"aspectRatio"`
	Duration     int     `json:"duration"`
	CreatedAt    string  `json:"createdAt"`
}

type ShowcaseAdminListDTO struct {
	Items []ShowcaseAdminItemDTO `json:"items"`
}

// ShowcaseSourceDTO is one of the admin's own finished works that can go on the landing page.
type ShowcaseSourceDTO struct {
	// ID is a job id, or "<episodeId>:<shotId>" for a film shot clip.
	ID           string  `json:"id"`
	Kind         string  `json:"kind"` // job | film_clip
	Title        string  `json:"title"`
	Subtitle     string  `json:"subtitle"`
	MediaType    string  `json:"mediaType"` // video | image
	MediaURL     *string `json:"mediaUrl"`
	ThumbnailURL *string `json:"thumbnailUrl"`
	AspectRatio  string  `json:"aspectRatio"`
	Duration     int     `json:"duration"`
	Showcased    bool    `json:"showcased"`
	CreatedAt    string  `json:"createdAt"`
}

type ShowcaseSourcesDTO struct {
	Items []ShowcaseSourceDTO `json:"items"`
	Total int64               `json:"total"`
	Page  int                 `json:"page"`
	Limit int                 `json:"limit"`
}

// StyleSampleDTO is one art style's picture in the series style picker, as the admin menu shows it.
type StyleSampleDTO struct {
	Style string `json:"style"`
	Label string `json:"label"`
	// Custom is true when an admin set the picture; otherwise the default one is shown.
	Custom    bool    `json:"custom"`
	ImageURL  *string `json:"imageUrl"`
	Prompt    string  `json:"prompt"`
	UpdatedAt *string `json:"updatedAt"`
}

type StyleSampleListDTO struct {
	Items        []StyleSampleDTO `json:"items"`
	DefaultScene string           `json:"defaultScene"`
	CanGenerate  bool             `json:"canGenerate"`
}
