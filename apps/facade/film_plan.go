package facade

// Film chat planning (ภาพยนตร์ phase 3). A "plan" job asks the story LLM for the episode's story,
// elements and shots, or rewrites one shot; the result replaces the episode's shots and adds any
// new elements. Isolated from Director: it only calls Director's JSON decoder and text clipper.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/google/uuid"
)

const (
	filmPromptMax   = 2000
	filmMessagesMax = 80
	// filmTargetMin is one 5-second shot.
	filmTargetMin        = 5
	filmTargetMax        = 300
	filmTargetDefault    = 60
	filmPlanMaxElements  = 14
	filmPlanHistoryTurns = 8
)

type filmStory struct {
	Title    string `json:"title"`
	Logline  string `json:"logline"`
	Synopsis string `json:"synopsis"`
	Theme    string `json:"theme"`
	// Story engine (Thai): what drives the film, shown on the story step like the outline's.
	Want     string `json:"want,omitempty"`
	Obstacle string `json:"obstacle,omitempty"`
	Stakes   string `json:"stakes,omitempty"`
	Turn     string `json:"turn,omitempty"`
	Ending   string `json:"ending,omitempty"`
	// Finale: the user said this episode is the series' last one (film_series.go).
	Finale bool `json:"finale,omitempty"`
}

// setEngine stores the story engine, each part clipped to fit.
func (s *filmStory) setEngine(want, obstacle, stakes, turn, ending string) {
	s.Want, s.Obstacle, s.Stakes = directorClipRunes(want, 400), directorClipRunes(obstacle, 400), directorClipRunes(stakes, 400)
	s.Turn, s.Ending = directorClipRunes(turn, 400), directorClipRunes(ending, 400)
}

type filmMessage struct {
	Role   string `json:"role"` // user | assistant
	Text   string `json:"text"`
	ShotID string `json:"shotId,omitempty"`
	// Target is the position the message was about, as shown then ("ฉาก 2 · ช็อต 1").
	Target string    `json:"target,omitempty"`
	At     time.Time `json:"at"`
	// Outline: this assistant message is a story outline to approve; Card is that outline (JSON),
	// shown as a card under the message.
	Outline bool   `json:"outline,omitempty"`
	Card    string `json:"card,omitempty"`
	// Asked: this assistant message is the assistant's own question back (planQuestion); the
	// user's next message answers it, so it goes to the assistant without the position check.
	Asked bool `json:"asked,omitempty"`
}

type filmPlanState struct {
	Status         string  `json:"status"` // queued | processing | failed
	JobID          string  `json:"jobId"`
	ShotID         string  `json:"shotId,omitempty"`
	Target         string  `json:"target,omitempty"`
	FailureMessage *string `json:"failureMessage,omitempty"`
	// Phase is the director's current stage (film_director.go), shown while it plans.
	Phase string `json:"phase,omitempty"`
}

// LLM schema.
type filmPlanLine struct {
	Speaker  string  `json:"speaker"`
	Line     string  `json:"line"`
	Delivery string  `json:"delivery"`
	Emotion  string  `json:"emotion,omitempty"`
	At       float64 `json:"at,omitempty"`
}
type filmPlanShot struct {
	// fight: the director marked this shot's scene as a fight (never part of the JSON).
	fight bool
	// No is an existing shot's 1-based number (context only); Keep, in an answer, reuses that shot
	// unchanged so its video survives; Scene groups shots: a new scene number means a cut.
	No    int `json:"no,omitempty"`
	Keep  int `json:"keep,omitempty"`
	Scene int `json:"scene,omitempty"`
	// InScene is the shot's number inside its scene (operations mode context).
	InScene int `json:"shot,omitempty"`
	// Dubbed (context only): the shot's clip carries its voices as a separate dub track, so a
	// dialogue-only edit re-dubs the voices and keeps the video (filmVoiceOnly).
	Dubbed     bool           `json:"dubbed,omitempty"`
	Seconds    int            `json:"seconds"`
	Transition string         `json:"transition"`
	Characters []string       `json:"characters"`
	Location   string         `json:"location"`
	Props      []string       `json:"props"`
	Action     string         `json:"action"`
	Camera     string         `json:"camera"`
	Dialogue   []filmPlanLine `json:"dialogue"`
	Audio      string         `json:"audio"`
	Blocking   string         `json:"blocking,omitempty"`
	// Cuts: 2-8 shots inside one multi-shot clip (trailers, fights, montages).
	Cuts []filmPlanCut `json:"cuts,omitempty"`
}

// filmPlanCut is one shot of a multi-shot clip as the planner writes it.
type filmPlanCut struct {
	Camera string  `json:"camera"`
	Action string  `json:"action"`
	From   float64 `json:"from,omitempty"`
	To     float64 `json:"to,omitempty"`
	Same   bool    `json:"same,omitempty"`
}
type filmPlanElement struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Spec string `json:"spec"`
	// Subject (characters only): "human", "animal" or "creature".
	Subject string `json:"subject,omitempty"`
	// Voice is a preset voice id the planner picks for a new character.
	Voice string `json:"voice,omitempty"`
	// CurrentVoice (input only) is the voice the character already has, so an edit keeps its gender.
	CurrentVoice string `json:"currentVoice,omitempty"`
}
type filmPlanOutput struct {
	Reply    string `json:"reply"`
	Title    string `json:"title"`
	Logline  string `json:"logline"`
	Synopsis string `json:"synopsis"`
	Theme    string `json:"theme"`
	// Story engine (Thai): what drives the film, shown on the story step like the outline's.
	Want     string            `json:"want,omitempty"`
	Obstacle string            `json:"obstacle,omitempty"`
	Stakes   string            `json:"stakes,omitempty"`
	Turn     string            `json:"turn,omitempty"`
	Ending   string            `json:"ending,omitempty"`
	Elements []filmPlanElement `json:"elements"`
	Shots    []filmPlanShot    `json:"shots"`
	Shot     *filmPlanShot     `json:"shot"`
	// Scenes is the scene bible, one entry per scene number (film_scenes.go).
	Scenes []filmScene `json:"scenes"`
	// Intent "answer": the user asked or talked instead of asking for a change (film_chat.go).
	Intent string `json:"intent"`
	// Operations mode: a question instead of an edit, or the edit as operations.
	Question string       `json:"question"`
	Ops      []filmPlanOp `json:"ops"`
	// Finale is true when the user said this is the series' last episode (film_series.go).
	Finale *bool `json:"finale,omitempty"`
}

// filmPlanJob is the frozen input of a plan job.
type filmPlanJob struct {
	Prompt        string            `json:"prompt"`
	ShotID        string            `json:"shotId,omitempty"`
	ShotIndex     int               `json:"shotIndex"`
	TargetSeconds int               `json:"targetSeconds"`
	Style         string            `json:"style"`
	Filmed        bool              `json:"filmed"`
	Ratio         string            `json:"ratio"`
	Model         string            `json:"model"`
	Story         *filmStory        `json:"story,omitempty"`
	Elements      []filmPlanElement `json:"elements"`
	Shots         []filmPlanShot    `json:"shots"`
	// ShotIDs maps the context's shot numbers to stored shots, so "keep" survives later edits.
	ShotIDs []string      `json:"shotIds,omitempty"`
	History []filmMessage `json:"history"`
	// Mode "ops": an edit of an episode with shots, answered as operations on positions.
	Mode string `json:"mode,omitempty"`
	// Target is the timeline selection, e.g. "ฉาก 2 · ช็อต 1" or "ฉาก 2".
	Target string `json:"target,omitempty"`
	// Skills are the episode's chosen film skills, frozen when the job was queued.
	Skills []filmPlanSkill `json:"skills,omitempty"`
	// Outline (mode "plan" of an empty episode): the approved outline the shots follow.
	Outline string `json:"outline,omitempty"`
	// Scenes is the episode's scene bible when it matches the current shots.
	Scenes []filmScene `json:"scenes,omitempty"`
	// Series places the episode in its series: earlier episodes and the next one (film_series.go).
	Series *filmSeriesContext `json:"series,omitempty"`
}

// filmPlanModeOutline: the first request of an empty episode is answered with a story outline.
const filmPlanModeOutline = "outline"

// filmOutline is the assistant's outline of an empty episode, shown for approval before any shot.
type filmOutline struct {
	Intent     string `json:"intent"`
	Reply      string `json:"reply"`
	Question   string `json:"question"`
	Title      string `json:"title"`
	Logline    string `json:"logline"`
	World      string `json:"world"`
	Look       string `json:"look"`
	Characters []struct {
		Name string `json:"name"`
		Look string `json:"look"`
	} `json:"characters"`
	Scenes []struct {
		Title   string `json:"title"`
		Seconds int    `json:"seconds"`
		Beat    string `json:"beat"`
	} `json:"scenes"`
	KeyImages []string `json:"keyImages"`
	// Story engine (film_director.go): what drives the film, so its scenes read as one story.
	Want         string             `json:"want,omitempty"`
	Obstacle     string             `json:"obstacle,omitempty"`
	Stakes       string             `json:"stakes,omitempty"`
	Turn         string             `json:"turn,omitempty"`
	Ending       string             `json:"ending,omitempty"`
	OpeningImage string             `json:"openingImage,omitempty"`
	ClosingImage string             `json:"closingImage,omitempty"`
	Setups       []filmOutlineSetup `json:"setups,omitempty"`
	// Finale: the user said this is the series' last episode (film_series.go).
	Finale bool `json:"finale,omitempty"`
	// Story map (film_arc.go): the whole story from this episode on, how many beats this episode
	// tells, and whether the user asked for it all in one episode.
	Beats  []string `json:"beats,omitempty"`
	To     int      `json:"to,omitempty"`
	Single bool     `json:"single,omitempty"`
}

// filmOutlineSetup is something planted early that the ending pays off.
type filmOutlineSetup struct {
	Plant  string `json:"plant"`
	Payoff string `json:"payoff"`
}

// text is the outline as the chat shows it.
func (o *filmOutline) text() string {
	var b strings.Builder
	if o.Title != "" {
		fmt.Fprintf(&b, "โครงเรื่อง: %s\n", o.Title)
	}
	if o.Logline != "" {
		fmt.Fprintf(&b, "%s\n", o.Logline)
	}
	if o.Want != "" || o.Obstacle != "" || o.Stakes != "" {
		b.WriteString("\nแกนเรื่อง\n")
		for _, l := range [][2]string{{"ต้องการ", o.Want}, {"อุปสรรค", o.Obstacle}, {"เดิมพัน", o.Stakes}, {"จุดหักมุม", o.Turn}, {"ตอนจบ", o.Ending}} {
			if l[1] != "" {
				fmt.Fprintf(&b, "• %s: %s\n", l[0], l[1])
			}
		}
	}
	if len(o.Characters) > 0 {
		b.WriteString("\nตัวละคร\n")
		for _, ch := range o.Characters {
			fmt.Fprintf(&b, "• %s — %s\n", ch.Name, ch.Look)
		}
	}
	if o.World != "" {
		fmt.Fprintf(&b, "\nโลกของเรื่อง: %s\n", o.World)
	}
	if o.Look != "" {
		fmt.Fprintf(&b, "โทนภาพ: %s\n", o.Look)
	}
	if len(o.Scenes) > 0 {
		b.WriteString("\nลำดับฉาก\n")
		for i, sc := range o.Scenes {
			fmt.Fprintf(&b, "%d. %s (%d วิ) — %s\n", i+1, sc.Title, sc.Seconds, sc.Beat)
		}
	}
	if o.OpeningImage != "" || o.ClosingImage != "" {
		fmt.Fprintf(&b, "\nภาพเปิด: %s\nภาพปิด: %s\n", o.OpeningImage, o.ClosingImage)
	}
	if len(o.Setups) > 0 {
		b.WriteString("\nปูไว้ → เก็บตอนจบ\n")
		for _, st := range o.Setups {
			fmt.Fprintf(&b, "• %s → %s\n", st.Plant, st.Payoff)
		}
	}
	if len(o.KeyImages) > 0 {
		b.WriteString("\nภาพจำ\n")
		for _, k := range o.KeyImages {
			fmt.Fprintf(&b, "• %s\n", k)
		}
	}
	// The story map comes last: the story's synopsis is clipped from this text.
	b.WriteString(filmArcOf(o).arcText())
	return strings.TrimSpace(b.String())
}

// filmRawJSON passes stored JSON through ("" = absent).
func filmRawJSON(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

// filmHistoryText is the conversation as the assistant reads it: outline cards in text form.
func filmHistoryText(history []filmMessage) []filmMessage {
	out := make([]filmMessage, len(history))
	for i, m := range history {
		out[i] = m
		if m.Card != "" {
			var o filmOutline
			if json.Unmarshal([]byte(m.Card), &o) == nil {
				out[i].Text = m.Text + "\n" + o.text()
			}
			out[i].Card = ""
		}
	}
	return out
}

// filmOutlinePrompt asks for a detailed outline of an empty episode, expanding a short idea.
func filmOutlinePrompt(in *filmPlanJob) string {
	ctx, _ := json.Marshal(struct {
		Outline  json.RawMessage   `json:"currentOutline,omitempty"`
		Elements []filmPlanElement `json:"existingElements"`
		History  []filmMessage     `json:"conversation"`
	}{filmRawJSON(in.Outline), in.Elements, filmHistoryText(in.History)})
	style := directorStyleTerms[in.Style]
	if style == "" {
		style = in.Style
	}
	var b strings.Builder
	b.WriteString("You are a film director and screenwriter developing a short film before it is broken into shots.\n")
	b.WriteString(filmChatRule)
	fmt.Fprintf(&b, "Visual style: %s. Aspect ratio %s. Total length: exactly %d seconds.\n", style, in.Ratio, in.TargetSeconds)
	b.WriteString(`Task: turn the user's idea into a detailed, concrete outline. The idea may be one short line: treat it as a seed, not a limit. Invent specific, vivid details the user did not give: who the characters are (names that fit the world, age, face, build, costume with colors and materials, one distinctive mark, what they want), the era and place with their textures, the visual tone (light, color, weather), the conflict and a turn, and the 2-3 images the audience will remember. Never fall back on generic settings or stock characters. Keep everything the user did say, exactly: what this episode cannot hold stays in the story map for later episodes (never crammed in, never dropped). If there is a currentOutline and the user asks for changes, return the whole revised outline with only those changes.
Scenes: split the film into scenes whose seconds add up to exactly the total; each scene is one moment in one place, 4-20 seconds for a short film, with one beat that moves the story (what happens, what changes).
` + filmStoryCraft + "\n" + filmStoryScale(in.TargetSeconds) + `
Only if the idea is too unclear to outline at all (for example a single unrelated word), return "question" (Thai, one short question offering 2-3 concrete directions) and leave the rest empty.
` + filmArcText(in) + filmSeriesText(in))
	if filmActionStory(in) {
		b.WriteString("Only for scenes that are real fights or chases, these rules shape the scenes and their seconds; write each fight in a scene's beat as its blows, in order, with who does what to whom and what breaks:\n" + filmActionRules)
	}
	b.WriteString(filmSkillsText(in.Skills))
	b.WriteString(`Write everything in Thai. Return exactly JSON: {"intent":"outline or answer","reply":"Thai, one short sentence","question":"","title":"","logline":"one or two sentences","world":"era, place and their textures","look":"light, color, weather, camera feel","characters":[{"name":"","look":"face, build, costume with colors, distinctive mark, what they want"}],"want":"what the protagonist wants and pursues on screen","obstacle":"who or what blocks it","stakes":"what is lost if they fail","turn":"the choice or discovery that changes the pressure","ending":"how the ending answers the opening pressure","openingImage":"","closingImage":"echoes or reverses the opening image","setups":[{"plant":"a prop, line or gesture shown in an early scene's beat","payoff":"how a later scene's beat uses it"}],"scenes":[{"title":"","seconds":10,"beat":"what the camera sees happen, in order: who wants what, what resists, what changes"}],"keyImages":["images that appear in the scenes, 1-3"],"beats":["Thai, the whole story from this episode on, one on-screen beat each"],"to":3,"single":false,"finale":false}` + "\n")
	fmt.Fprintf(&b, "Context: %s\n", ctx)
	fmt.Fprintf(&b, "User request: %s\n", in.Prompt)
	return b.String()
}

func filmAddMessage(d *filmDocument, m filmMessage) {
	d.Messages = append(d.Messages, m)
	if n := len(d.Messages); n > filmMessagesMax {
		d.Messages = append([]filmMessage(nil), d.Messages[n-filmMessagesMax:]...)
	}
}

func filmPlanActive(p *filmPlanState) bool {
	return p != nil && (p.Status == "queued" || p.Status == "processing")
}

// filmPlanShotOf describes a stored shot by element names, as the LLM sees it.
func filmPlanShotOf(sh *filmShot, byID map[string]*models.FilmElement) filmPlanShot {
	name := func(id string) string {
		if el, ok := byID[id]; ok {
			return el.Name
		}
		return ""
	}
	out := filmPlanShot{Seconds: sh.Seconds, Transition: sh.Transition, Location: name(sh.LocationID), Action: sh.Action, Camera: sh.Camera, Audio: sh.Audio, Blocking: sh.Blocking, Characters: []string{}, Props: []string{}, Dialogue: []filmPlanLine{}}
	out.Dubbed = sh.Video != nil && sh.Video.Status == "succeeded" && filmVoiceOnly(sh.Video)
	for _, c := range sh.Cuts {
		out.Cuts = append(out.Cuts, filmPlanCut{Camera: c.Camera, Action: c.Action, From: c.From, To: c.To, Same: c.Same})
	}
	for _, id := range sh.CharacterIDs {
		out.Characters = append(out.Characters, name(id))
	}
	for _, id := range sh.PropIDs {
		out.Props = append(out.Props, name(id))
	}
	for _, l := range sh.Dialogue {
		out.Dialogue = append(out.Dialogue, filmPlanLine{Speaker: name(l.SpeakerID), Line: l.Line, Delivery: l.Delivery, Emotion: l.Emotion, At: l.At})
	}
	return out
}

func filmShotRequest(sh *filmShot) req.FilmShotRequest {
	lines := []req.FilmLineRequest{}
	for _, l := range sh.Dialogue {
		lines = append(lines, req.FilmLineRequest{SpeakerID: l.SpeakerID, Line: l.Line, Delivery: l.Delivery, Emotion: l.Emotion, At: l.At})
	}
	return req.FilmShotRequest{ID: sh.ID, Seconds: sh.Seconds, Transition: sh.Transition, CharacterIDs: append([]string{}, sh.CharacterIDs...), LocationID: sh.LocationID, PropIDs: append([]string{}, sh.PropIDs...), Action: sh.Action, Camera: sh.Camera, Dialogue: lines, Audio: sh.Audio, Blocking: sh.Blocking, Cuts: filmCutRequests(sh.Cuts), TrimIn: sh.TrimIn, TrimOut: sh.TrimOut, LineAt: append([]float64(nil), sh.LineAt...), Blend: sh.Blend, BlendSeconds: sh.BlendSeconds}
}

func (f *FilmFacade) RequestPlan(c context.Context, projectID, user string, in req.FilmPlanRequest) (dto.FilmEpisode, error) {
	if !filmUUID(projectID) {
		return dto.FilmEpisode{}, ErrFilmNotFound
	}
	if !filmUUID(in.IdempotencyKey) {
		return dto.FilmEpisode{}, directorInvalid("idempotencyKey")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if !filmBound(prompt, 1, filmPromptMax) {
		return dto.FilmEpisode{}, directorInvalid("prompt")
	}
	if in.TargetSeconds != 0 && (in.TargetSeconds < filmTargetMin || in.TargetSeconds > filmTargetMax) {
		return dto.FilmEpisode{}, directorInvalid("targetSeconds")
	}
	if in.Scope != "" && in.Scope != "shot" && in.Scope != "scene" || in.Scope != "" && in.ShotID == "" {
		return dto.FilmEpisode{}, directorInvalid("scope")
	}
	if f.options.Analyzer == nil || f.options.AnalysisModel == "" {
		return dto.FilmEpisode{}, &DirectorError{Status: 503, Code: "PLAN_UNAVAILABLE", Message: "ระบบวางเรื่องยังไม่พร้อมใช้งาน"}
	}
	hash := storyHash(struct {
		Action, Project string
		Input           req.FilmPlanRequest
	}{"film-plan", projectID, in})
	// Earlier episodes are read before the episode is locked; the plan job freezes them.
	series := f.seriesContext(c, projectID, user)
	_, e := f.store.ChangeEpisode(c, projectID, user, in.IdempotencyKey, hash, func(ep *models.FilmEpisode, _ *models.DirectorProject, s *models.DirectorSeries, elements []models.FilmElement) ([]models.FilmJob, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if filmPlanActive(d.Plan) {
			return nil, &DirectorError{Status: 409, Code: "PLAN_BUSY", Message: "ผู้ช่วยกำลังวางเรื่องอยู่ กรุณารอสักครู่"}
		}
		byID := filmElementMap(elements)
		// With shots, every edit names a position (phase 6): ask back now, free, when it does not.
		if len(d.Shots) > 0 {
			return f.queueOpsPlan(&d, ep, s, elements, in, prompt, series)
		}
		index := -1
		if in.ShotID != "" {
			i, sh := filmFindShot(&d, in.ShotID)
			if sh == nil {
				return nil, ErrFilmNotFound
			}
			if filmActive(sh.Video) {
				return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "ช็อตนี้กำลังสร้างวิดีโอ กรุณารอให้เสร็จก่อนแก้"}
			}
			index = i
		} else {
			for i := range d.Shots {
				if filmActive(d.Shots[i].Video) {
					return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "มีช็อตกำลังสร้างวิดีโอ กรุณารอให้เสร็จก่อนวางเรื่องใหม่"}
				}
			}
		}
		target := in.TargetSeconds
		if target == 0 {
			target = d.TargetSeconds
		}
		if target == 0 {
			target = filmTargetDefault
		}
		snap := filmPlanJob{Prompt: prompt, ShotID: in.ShotID, ShotIndex: index, TargetSeconds: target, Style: s.Style, Filmed: filmFilmed(s.Style), Ratio: s.AspectRatio, Model: f.options.AnalysisModel, Story: d.Story, Scenes: filmAlignedScenes(&d), Skills: filmPlanSkills(&d), Elements: []filmPlanElement{}, Shots: []filmPlanShot{}, Series: series}
		for i := range elements {
			snap.Elements = append(snap.Elements, filmPlanElement{Kind: elements[i].Kind, Name: elements[i].Name, Spec: elements[i].Spec, Subject: filmSubjectOf(&elements[i]), CurrentVoice: filmPlanCurrentVoice(&elements[i])})
		}
		scene := 0
		for i := range d.Shots {
			if i == 0 || d.Shots[i].Transition == "cut" {
				scene++
			}
			p := filmPlanShotOf(&d.Shots[i], byID)
			p.No, p.Scene = i+1, scene
			snap.Shots = append(snap.Shots, p)
			snap.ShotIDs = append(snap.ShotIDs, d.Shots[i].ID)
		}
		history := d.Messages
		if len(history) > filmPlanHistoryTurns {
			history = history[len(history)-filmPlanHistoryTurns:]
		}
		snap.History = append([]filmMessage{}, history...)
		raw, e := json.Marshal(snap)
		if e != nil {
			return nil, e
		}
		cost := f.options.PlanPoints
		if in.ShotID != "" {
			cost = max(1, (f.options.PlanPoints+3)/4)
		}
		if len(d.Shots) == 0 && in.ShotID == "" {
			if in.UseOutline && d.Outline != "" {
				// Shots from the approved outline, at the plan price.
				snap.Outline = d.Outline
			} else {
				// An empty episode starts with an outline to approve (a quarter of the plan price);
				// a later message revises the current outline.
				snap.Mode = filmPlanModeOutline
				snap.Outline = d.Outline
				cost = max(1, (f.options.PlanPoints+3)/4)
			}
			if raw, e = json.Marshal(snap); e != nil {
				return nil, e
			}
		}
		jobID := uuid.New()
		filmAddMessage(&d, filmMessage{Role: "user", Text: prompt, ShotID: in.ShotID, At: time.Now().UTC()})
		d.Plan = &filmPlanState{Status: "queued", JobID: jobID.String(), ShotID: in.ShotID}
		if in.ShotID == "" {
			d.TargetSeconds = target
		}
		if e = filmEncode(ep, &d); e != nil {
			return nil, e
		}
		project := ep.ProjectID
		return []models.FilmJob{{ID: jobID, SeriesID: s.ID, ProjectID: &project, Kind: "plan", TargetID: "plan:" + projectID, Snapshot: raw, Cost: cost}}, nil
	})
	if e != nil {
		return dto.FilmEpisode{}, e
	}
	return f.GetEpisode(c, projectID, user)
}

const filmPlanRules = `Rules:
- A short request is a seed, not a limit: invent specific, vivid details the user did not give (names that fit the world, era and place with their textures, costumes with colors and materials, light and weather, a conflict and a turn, a memorable image per scene). Never fall back on generic places, stock characters or vague actions; keep everything the user did say exactly, except that when the approved outline has a story map, this episode tells only its beats up to "to" and the later beats stay for later episodes.
- Write title, logline, synopsis, theme and reply in Thai. Dialogue lines are natural spoken Thai. Everything else (spec, action, camera, audio, delivery) is English.
- Elements are every recurring character, location and important prop. Each has a short Thai name (used as @name for characters and #name for locations) and a detailed English visual spec: every character has "subject": "human" for a person, "animal" for a real animal (a cat, a dog, a bird...), "creature" for a dragon, robot, monster or other non-human being; a human spec gives age, gender, build, face, hair, outfit with exact colors and materials, and accessories; an animal or creature spec opens with what it is (species and breed, never a person or a costume), then size and build, fur, feather, scale or skin colors and markings, eyes, and any collar or accessory; every costume, weapon and tool is of the story's own time and place, named by its period cut and material (ancient China: layered hemp robes with a sash, cloth leg wraps, a cloth face wrap, a straight steel sword; never a modern jacket, tactical mask, zip or boots with laces) unless the story itself mixes times; locations give architecture, layout, time of day, weather and light; props give the exact real-world structure. Never mention an art style or medium in a spec. Reuse existing elements by their exact name; add new ones only when needed. Do not create a prop for anything a character already wears or carries in its spec (such as a character's own sword); create a prop only for an object that is handed over, shown on its own, or shared by several characters.
- Shots: "action" is beat-by-beat motion in 40-120 English words naming characters by their element names; "camera" states shot size, angle and movement; list every visible character in "characters" (at most 10) and place them clearly; show at most two faces clearly and never stage faces touching; dialogue speakers must be listed in the shot's characters; "audio" lists sound effects, ambience and music mood.
- Think in scenes and shots like a film editor. A scene is one moment in one location, told in 1-5 shots; every shot is its own generated clip of 6-10 seconds and holds a run of 3-5 camera setups (see the editing style). Give every shot a "scene" number (1, 2, 3...). Every later shot of the same scene has "transition": "angle" (a hard cut to a new camera angle of the same moment, picking the action up where the previous shot left it) or "transition": "continue" (it starts exactly on the previous shot's last frame with the same camera and the same place, so the motion runs on with no cut). Use "continue" when one unbroken movement is longer than one clip and a cut would break it: following a character walking or running through a doorway, down a corridor or into the next room of the same location; a tracking or crane move that keeps travelling; a chase, a fall or a dance phrase that is still in motion when the clip ends; one long take the user asks for (a long take is a static camera that lets the acting run, unless they ask for a moving one). Its action picks up the exact pose, position and motion of the previous shot's last moment, and its camera keeps the same direction of travel. Use "angle" for everything else: a new beat, a reaction, a conversation, an insert, any change of framing. Never "continue" into another location, after a still ending, or more than 3 shots in a row. Never put two setups of the same framing in a row, and open an "angle" shot on another framing than the one the previous shot ended on. A new setup really moves the camera: another side of the place, another height or another distance. Characters face each other or the action, three-quarter or in profile, never all lined up facing the lens like a poster. Each shot must add a new story beat; never write two near-identical shots.
- Cast: every person or group who acts, fights, speaks or is acted upon on screen is listed in "characters"; never describe an off-screen attacker, opponent or crowd. Inside a scene, everyone visible at the end of a shot is still listed in the next shot unless the action shows them leave. A crowd that must be seen (villagers, an army) is its own character element.
- Dialogue timing: every dialogue line gets "at", the second (0.1 steps, from the shot's start) when its first word is spoken, inside the timeline segment where that segment's action has the speaker say it; leave at least 0.4 s before the first line, and start each next line after the previous one ends (Thai is spoken at about 8 characters per second, plus a short breath). The voice is placed exactly there and the picture moves the speaker's lips at the same seconds.
- Dialogue emotion: every dialogue line gets "emotion", one of: %EMOTIONS%. Choose it from this shot's action, the scene's moment and the words themselves, never from the character alone: the same character whispers comfort in one scene and shouts a battle cry in the next. "delivery" adds the detail in English (pace, breath, volume, who they speak to).
- Voices: every new character element gets "voice", the id of the preset voice that best fits its gender, age and personality. Presets: %VOICES%.
- Props: an object a character holds stays in the same hands for the rest of the scene and is listed in every shot where it is visible; "action" and "blocking" say which hand holds it ("the umbrella in her right hand"), and the other hand does everything else; never give one hand two jobs: an action that needs both hands (knocking while holding a bag and an umbrella, opening a box) first shows the object put down, tucked under an arm, rested on a shoulder or handed over; a boat sits in water, a ladder leans on a wall, and every object obeys real physics.
- Action: one clear action per setup that a real stunt performer could do in its seconds; no superhuman leaps or acrobatics.
` + filmEditingRules + filmSidesRule + filmPlaceRules + filmCameraRules + `
- Blocking ("blocking" field, English, every shot with characters): for each visible character "@name: room place anchored to a fixed part of the location (by the window, behind the counter, at the round table in the middle), frame side (screen-left / screen-right / center, foreground or background), posture (seated at ..., standing by ..., leaning on ...), facing (toward screen-right, toward @other, toward the window)". Inside a scene keep one camera side of the action (180-degree rule): a character who is screen-left stays screen-left in every shot of the scene, also in over-the-shoulder reverses, and nobody changes posture (sits, stands, walks) unless that shot's action shows it; the next shot's blocking starts from where the last one ended. Room places never change inside a scene unless that shot's action shows the person walking there; repeat each person's room place word for word in every shot of the scene. A new scene states the new blocking in full.
- Timeline and lines: a spoken line plays inside one setup long enough for it (the dialogue limit counts that setup's seconds), whose action names the speaker saying it; it may run on over the next setup only when that one shows the listener, or the speaker from behind. "same": true continues the previous setup's camera with no cut: use it only for a second beat that must be seen from the same place without interruption. For a trailer or a montage up to 8 setups per clip are allowed.
- Fights: tell a fight as exchanges cut from several angles, never one long take of two fighters. Each setup is one or two moves at real speed: wind-up, strike, contact or block, reaction, with weight (feet planted, hips turn, recoil, cloth and hair following through). Cut in the middle of a move, never after a held pose. Show the strike, then the reaction from a new angle in the next setup; add inserts of the blade, hands and feet. Never write a held sword-lock, a slow-motion swing, two fighters gliding or sliding toward each other, or a standoff longer than 2 seconds.
- Story order: shots and cuts follow story time; a jump back is a flashback only when its action says "flashback". When a flashback or a time jump shows a person years younger or older, that age is its own character element (its own name, spec with that age, hair and clothes of that time), used in those shots instead of the present one. A character who dies, faints, is taken or leaves never speaks or acts in a later shot of the present: last words come before the death, in the same or an earlier shot. Every cut must make sense right after the one before it: the viewer always knows who is where and why.
- Every attack has its target: in the same cut or the very next one the attacked character is on the side the attacker faces and reacts (blocks, dodges, is hit, falls back). Never cut from a strike or a leap to a target who stands still somewhere else, and never end a fight on an attack with no visible result.
- Spoken lines must be understood: the speaker's face is seen in a medium close-up or closer, three-quarter, head up, saying the line in a clear, firm voice at normal or strong volume; never whispered, breathy, mumbled, through clenched teeth or with the head bowed. Keep each line short and give it its own setup.
- Sound is real: weapons and impacts are dry, physical foley (steel ring, a blade cutting air, cloth whoosh, footsteps on wood or stone); never synthetic, electronic, laser-like, metallic-echo or cartoon clangs.
- Speed: every shot plays in real time. Write "slow motion" (or a speed ramp, time-lapse) in a shot's action only when the user or a chosen skill asks for it; a climax is played at real speed like everything else. Give every shot enough beats at real speed to fill its seconds, so nothing is stretched. Real time needs no words: never write "no slow motion" or "real-time speed" in a shot (the system adds it); and avoid "slowly" for people's movements unless the moment needs it.
- Every shot is 4 to 15 seconds; only when the user asks for a longer shot, up to 30 seconds (Seedance 2.5 makes up to 30 s, Seedance 2.0 up to 15 s).
- You only write the plan. You cannot render images or video: if the user asks for a video or draft, plan or edit the shots and say in the reply that they can press the draft button for those shots.`

// filmCinemaRules make filmed (realistic/cinematic) plans read like a real movie: lens, focus,
// composition, eyeline, motivated light and coverage in every shot, and none of the generated clichés.
const filmCinemaRules = `
- Cinematography (this is a live-action movie): every "camera" names shot size, lens (24, 35, 50 or 85 mm), what is in sharp focus with a shallow depth of field, and that the camera is static (see the camera rules for the only exceptions). Every "action" starts with the composition: where the subject sits in frame (left or right third, never dead centre), what soft foreground element partly frames it (a shoulder, door frame, glass, plant, screen edge), where each person looks (at another person or an object off-camera; never into the lens), and the single motivated light source and its direction (window daylight, a desk lamp, overcast sky, fluorescent office light). Then one small, restrained physical task (typing, sipping, rubbing eyes, turning a cup) instead of posing. A live-action "action" may run to 160 words to hold all this.
- Close-ups are filmed, not posed: never a centred, frontal head-and-shoulders portrait in front of a scenic backdrop. The face sits on a third in three-quarter or profile, the eyes are on someone or something off-frame, a soft foreground (a shoulder, rain, smoke, a branch, a door edge) crosses the frame, the background is mostly out of focus, and the scene's own light falls on the face from the side. Prefer catching the character in the middle of a small action (wiping rain, tightening a grip, breathing out) over a still stare or a smirk at the lens.
- Camera angle: never square-on. Place the camera 30-60 degrees off the subject's face line (three-quarter or profile), as if standing beside the other person or object they face; a person looking at a screen is seen from beside or behind the screen's edge, not from inside it. Vary height a little (slightly above or below eye level). Two people at once: one in three-quarter profile, the other in profile or over the shoulder, never both facing the lens. No frontal, centered, eye-level "portrait" framing.
- Faces stay the same actor: every human character spec opens with nationality/ethnicity that fits the story's place (an ancient Chinese wuxia story: Chinese; a story in Thailand: Thai; never default to Thai), apparent age, then a precise face (face shape, eyes, eyebrows, nose, lips, skin tone, hair cut and colour, facial hair) and one distinctive mark (a mole, scar, ear piercing, glasses). Write age-appropriate detail so a 30-year-old never reads as a teenager.
- Dialogue on screen like a real film: a line is most convincing when the speaker's mouth is not the subject. Prefer the listener's reaction, the speaker seen from behind or in profile, an over-the-shoulder shot from behind the speaker, or the speaker small in frame; keep at most one line per shot in a close, frontal view of the speaker's mouth.
- Speakers are set before they speak: the dub starts about half a second into the shot, so a speaking character is already in frame and in position at the start of the shot. Never write an entrance, a walk-in, a turn toward camera, eating, drinking, laughing or kissing for a character while their line plays; put such business after the line or in another shot. A speaker who is the out-of-focus foreground shoulder or seen from behind keeps their back to camera for the whole shot (say so in "action"). "delivery" stays conversational (low or medium volume) unless the moment truly needs a shout.
- An over-the-shoulder shot needs the foreground person: list that character in "characters" and say whose shoulder fills the foreground.
- Coverage: tell a conversation in singles and over-the-shoulder reverses, and add inserts (hands, a screen, an object) between them; avoid one wide shot holding a whole exchange. Wide shots are for openings and isolation beats.
- Real world, not a render: locations and wardrobe are ordinary, specific and lived-in (t-shirts, hoodies, lanyards, cluttered desks, worn furniture). Avoid generated clichés unless the user asks: exposed brick with Edison bulbs, wet neon streets, glass skyscraper panoramas at sunset, floating holograms or formulas, everyone in tailored suits, symmetrical one-point-perspective rooms, a tiny figure alone in an empty city.
- Trailers: when the user asks for a trailer or teaser, cut like a theatrical trailer: many short setups (1-2 s) inside each clip, each short line in its own close-up setup, three acts (the world and the wound, rising conflict, the fastest climax) and a slower beat after the climax.
- Sound: every "audio" names the room tone or ambience of the place (HVAC hum, distant traffic, restaurant murmur) besides any effects.`

// filmAnimeRules make anime plans read like a theatrical anime film: layered depth,
// motivated rim light and continuous motion, instead of posed key visuals.
const filmAnimeRules = `
- Anime cinematography (this is a theatrical anime film, not a slideshow of illustrations): every "camera" names shot size and angle on a static camera (see the camera rules for the only exceptions) and composes in layered depth: a foreground element (leaves, a railing, sparks, rain) crosses close to the lens, the characters sit in the middle, the painted background lies behind. The camera holds still, so something in frame always moves.
- Light in anime: every "action" names one motivated key light and its color (lantern, moonlight, fire, a glowing technique) and a bright rim light outlining the characters against a darker background; bokeh lights or drifting particles in the background add depth.
- Motion in anime: characters are never posed and frozen. Every shot has continuous motion: a turn, a step, breathing, hair and clothing moving in the wind or with the action. A fight shows fast readable moves with anticipation, impact frames and follow-through, plus effects animation (light trails along a blade, sparks on impact, glowing water or fire).
- Anime action timing: write each move as anticipation, action, follow-through in order (a crouch and wind-up, the dash or strike, hair, cloth and armor whipping past the end of the move), with a short hit-stop on impact. A dash, run or leap really covers ground: the character crosses the frame, or a tracking camera follows them while the background streaks past; never a body frozen in one pose sliding over the set. One move and its effect per shot; put the aftermath (explosion, debris, a second character's reaction) in the next shot instead of cramming it in.
- Anime depth: every anime "camera" lists its layers, what passes in the foreground, what sits in the middle ground and what is in the far background; a camera that is allowed to move always shows parallax between them. Something in the background keeps moving too (rain, drifting embers, smoke, clouds, flickering light).
- Blocking agrees with the action: a character who follows, guards or stands behind another is placed behind them in "blocking" (further from camera, same facing), never in front of them or in the path of their attack; only the target of an attack stands in its path.`

// filmStyleRules adds the rules of one art style to a plan prompt.
func filmStyleRules(style string) string {
	if style == "anime" {
		return filmAnimeRules
	}
	return ""
}

// filmPlanRulesText is filmPlanRules with the preset voice list filled in; filmed plans add the
// cinematography rules.
func filmPlanRulesText(filmed ...bool) string {
	labels := make([]string, 0, len(voiceEmotions))
	for _, e := range voiceEmotions {
		labels = append(labels, e.Label)
	}
	rules := strings.NewReplacer("%VOICES%", filmPlanVoiceGuide(), "%EMOTIONS%", strings.Join(labels, ", ")).Replace(filmPlanRules)
	rules += filmSceneRules + filmDialogueRule
	if len(filmed) > 0 && filmed[0] {
		rules += filmCinemaRules
	}
	return rules
}

func filmPlanPrompt(in *filmPlanJob) string {
	ctx, _ := json.Marshal(struct {
		Story    *filmStory        `json:"story,omitempty"`
		Scenes   []filmScene       `json:"scenes,omitempty"`
		Elements []filmPlanElement `json:"elements"`
		Shots    []filmPlanShot    `json:"shots"`
		History  []filmMessage     `json:"conversation"`
	}{in.Story, in.Scenes, in.Elements, in.Shots, in.History})
	style := directorStyleTerms[in.Style]
	if style == "" {
		style = in.Style
	}
	var b strings.Builder
	b.WriteString("You are a film director and screenwriter. The episode is generated shot by shot by a reference-to-video AI model that receives each element's reference image, so every shot must be self-contained and consistent.\n")
	fmt.Fprintf(&b, "Visual style: %s. Aspect ratio %s.\n", style, in.Ratio)
	b.WriteString(filmSeriesText(in))
	shotJSON := filmShotJSON
	if in.ShotID == "" && len(in.Shots) > 0 {
		b.WriteString("Task: edit the existing episode following the user's request (add, remove, reorder, split or change shots or scenes). Return the complete new ordered shot list. For every existing shot that stays exactly as it is, return only {\"keep\": its no, \"scene\": n} so its finished video is kept; write a full shot only for new or changed shots. Change only what the request needs. Keep shot seconds unless asked; the total length may change. Only if the user clearly asks to start over, return all new shots. If the user names a total length, the sum of all shot seconds (kept shots included) must equal it exactly: add the seconds up before answering.\n")
		total := 0
		for _, sh := range in.Shots {
			total += sh.Seconds
		}
		fmt.Fprintf(&b, "The episode is currently %d seconds long in %d shots.\n", total, len(in.Shots))
		b.WriteString(filmPlanRulesFor(in, filmActionStory(in)))
		b.WriteString(`Return exactly JSON: {"reply":"Thai, 1-3 sentences telling the user what you changed","title":"Thai, only if the story changed","logline":"","synopsis":"","theme":"","finale":false,"elements":[{"kind":"character|location|prop","name":"Thai","spec":"English, <=600 chars","subject":"human|animal|creature, characters only","voice":"preset id, characters only"}],"scenes":[{"title":"Thai","goal":"Thai","time":"English","layout":"English","state":"English","ends":"English","want":"Thai","obstacle":"Thai","turn":"Thai","knows":"Thai","identity":"English or empty"}],"shots":[{"keep":1,"scene":1},` + shotJSON + `]}` + "\n")
	} else if in.ShotID == "" {
		if in.Outline != "" {
			fmt.Fprintf(&b, "The user approved this outline (JSON). Follow it exactly: the same title, characters with these looks, world, visual tone and scenes in this order with these seconds; break every scene beat into its shots and keep the key images. Outline: %s\n", in.Outline)
			b.WriteString(filmArcFollow(in))
		}
		fmt.Fprintf(&b, "Task: plan the whole episode from the user's request. Total length must be exactly %d seconds (the sum of all shot seconds), so plan about %d shots (clips) of 6-10 seconds each, every one cut into 3-5 static setups of 1.5-3 seconds, grouped into scenes; never pad: a setup where nothing happens is left out.\n", in.TargetSeconds, filmPlanShotCount(in.TargetSeconds))
		b.WriteString(filmStoryScale(in.TargetSeconds))
		b.WriteString(filmPlanRulesFor(in, filmActionStory(in)))
		b.WriteString(`Return exactly JSON: {"reply":"Thai, 1-3 sentences telling the user what you made","title":"Thai","logline":"Thai","synopsis":"Thai, <=800 chars","theme":"Thai","finale":false,"elements":[{"kind":"character|location|prop","name":"Thai","spec":"English, <=600 chars","subject":"human|animal|creature, characters only","voice":"preset id, characters only"}],"scenes":[{"title":"Thai","goal":"Thai","time":"English","layout":"English","state":"English","ends":"English","want":"Thai","obstacle":"Thai","turn":"Thai","knows":"Thai","identity":"English or empty"}],"shots":[` + shotJSON + `]}` + "\n")
	} else {
		fmt.Fprintf(&b, "Task: rewrite only shot number %d (1-based) following the user's instruction. Keep its seconds unless asked. Use only existing elements, plus new ones in \"elements\" if the instruction needs them. Keep continuity with the neighboring shots.\n", in.ShotIndex+1)
		b.WriteString(filmPlanRulesFor(in, filmActionStory(in)))
		b.WriteString(`Return exactly JSON: {"reply":"Thai, 1-2 sentences","elements":[],"shot":{"transition":"cut|angle|continue","seconds":6,"characters":["names"],"location":"name","props":["names"],"blocking":"English","action":"English","camera":"English","cuts":[{"from":0,"to":2,"same":false,"camera":"English","action":"English"},{"from":2,"to":3.5,"same":false,"camera":"English","action":"English"},{"from":3.5,"to":6,"same":false,"camera":"English","action":"English"}],"dialogue":[{"speaker":"name","at":1.0,"line":"Thai","emotion":"one listed emotion","delivery":"English"}],"audio":"English"}}` + "\n")
	}
	fmt.Fprintf(&b, "Current episode data: %s\n", ctx)
	fmt.Fprintf(&b, "User request: %s\n", in.Prompt)
	return b.String()
}

// filmPlanCuts keeps the planner's cuts that have an action, clipped to the limits; a single cut
// is just a shot, so it is dropped.
func filmPlanCuts(in []filmPlanCut) []req.FilmCutRequest {
	out := []req.FilmCutRequest{}
	for _, c := range in {
		action := directorClipRunes(strings.TrimSpace(c.Action), filmCutActionMax)
		if action == "" || len(out) == filmMaxCuts {
			continue
		}
		out = append(out, req.FilmCutRequest{Camera: directorClipRunes(strings.TrimSpace(c.Camera), filmCutCameraMax), Action: action, From: c.From, To: c.To, Same: c.Same && len(out) > 0})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// filmPlanShotCount suggests how many clips fill a target length at about 8 seconds per clip; each
// clip holds several camera setups (filmEditingRules).
func filmPlanShotCount(target int) int {
	return min(max((target+6)/8, 1), filmMaxShots)
}

// filmElementName drops the @/# markers the planner sometimes copies from the prompt into names.
func filmElementName(name string) string {
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(name), "@#＠＃"))
}

// filmBalanceSeconds clamps every shot to 4-15 s (filmPlanMaxSeconds) and moves the total to target one second at a time.
// It returns the shots, without those that cannot fit even at 4 s each (a 10 s film holds two).
func filmBalanceSeconds(shots []req.FilmShotRequest, target int) []req.FilmShotRequest {
	if fit := max(1, target/filmMinSeconds); len(shots) > fit {
		shots = shots[:fit]
	}
	sum := 0
	for i := range shots {
		shots[i].Seconds = min(max(shots[i].Seconds, filmMinSeconds), filmPlanMaxSeconds)
		sum += shots[i].Seconds
	}
	for diff := target - sum; diff != 0; {
		moved := false
		for i := range shots {
			if diff > 0 && shots[i].Seconds < filmPlanMaxSeconds {
				shots[i].Seconds++
				diff--
				moved = true
			} else if diff < 0 && shots[i].Seconds > filmMinSeconds {
				shots[i].Seconds--
				diff++
				moved = true
			}
			if diff == 0 {
				break
			}
		}
		if !moved {
			break
		}
	}
	return shots
}

// filmResolveShot turns an LLM shot into a valid request, dropping references it cannot resolve.
func filmResolveShot(p filmPlanShot, prevLocation string, first bool, resolve func(kind, name string) string) req.FilmShotRequest {
	filmTagShot(&p)
	out := req.FilmShotRequest{Seconds: p.Seconds, Transition: "cut", CharacterIDs: []string{}, PropIDs: []string{}, Dialogue: []req.FilmLineRequest{}}
	seen := map[string]bool{}
	out.LocationID = resolve("location", p.Location)
	// Speakers are kept first when a shot lists more characters than the limit.
	cast := make([]string, 0, len(p.Dialogue)+len(p.Characters))
	for _, l := range p.Dialogue {
		cast = append(cast, l.Speaker)
	}
	for _, n := range append(cast, p.Characters...) {
		if id := resolve("character", n); id != "" && !seen[id] && len(out.CharacterIDs) < filmMaxCharacters {
			out.CharacterIDs, seen[id] = append(out.CharacterIDs, id), true
		}
	}
	for _, n := range p.Props {
		if id := resolve("prop", n); id != "" && !seen[id] && len(out.PropIDs) < filmMaxProps {
			out.PropIDs, seen[id] = append(out.PropIDs, id), true
		}
	}
	if !first && p.Transition == "continue" && out.LocationID == prevLocation {
		out.Transition = "continue"
	} else if !first && (p.Transition == "angle" || p.Transition == "continue") && (prevLocation == "" || out.LocationID == "" || out.LocationID == prevLocation) {
		out.Transition = "angle"
	}
	out.Action = directorClipRunes(strings.TrimSpace(p.Action), filmActionMax)
	if out.Action == "" {
		out.Action = "Hold on the scene with subtle natural movement."
	}
	out.Camera = directorClipRunes(strings.TrimSpace(p.Camera), filmCameraMax)
	out.Audio = directorClipRunes(strings.TrimSpace(p.Audio), filmAudioMax)
	out.Blocking = directorClipRunes(strings.TrimSpace(p.Blocking), filmBlockingMax)
	out.Cuts = filmPlanCuts(p.Cuts)
	speakers := []string{}
	for _, l := range p.Dialogue {
		id := resolve("character", l.Speaker)
		line := directorClipRunes(strings.TrimSpace(l.Line), filmLineMax)
		if id == "" || !seen[id] || line == "" || len(out.Dialogue) >= filmMaxLines {
			continue
		}
		speakers = append(speakers, strings.TrimPrefix(strings.TrimSpace(l.Speaker), "@"))
		emotion := strings.TrimSpace(l.Emotion)
		if _, ok := voiceEmotionPrompt(emotion); !ok {
			emotion = ""
		}
		out.Dialogue = append(out.Dialogue, req.FilmLineRequest{SpeakerID: id, Line: line, Delivery: directorClipRunes(strings.TrimSpace(l.Delivery), filmDeliveryMax), Emotion: emotion, At: l.At})
	}
	filmPlanLineStarts(out.Dialogue, speakers, out.Cuts, out.Seconds)
	return out
}

// filmPlanShots turns a planned shot list into shot requests. A "keep" entry reuses the stored
// shot (same id, so its video and draft survive); shots in the same scene continue from the
// previous shot's last frame. It returns how many shots are new or rewritten.
func filmPlanShots(plan []filmPlanShot, ids []string, d *filmDocument, resolve func(kind, name string) string) ([]req.FilmShotRequest, int) {
	shots := []req.FilmShotRequest{}
	used := map[string]bool{}
	changed, prevLocation, prevScene, prevBlocking := 0, "", 0, ""
	for _, p := range plan {
		if len(shots) >= filmMaxShots {
			break
		}
		first := len(shots) == 0
		if p.Keep > 0 {
			if p.Keep > len(ids) || used[ids[p.Keep-1]] {
				continue
			}
			_, sh := filmFindShot(d, ids[p.Keep-1])
			if sh == nil {
				continue
			}
			used[sh.ID] = true
			r := filmShotRequest(sh)
			// A kept shot keeps its own transition (its video depends on it) unless it now opens the
			// episode or the plan moved it into a new scene.
			if first || p.Scene != 0 && p.Scene != prevScene {
				r.Transition = "cut"
			} else if p.Scene != 0 && r.Transition == "cut" {
				r.Transition = "angle"
			}
			shots = append(shots, r)
			prevLocation, prevScene, prevBlocking = r.LocationID, p.Scene, r.Blocking
			continue
		}
		if p.Scene != 0 {
			// Inside a scene every shot is its own clip from a new angle, unless the plan says it
			// continues the previous clip's motion unbroken.
			if p.Scene != prevScene {
				p.Transition = "cut"
			} else if p.Transition != "continue" {
				p.Transition = "angle"
			}
		}
		r := filmResolveShot(p, prevLocation, first, resolve)
		if r.Blocking == "" && !first && p.Scene == prevScene && r.LocationID == prevLocation {
			// Same scene, no new blocking: everyone stays where the previous shot put them.
			r.Blocking = prevBlocking
		}
		shots = append(shots, r)
		changed++
		prevLocation, prevScene, prevBlocking = r.LocationID, p.Scene, r.Blocking
	}
	return shots, changed
}

func (f *FilmFacade) planFail(c context.Context, j *models.FilmJob, message string, cause error) error {
	if cause != nil {
		log.Printf("film: plan job=%s failed: %v", j.ID, cause)
		message = filmPlanBusyMessage(message, cause)
	}
	return f.store.CompleteEpisode(c, j, "failed", true, func(ep *models.FilmEpisode) error {
		d, e := filmDecode(ep)
		if e != nil {
			return e
		}
		if d.Plan == nil || d.Plan.JobID != j.ID.String() {
			return nil
		}
		d.Plan.Status, d.Plan.FailureMessage = "failed", &message
		filmAddMessage(&d, filmMessage{Role: "assistant", Text: message + " (คืนแต้มแล้ว)", At: time.Now().UTC()})
		return filmEncode(ep, &d)
	})
}

func (f *FilmFacade) planJob(c context.Context, j *models.FilmJob) error {
	var in filmPlanJob
	if e := json.Unmarshal(j.Snapshot, &in); e != nil || j.ProjectID == nil {
		return f.planFail(c, j, "ข้อมูลงานไม่ถูกต้อง", e)
	}
	if f.options.Analyzer == nil {
		return f.planFail(c, j, "ระบบวางเรื่องยังไม่พร้อมใช้งาน", nil)
	}
	if e := f.store.ProgressEpisode(c, j, func(ep *models.FilmEpisode) error {
		d, e := filmDecode(ep)
		if e != nil {
			return e
		}
		if d.Plan != nil && d.Plan.JobID == j.ID.String() {
			d.Plan.Status = "processing"
		}
		return filmEncode(ep, &d)
	}); e != nil {
		return e
	}
	if in.Mode == filmPlanModeOutline {
		return f.outlineJob(c, j, &in)
	}
	if f.directorPlanEnabled(&in) {
		out, e := f.directorPlan(c, j, &in)
		if e != nil {
			return f.planFail(c, j, "ผู้กำกับวางเรื่องไม่สำเร็จ กรุณาลองใหม่", e)
		}
		return f.planApply(c, j, &in, out)
	}
	prompt := filmPlanPrompt(&in)
	if in.Mode == filmPlanModeOps {
		prompt = filmOpsPrompt(&in)
	}
	text, e := f.filmAnalyze(c, in.Model, prompt)
	if e != nil {
		return f.planFail(c, j, "ผู้ช่วยวางเรื่องไม่สำเร็จ กรุณาลองใหม่", e)
	}
	var out filmPlanOutput
	if e = directorDecodeJSON(text, &out); e != nil {
		// One more try: models sometimes leave quotes unescaped or answer a number as a string.
		log.Printf("film: plan job=%s unreadable answer (%v): %.1500s", j.ID, e, text)
		retry := prompt + "\nYour previous answer was not valid JSON (" + directorTruncate(e.Error(), 200) + "). Answer again with valid JSON only: numbers as numbers, every double quote inside a string escaped, no comments, no trailing commas."
		if text, e = f.options.Analyzer.Analyze(c, in.Model, retry); e == nil {
			out = filmPlanOutput{}
			e = directorDecodeJSON(text, &out)
		}
		if e != nil {
			return f.planFail(c, j, "ผู้ช่วยตอบกลับในรูปแบบที่อ่านไม่ได้ กรุณาลองใหม่", e)
		}
	}
	if in.Mode == filmPlanModeOps {
		return f.planOpsJob(c, j, &in, &out)
	}
	f.planRepairDialogue(c, j, &in, prompt, &out)
	return f.planApply(c, j, &in, out)
}

// planRepairDialogue asks the planner once more when its plan or rewritten shot breaks the dialogue
// rule (film_dialogue.go) or a craft rule (film_craft.go). The repaired answer replaces the plan
// only when it is readable and has fewer faults; otherwise the plan stays and the reply names the shots that are still too long.
func (f *FilmFacade) planRepairDialogue(c context.Context, j *models.FilmJob, in *filmPlanJob, prompt string, out *filmPlanOutput) {
	shots := out.Shots
	if in.ShotID != "" {
		if out.Shot == nil {
			return
		}
		shots = []filmPlanShot{*out.Shot}
	}
	elements := append(append([]filmPlanElement{}, in.Elements...), out.Elements...)
	// The whole answer is judged as a fight only when it is one: an edit may touch quiet shots.
	craft := filmCraftContextOf(in, elements, false)
	issues, faults := filmPlanDialogueIssues(shots), filmCraftIssues(shots, craft)
	if len(issues)+len(faults) == 0 {
		return
	}
	log.Printf("film: plan job=%s repair: %s", j.ID, strings.Join(append(append([]string{}, issues...), faults...), "; "))
	var fixed filmPlanOutput
	if e := f.filmAnalyzeJSON(c, j, in.Model, prompt+filmPlanRepair(issues, faults), &fixed); e != nil {
		log.Printf("film: plan job=%s repair failed: %v", j.ID, e)
		return
	}
	next := fixed.Shots
	if in.ShotID != "" {
		next = nil
		if fixed.Shot != nil {
			next = []filmPlanShot{*fixed.Shot}
		}
	}
	if filmPickRepaired(j.ID.String(), shots, next, craft) {
		*out = fixed
	}
}

// planApply stores a whole-episode plan or a one-shot rewrite: new elements, shots, scene bible,
// story and the assistant's reply.
func (f *FilmFacade) planApply(c context.Context, j *models.FilmJob, in *filmPlanJob, out filmPlanOutput) error {
	defaults := filmPlanDefaultsOf(in)
	for i := range out.Shots {
		defaults.apply(&out.Shots[i])
	}
	defaults.apply(out.Shot)
	if in.ShotID == "" && len(out.Shots) == 0 || in.ShotID != "" && out.Shot == nil {
		return f.planFail(c, j, "ผู้ช่วยไม่ได้ส่งช็อตกลับมา กรุณาลองใหม่หรือเล่ารายละเอียดเพิ่ม", nil)
	}
	e := f.store.CompletePlan(c, j, func(ep *models.FilmEpisode, elements []models.FilmElement, s *models.DirectorSeries) ([]models.FilmElement, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if d.Plan == nil || d.Plan.JobID != j.ID.String() {
			return nil, nil
		}
		created, resolve := filmPlanElements(j, out.Elements, elements)
		all := append(append([]models.FilmElement{}, elements...), created...)
		var shots []req.FilmShotRequest
		summary := ""
		if in.ShotID == "" {
			editing := len(in.ShotIDs) > 0
			var changed int
			shots, changed = filmPlanShots(out.Shots, in.ShotIDs, &d, resolve)
			if !editing {
				shots = filmBalanceSeconds(shots, in.TargetSeconds)
				total := 0
				for _, sh := range shots {
					total += sh.Seconds
				}
				// Too few shots cannot reach the target even at 15 s each; say so instead of claiming it.
				if total != in.TargetSeconds {
					summary = fmt.Sprintf(" · ได้ความยาวรวม %d:%02d จากที่ตั้งไว้ %d:%02d พิมพ์ให้เพิ่มช็อตได้", total/60, total%60, in.TargetSeconds/60, in.TargetSeconds%60)
				}
			} else {
				kept, total := len(shots)-changed, 0
				for _, sh := range shots {
					total += sh.Seconds
				}
				summary = fmt.Sprintf(" · ความยาวรวม %d:%02d · คงไว้ %d ช็อต", total/60, total%60, kept)
				if changed > 0 {
					summary += fmt.Sprintf(" แก้/เพิ่ม %d ช็อต", changed)
				}
				if removed := len(in.ShotIDs) - kept; removed > 0 {
					summary += fmt.Sprintf(" ลบ %d ช็อต", removed)
				}
			}
			if len(shots) == 0 {
				return nil, fmt.Errorf("plan returned no usable shots")
			}
		} else {
			i, sh := filmFindShot(&d, in.ShotID)
			if sh == nil {
				return nil, fmt.Errorf("target shot removed")
			}
			prev := ""
			if i > 0 {
				prev = d.Shots[i-1].LocationID
			}
			for k := range d.Shots {
				shots = append(shots, filmShotRequest(&d.Shots[k]))
			}
			r := filmResolveShot(*out.Shot, prev, i == 0, resolve)
			r.ID = sh.ID
			r.Seconds = min(max(r.Seconds, filmMinSeconds), filmMaxSeconds)
			shots[i] = r
		}
		valid, e := filmValidateShots(shots, d.Shots, filmElementMap(all), s.Style)
		if e != nil {
			return nil, e
		}
		d.Shots = valid
		if in.ShotID == "" {
			d.Scenes = filmNextScenes(d.Scenes, out.Scenes, len(filmScenes(d.Shots)))
		}
		// An edit may leave the story fields empty; keep the current story then.
		if in.ShotID == "" && (strings.TrimSpace(out.Title) != "" || strings.TrimSpace(out.Synopsis) != "" || d.Story == nil) {
			next := filmStory{Title: directorClipRunes(out.Title, 120), Logline: directorClipRunes(out.Logline, 600), Synopsis: directorClipRunes(out.Synopsis, 1200), Theme: directorClipRunes(out.Theme, 400)}
			next.setEngine(out.Want, out.Obstacle, out.Stakes, out.Turn, out.Ending)
			if d.Story != nil {
				if next.Want == "" && next.Obstacle == "" && next.Stakes == "" && next.Turn == "" && next.Ending == "" {
					next.setEngine(d.Story.Want, d.Story.Obstacle, d.Story.Stakes, d.Story.Turn, d.Story.Ending)
				}
				if next.Title == "" {
					next.Title = d.Story.Title
				}
				if next.Logline == "" {
					next.Logline = d.Story.Logline
				}
				if next.Synopsis == "" {
					next.Synopsis = d.Story.Synopsis
				}
				if next.Theme == "" {
					next.Theme = d.Story.Theme
				}
			}
			next.Finale = filmSeriesFinale(d.Story, out.Finale)
			d.Story = &next
		} else if in.ShotID == "" && d.Story != nil && out.Finale != nil && *out.Finale {
			d.Story.Finale = true
		}
		reply := strings.TrimSpace(out.Reply)
		if reply == "" {
			reply = "เรียบร้อยแล้ว"
		}
		reply += summary + filmDialogueWarnings(d.Shots) + filmRedubNote(d.Shots, filmElementMap(all), s.Style)
		if len(created) > 0 {
			reply += fmt.Sprintf(" · เพิ่มองค์ประกอบใหม่ %d รายการ กดสร้างภาพในแท็บองค์ประกอบก่อนสร้างวิดีโอ", len(created))
		}
		filmAddMessage(&d, filmMessage{Role: "assistant", Text: reply, ShotID: in.ShotID, At: time.Now().UTC()})
		d.Plan = nil
		return created, filmEncode(ep, &d)
	})
	if e != nil {
		return f.planFail(c, j, "จัดช็อตจากคำตอบของผู้ช่วยไม่สำเร็จ กรุณาลองใหม่", e)
	}
	return nil
}

// filmPlanBusyMessage tells the user when the planner provider refused for load (rate limit or
// overload) rather than for the request, so they wait before retrying instead of retrying at once.
func filmPlanBusyMessage(message string, cause error) string {
	text := cause.Error()
	switch {
	case strings.Contains(text, "credit balance"):
		return "เครดิตของบัญชี AI วางเรื่องหมด (Anthropic API) กรุณาแจ้งผู้ดูแลระบบให้เติมเครดิต"
	case strings.Contains(text, "http 401"), strings.Contains(text, "http 403"):
		return "ระบบ AI วางเรื่องปฏิเสธคีย์ที่ตั้งไว้ กรุณาแจ้งผู้ดูแลระบบให้ตรวจ API key"
	case strings.Contains(text, "http 429"):
		return "ระบบ AI วางเรื่องถูกจำกัดจำนวนคำขอต่อนาที (rate limit) กรุณารอประมาณ 1 นาทีแล้วลองใหม่"
	case strings.Contains(text, "http 529"), strings.Contains(text, "overloaded"):
		return "ระบบ AI วางเรื่องมีผู้ใช้งานหนาแน่นชั่วคราว กรุณารอสักครู่แล้วลองใหม่"
	}
	return message
}

// outlineJob answers the first request of an empty episode with a story outline to approve.
func (f *FilmFacade) outlineJob(c context.Context, j *models.FilmJob, in *filmPlanJob) error {
	prompt := filmOutlinePrompt(in)
	text, e := f.filmAnalyze(c, in.Model, prompt)
	if e != nil {
		return f.planFail(c, j, "ผู้ช่วยวางโครงเรื่องไม่สำเร็จ กรุณาลองใหม่", e)
	}
	var out filmOutline
	if e = directorDecodeJSON(text, &out); e != nil {
		retry := prompt + "\nYour previous answer was not valid JSON (" + directorTruncate(e.Error(), 200) + "). Answer again with valid JSON only."
		if text, e = f.options.Analyzer.Analyze(c, in.Model, retry); e == nil {
			out = filmOutline{}
			e = directorDecodeJSON(text, &out)
		}
		if e != nil {
			return f.planFail(c, j, "ผู้ช่วยตอบกลับในรูปแบบที่อ่านไม่ได้ กรุณาลองใหม่", e)
		}
	}
	if a := filmChatAnswer(out.Intent, out.Question, out.Reply); a != "" {
		return f.planAsk(c, j, a, "")
	}
	if len(out.Scenes) == 0 {
		q := strings.TrimSpace(out.Question)
		if q == "" {
			q = "ช่วยเล่าไอเดียเพิ่มอีกนิด เช่น ตัวละครหลัก สถานที่ หรืออารมณ์ของเรื่อง"
		}
		return f.planQuestion(c, j, q, "")
	}
	stored, e := json.Marshal(out)
	if e != nil {
		return f.planFail(c, j, "ผู้ช่วยวางโครงเรื่องไม่สำเร็จ กรุณาลองใหม่", e)
	}
	e = f.store.CompletePlan(c, j, func(ep *models.FilmEpisode, _ []models.FilmElement, _ *models.DirectorSeries) ([]models.FilmElement, error) {
		d, e := filmDecode(ep)
		if e != nil {
			return nil, e
		}
		if d.Plan == nil || d.Plan.JobID != j.ID.String() {
			return nil, nil
		}
		d.Plan = nil
		d.Outline = string(stored)
		d.Arc = filmArcOf(&out)
		finale := out.Finale
		d.Story = &filmStory{Title: directorClipRunes(out.Title, 120), Logline: directorClipRunes(out.Logline, 600), Synopsis: directorClipRunes(out.text(), 1200), Theme: directorClipRunes(out.Look, 400), Finale: filmSeriesFinale(d.Story, &finale)}
		d.Story.setEngine(out.Want, out.Obstacle, out.Stakes, out.Turn, out.Ending)
		reply := strings.TrimSpace(out.Reply)
		if reply == "" {
			reply = "ขยายไอเดียเป็นโครงเรื่องให้แล้ว"
		}
		filmAddMessage(&d, filmMessage{Role: "assistant", Text: directorClipRunes(reply, 600), At: time.Now().UTC(), Outline: true, Card: string(stored)})
		return nil, filmEncode(ep, &d)
	})
	if e != nil {
		return f.planFail(c, j, "บันทึกโครงเรื่องไม่สำเร็จ กรุณาลองใหม่", e)
	}
	return nil
}

// filmPlanElements makes the new elements of an answer (existing names are reused) and returns
// them with a name→id resolver over old and new elements.
func filmPlanElements(j *models.FilmJob, planned []filmPlanElement, elements []models.FilmElement) ([]models.FilmElement, func(kind, name string) string) {
	names := map[string]string{}
	for i := range elements {
		names[elements[i].Kind+":"+strings.ToLower(elements[i].Name)] = elements[i].ID.String()
	}
	created := []models.FilmElement{}
	for _, pe := range planned {
		name := directorClipRunes(filmElementName(pe.Name), filmNameMax)
		key := pe.Kind + ":" + strings.ToLower(name)
		if filmAssetKinds[pe.Kind] == "" || name == "" || names[key] != "" || len(elements)+len(created) >= filmPlanMaxElements {
			continue
		}
		now := time.Now().UTC()
		el := models.FilmElement{Base: models.Base{ID: uuid.New(), CreatedAt: now, UpdatedAt: now}, UserID: j.UserID, SeriesID: j.SeriesID, Kind: pe.Kind, Name: name, Spec: directorClipRunes(strings.TrimSpace(pe.Spec), filmSpecMax), ImageStatus: "idle", Revision: 1}
		if pe.Kind == "character" {
			el.Voice = filmPlanVoice(pe.Voice)
			if pe.Subject != "" && filmSubjects[pe.Subject] {
				el.Subject = pe.Subject
			}
		}
		created = append(created, el)
		names[key] = el.ID.String()
	}
	resolve := func(kind, name string) string {
		if id := names[kind+":"+strings.ToLower(strings.TrimSpace(name))]; id != "" {
			return id
		}
		return names[kind+":"+strings.ToLower(filmElementName(name))]
	}
	return created, resolve
}

// queueOpsPlan queues an operations edit of an episode with shots, or answers at once (free)
// when the message does not say where to edit or names a position that does not exist.
func (f *FilmFacade) queueOpsPlan(d *filmDocument, ep *models.FilmEpisode, s *models.DirectorSeries, elements []models.FilmElement, in req.FilmPlanRequest, prompt string, series *filmSeriesContext) ([]models.FilmJob, error) {
	scenes := filmScenes(d.Shots)
	var target *filmPos
	label := ""
	if in.ShotID != "" {
		i, sh := filmFindShot(d, in.ShotID)
		if sh == nil {
			return nil, ErrFilmNotFound
		}
		pos := filmPosOf(scenes, i)
		if in.Scope == "scene" {
			pos.Shot = 0
		}
		target, label = &pos, filmPosLabel(pos.Scene, pos.Shot)
	}
	now := time.Now().UTC()
	// A new message replaces an edit still waiting for confirmation.
	d.Pending = nil
	names := make([]string, 0, len(elements))
	for i := range elements {
		names = append(names, elements[i].Name)
	}
	if q := filmPromptCheck(prompt, scenes, target, names...); q != "" && !(filmLastAsked(d) && len(filmPositionMentions(prompt)) == 0) {
		filmAddMessage(d, filmMessage{Role: "user", Text: prompt, ShotID: in.ShotID, Target: label, At: now})
		filmAddMessage(d, filmMessage{Role: "assistant", Text: q, Target: label, At: now})
		return nil, filmEncode(ep, d)
	}
	for i := range d.Shots {
		if filmActive(d.Shots[i].Video) {
			return nil, &DirectorError{Status: 409, Code: "SHOT_BUSY", Message: "มีช็อตกำลังสร้างวิดีโอ กรุณารอให้เสร็จก่อนแก้"}
		}
	}
	byID := filmElementMap(elements)
	snap := filmPlanJob{Mode: filmPlanModeOps, Target: label, Prompt: prompt, ShotIndex: -1, TargetSeconds: d.TargetSeconds, Style: s.Style, Filmed: filmFilmed(s.Style), Ratio: s.AspectRatio, Model: f.options.AnalysisModel, Story: d.Story, Outline: d.Outline, Scenes: filmAlignedScenes(d), Skills: filmPlanSkills(d), Elements: []filmPlanElement{}, Shots: []filmPlanShot{}, Series: series}
	for i := range elements {
		snap.Elements = append(snap.Elements, filmPlanElement{Kind: elements[i].Kind, Name: elements[i].Name, Spec: elements[i].Spec, Subject: filmSubjectOf(&elements[i]), CurrentVoice: filmPlanCurrentVoice(&elements[i])})
	}
	for i := range d.Shots {
		p := filmPlanShotOf(&d.Shots[i], byID)
		pos := filmPosOf(scenes, i)
		p.Scene, p.InScene, p.Transition = pos.Scene, pos.Shot, ""
		snap.Shots = append(snap.Shots, p)
		snap.ShotIDs = append(snap.ShotIDs, d.Shots[i].ID)
	}
	history := d.Messages
	if len(history) > filmPlanHistoryTurns {
		history = history[len(history)-filmPlanHistoryTurns:]
	}
	snap.History = append([]filmMessage{}, history...)
	raw, e := json.Marshal(snap)
	if e != nil {
		return nil, e
	}
	// One selected shot costs a quarter; everything else the full plan price.
	cost := f.options.PlanPoints
	if target != nil && target.Shot > 0 && len(filmPositionMentions(prompt)) == 0 {
		cost = max(1, (f.options.PlanPoints+3)/4)
	}
	jobID := uuid.New()
	filmAddMessage(d, filmMessage{Role: "user", Text: prompt, ShotID: in.ShotID, Target: label, At: now})
	d.Plan = &filmPlanState{Status: "queued", JobID: jobID.String(), ShotID: in.ShotID, Target: label}
	if e = filmEncode(ep, d); e != nil {
		return nil, e
	}
	project := ep.ProjectID
	return []models.FilmJob{{ID: jobID, SeriesID: s.ID, ProjectID: &project, Kind: "plan", TargetID: "plan:" + ep.ProjectID.String(), Snapshot: raw, Cost: cost}}, nil
}
