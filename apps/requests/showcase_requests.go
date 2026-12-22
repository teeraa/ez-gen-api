package requests

// ShowcaseAddRequest puts one of the admin's own works on the landing page.
type ShowcaseAddRequest struct {
	Slot     string  `json:"slot"`
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	// SourceKind: job | film_clip. SourceID: a job id, or "<episodeId>:<shotId>".
	SourceKind string `json:"sourceKind"`
	SourceID   string `json:"sourceId"`
}

// ShowcaseUpdateRequest changes only the fields that are sent.
type ShowcaseUpdateRequest struct {
	Title    *string `json:"title"`
	Subtitle *string `json:"subtitle"`
	Slot     *string `json:"slot"`
	IsActive *bool   `json:"isActive"`
}

type ShowcaseReorderRequest struct {
	Slot string   `json:"slot"`
	IDs  []string `json:"ids"`
}
