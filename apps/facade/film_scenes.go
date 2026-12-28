package facade

// Scene bible (story continuity). Every shot is its own generated clip, and an "angle" cut is made
// from reference images alone, so nothing visual ties it to the shot before it: light, time of day
// and the moment drifted between cuts and a scene read as unrelated clips. The planner now writes
// one entry per scene (its story goal, light, opening situation and ending) before the shots; the
// episode keeps it, later plans and edits read it, and every clip of a scene is prompted with the
// same scene light plus the moment the previous shot ended on.

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	filmSceneTitleMax = 80
	filmSceneGoalMax  = 300
	filmSceneTextMax  = 400
	// filmCutTailMax bounds the previous shot's ending quoted in an angle cut's prompt.
	filmCutTailMax = 320
)

type filmScene struct {
	Title string `json:"title"`
	// Goal (Thai) is what the scene changes in the story and why it follows the previous scene.
	Goal string `json:"goal"`
	// Time (English): time of day, weather and the key light; every shot of the scene keeps it.
	Time string `json:"time"`
	// Layout (English): the map of the place, where its landmarks stand and how far apart.
	Layout string `json:"layout,omitempty"`
	// State (English): who is present, where, wearing and holding what at the scene's start.
	State string `json:"state"`
	// Ends (English): the situation the scene ends on, which the next scene picks up.
	Ends string `json:"ends"`
	// Scene transaction (Thai, film_director.go): who wants what in this scene, what resists, and
	// what is gained, lost or revealed by its end. Optional: older bibles have none.
	Want     string `json:"want,omitempty"`
	Obstacle string `json:"obstacle,omitempty"`
	Turn     string `json:"turn,omitempty"`
	// Knows (Thai): what each character present knows, believes or has wrong when the scene starts,
	// what the audience knows, and what must stay hidden until a later reveal. Planner-only.
	Knows string `json:"knows,omitempty"`
	// Identity (English): only for disguise, impersonation, a double or a substitute: who the
	// person on screen really is (whose face and body to render) and whom they play. Sent to the
	// video model so it never renders the wrong person; empty for ordinary scenes.
	Identity string `json:"identity,omitempty"`
}

const filmSceneRules = `
- Scene bible ("scenes", one entry per scene number, in story order, written BEFORE the shots; derive the shots from it): "title" (Thai), "goal" (Thai: what this scene changes in the story and why it follows the previous scene), "time" (English: time of day, weather and the one key light source with its direction and color; every shot of the scene keeps exactly this light), "layout" (English: the map of the place, see the rule on it), "state" (English: who is present, where each one stands or sits, what they wear and hold when the scene starts), "ends" (English: the situation the scene ends on), "want" (Thai: who wants what right now in this scene), "obstacle" (Thai: who or what resists it), "turn" (Thai: what is gained, lost, revealed or damaged by the end, so the scene ends in a different state than it began), "knows" (Thai: what each character present knows, believes or has wrong as the scene starts, what the audience knows so far, and what must stay hidden until a later reveal), "identity" (English, only when someone is disguised, impersonates someone, is a double or a stand-in, or hides who they are: "Actual identity: @real. Plays: @role. Render @real's face and body in every shot."; empty otherwise).
- Cause and effect: each scene starts from where the previous one ended or makes the jump obvious (a new place, a time cut shown by the light or a line). Inside a scene every shot opens on what the previous shot left (same positions, same props in the same hands, same light) and its "action" begins by picking that moment up, then ends on a state the next shot continues; nothing happens without a visible cause, and the scene's goal is visibly reached by its last shot. A scene stays in one location.
- Knowledge and reveals: nobody acts on or says what they cannot know yet by "knows"; nothing held back for a later reveal is shown, said or framed clearly early. A delayed reveal hides the truth from the audience with framing, blocking, light or editing (back to camera, partly out of frame, in shadow, cutting away), never by leaving the model unsure who is on screen: the person is always the actual-identity character element, listed in "characters" by that name.
- No readable writing in the picture: the video model cannot write legible text (Thai least of all), so no beat depends on reading a sign, screen, letter, label or note. Show what it means through a reaction, a line or the action instead; signs and screens may be seen, without readable words.`

// filmCleanScenes clips the planner's scenes to their limits and drops empty entries.
func filmCleanScenes(in []filmScene) []filmScene {
	out := []filmScene{}
	for _, s := range in {
		c := filmScene{
			Title:  directorClipRunes(strings.TrimSpace(s.Title), filmSceneTitleMax),
			Goal:   directorClipRunes(strings.TrimSpace(s.Goal), filmSceneGoalMax),
			Time:   directorClipRunes(strings.TrimSpace(s.Time), filmSceneTextMax),
			Layout: directorClipRunes(strings.TrimSpace(s.Layout), filmSceneTextMax),
			State:  directorClipRunes(strings.TrimSpace(s.State), filmSceneTextMax),
			Ends:   directorClipRunes(strings.TrimSpace(s.Ends), filmSceneTextMax),
			// Transaction fields share the goal's limit.
			Want:     directorClipRunes(strings.TrimSpace(s.Want), filmSceneGoalMax),
			Obstacle: directorClipRunes(strings.TrimSpace(s.Obstacle), filmSceneGoalMax),
			Turn:     directorClipRunes(strings.TrimSpace(s.Turn), filmSceneGoalMax),
			Knows:    directorClipRunes(strings.TrimSpace(s.Knows), filmSceneTextMax),
			Identity: directorClipRunes(strings.TrimSpace(s.Identity), filmSceneTextMax),
		}
		if c.Title == "" && c.Goal == "" && c.Time == "" && c.State == "" && c.Ends == "" {
			continue
		}
		if len(out) == filmMaxShots {
			break
		}
		out = append(out, c)
	}
	return out
}

// filmNextScenes is the scene bible after a plan or edit with count scenes: the answer's scenes
// when they cover every scene (extra ones belong to shots that did not fit and are dropped),
// otherwise the current bible. A bible that no longer matches the scene count is kept but unused
// (filmAlignedScenes) until a later answer rewrites it.
func filmNextScenes(cur, answer []filmScene, count int) []filmScene {
	next := filmCleanScenes(answer)
	if count > 0 && len(next) >= count {
		return next[:count]
	}
	return cur
}

// filmAlignedScenes is the bible when it has exactly one entry per scene of the current shots.
func filmAlignedScenes(d *filmDocument) []filmScene {
	if len(d.Scenes) == 0 || len(d.Scenes) != len(filmScenes(d.Shots)) {
		return nil
	}
	return d.Scenes
}

// filmSceneAt is the bible entry of the scene holding shot index, or nil.
func filmSceneAt(d *filmDocument, index int) *filmScene {
	scenes := filmAlignedScenes(d)
	if scenes == nil {
		return nil
	}
	for n, idx := range filmScenes(d.Shots) {
		for _, i := range idx {
			if i == index {
				return &scenes[n]
			}
		}
	}
	return nil
}

// filmShotTail is the end of a shot's action, cut at a sentence start, for the next cut's prompt.
func filmShotTail(action string) string {
	action = strings.TrimSpace(action)
	if utf8.RuneCountInString(action) <= filmCutTailMax {
		return action
	}
	r := []rune(action)
	tail := string(r[len(r)-filmCutTailMax:])
	if i := strings.Index(tail, ". "); i >= 0 && i < len(tail)-2 {
		tail = tail[i+2:]
	}
	return strings.TrimSpace(tail)
}

// filmSceneLines writes the scene light and, for an angle cut, the moment the previous shot ended
// on, so every clip of a scene is the same place, light and moment seen from another camera.
func filmSceneLines(b *filmBrief) string {
	var w strings.Builder
	if b.Scene != nil {
		if t := filmText(b, b.Scene.Time); t != "" {
			fmt.Fprintf(&w, "[Scene light] Every shot of this scene has the same time of day, weather and light: %s. Keep this light direction and color exactly.\n", t)
		}
		if m := filmText(b, b.Scene.Layout); m != "" {
			fmt.Fprintf(&w, "[Place map] Fixed for every shot of this scene: %s A person written at a landmark stands at that landmark and at that distance from the others, with what is really behind it there; two landmarks are never merged into one.\n", m)
		}
		if id := filmText(b, b.Scene.Identity); id != "" {
			fmt.Fprintf(&w, "[Identity] %s The person on screen always keeps this actual identity's face and body, even while playing another role; never render the role's own face.\n", id)
		}
	}
	if after := filmText(b, b.After); after != "" {
		fmt.Fprintf(&w, "[Previous shot] The previous shot of this scene ended with: %s\nThis shot is a cut to a new camera angle of the very next moment: pick the action up exactly where it ended (match on action), in the same place and light, with everyone where they were and holding what they held; no reset, no time jump, no new establishing of the scene.\n", after)
	}
	if pos := filmText(b, b.Positions); pos != "" && len(b.Cast) > 0 {
		fmt.Fprintf(&w, "[Room positions] Earlier in this scene everyone was placed like this: %s\nEveryone stays in the same place in the room and in the same position relative to each other and to the furniture; only the camera has moved, so frame sides follow the new camera angle. Nobody changes place unless this shot's action moves them, and then they walk there on screen.\n", pos)
	}
	return w.String()
}

// filmScenePositions is the latest non-empty blocking before shot i in the same scene ("" when
// shot i opens a scene or nothing earlier in the scene has blocking).
func filmScenePositions(d *filmDocument, i int) string {
	for j := i - 1; j >= 0; j-- {
		if b := strings.TrimSpace(d.Shots[j].Blocking); b != "" {
			return b
		}
		if d.Shots[j].Transition == "cut" || j == 0 {
			break
		}
	}
	return ""
}
