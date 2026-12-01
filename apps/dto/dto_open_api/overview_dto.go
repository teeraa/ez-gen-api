package dto_open_api

import "time"

// OverviewItemDTO is one finished piece of work from any creation menu (dashboard sample or library row).
type OverviewItemDTO struct {
	ID string `json:"id"`
	// Kind: image | video | film_video | film_clip | film_character | voice | product.
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	// MediaType: image | video | audio, or "" when the work has no stored media (a product without photos).
	MediaType string     `json:"mediaType"`
	URL       *string    `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Seconds   float64    `json:"seconds"`
	// Href is the studio page the work was made in.
	Href      string    `json:"href"`
	CreatedAt time.Time `json:"createdAt"`
}

// OverviewMenuDTO is one creation menu on the dashboard. Marketplace counts products: succeeded =
// on sale, active = draft, failed = archived; extra is its shop count (0 for the other menus).
type OverviewMenuDTO struct {
	Key       string            `json:"key"`
	Total     int64             `json:"total"`
	Succeeded int64             `json:"succeeded"`
	Failed    int64             `json:"failed"`
	Active    int64             `json:"active"`
	Extra     int64             `json:"extra"`
	Samples   []OverviewItemDTO `json:"samples"`
}

type OverviewDTO struct {
	Menus []OverviewMenuDTO `json:"menus"`
}

type OverviewLibraryDTO struct {
	Items []OverviewItemDTO `json:"items"`
	Total int64             `json:"total"`
	Page  int               `json:"page"`
	Limit int               `json:"limit"`
}
