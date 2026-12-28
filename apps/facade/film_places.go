package facade

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Who and where. An old man last seen on a mountain at the end of one episode stood in front of the
// hero's house door in the next: the setups called him "the old man at the gate" (never by his
// element name), the place had both a road gate and a house door with nothing saying how far apart,
// no setup showed him arriving, and his hat was in the text but not in his spec.

// filmPlaceRules is the planner's rule for naming people and placing them.
const filmPlaceRules = `- Names: every time a character is mentioned in "action", "blocking", "camera" or a cut, write the exact element name with @ ("@ชายชราเงา at the yard gate"), in every setup they are in; never "the old man", "the girl", "he" as the first mention in a setup, and never a translation or romanization of the name. The video model draws whoever is not named that way as a stranger.
- Map of the place ("layout" of the scene, English, at most 60 words): where each fixed landmark stands and how far apart they are, seen from one stated camera side ("House with its plank door at the back left. Chopping stump in the middle of the yard, 4 steps in front of the door. Bamboo yard gate at the front right on the road edge, 8 steps from the house. The road runs off right toward the mountain."). Scenes in the same location repeat it word for word. A new location's spec says the same.
- Landmarks have full names: "the yard gate on the road", "the house door", "the back window"; never a bare "the gate", "the door" or "the entrance" in a place that has more than one opening.
- Position in every setup: each setup's "action" says at which landmark each visible person stands and how far from the other ("@A by the stump, @B 6 steps away in the yard gate, the dark road behind him"), and its "camera" says what is behind each of them from there. Someone at the yard gate has the road behind them, never the house wall.
- Arrivals: a character last seen somewhere else (an earlier scene, or lastShots of the previous episode) never simply stands in the new place. A setup of their own shows them coming, from the direction of where they were, to a named landmark, before they speak or are spoken to (@ชายชราเงา walks up the misty road from the mountain, his lantern swaying, and stops in the yard gate). A character who vanishes on purpose may appear without a walk only when someone on screen is startled by it.
- Looks come from the spec only: never write a hat, a beard, a garment or a hand prop that the character's spec does not have. A spec describes the person alone: no place, no pose, no framing ("stands on a cliff", "seen only as a silhouette"). When an existing spec hides or contradicts what this episode must show (a face never seen that now has a close-up), add a new character element with a new name and a complete spec that keeps everything already known, and use it in this episode.
`

// filmTagNames writes @ before every listed character's name that lacks it, so each setup is bound
// to that character's reference picture. Thai text and names glued into longer words are left alone.
func filmTagNames(text string, names []string) string {
	if text == "" || len(names) == 0 {
		return text
	}
	sorted := make([][]rune, 0, len(names))
	for _, n := range names {
		if n = filmElementName(n); n != "" {
			sorted = append(sorted, []rune(n))
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	// The names are Thai themselves: only the words around them tell the language of the text.
	rest := text
	for _, n := range sorted {
		rest = strings.ReplaceAll(rest, string(n), "")
	}
	if filmThai(rest) {
		return text
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) }
	src := []rune(text)
	var b strings.Builder
	for i := 0; i < len(src); {
		matched := 0
		if i == 0 || !word(src[i-1]) {
			for _, n := range sorted {
				if end := i + len(n); end <= len(src) && string(src[i:end]) == string(n) && (end == len(src) || !word(src[end])) {
					matched = len(n)
					break
				}
			}
		}
		if matched == 0 {
			b.WriteRune(src[i])
			i++
			continue
		}
		if i == 0 || src[i-1] != '@' && src[i-1] != '#' {
			b.WriteRune('@')
		}
		b.WriteString(string(src[i : i+matched]))
		i += matched
	}
	return b.String()
}

// filmTagShot tags the names of a planned shot's own characters in all its directions.
func filmTagShot(p *filmPlanShot) {
	names := append([]string{}, p.Characters...)
	for _, l := range p.Dialogue {
		names = append(names, l.Speaker)
	}
	p.Action, p.Camera, p.Blocking = filmTagNames(p.Action, names), filmTagNames(p.Camera, names), filmTagNames(p.Blocking, names)
	p.Cuts = append([]filmPlanCut(nil), p.Cuts...)
	for i := range p.Cuts {
		p.Cuts[i].Action, p.Cuts[i].Camera = filmTagNames(p.Cuts[i].Action, names), filmTagNames(p.Cuts[i].Camera, names)
	}
}

var (
	filmGateWord = regexp.MustCompile(`(?i)\bgate(way|post)?\b`)
	filmDoorWord = regexp.MustCompile(`(?i)\bdoor(way)?\b`)
	filmBareGate = regexp.MustCompile(`(?i)\b(at|in|by|near|through|toward|towards|from|beside) the (gate|door|doorway|gateway|entrance)\b(?: (?:of|on|to|at) the \w+)?`)
)

// filmPlaceIssues lists the characters a shot shows without naming them, and landmarks that could be
// either of two openings.
func filmPlaceIssues(sh filmPlanShot, elements []filmPlanElement) []string {
	out := []string{}
	if len(sh.Cuts) > 0 {
		text := ""
		for _, c := range sh.Cuts {
			text += c.Camera + "\n" + c.Action + "\n"
		}
		for _, n := range sh.Characters {
			if n = filmElementName(n); n != "" && !strings.Contains(text, n) {
				out = append(out, fmt.Sprintf("@%s is in \"characters\" but no setup names them; write @%s in every setup that shows them instead of a description or a translated name", n, n))
			}
		}
	}
	spec := ""
	for _, e := range elements {
		if e.Kind == "location" && filmElementName(e.Name) == filmElementName(sh.Location) {
			spec = e.Spec
		}
	}
	if !filmGateWord.MatchString(spec) || !filmDoorWord.MatchString(spec) {
		return out
	}
	for k, c := range sh.Cuts {
		if m := filmBareGate.FindString(c.Action); m != "" && len(strings.Fields(m)) == 3 {
			out = append(out, fmt.Sprintf("setup %d says %q in a place with a gate and a house door; name the landmark in full (the yard gate on the road, the house door)", k+1, m))
		}
	}
	return out
}
