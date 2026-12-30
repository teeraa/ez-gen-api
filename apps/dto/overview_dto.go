package dto

import "time"

// OverviewItemDTO is one finished piece of work from any creation menu (dashboard sample or library row).
type OverviewItemDTO struct {
	ID string `json:"id"`
	// Kind: image | video | film_video | film_clip | film_character | promo_video | voice | product.
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	// MediaType: image | video | audio, or "" when the work has no stored media (a product without photos).
	MediaType string     `json:"mediaType"`
	URL       *string    `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	// PosterURL is a still of a video, to show before it plays; only in the latest videos.
	PosterURL *string `json:"posterUrl,omitempty"`
	Seconds   float64 `json:"seconds"`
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
	// LastAt is when the newest work was made; only in the summary.
	LastAt *time.Time `json:"lastAt,omitempty"`
}

// OverviewVideosDTO is the newest videos of every menu.
type OverviewVideosDTO struct {
	Items []OverviewItemDTO `json:"items"`
}

// OverviewFilmDTO is how far one film episode is.
type OverviewFilmDTO struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	EpisodeNumber *int   `json:"episodeNumber"`
	EpisodeTitle  string `json:"episodeTitle"`
	// Shots is the state of every shot in film order: ready | working | failed | todo.
	Shots     []string  `json:"shots"`
	Planning  bool      `json:"planning"`
	Outline   bool      `json:"outline"`
	Exported  bool      `json:"exported"`
	Href      string    `json:"href"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// OverviewSummaryDTO is the dashboard's first paint: numbers only, menus without samples.
type OverviewSummaryDTO struct {
	Menus   []OverviewMenuDTO `json:"menus"`
	Films   []OverviewFilmDTO `json:"films"`
	Balance int64             `json:"balance"`
	Points  OverviewPointsDTO `json:"points"`
}

type OverviewDTO struct {
	Menus []OverviewMenuDTO `json:"menus"`
}

// OverviewPointBucketDTO is one period of the point-usage chart: net points spent per menu.
type OverviewPointBucketDTO struct {
	// Start is the local start of the period; Label is its short Thai axis label.
	Start time.Time `json:"start"`
	Label string    `json:"label"`
	Image int64     `json:"image"`
	Video int64     `json:"video"`
	Film  int64     `json:"film"`
	Voice int64     `json:"voice"`
}

// OverviewPointMenuDTO is one menu's share of the points spent over the whole range.
type OverviewPointMenuDTO struct {
	Key    string `json:"key"`
	Points int64  `json:"points"`
}

// OverviewPointsDTO is the point-usage chart: a zero-filled series of buckets and the
// per-menu totals over the selected range (day = last 14 days, month = 12 months, year = 5 years).
type OverviewPointsDTO struct {
	Range   string                   `json:"range"`
	Total   int64                    `json:"total"`
	Buckets []OverviewPointBucketDTO `json:"buckets"`
	ByMenu  []OverviewPointMenuDTO   `json:"byMenu"`
}

// OverviewFailedItemDTO is one job that did not finish, for the dashboard's failed-work list.
type OverviewFailedItemDTO struct {
	ID string `json:"id"`
	// Menu: image | video | film.
	Menu      string    `json:"menu"`
	Title     string    `json:"title"`
	Reason    string    `json:"reason"`
	Href      string    `json:"href"`
	CreatedAt time.Time `json:"createdAt"`
}

type OverviewFailedDTO struct {
	Items []OverviewFailedItemDTO `json:"items"`
}

// OverviewJobDTO is one piece of background work in the navbar's list.
type OverviewJobDTO struct {
	ID string `json:"id"`
	// Menu: film | image | video | editor.
	Menu   string `json:"menu"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Status: queued | running | succeeded | failed.
	Status string `json:"status"`
	// Progress is 0-99 while running, 0 when it is not known.
	Progress int `json:"progress"`
	// Slow: it has been running longer than this kind of work usually takes.
	Slow       bool       `json:"slow"`
	Reason     string     `json:"reason"`
	Href       string     `json:"href"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
}

type OverviewJobsDTO struct {
	Items  []OverviewJobDTO `json:"items"`
	Active int              `json:"active"`
	// Now is the server's clock, so elapsed times do not depend on the browser's.
	Now time.Time `json:"now"`
}

type OverviewLibraryDTO struct {
	Items []OverviewItemDTO `json:"items"`
	Total int64             `json:"total"`
	Page  int               `json:"page"`
	Limit int               `json:"limit"`
}
