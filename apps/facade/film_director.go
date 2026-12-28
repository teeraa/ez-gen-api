package facade

// Director agent for the film chat (ภาพยนตร์). A whole-episode plan used to be one LLM call that
// wrote the story, elements, scene bible and every shot at once: the model spent its attention on
// the JSON and shot rules, and scenes came out as separate clips that did not read as one story.
// The director now plans in stages, like a film crew:
//  1. story: the story engine (want, obstacle, stakes, turn, ending), the elements and the scene
//     bible with each scene's seconds and transaction; no shots yet;
//  2. shots: every scene is broken into shots on its own call (a few in parallel), reading the
//     whole bible plus how the previous scene ended and how the next one begins;
//  3. audit: a story editor reads the whole plan as a viewer would (clips only, no synopsis) and
//     rewrites only the shots that break causality, the story engine or continuity.
// Only whole-episode plans of an empty episode go through the director (FilmOptions.DirectorAgent);
// one-shot rewrites and position edits stay single calls. The story craft rules are adapted from
// director-skills (github.com/0xhughs/director-skills, MIT License, Copyright (c) 2026 0xhughs).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

const (
	// filmDirectorParallel bounds the scene calls running at once: every scene of a normal film
	// runs together, so the shot stage takes as long as its slowest scene.
	filmDirectorParallel = 8
	// filmDirectorAuditShots caps the shots the audit may rewrite: its answer is the slowest part
	// of the audit, and a plan needing more rewrites than this needs a new plan, not an edit.
	filmDirectorAuditShots = 3
	// filmDirectorMaxScenes keeps a plan to a number of scene calls that fits the job lease.
	filmDirectorMaxScenes = 12
	filmDirectorBeatMax   = 400
)

// filmStoryCraft is how the director thinks about story; the outline, story, shot and audit
// prompts all carry it.
const filmStoryCraft = `Story craft:
- Story engine: one protagonist with a concrete want they pursue on screen, an obstacle (a person, a place or themselves) that blocks it, and stakes (what is lost if they fail). Under 3 minutes: one core conflict and one major turn.
- Shape: setup (the person, the pressure, the place) -> turn (a choice or discovery that changes the pressure) -> payoff (the consequence lands in an image or an action). Start late, leave early; no backstory unless it changes present action.
- Every scene is a transaction: who wants what right now, who or what resists, which tactic is tried, what changes it, and what is gained, lost, revealed or damaged. A scene ends in a different state than it began; a scene that changes nothing is cut or merged.
- Plant and pay off: the ending answers the opening pressure with something planted earlier (a prop, a line, a gesture); never resolve with a new explanation or a coincidence. The closing image echoes or reverses the opening image.
- Show, do not tell: feelings are behavior the camera can see (she wipes the already clean glass again, he pockets the receipt), never stated in action or dialogue.
- Dialogue: every line pursues a tactic (asks, tests, deflects, threatens, pleads, hides); it never explains the theme, never says exactly what the speaker feels unless that confession is the beat, and never repeats what is already visible. Two lines with the same tactic become one.
- The protagonist acts and chooses; never only watches. Every beautiful image serves the story.`

// filmShotJSON is one planned shot as every plan prompt asks for it.
const filmShotJSON = `{"scene":1,"transition":"angle","seconds":6,"characters":["names"],"location":"name","props":["names"],"action":"English","blocking":"English","camera":"English","cuts":[{"from":0,"to":2,"same":false,"camera":"English","action":"English"},{"from":2,"to":3.5,"same":false,"camera":"English","action":"English"},{"from":3.5,"to":6,"same":false,"camera":"English","action":"English"}],"dialogue":[{"speaker":"name","at":1.0,"line":"Thai","emotion":"one listed emotion","delivery":"English, short"}],"audio":"English"}`

// filmDirectorScene is a scene bible entry with the seconds and beat the story stage gives it.
type filmDirectorScene struct {
	filmScene
	Seconds int    `json:"seconds"`
	Beat    string `json:"beat,omitempty"`
	// Fight: people physically fight or chase each other in this scene, as the director judged it.
	Fight bool `json:"fight,omitempty"`
}

// filmDirectorStory is the story stage's answer.
type filmDirectorStory struct {
	Reply    string              `json:"reply"`
	Title    string              `json:"title"`
	Logline  string              `json:"logline"`
	Synopsis string              `json:"synopsis"`
	Theme    string              `json:"theme"`
	Want     string              `json:"want"`
	Obstacle string              `json:"obstacle"`
	Stakes   string              `json:"stakes"`
	Turn     string              `json:"turn"`
	Ending   string              `json:"ending"`
	Elements []filmPlanElement   `json:"elements"`
	Scenes   []filmDirectorScene `json:"scenes"`
	Finale   bool                `json:"finale,omitempty"`
}

// filmDirectorEngine is the story engine as later stages read it.
type filmDirectorEngine struct {
	Title    string `json:"title"`
	Logline  string `json:"logline"`
	Synopsis string `json:"synopsis"`
	Want     string `json:"want"`
	Obstacle string `json:"obstacle"`
	Stakes   string `json:"stakes"`
	Turn     string `json:"turn"`
	Ending   string `json:"ending"`
}

func (s *filmDirectorStory) engine() filmDirectorEngine {
	return filmDirectorEngine{Title: s.Title, Logline: s.Logline, Synopsis: s.Synopsis, Want: s.Want, Obstacle: s.Obstacle, Stakes: s.Stakes, Turn: s.Turn, Ending: s.Ending}
}

// filmDirectorNumbered is a bible entry with its scene number, as the shot and audit stages see it.
type filmDirectorNumbered struct {
	No int `json:"no"`
	filmDirectorScene
}

// filmDirectorAudit is the story editor's answer.
type filmDirectorAudit struct {
	Issues []struct {
		Severity string `json:"severity"`
		Shot     int    `json:"shot"`
		Problem  string `json:"problem"`
	} `json:"issues"`
	Shots  []filmPlanShot `json:"shots"`
	Scenes []struct {
		No int `json:"no"`
		filmScene
	} `json:"scenes"`
}

// directorPlanEnabled: the director plans whole episodes of an empty episode.
func (f *FilmFacade) directorPlanEnabled(in *filmPlanJob) bool {
	return f.options.DirectorAgent && in.Mode == "" && in.ShotID == "" && len(in.ShotIDs) == 0
}

// filmAnalyzeJSON asks the planner and decodes its JSON answer, asking once more when the answer
// is not valid JSON.
func (f *FilmFacade) filmAnalyzeJSON(c context.Context, j *models.FilmJob, model, prompt string, out any) error {
	text, e := f.filmAnalyze(c, model, prompt)
	if e != nil {
		return e
	}
	if e = directorDecodeJSON(text, out); e == nil {
		return nil
	}
	log.Printf("film: director job=%s unreadable answer (%v): %.1500s", j.ID, e, text)
	retry := prompt + "\nYour previous answer was not valid JSON (" + directorTruncate(e.Error(), 200) + "). Answer again with valid JSON only: numbers as numbers, every double quote inside a string escaped, no comments, no trailing commas."
	if text, e = f.options.Analyzer.Analyze(c, model, retry); e != nil {
		return e
	}
	reflect.ValueOf(out).Elem().SetZero()
	return directorDecodeJSON(text, out)
}

// planPhase shows which stage the director is in under the chat's typing indicator.
func (f *FilmFacade) planPhase(c context.Context, j *models.FilmJob, phase string) {
	e := f.store.ProgressEpisode(c, j, func(ep *models.FilmEpisode) error {
		d, e := filmDecode(ep)
		if e != nil {
			return e
		}
		if d.Plan == nil || d.Plan.JobID != j.ID.String() {
			return nil
		}
		d.Plan.Phase = phase
		return filmEncode(ep, &d)
	})
	if e != nil {
		log.Printf("film: director job=%s phase %q not saved: %v", j.ID, phase, e)
	}
}

// directorPlan plans a whole episode in stages and returns it in the single-call plan's shape, so
// planApply stores it the same way.
func (f *FilmFacade) directorPlan(c context.Context, j *models.FilmJob, in *filmPlanJob) (filmPlanOutput, error) {
	started, stage := time.Now(), time.Now()
	lap := func(name string) {
		log.Printf("film: director job=%s %s %.1fs (total %.1fs)", j.ID, name, time.Since(stage).Seconds(), time.Since(started).Seconds())
		stage = time.Now()
	}
	f.planPhase(c, j, "ผู้กำกับกำลังวางแกนเรื่องและลำดับฉาก…")
	var story filmDirectorStory
	if e := filmDirectorRetry(c, j, "story stage", func() error {
		story = filmDirectorStory{}
		return f.filmAnalyzeJSON(c, j, in.Model, filmDirectorStoryPrompt(in), &story)
	}); e != nil {
		return filmPlanOutput{}, fmt.Errorf("story stage: %w", e)
	}
	if story.Finale {
		// The later stages read the finale from the story, as an edit of this episode would.
		st := filmStory{Finale: true}
		if in.Story != nil {
			st = *in.Story
			st.Finale = true
		}
		in.Story = &st
	}
	scenes := filmDirectorSeconds(story.Scenes, in.TargetSeconds)
	if len(scenes) == 0 {
		return filmPlanOutput{}, fmt.Errorf("story stage returned no scenes")
	}
	elements := append(append([]filmPlanElement{}, in.Elements...), story.Elements...)
	lap(fmt.Sprintf("story stage (%d scenes)", len(scenes)))

	f.planPhase(c, j, fmt.Sprintf("ผู้กำกับกำลังแตกช็อตทีละฉาก (%d ฉาก)…", len(scenes)))
	shots := make([][]filmPlanShot, len(scenes))
	errs := make([]error, len(scenes))
	sem := make(chan struct{}, filmDirectorParallel)
	var wg sync.WaitGroup
	for i := range scenes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			// One scene failing used to fail the whole plan, so a plan of N scenes failed N times as
			// often as one call: give a failed scene one more full try before giving up.
			errs[i] = filmDirectorRetry(c, j, fmt.Sprintf("scene %d", i+1), func() error {
				out, e := f.directorSceneShots(c, j, in, &story, scenes, elements, i)
				if e != nil {
					return fmt.Errorf("scene %d: %w", i+1, e)
				}
				shots[i] = out
				return nil
			})
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return filmPlanOutput{}, fmt.Errorf("shot stage: %w", e)
		}
	}
	lap("shot stage")

	plan := filmPlanOutput{Reply: story.Reply, Title: story.Title, Logline: story.Logline, Synopsis: story.Synopsis, Theme: story.Theme, Want: story.Want, Obstacle: story.Obstacle, Stakes: story.Stakes, Turn: story.Turn, Ending: story.Ending, Elements: story.Elements, Shots: []filmPlanShot{}, Scenes: make([]filmScene, len(scenes)), Finale: &story.Finale}
	for i := range scenes {
		plan.Scenes[i] = scenes[i].filmScene
		plan.Shots = append(plan.Shots, shots[i]...)
	}

	if f.options.DirectorAudit {
		f.planPhase(c, j, "ผู้กำกับกำลังตรวจทานความต่อเนื่องของเรื่อง…")
		if fixed := f.directorAudit(c, j, in, &story, scenes, elements, &plan); fixed > 0 {
			plan.Reply = strings.TrimSpace(plan.Reply) + fmt.Sprintf(" · ตรวจทานแล้วแก้ %d ช็อตให้เรื่องต่อกัน", fixed)
		}
		lap("audit stage")
	}
	return plan, nil
}

// filmDirectorRetryWait is the pause before a stage's second try, so a brief provider blip clears.
var filmDirectorRetryWait = 3 * time.Second

// filmDirectorRetry runs a director stage and runs it once more when it fails for a reason a
// second try can fix (cut or unreadable answer, timeout, provider blip). A refused key or an
// unconfigured planner fails at once.
func filmDirectorRetry(c context.Context, j *models.FilmJob, stage string, run func() error) error {
	e := run()
	if e == nil || !filmDirectorRetryable(c, e) {
		return e
	}
	log.Printf("film: director job=%s %s failed, trying once more: %v", j.ID, stage, e)
	select {
	case <-c.Done():
		return e
	case <-time.After(filmDirectorRetryWait):
	}
	return run()
}

func filmDirectorRetryable(c context.Context, e error) bool {
	if c.Err() != nil {
		return false
	}
	var se *modelark.StoryAnalysisError
	if errors.As(e, &se) && (se.Code == "ANALYSIS_REJECTED" || se.Code == "ANALYSIS_NOT_CONFIGURED") {
		return false
	}
	text := e.Error()
	return !strings.Contains(text, "credit balance") && !strings.Contains(text, "http 401") && !strings.Contains(text, "http 403")
}

// directorSceneShots breaks one scene into shots, asking once more when the dialogue does not fit.
func (f *FilmFacade) directorSceneShots(c context.Context, j *models.FilmJob, in *filmPlanJob, story *filmDirectorStory, scenes []filmDirectorScene, elements []filmPlanElement, i int) ([]filmPlanShot, error) {
	type sceneShots struct {
		Shots []filmPlanShot `json:"shots"`
	}
	var out sceneShots
	prompt := filmDirectorShotsPrompt(in, story, scenes, elements, i)
	if e := f.filmAnalyzeJSON(c, j, in.Model, prompt, &out); e != nil {
		return nil, e
	}
	for k := range out.Shots {
		out.Shots[k].Scene, out.Shots[k].Keep, out.Shots[k].No = i+1, 0, 0
	}
	// Dialogue that does not fit its shots comes out garbled, and some faults come back in every plan
	// (film_craft.go): ask once more for this scene with what is wrong.
	craft := filmCraftContextOf(in, elements, scenes[i].Fight)
	if issues, faults := filmPlanDialogueIssues(out.Shots), filmCraftIssues(out.Shots, craft); len(issues)+len(faults) > 0 {
		log.Printf("film: director job=%s scene %d repair: %s", j.ID, i+1, strings.Join(append(append([]string{}, issues...), faults...), "; "))
		var fixed sceneShots
		if e := f.filmAnalyzeJSON(c, j, in.Model, prompt+filmPlanRepair(issues, faults), &fixed); e != nil {
			log.Printf("film: director job=%s scene %d repair failed: %v", j.ID, i+1, e)
		} else if filmPickRepaired(j.ID.String(), out.Shots, fixed.Shots, craft) {
			for k := range fixed.Shots {
				fixed.Shots[k].Scene, fixed.Shots[k].Keep, fixed.Shots[k].No = i+1, 0, 0
			}
			out = fixed
		}
	}
	if len(out.Shots) == 0 {
		return nil, fmt.Errorf("no shots")
	}
	for k := range out.Shots {
		out.Shots[k].fight = scenes[i].Fight
	}
	return out.Shots, nil
}

// directorAudit lets the story editor rewrite broken shots in place and returns how many it
// rewrote. A failed audit keeps the plan as it is: the plan is already usable.
func (f *FilmFacade) directorAudit(c context.Context, j *models.FilmJob, in *filmPlanJob, story *filmDirectorStory, scenes []filmDirectorScene, elements []filmPlanElement, plan *filmPlanOutput) int {
	limit := filmDirectorAuditShots
	var audit filmDirectorAudit
	if e := f.filmAnalyzeJSON(c, j, in.Model, filmDirectorAuditPrompt(in, story, scenes, elements, plan.Shots, limit), &audit); e != nil {
		log.Printf("film: director job=%s audit skipped: %v", j.ID, e)
		return 0
	}
	for _, is := range audit.Issues {
		log.Printf("film: director job=%s audit %s shot %d: %.300s", j.ID, is.Severity, is.Shot, is.Problem)
	}
	return filmApplyAudit(plan, &audit, limit)
}

// filmApplyAudit puts the editor's rewritten shots in place, keeping each shot's scene and seconds
// (the scene bible and the film length do not move), and merges its scene bible corrections.
func filmApplyAudit(plan *filmPlanOutput, a *filmDirectorAudit, limit int) int {
	fixed, seen := 0, map[int]bool{}
	for _, sh := range a.Shots {
		n := sh.No
		if n < 1 || n > len(plan.Shots) || seen[n] || fixed >= limit || strings.TrimSpace(sh.Action) == "" {
			continue
		}
		orig := plan.Shots[n-1]
		sh.No, sh.Keep, sh.Scene, sh.Seconds, sh.fight = 0, 0, orig.Scene, orig.Seconds, orig.fight
		if strings.TrimSpace(sh.Location) == "" {
			sh.Location = orig.Location
		}
		if sh.Transition == "" {
			sh.Transition = orig.Transition
		}
		plan.Shots[n-1] = sh
		seen[n] = true
		fixed++
	}
	for _, sc := range a.Scenes {
		if sc.No < 1 || sc.No > len(plan.Scenes) {
			continue
		}
		cur := &plan.Scenes[sc.No-1]
		for _, p := range [][2]*string{{&cur.Goal, &sc.Goal}, {&cur.Time, &sc.Time}, {&cur.Layout, &sc.Layout}, {&cur.State, &sc.State}, {&cur.Ends, &sc.Ends}, {&cur.Want, &sc.Want}, {&cur.Obstacle, &sc.Obstacle}, {&cur.Turn, &sc.Turn}, {&cur.Knows, &sc.Knows}, {&cur.Identity, &sc.Identity}} {
			if v := strings.TrimSpace(*p[1]); v != "" {
				*p[0] = v
			}
		}
	}
	return fixed
}

// filmDirectorSeconds cleans the story stage's scenes and makes their seconds add up to target:
// every scene gets at least one 4-second shot, and scenes that cannot fit are dropped.
func filmDirectorSeconds(in []filmDirectorScene, target int) []filmDirectorScene {
	out := []filmDirectorScene{}
	for _, s := range in {
		clean := filmCleanScenes([]filmScene{s.filmScene})
		if len(clean) == 0 {
			continue
		}
		out = append(out, filmDirectorScene{filmScene: clean[0], Seconds: s.Seconds, Beat: directorClipRunes(strings.TrimSpace(s.Beat), filmDirectorBeatMax), Fight: s.Fight})
	}
	if fit := max(1, min(filmDirectorMaxScenes, target/filmMinSeconds)); len(out) > fit {
		out = out[:fit]
	}
	if len(out) == 0 {
		return out
	}
	sum := 0
	for i := range out {
		if out[i].Seconds <= 0 {
			out[i].Seconds = max(filmMinSeconds, target/len(out))
		}
		sum += out[i].Seconds
	}
	if sum != target {
		used := 0
		for i := range out {
			out[i].Seconds = max(filmMinSeconds, out[i].Seconds*target/sum)
			used += out[i].Seconds
		}
		// The rounding remainder is spread one second at a time from the first scene, never below
		// one short shot.
		for diff := target - used; diff != 0; {
			moved := false
			for i := range out {
				if diff > 0 {
					out[i].Seconds++
					diff--
					moved = true
				} else if out[i].Seconds > filmMinSeconds {
					out[i].Seconds--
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
	}
	return out
}

// filmAnyFight reports whether the director marked any scene as a fight or a chase.
func filmAnyFight(scenes []filmDirectorScene) bool {
	for i := range scenes {
		if scenes[i].Fight {
			return true
		}
	}
	return false
}

func filmDirectorStyle(in *filmPlanJob) string {
	if s := directorStyleTerms[in.Style]; s != "" {
		return s
	}
	return in.Style
}

func filmDirectorNumber(scenes []filmDirectorScene) []filmDirectorNumbered {
	out := make([]filmDirectorNumbered, len(scenes))
	for i := range scenes {
		out[i] = filmDirectorNumbered{No: i + 1, filmDirectorScene: scenes[i]}
	}
	return out
}

// filmDirectorStoryPrompt is stage 1: story engine, elements and scene bible, no shots.
func filmDirectorStoryPrompt(in *filmPlanJob) string {
	ctx, _ := json.Marshal(struct {
		Story    *filmStory        `json:"story,omitempty"`
		Elements []filmPlanElement `json:"existingElements"`
		History  []filmMessage     `json:"conversation"`
	}{in.Story, in.Elements, filmHistoryText(in.History)})
	var b strings.Builder
	b.WriteString("You are the director and screenwriter of a short film, working in stages like a film crew. This stage writes the story and the scene bible only. Each scene is broken into shots later, on its own, by someone who reads only what you write now, so the scene bible must carry the whole story: why each scene follows the one before, what it changes, and where everyone stands when it begins and ends.\n")
	fmt.Fprintf(&b, "Visual style: %s. Aspect ratio %s. Total length: exactly %d seconds.\n", filmDirectorStyle(in), in.Ratio, in.TargetSeconds)
	if in.Outline != "" {
		fmt.Fprintf(&b, "The user approved this outline (JSON). Follow it exactly: the same title, story engine, characters with these looks, world, visual tone, scenes in this order with these seconds, setups and payoffs, opening and closing images, and key images. Outline: %s\n", in.Outline)
		b.WriteString(filmArcFollow(in))
	}
	fmt.Fprintf(&b, "Task: from the user's request, write the title, logline, synopsis and theme, the story engine, every element (character, location, important prop) any shot will show, and the scene bible: one entry per scene, in story order, with its seconds (all scenes add up to exactly %d; each scene 4-30 seconds, one moment in one location element) and its beat; the beat of a fight or chase scene lists its blows in order: who does what to whom and what breaks or is lost, and that scene has \"fight\": true. \"fight\" is true only when people physically fight, attack or chase each other for real; a quarrel in words, an illness, a contest, sport, a dance, play, comedy or a scare is \"fight\": false. Do not write shots. Reuse existing elements by their exact names.\n", in.TargetSeconds)
	b.WriteString(filmStoryCraft + "\n" + filmStoryScale(in.TargetSeconds) + filmSeriesText(in))
	b.WriteString("The shot rules below are what the shots will follow later: give every element the spec those shots need, and plan scenes that can be filmed under them.\n")
	b.WriteString(filmPlanRulesFor(in, filmActionStory(in)))
	b.WriteString(`Return exactly JSON: {"reply":"Thai, 1-2 sentences telling the user what the finished film tells; the shots are written right after this stage, so never say they are missing, pending or a next step","title":"Thai","logline":"Thai: protagonist, want, obstacle, stakes","synopsis":"Thai, <=800 chars","theme":"Thai","want":"Thai","obstacle":"Thai","stakes":"Thai","turn":"Thai","ending":"Thai: how the ending answers the opening pressure and which plant it pays off (in a series episode also the hook into the next episode)","finale":false,"elements":[{"kind":"character|location|prop","name":"Thai","spec":"English, <=600 chars","subject":"human|animal|creature, characters only","voice":"preset id, characters only"}],"scenes":[{"title":"Thai","seconds":10,"beat":"English: what happens, beat by beat","fight":false,"goal":"Thai","want":"Thai","obstacle":"Thai","turn":"Thai","knows":"Thai","identity":"English or empty","time":"English","layout":"English","state":"English","ends":"English"}]}` + "\n")
	fmt.Fprintf(&b, "Context: %s\n", ctx)
	fmt.Fprintf(&b, "User request: %s\n", in.Prompt)
	return b.String()
}

// filmDirectorShotsPrompt is stage 2 for scene i: its shots only, from the whole bible.
func filmDirectorShotsPrompt(in *filmPlanJob, story *filmDirectorStory, scenes []filmDirectorScene, elements []filmPlanElement, i int) string {
	ctx, _ := json.Marshal(struct {
		Story    filmDirectorEngine     `json:"story"`
		Scenes   []filmDirectorNumbered `json:"scenes"`
		Elements []filmPlanElement      `json:"elements"`
	}{story.engine(), filmDirectorNumber(scenes), elements})
	sc := scenes[i]
	var b strings.Builder
	b.WriteString("You are the director of a short film, breaking ONE scene of an approved scene bible into shots. The episode is generated shot by shot by a reference-to-video AI model that receives each element's reference image, so every shot must be self-contained and consistent.\n")
	fmt.Fprintf(&b, "Visual style: %s. Aspect ratio %s.\n", filmDirectorStyle(in), in.Ratio)
	fmt.Fprintf(&b, "Task: write the shots of scene %d (\"%s\") only. Their seconds add up to exactly %d: about %d shots (clips) of 6-10 seconds, every one cut into 3-5 static setups of 1.5-3 seconds; never pad: a setup where nothing happens is left out. Every shot has \"scene\": %d.\n", i+1, sc.Title, sc.Seconds, filmPlanShotCount(sc.Seconds), i+1)
	fmt.Fprintf(&b, "The first shot opens on the scene's \"state\"")
	if i > 0 {
		fmt.Fprintf(&b, ", which picks up from how scene %d ended: %s", i, scenes[i-1].Ends)
	}
	b.WriteString(". ")
	if i+1 < len(scenes) {
		fmt.Fprintf(&b, "The last shot lands on the scene's \"ends\", because scene %d begins from it: %s. ", i+2, scenes[i+1].State)
	} else {
		if in.Series != nil && (in.Story == nil || !in.Story.Finale) && !story.Finale {
			b.WriteString("This is the episode's last scene: its last shot settles the episode's pressure and lands the hook into the next episode, never a closing of the whole series. ")
		} else {
			b.WriteString("This is the last scene: its last shot is the film's closing image and pays off the story's ending. ")
		}
	}
	b.WriteString(filmSeriesText(in) + filmArcFollow(in))
	b.WriteString("Play the scene's want, obstacle and turn as actions the camera can see; its goal is visibly reached by its last shot. Follow the scene's beat, time (light) and location. Use only the listed elements, by their exact names; never invent new ones.\n")
	b.WriteString(filmStoryCraft + "\n")
	b.WriteString(filmPlanRulesFor(in, scenes[i].Fight))
	b.WriteString(`Return exactly JSON: {"shots":[` + filmShotJSON + `]}` + "\n")
	fmt.Fprintf(&b, "Film data: %s\n", ctx)
	fmt.Fprintf(&b, "User request for the whole film: %s\n", in.Prompt)
	return b.String()
}

// filmDirectorAuditPrompt is stage 3: the story editor reviews the whole plan.
func filmDirectorAuditPrompt(in *filmPlanJob, story *filmDirectorStory, scenes []filmDirectorScene, elements []filmPlanElement, shots []filmPlanShot, limit int) string {
	numbered := make([]filmPlanShot, len(shots))
	for k := range shots {
		numbered[k] = shots[k]
		numbered[k].No = k + 1
	}
	ctx, _ := json.Marshal(struct {
		Story    filmDirectorEngine     `json:"story"`
		Scenes   []filmDirectorNumbered `json:"scenes"`
		Elements []filmPlanElement      `json:"elements"`
		Shots    []filmPlanShot         `json:"shots"`
	}{story.engine(), filmDirectorNumber(scenes), elements, numbered})
	var b strings.Builder
	b.WriteString("You are the story editor of a short film, reviewing its shot plan before anything is filmed. Every shot becomes a separate AI-generated clip, and the audience sees only the clips in order: no synopsis, no scene bible.\n")
	fmt.Fprintf(&b, "Visual style: %s. Aspect ratio %s.\n", filmDirectorStyle(in), in.Ratio)
	b.WriteString(`Review in this order and list every problem you find:
1. Causality: each scene follows from how the previous one ended, or the jump is obvious on screen; nothing happens without a visible cause; story time runs forward.
2. Story engine: the protagonist's want, the obstacle and the stakes are visible in the shots, the turn happens on screen, and the ending pays off something planted earlier instead of a new explanation.
3. Scene transactions: every scene ends in a different state than it began, and its goal is visibly reached by its last shot.
4. Continuity between shots: who is where, facing whom, holding what, in which light; characters who die, faint or leave do not return; speakers are listed in their shot.
5. Dialogue: every line has a tactic; no line states the theme or names a feeling outright; no two lines do the same job; lines fit their shot's seconds.
6. Clarity: a viewer who sees only these clips understands who wants what and what happened.
7. Series: the episode follows from earlier episodes without contradicting them, and (unless it is the series' last episode) ends on a hook instead of closing the series.
8. Knowledge and identity: nobody acts on what they cannot know yet; nothing a scene holds back is revealed early; a disguised or stand-in character is always the same actual-identity element in every shot.
9. Camera and speed: every "camera", in the shot and in its cuts, is static; a move (push in, zoom, pan, tilt, arc, orbit, crane, drift, handheld) or slow motion that the user did not ask for is a high problem. The exceptions are a camera that follows someone who really travels, and in a scene marked "fight" a handheld tracking setup in which a blow lands.
10. Cutting: a clip of 6 seconds or more has 3-5 setups of 1.5-3 seconds in "cuts", each with one physical action, an action answered by what it causes or by a face, and no framing twice in a row; a long single setup nobody asked for is a medium problem.
11. Contradictions across cuts, setup by setup: pose, hands, held objects, clothes, weather, light, screen side, direction of travel, and what a person looks at against what the next setup shows. Any mismatch is a high problem. A jump cut is one too: the same person from the same camera side twice in a row, or a person whose back was to the camera facing it in the next setup without the camera having moved to the other side.
12. Sides of a wall: a clip whose "location" is the room while its camera or people are on the street (or the reverse), or whose cuts change side, is a high problem: the picture of the room would be put behind someone standing outdoors. Keep the clip on its location's side, people on the other side seen only through the glass or the open door.
13. Missing steps: a shot that opens on a situation no earlier shot led to (someone suddenly pinned, armed, elsewhere, or knowing something) is a high problem; the step that causes it must be on screen. So is a character who was last seen somewhere else (an earlier scene, or lastShots of the previous episode) and now simply stands here: a setup must show them arriving at a named landmark.
14. Force, only in scenes marked "fight": true: attackers who walk, wait or pose, blows without a visible result, enemies beaten all at once by a light or a shockwave, and more than a quarter of the film spent after the last blow are high problems.
15. Who and where: a setup that shows a listed character without their @name, a landmark that could be either of two (gate or house door), a person whose place contradicts the scene's "layout", or a hat, garment or prop missing from the character's spec is a high problem.
`)
	b.WriteString(filmSeriesText(in))
	fmt.Fprintf(&b, "Fix only problems of severity high or medium, by rewriting whole shots: return each rewritten shot complete with its \"no\", keeping its scene, seconds and location, using only the listed elements by their exact names and following every rule below. Rewrite at most %d shots, the ones that matter most, and list at most 8 issues; if a scene bible entry is wrong, return the corrected fields with its \"no\". Return empty lists when the plan already works.\n", limit)
	b.WriteString(filmStoryCraft + "\n")
	b.WriteString(filmPlanRulesFor(in, filmAnyFight(scenes)))
	shot := strings.Replace(filmShotJSON, `{"scene":1,`, `{"no":3,"scene":1,`, 1)
	b.WriteString(`Return exactly JSON: {"issues":[{"severity":"high|medium|low","shot":3,"problem":"English, one sentence"}],"shots":[` + shot + `],"scenes":[{"no":2,"goal":"Thai","want":"Thai","obstacle":"Thai","turn":"Thai","knows":"Thai","identity":"English or empty","layout":"English","state":"English","ends":"English"}]}` + "\n")
	fmt.Fprintf(&b, "Film plan: %s\n", ctx)
	fmt.Fprintf(&b, "User request for the whole film: %s\n", in.Prompt)
	return b.String()
}
