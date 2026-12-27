package dto

import "time"

type FilmFailure struct {
	FailureCode    *string `json:"failureCode"`
	FailureMessage *string `json:"failureMessage"`
	CanRetry       bool    `json:"canRetry"`
}

type FilmElement struct {
	ID       string `json:"id"`
	SeriesID string `json:"seriesId"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Spec     string `json:"spec"`
	// Subject (characters only): "human", "animal" or "creature"; "" for locations and props.
	Subject string `json:"subject"`
	// SubjectAuto is true when Subject was detected from the spec, not chosen.
	SubjectAuto    bool       `json:"subjectAuto"`
	Revision       int        `json:"revision"`
	ImageStatus    string     `json:"imageStatus"`
	ImageURL       *string    `json:"imageUrl"`
	ImageExpiresAt *time.Time `json:"imageExpiresAt"`
	// SyntheticURL is the faceless costume reference of a realistic/cinematic character.
	SyntheticURL *string `json:"syntheticUrl"`
	// FaceLock is the fixed face description of a realistic/cinematic person character, read
	// from its portrait; it is repeated in every shot prompt. Read-only.
	FaceLock   string `json:"faceLock,omitempty"`
	OutfitLock string `json:"outfitLock,omitempty"`
	// Prepared is true when the element has the reference a shot video needs (for realistic and
	// cinematic characters: the faceless costume reference).
	Prepared bool `json:"prepared"`
	// Voice is set only on characters that have one.
	Voice *CharacterVoiceDTO `json:"voice"`
	FilmFailure
	UpdatedAt time.Time `json:"updatedAt"`
}

type FilmElementList struct {
	Items []FilmElement `json:"items"`
}

type FilmLine struct {
	SpeakerID string  `json:"speakerId"`
	Line      string  `json:"line"`
	Delivery  string  `json:"delivery"`
	Emotion   string  `json:"emotion"`
	At        float64 `json:"at,omitempty"`
}

type FilmShotVideo struct {
	Status    string     `json:"status"`
	Progress  int        `json:"progress"`
	URL       *string    `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Stale     bool       `json:"stale"`
	ModelID   string     `json:"modelId"`
	// Speech: "native" (the video model spoke the lines), "dub" (lines mixed over it) or "".
	Speech  string `json:"speech,omitempty"`
	Seconds int    `json:"seconds"`
	// Mode is "reference" (built from element images), "continue" (from the previous clip's last
	// frame) or "finalize" (the full clip rendered from this shot's draft).
	Mode string `json:"mode"`
	// Start, on a continued shot: "frame" (starts exactly on the previous clip's last frame),
	// "loose" (that frame was only a reference image, so framing can drift) or "reference" (the
	// frame was refused; no continuity). Empty on other shots and on clips made before it was kept.
	Start string `json:"start,omitempty"`
	// Draft marks a 480p preview; CanFinalize means it can still be turned into the full clip.
	Draft          bool `json:"draft"`
	CanFinalize    bool `json:"canFinalize"`
	PointsCharged  int  `json:"pointsCharged"`
	PointsRefunded int  `json:"pointsRefunded"`
	// Voice is the state of the dubbed dialogue: "current", "outdated" (a character's voice changed;
	// POST /redub updates it without a new video), "updating", "failed" or "legacy" (made before
	// dubbing was kept apart from the clip: only a new video changes its voices) or "overlap"
	// (dubbed over the provider's own speech; the clip is also stale and needs a new video).
	Voice        string  `json:"voice"`
	VoiceMessage *string `json:"voiceMessage"`
	// RawURL is the clip without dubbed dialogue; Lines are the generated dialogue audio clips (at =
	// where the line was placed when generated). The studio plays them together and can move lines.
	RawURL *string       `json:"rawUrl"`
	Lines  []FilmDubLine `json:"lines"`
	// Ambience: the raw clip's own audio is scene sound to play under the lines (otherwise muted).
	Ambience bool `json:"ambience,omitempty"`
	// Edit mode: Edit is the instruction of the latest edit (mode "edit"), EditFailed why the last
	// edit failed (the clip shown is the one it would have replaced), CanEdit whether the clip can be
	// edited now and EditPoints what one edit costs.
	Edit       string  `json:"edit,omitempty"`
	EditFailed *string `json:"editFailed,omitempty"`
	CanEdit    bool    `json:"canEdit"`
	EditPoints int     `json:"editPoints,omitempty"`
	FilmFailure
}

// FilmDubLine is one generated dialogue line of a clip.
type FilmDubLine struct {
	SpeakerID string  `json:"speakerId"`
	Text      string  `json:"text"`
	URL       string  `json:"url"`
	Seconds   float64 `json:"seconds"`
	At        float64 `json:"at"`
}

// FilmCut is one shot inside a multi-shot clip.
type FilmCut struct {
	Camera string `json:"camera"`
	Action string `json:"action"`
	// From/To (seconds from the clip start) time the segment; both zero = untimed, equal parts.
	From float64 `json:"from,omitempty"`
	To   float64 `json:"to,omitempty"`
	// Same keeps the previous segment's camera with no cut (a timed beat of one continuous
	// shot); otherwise the segment is a hard cut to a new angle.
	Same bool `json:"same,omitempty"`
}

type FilmShot struct {
	ID           string     `json:"id"`
	Index        int        `json:"index"`
	Seconds      int        `json:"seconds"`
	Start        int        `json:"start"`
	Transition   string     `json:"transition"`
	CharacterIDs []string   `json:"characterIds"`
	LocationID   string     `json:"locationId"`
	PropIDs      []string   `json:"propIds"`
	Action       string     `json:"action"`
	Camera       string     `json:"camera"`
	Dialogue     []FilmLine `json:"dialogue"`
	Audio        string     `json:"audio"`
	Blocking     string     `json:"blocking"`
	Cuts         []FilmCut  `json:"cuts"`
	TrimIn       float64    `json:"trimIn"`
	TrimOut      float64    `json:"trimOut"`
	LineAt       []float64  `json:"lineAt"`
	// Blend joins the previous clip to this one ("" = episode default, "none" = hard cut).
	Blend        string         `json:"blend"`
	BlendSeconds float64        `json:"blendSeconds"`
	Video        *FilmShotVideo `json:"video"`
}

// FilmSound is a sound-library file (sound effect or music) placed on the film like the music track.
// ID is this placement, SoundID the library sound.
type FilmSound struct {
	ID      string `json:"id"`
	SoundID string `json:"soundId"`
	Kind    string `json:"kind"`
	FilmMusic
}

// FilmBlend is a shot transition: an xfade name and its length in seconds.
type FilmBlend struct {
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
}

// FilmMusic is the episode's music track, mixed under the whole film from its start.
type FilmMusic struct {
	Name      string     `json:"name"`
	Seconds   float64    `json:"seconds"`
	Volume    float64    `json:"volume"`
	Start     float64    `json:"start"`
	TrimIn    float64    `json:"trimIn"`
	Length    float64    `json:"length"`
	FadeIn    *float64   `json:"fadeIn"`  // null = automatic
	FadeOut   *float64   `json:"fadeOut"` // null = automatic
	URL       *string    `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
}

type FilmVideoModel struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	MinSeconds int    `json:"minSeconds"`
	MaxSeconds int    `json:"maxSeconds"`
	Audio      bool   `json:"audio"`
	Default    bool   `json:"default"`
	// Draft means the model offers 480p preview renders (priced by DraftPointsPer5s).
	Draft bool `json:"draft"`
}

type FilmEpisode struct {
	ProjectID     string           `json:"projectId"`
	SeriesID      string           `json:"seriesId"`
	EpisodeNumber *int             `json:"episodeNumber"`
	EpisodeTitle  *string          `json:"episodeTitle"`
	Revision      int              `json:"revision"`
	Style         string           `json:"style"`
	AspectRatio   string           `json:"aspectRatio"`
	Resolution    string           `json:"resolution"`
	Filmed        bool             `json:"filmed"`
	TotalSeconds  int              `json:"totalSeconds"`
	Shots         []FilmShot       `json:"shots"`
	Elements      []FilmElement    `json:"elements"`
	VideoModels   []FilmVideoModel `json:"videoModels"`
	ImagePoints   int              `json:"imagePoints"`
	// VideoPointsPer5s is the price of five seconds of video; a shot costs it pro rata, rounded up.
	VideoPointsPer5s int `json:"videoPointsPer5s"`
	// DraftPointsPer5s prices a 480p draft; 0 means drafts are off.
	DraftPointsPer5s int           `json:"draftPointsPer5s"`
	Balance          int64         `json:"balance"`
	PlanPoints       int           `json:"planPoints"`
	PlanAvailable    bool          `json:"planAvailable"`
	TargetSeconds    int           `json:"targetSeconds"`
	Story            *FilmStory    `json:"story"`
	Messages         []FilmMessage `json:"messages"`
	Plan             *FilmPlan     `json:"plan"`
	Export           *FilmExport   `json:"export"`
	ExportAvailable  bool          `json:"exportAvailable"`
	Music            *FilmMusic    `json:"music"`
	// Sounds are the library sounds on the film.
	Sounds []FilmSound `json:"sounds"`
	// Blend is the default transition between shots (PUT /film/episodes/:id/blend); nil = hard cuts.
	Blend *FilmBlend `json:"blend"`
	// RedubShots clips can take their characters' current voices for RedubPoints points.
	RedubShots     int  `json:"redubShots"`
	RedubPoints    int  `json:"redubPoints"`
	RedubAvailable bool `json:"redubAvailable"`
	// Pending is an assistant edit waiting for confirmation; nil when none.
	Pending *FilmPending `json:"pending"`
	// Skills are the episode's chosen film skills (PUT /film/episodes/:id/skills); the planner applies them.
	Skills          []FilmSkill `json:"skills"`
	SkillsAvailable bool        `json:"skillsAvailable"`
}

// FilmSkill is a Skills-menu film skill chosen for an episode.
type FilmSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
}

// FilmPending is an assistant edit that deletes a paid clip or changes a voice: it waits for
// POST /film/episodes/:id/plan/confirm.
type FilmPending struct {
	ID      string `json:"id"`
	Reply   string `json:"reply"`
	Summary string `json:"summary"`
	// Deletes lists the positions ("ฉาก N · ช็อต M") whose paid clip or draft would be lost.
	Deletes []string `json:"deletes"`
	// Outdated lists positions whose paid clip the edit makes out of date (not deleted, not asked).
	Outdated []string           `json:"outdated"`
	Voices   []FilmPendingVoice `json:"voices"`
	// RedubPoints re-dub clips; VideoPoints re-make clips whose voice is part of the video.
	RedubPoints int `json:"redubPoints"`
	VideoPoints int `json:"videoPoints"`
	// Stale continuation clips start on a re-made clip's last frame and become out of date.
	Stale     int       `json:"stale"`
	CreatedAt time.Time `json:"createdAt"`
}

type FilmPendingVoice struct {
	Name        string `json:"name"`
	Voice       string `json:"voice"`
	RedubClips  int    `json:"redubClips"`
	RemakeClips int    `json:"remakeClips"`
}

// FilmExport is the merged film of an episode; Stale means a clip changed after it was made.
type FilmExport struct {
	Status    string     `json:"status"`
	Progress  int        `json:"progress"`
	URL       *string    `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Stale     bool       `json:"stale"`
	ClipCount int        `json:"clipCount"`
	Skipped   int        `json:"skipped"`
	Subtitles bool       `json:"subtitles"`
	// SrtURL/VttURL download the film's dialogue subtitles (null when it has no dialogue).
	SrtURL         *string `json:"srtUrl"`
	VttURL         *string `json:"vttUrl"`
	FailureMessage *string `json:"failureMessage"`
}

// FilmSeriesExport is the video of a whole series and the episodes it is made from.
type FilmSeriesExport struct {
	Available bool `json:"available"`
	// Export is the latest one (ClipCount counts all its clips, Skipped the shots without a clip).
	Export *FilmExport `json:"export"`
	// ExportEpisodes is how many episodes the latest export holds.
	ExportEpisodes int                       `json:"exportEpisodes"`
	Episodes       []FilmSeriesExportEpisode `json:"episodes"`
}

// FilmSeriesExportEpisode says what an episode would bring to the video: Ready of its Shots have a
// finished clip (0 = left out), Drafts of those are 480p previews.
type FilmSeriesExportEpisode struct {
	ProjectID     string  `json:"projectId"`
	EpisodeNumber *int    `json:"episodeNumber"`
	EpisodeTitle  *string `json:"episodeTitle"`
	Shots         int     `json:"shots"`
	Ready         int     `json:"ready"`
	Drafts        int     `json:"drafts"`
}

type FilmStory struct {
	Title    string `json:"title"`
	Logline  string `json:"logline"`
	Synopsis string `json:"synopsis"`
	Theme    string `json:"theme"`
	// Story engine (empty on stories planned before it was kept).
	Want     string `json:"want"`
	Obstacle string `json:"obstacle"`
	Stakes   string `json:"stakes"`
	Turn     string `json:"turn"`
	Ending   string `json:"ending"`
}

type FilmMessage struct {
	Role   string    `json:"role"`
	Text   string    `json:"text"`
	ShotID string    `json:"shotId"`
	Target string    `json:"target"`
	At     time.Time `json:"at"`
	// Outline marks the assistant's story outline of an empty episode (approve it to plan shots);
	// OutlineCard is that outline, shown as a card.
	Outline     bool             `json:"outline,omitempty"`
	OutlineCard *FilmOutlineCard `json:"outlineCard,omitempty"`
}

// FilmOutlineCard is a story outline: who, where, how it looks, and the scenes in order (Thai).
type FilmOutlineCard struct {
	Title      string                 `json:"title"`
	Logline    string                 `json:"logline"`
	World      string                 `json:"world"`
	Look       string                 `json:"look"`
	Characters []FilmOutlineCharacter `json:"characters"`
	Scenes     []FilmOutlineScene     `json:"scenes"`
	KeyImages  []string               `json:"keyImages"`
	// Story engine: what drives the film, and what the ending pays off.
	Want         string             `json:"want,omitempty"`
	Obstacle     string             `json:"obstacle,omitempty"`
	Stakes       string             `json:"stakes,omitempty"`
	Turn         string             `json:"turn,omitempty"`
	Ending       string             `json:"ending,omitempty"`
	OpeningImage string             `json:"openingImage,omitempty"`
	ClosingImage string             `json:"closingImage,omitempty"`
	Setups       []FilmOutlineSetup `json:"setups,omitempty"`
	// Story map: the whole story from this episode on, how many beats this episode tells, and
	// whether the user asked for it all in one episode (later beats wait for later episodes).
	Beats  []string `json:"beats,omitempty"`
	To     int      `json:"to,omitempty"`
	Single bool     `json:"single,omitempty"`
}

type FilmOutlineSetup struct {
	Plant  string `json:"plant"`
	Payoff string `json:"payoff"`
}

type FilmOutlineCharacter struct {
	Name string `json:"name"`
	Look string `json:"look"`
}

type FilmOutlineScene struct {
	Title   string `json:"title"`
	Seconds int    `json:"seconds"`
	Beat    string `json:"beat"`
}

// FilmPlan is a running or failed chat planning request; nil when idle.
type FilmPlan struct {
	Status         string  `json:"status"`
	ShotID         string  `json:"shotId"`
	Target         string  `json:"target"`
	FailureMessage *string `json:"failureMessage"`
	// Phase is the director's current stage while it plans a whole episode ("" otherwise).
	Phase string `json:"phase,omitempty"`
}

// FilmTranslation is one translation per requested text, in the same order.
type FilmTranslation struct {
	To    string   `json:"to"`
	Texts []string `json:"texts"`
}
