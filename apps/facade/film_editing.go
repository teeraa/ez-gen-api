package facade

import (
	"regexp"
	"strings"
)

// How films are cut by default. A reference film the product follows (45 s) has 26 setups of about
// 1.7 s: nearly all of them locked-off, one physical action each, an action always answered by what
// is seen or by a face, and earlier setups coming back unchanged. One generated clip holds several
// such setups, so place, light, clothes and positions are made together and cannot drift apart.

// filmEditingRules is the default editing style given to every planning stage.
const filmEditingRules = `- Editing style (the default for every film): short STATIC setups joined by hard cuts, at real speed. The energy comes from what people do and from the cuts, never from the camera. A setup is one camera position; it lasts 1.5-3 seconds (1 second for an insert, up to 4 for a face the story needs to rest on, and as long as a spoken line needs).
- One clip, several setups: every shot in the JSON is one generated clip of 6-10 seconds that holds 3-5 setups in its "cuts" timeline: "from" and "to" in steps of 0.5 seconds, the first from 0, each from where the previous one ended, the last ending at the shot's seconds, "same": false for every new setup. Setups made in one clip share the same place, light, clothes and positions, so keep a run of action and its reactions together in one clip. A clip of 4-5 seconds holds 1-3 setups. Use one setup for a whole clip only for a line that needs it, or when the user asks for a long take. Every "camera" of a cut stays under 180 characters. Whenever you write or edit a shot, write its complete "cuts" timeline to match; the shot's "action" and "camera" still summarize the whole clip.
- One setup, one action: each cut's "action" is a single physical thing that starts and lands inside its seconds (she drops to her knees at the well; the dog puts its paws on the rim; a hand grips the glove). It names who does it, with which hand, toward what. No waiting, no posing, no mood without an action.
- Inserts (a hand, an object) last 1-1.5 seconds and show a whole gesture at normal speed: the object is seen first, the hand comes into frame, takes it, and the cut falls as the gesture lands. Never open on a hand already closed around the thing, never hold a finished grip, and never spend a setup on fingers slowly tightening. The next setup of that person still shows the hand where the insert left it; when that is awkward, end the clip on the insert. Frame a hand insert wide enough for the wrist and the sleeved forearm: its "camera" says from which side of the frame the arm comes in, and its "action" names the sleeve; never frame fingers or a fist alone. An insert of an object may lead into the scene that explains it.
- Action, then answer: cut from an action to what it causes. Someone looks -> what they see, from where they stand -> their face reacting. Someone reaches -> the insert of the hand -> who receives it. Someone runs in -> the wide that shows where to. Every story beat is told in 2-3 such setups, so a viewer without sound follows it.
- Nothing contradicts across a cut: the next setup begins at the exact moment the previous one ended, with the same pose, the same hand, the same object in the same place, the same light and weather, wet or snowy clothes still wet or snowy. What a person looks at is where the next setup shows it: someone looking down into a well is seen from below against the sky, and those below look up. Someone who enters frame-right came from frame-left in the setup before.
- No jump cuts: two setups in a row that show the same person never share the camera side and background, and nobody changes pose, facing or place on the cut itself. If a person faces someone with their back to the camera, their face is seen only from that someone's side: write the next setup as the reverse ("from the doorstep looking out to the street"), with what is really behind them there, and the other person as a soft shoulder in the foreground or out of frame. Any turn of the head or body is an "action" inside a setup, before or after the cut. In a two-person exchange the pattern is over A's shoulder -> reverse over B's shoulder, eyes on each other, never on the lens.
- Vary the size on every cut: wide -> insert -> medium -> close-up, never the same framing twice in a row. Come back to an earlier setup instead of inventing a new one when the action returns there, and then repeat its "camera" words exactly: same side, same lens, same background. A scene has one wide master and at most 4-6 setups in all.
`

// filmLockedSetups is the camera line of a multi-shot clip whose setups are all static.
const filmLockedSetups = "Every shot of the sequence is filmed on a locked tripod: inside a shot the framing does not change at all, no zoom, no push in or pull out, no pan, tilt, dolly, orbit or handheld drift. The view changes only at the hard cuts."

// filmOneMoment ties the setups of one clip to one place and one running action.
const filmOneMoment = "All shots of the sequence are one continuous moment in one place, filmed from different positions: the same set layout, weather, light, clothes, props in the same hands and people in the same positions. Each shot begins exactly where the action of the shot before it ended, nothing is repeated, skipped or contradicted; whoever is screen-left stays screen-left; what a person looks at is where the next shot shows it. No jump cuts: across a cut a person keeps the same pose, body direction and gaze target; when the camera goes to the other side of them, the background behind them changes to that side of the place. Nobody spins toward the camera on a cut, and nobody looks into the lens.\n"

// filmStillSequence reports whether no segment of a timeline moves the camera.
func filmStillSequence(sh *filmShot) bool {
	for i, c := range sh.Cuts {
		cam := c.Camera
		if i == 0 && strings.TrimSpace(cam) == "" {
			cam = sh.Camera
		}
		if !filmStillCamera(cam) {
			return false
		}
	}
	return true
}

var (
	filmMoveMentionThai = regexp.MustCompile(`ซูม|แพน|แพลน|ดอลลี่|ทิลต์|แทร็กกิ้ง|แฮนด์เฮลด์|โดรน|กล้อง\S*(ขยับ|เคลื่อน|ตาม|หมุน|ถอย|ดัน|วน|สั่น|ลอย|พุ่ง)|(ขยับ|เคลื่อน|หมุน|ดัน|ถอย|วน)กล้อง`)
	filmMoveMention     = regexp.MustCompile(`\b(zoom(s|ing)?|pan(s|ning)?|tilt(s|ing)?|doll(y|ies|ying)|push(es|ing)?[- ]?in|pull(s|ing)?[- ]?(back|out)|track(s|ing)?|orbit(s|ing)?|crane|handheld|hand-held|steadicam|gimbal|drone|arc(s|ing)? (shot|around)|whip[- ]pan|(camera|lens)[^.;,]*\b(mov\w*|follow\w*|drift\w*|glid\w*|circl\w*|travel\w*|rotat\w*|float\w*|sway\w*))\b`)
	filmMoveRefused     = regexp.MustCompile(`\b(no|not|never|without|don't|avoid|stop|static|locked)\b|ไม่|ห้าม|เลิก|งด|อย่า|หยุด|นิ่ง|เอาออก`)
	filmSlowMention     = regexp.MustCompile(`(?i)slow[\s-]*mo|slo-?mo|speed[\s-]*ramp|time[\s-]*lapse|bullet[\s-]*time|สโลว์|สโลโม|ภาพช้า|ไทม์แลป`)
	filmButClause       = regexp.MustCompile(`แต่|\bbut\b|\n`)
)

// filmTextAsks reads one message: whether it mentions a subject at all, and whether it asks for it
// (rather than refuses it) in any of its parts.
func filmTextAsks(text string, mentions ...*regexp.Regexp) (mentioned, asks bool) {
	for _, part := range filmButClause.Split(strings.ToLower(text), -1) {
		for _, m := range mentions {
			if m.MatchString(part) {
				mentioned = true
				if !filmMoveRefused.MatchString(part) {
					asks = true
				}
			}
		}
	}
	return mentioned, asks
}

// filmUserAsks reports whether the user or a chosen skill asked for something: the user's newest
// message that mentions it decides, then the skills.
func filmUserAsks(in *filmPlanJob, mentions ...*regexp.Regexp) bool {
	if mentioned, asks := filmTextAsks(in.Prompt, mentions...); mentioned {
		return asks
	}
	for i := len(in.History) - 1; i >= 0; i-- {
		if in.History[i].Role != "user" {
			continue
		}
		if mentioned, asks := filmTextAsks(in.History[i].Text, mentions...); mentioned {
			return asks
		}
	}
	for _, s := range in.Skills {
		for _, sentence := range strings.FieldsFunc(s.Directive, func(r rune) bool { return r == '.' || r == ';' || r == '\n' }) {
			if _, asks := filmTextAsks(sentence, mentions...); asks {
				return true
			}
		}
	}
	return false
}

var (
	// filmMovePhrase is a camera move as the planner writes it, with its adverb and its target.
	filmMovePhrase = regexp.MustCompile(`(?i)\b((very|extremely|slow|slowly|gentle|gently|subtle|subtly|smooth|smoothly|quick|quickly|fast|slight|slightly|steady|gradual|gradually|soft|softly)[ ,]+)*(push(es|ing)?[- ]?(in|out|closer|forward|toward|towards)|pull(s|ing)?[- ]?(back|out|away)|zoom(s|ing)?([- ](in|out|closer))?|crash[- ]zoom|doll(y|ies|ying)([- ](in|out|back|left|right|forward|zoom))?|(whip[- ])?pan(s|ning)?([- ](left|right|up|down|across))?|tilt(s|ing)?([- ](up|down))?|orbit(s|ing)?|arc(s|ing)?|circl(es|ing)|cran(e|es|ing)([- ](up|down))?|track(s|ing)?|follow(s|ing)|drift(s|ing)?|glid(e|es|ing)|creep(s|ing)?|sway(s|ing)?|handheld|hand-held|steadicam|gimbal|eas(es|ing)[- ](in|out|back))\b(\s+(in|on|onto|to|toward|towards|into|from|around|across|along|alongside|with|past|behind|beside|over|her|him|them|the|his|their|@)[^,.;]*)?`)
	// filmCameraLeftover is a clause with nothing left in it once its move is gone.
	filmCameraLeftover = regexp.MustCompile(`(?i)^(\s|the|a|an|and|then|as|while|camera|lens|shot|move|movement|motion|that|which|it|is|very|slow|slowly|slight|slightly|gentle|subtle|one|single|with)*$`)
	filmFollowMove     = regexp.MustCompile(`(?i)\b(track(s|ing)?|follow(s|ing)?|travel(s|ling|ing)?|steadicam|alongside)\b`)
	filmOtherMove      = regexp.MustCompile(`(?i)\b(push(es|ing)?[- ]?in|pull(s|ing)?[- ]?(back|out)|zoom(s|ing)?|doll(y|ies|ying)|pan(s|ning)?|tilt(s|ing)?|orbit(s|ing)?|arc(s|ing)?|circl(es|ing)|cran(e|es|ing))\b`)
	filmTravels        = regexp.MustCompile(`(?i)\b(walk|run|ran\b|running|sprint|jog|rid(e|es|ing)\b|driv(e|es|ing)\b|chas(e|es|ing)\b|dash|flee|gallop|stride|march|rush|race|racing)`)
	filmCameraSentence = regexp.MustCompile(`(?i)\b(the )?camera\b`)
	filmSlowPhrase     = regexp.MustCompile(`(?i),?\s*\b((in|into|as|with)\s+)?((an?|extreme|dramatic|brief|subtle|slight|beautiful)\s+)*(slow[\s-]*mo(tion)?|slo-?mo|speed[\s-]*ramp(s|ed|ing)?|bullet[\s-]*time)\b`)
)

// filmStillText rewrites a camera line without its moves: "Slow tracking medium shot, 35mm, the
// camera pushes in" becomes "Static locked-off medium shot, 35mm". A line without a move, one typed
// in Thai, and one that follows a person who really travels or, in a fight scene, a blow that lands are returned as they are.
func filmStillText(camera, action string, fight ...bool) string {
	bare := filmNegatedMove.ReplaceAllString(strings.ToLower(camera), "")
	if strings.TrimSpace(camera) == "" || !filmMovePhrase.MatchString(bare) || filmThai(camera) {
		return camera
	}
	if filmFollowMove.MatchString(bare) && !filmOtherMove.MatchString(bare) && (strings.TrimSpace(action) == "" || filmTravels.MatchString(action) || len(fight) > 0 && fight[0] && filmHitCamera(action)) {
		return camera
	}
	kept := []string{}
	for _, clause := range filmClauses(camera) {
		if filmNegatedMove.MatchString(strings.ToLower(clause)) {
			continue // "no zoom": said once more, better, by the prompt itself.
		}
		if rest := filmMovePhrase.ReplaceAllString(clause, ""); rest != clause {
			clause = strings.Join(strings.Fields(rest), " ")
			if filmCameraLeftover.MatchString(clause) {
				continue
			}
		}
		if clause = strings.TrimSpace(clause); clause != "" {
			kept = append(kept, clause)
		}
	}
	out := strings.Join(kept, ", ")
	if !filmStaticCamera(out) {
		out = strings.TrimSpace("Static locked-off " + out)
	}
	return out
}

// filmStillAction drops the sentences of an action that move the camera.
func filmStillAction(action string) string {
	if filmThai(action) || !filmCameraSentence.MatchString(action) {
		return action
	}
	kept, dropped := []string{}, false
	for _, s := range strings.SplitAfter(action, ". ") {
		if filmCameraSentence.MatchString(s) && !filmTravels.MatchString(s) && filmMovePhrase.MatchString(filmNegatedMove.ReplaceAllString(strings.ToLower(s), "")) {
			dropped = true
			continue
		}
		kept = append(kept, s)
	}
	if out := strings.TrimSpace(strings.Join(kept, "")); dropped && out != "" {
		return out
	}
	return action
}

// filmRealTimeText takes slow motion out of a planned text, leaving a refusal of it alone.
func filmRealTimeText(text string) string {
	if !filmSlowMotion.MatchString(filmNoSlowMotion.ReplaceAllString(text, " ")) || filmNoSlowMotion.MatchString(text) {
		return text
	}
	if out := strings.TrimSpace(filmSlowPhrase.ReplaceAllString(text, "")); out != "" {
		return out
	}
	return text
}

var filmClauseEnd = regexp.MustCompile(`[,;]\s*|\.\s+|\.$`)

func filmClauses(s string) []string { return filmClauseEnd.Split(s, -1) }

// filmThai reports whether a text is written in Thai. Element names are Thai inside the planner's
// English ("medium shot, @เมย์ left"), so a few Thai words do not make a text Thai.
func filmThai(s string) bool {
	thai, latin := 0, 0
	for _, r := range s {
		switch {
		case r >= 'ก' && r <= '๛':
			thai++
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			latin++
		}
	}
	return thai > latin
}

// filmPlanDefaults holds the planner to the default style where the user asked for nothing else:
// static cameras and real speed. A camera line already in the episode is the user's and stays.
type filmPlanDefaults struct {
	still, realTime bool
	// fight: the job's story may have fights, so a setup of a blow may keep its tracking camera.
	fight bool
	own   map[string]bool
}

func filmPlanDefaultsOf(in *filmPlanJob) filmPlanDefaults {
	d := filmPlanDefaults{
		still:    !filmUserAsks(in, filmMoveMention, filmMoveMentionThai),
		realTime: !filmUserAsks(in, filmSlowMention),
		fight:    filmActionStory(in),
		own:      map[string]bool{},
	}
	for _, sh := range in.Shots {
		d.own[strings.TrimSpace(sh.Camera)] = true
		for _, c := range sh.Cuts {
			d.own[strings.TrimSpace(c.Camera)] = true
		}
	}
	return d
}

// apply rewrites one planned shot in place. It returns whether anything changed.
func (d filmPlanDefaults) apply(sh *filmPlanShot) bool {
	if sh == nil || sh.Keep > 0 {
		return false
	}
	changed := false
	set := func(p *string, v string) {
		if *p != v {
			*p, changed = v, true
		}
	}
	fix := func(camera, action *string) {
		if d.still && !d.own[strings.TrimSpace(*camera)] {
			set(camera, filmStillText(*camera, *action, d.fight || sh.fight))
		}
		if d.still {
			set(action, filmStillAction(*action))
		}
		if d.realTime {
			set(camera, filmRealTimeText(*camera))
			set(action, filmRealTimeText(*action))
		}
	}
	fix(&sh.Camera, &sh.Action)
	if len(sh.Cuts) > 0 {
		// The caller's slice is shared with the raw answer: change a copy.
		sh.Cuts = append([]filmPlanCut(nil), sh.Cuts...)
		for i := range sh.Cuts {
			fix(&sh.Cuts[i].Camera, &sh.Cuts[i].Action)
		}
	}
	return changed
}
