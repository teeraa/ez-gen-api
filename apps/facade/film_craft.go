package facade

import (
	"fmt"
	"log"
	"regexp"
	"strings"
)

// Craft checks. The planning rules are long, and the planner breaks some of them in every plan; the
// user then had shots rewritten by hand for the same few faults. The faults that can be read from
// the text are checked here, and the planner gets its own answer back once with what is wrong. The
// checks only name faults that are certain from the words: the rest is the audit's work.

// filmCraftContext is what the checks need to know besides the shots.
type filmCraftContext struct {
	// fight: this run of shots tells a fight or a chase.
	fight bool
	// longTake: the user or a skill asked for long takes.
	longTake bool
	elements []filmPlanElement
}

var (
	filmLongTakeMention = regexp.MustCompile(`(?i)\b(long|single|one)[- ](take|shot)s?\b|ลองเทค|เทคเดียว|ช็อตยาว|ไม่ตัด`)
	filmInsertCamera    = regexp.MustCompile(`(?i)\binsert\b|extreme close`)
	filmInsertHand      = regexp.MustCompile(`(?i)\b(hands?|fists?|fingers?|thumbs?|palms?)\b`)
	filmArmSeen         = regexp.MustCompile(`(?i)\b(wrists?|forearms?|arms?|sleeve[sd]?|cuffs?)\b`)
	filmPinned          = regexp.MustCompile(`(?i)\b(is|are|lies|already|held|stands) (\w+ )?(pinned|cornered|disarmed|wounded|beaten|trapped|surrounded|overpowered)\b`)
	filmFrameSize       = regexp.MustCompile(`(?i)\b(extreme wide|wide|medium[- ]wide|medium close(-up)?|medium|extreme close(-up)?|close(-up)?|insert)\b`)
	filmFrameLens       = regexp.MustCompile(`(?i)\b\d{2,3} ?mm\b`)
)

func filmCraftContextOf(in *filmPlanJob, elements []filmPlanElement, fight bool) filmCraftContext {
	return filmCraftContext{fight: fight, longTake: filmUserAsks(in, filmLongTakeMention), elements: elements}
}

// filmCraftIssues lists the faults of planned shots, as feedback the planner can act on.
func filmCraftIssues(shots []filmPlanShot, x filmCraftContext) []string {
	out := []string{}
	add := func(i int, format string, a ...any) {
		out = append(out, fmt.Sprintf("shot %d: ", i+1)+fmt.Sprintf(format, a...))
	}
	setups, idle, hits := 0, 0, 0
	for i, sh := range shots {
		if sh.Keep > 0 {
			continue
		}
		if sh.Seconds >= 6 && len(sh.Cuts) < 2 && !x.longTake && sh.Transition != "continue" && len(sh.Dialogue) == 0 {
			add(i, "%d seconds in one setup; cut it into 3-5 setups", sh.Seconds)
		}
		if x.fight && filmPinned.MatchString(sh.Action) && (i == 0 || !filmPinnedBefore(shots[i-1])) {
			add(i, "opens on someone already pinned or beaten; show the blows that put them there first")
		}
		for _, s := range filmPlaceIssues(sh, x.elements) {
			add(i, "%s", s)
		}
		room := filmRoomElement(x.elements, sh.Location)
		prevIdle := false
		for k, c := range sh.Cuts {
			setups++
			still := filmStaticIdle(c.Action) && !filmCutHasLine(sh, c)
			if still {
				idle++
			}
			if filmHitCamera(c.Action) {
				hits++
			}
			// In a quiet film one person looks and another looks back: only the same person twice is idle.
			if still && prevIdle && (x.fight || filmFirstName(c.Action) != "" && filmFirstName(c.Action) == filmFirstName(sh.Cuts[k-1].Action)) {
				add(i, "setups %d and %d both only show someone standing or looking; give one of them a physical action or remove it", k, k+1)
			}
			prevIdle = still
			if filmInsertCamera.MatchString(c.Camera) && filmInsertHand.MatchString(c.Action) && !filmArmSeen.MatchString(c.Camera+" "+c.Action) {
				add(i, "setup %d is an insert of a hand with no wrist or sleeved forearm in frame; say from which side the sleeved arm comes in", k+1)
			}
			if room && filmFromOutside.MatchString(c.Camera) {
				add(i, "setup %d films from the street, but the shot's location is the room; move it to a shot at the outside location", k+1)
			}
			if k > 0 && !c.Same && filmSameFraming(sh.Cuts[k-1], c) {
				add(i, "setups %d and %d have the same size and lens on the same person: a jump cut; change the size and the side", k, k+1)
			}
			if x.fight && filmBlow.MatchString(c.Action) && !filmBlowLands.MatchString(c.Action) {
				next := ""
				if k+1 < len(sh.Cuts) {
					next = sh.Cuts[k+1].Action
				} else if i+1 < len(shots) {
					if n := shots[i+1]; len(n.Cuts) > 0 {
						next = n.Cuts[0].Action
					} else {
						next = n.Action
					}
				}
				if !filmBlowLands.MatchString(next) {
					add(i, "setup %d attacks and nothing shows the result; show it land, be blocked or be dodged there or in the next setup", k+1)
				}
			}
		}
	}
	if x.fight && setups >= 3 {
		if hits*2 < setups {
			out = append(out, fmt.Sprintf("this is a fight or chase, but only %d of %d setups have anyone attacking, defending or running; rewrite it as full-force exchanges with visible results", hits, setups))
		}
		if idle*4 > setups {
			out = append(out, fmt.Sprintf("%d of %d setups only show people standing, holding or watching; replace them with blows and their results", idle, setups))
		}
	}
	return out
}

func filmPinnedBefore(sh filmPlanShot) bool {
	text := sh.Action
	for _, c := range sh.Cuts {
		text += " " + c.Action
	}
	return filmBlow.MatchString(text)
}

// filmCutHasLine reports whether a line starts inside a setup: speaking is its action.
func filmCutHasLine(sh filmPlanShot, c filmPlanCut) bool {
	for _, l := range sh.Dialogue {
		if l.At >= c.From && l.At < c.To {
			return true
		}
	}
	return false
}

// filmRoomElement reports whether a location's spec describes a room, not a place outdoors.
func filmRoomElement(elements []filmPlanElement, name string) bool {
	name = filmElementName(name)
	for _, e := range elements {
		if e.Kind == "location" && filmElementName(e.Name) == name {
			return filmRoomSpec.MatchString(e.Spec) && !filmStreetSpec.MatchString(e.Spec)
		}
	}
	return false
}

// filmSameFraming reports whether two setups in a row look at the same people alike: the same size
// and lens, and the same first named person.
func filmSameFraming(a, b filmPlanCut) bool {
	size, lens := filmFrameSize.FindString(a.Camera), filmFrameLens.FindString(a.Camera)
	if size == "" || lens == "" || !strings.EqualFold(size, filmFrameSize.FindString(b.Camera)) || !strings.EqualFold(lens, filmFrameLens.FindString(b.Camera)) {
		return false
	}
	who := filmFirstName(a.Action)
	return who != "" && who == filmFirstName(b.Action) && !filmHitCamera(b.Action)
}

var filmNamed = regexp.MustCompile(`@[\p{L}\p{M}\p{N}_]+`)

func filmFirstName(s string) string { return filmNamed.FindString(s) }

// filmPlanRepair is the prompt suffix that sends an answer's faults back to the planner.
func filmPlanRepair(dialogue, craft []string) string {
	s := ""
	if len(dialogue) > 0 {
		s = filmDialogueRepair(dialogue)
	}
	if len(craft) > 0 {
		s += "\nYour previous answer has these faults: " + strings.Join(craft, "; ") + ". Answer again with the complete corrected JSON. Fix every one of them, change nothing the user asked for, and keep the story, the total length and the lines."
	}
	return s
}

// filmPickRepaired returns the repaired shots when they are better: no more dialogue faults and
// fewer faults in all.
func filmPickRepaired(job string, old, fixed []filmPlanShot, x filmCraftContext) bool {
	if len(fixed) == 0 {
		return false
	}
	d0, d1 := len(filmPlanDialogueIssues(old)), len(filmPlanDialogueIssues(fixed))
	c0, c1 := len(filmCraftIssues(old, x)), len(filmCraftIssues(fixed, x))
	better := d1 < d0 || d1 == d0 && c1 < c0
	log.Printf("film: job=%s repair: dialogue %d->%d craft %d->%d used=%v", job, d0, d1, c0, c1, better)
	return better
}
