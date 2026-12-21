package facade

// Story map (แผนเรื่อง) of a series. Users often hand the film chat a whole story (a fairy tale
// from the mother's order to the rescue) for one episode of 15 seconds. Told at once, it came out
// as a crammed summary: every beat squeezed into one shot, a payoff whose plant nobody saw, a
// rescue nobody set up. The outline now lists the whole story as beats, tells only as many as the
// episode's seconds hold, and keeps the rest for later episodes. Each episode's document carries
// the map: its beats from this episode on and how many this episode tells ("to"). The next
// episode's planner continues from the first beat not told yet. No beat is dropped or crammed;
// only when the user asks for the whole story in one episode ("single"), or in the series' last
// episode, is it compressed: one central moment is shown and the other beats stay as visible
// traces in the frame.

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	filmArcMaxBeats   = 40
	filmArcBeatRunes  = 300
	filmArcBeatSecond = 5
)

// filmArc is the story map as an episode stores it.
type filmArc struct {
	// Beats is the story from this episode on, in story order (Thai), one on-screen event each.
	Beats []string `json:"beats"`
	// To is how many of the first beats this episode tells.
	To int `json:"to"`
	// Single: the user asked for the whole story in this one episode.
	Single bool `json:"single,omitempty"`
}

// filmArcCapacity is how many story beats an episode of these seconds tells without rushing.
func filmArcCapacity(seconds int) int {
	return min(max(seconds/filmArcBeatSecond, 2), filmArcMaxBeats)
}

// filmArcOf reads the story map of an outline answer, cleaned; nil when it has none.
func filmArcOf(o *filmOutline) *filmArc {
	if o == nil {
		return nil
	}
	a := &filmArc{Single: o.Single}
	for _, b := range o.Beats {
		if b = strings.TrimSpace(b); b != "" && len(a.Beats) < filmArcMaxBeats {
			a.Beats = append(a.Beats, directorClipRunes(b, filmArcBeatRunes))
		}
	}
	if len(a.Beats) == 0 {
		return nil
	}
	a.To = min(max(o.To, 1), len(a.Beats))
	if a.Single || o.Finale {
		a.To = len(a.Beats)
	}
	return a
}

// filmOutlineArc reads the story map of a stored outline (JSON); nil when it has none.
func filmOutlineArc(outline string) *filmArc {
	if outline == "" {
		return nil
	}
	var o filmOutline
	if json.Unmarshal([]byte(outline), &o) != nil {
		return nil
	}
	return filmArcOf(&o)
}

// upcoming is the beats this episode leaves for later episodes.
func (a *filmArc) upcoming() []string {
	if a == nil || a.Single || a.To >= len(a.Beats) {
		return nil
	}
	return append([]string{}, a.Beats[a.To:]...)
}

// filmArcText is the story map part of the outline prompt.
func filmArcText(in *filmPlanJob) string {
	n := filmArcCapacity(in.TargetSeconds)
	var b strings.Builder
	fmt.Fprintf(&b, `Story map: the user may hand you more story than one episode can hold. This episode is %d seconds and tells at most %d story beats (a beat is one thing that happens on screen, about %d seconds).
- "beats": the whole story from this episode on, in story order, in plain Thai: everything the user gave, plus what the story needs to make sense (the visible cause of every later beat, such as who gave the prop and why). One beat per entry, each a visible action with its cause, never a summary of several events.
`, in.TargetSeconds, n, filmArcBeatSecond)
	if in.Series != nil && len(in.Series.Upcoming) > 0 {
		b.WriteString(`- The series context's upcomingBeats are the story the user already gave for this and later episodes: "beats" starts from them, in their order, changed only as the user now asks (beats the earlier episodes already showed are left out).
`)
	}
	fmt.Fprintf(&b, `- "to": how many of the first beats THIS episode tells, at most %d. Tell them fully on screen, unhurried: the setup is seen before the turn, and each beat gets its own time. Never skip a beat that causes a later one, never cram later beats in and never drop them: beats after "to" wait for the next episodes. When the whole story fits, "to" is the last beat.
- The outline (title, logline, story engine, scenes, setups, opening and closing image, key images) covers only beats 1 to "to". Its ending lands beat "to" and hooks into the next beat; a plant whose payoff is a later beat may be planted now and paid off in a later episode.
- "single": true only when the user clearly asks for the whole story in this one episode (จบในตอนเดียว, ตอนเดียวจบ, ไม่ต้องแบ่งตอน, เล่าให้จบในคลิปเดียว, one episode). Then, and in the series' last episode, "to" is the last beat, yet the episode still acts out at most %d beats on screen: choose the one central moment (usually the turn) for the scenes, and let the other beats be seen as traces in the frame (a prop, a costume, a wound, an object in the room) instead of rushing through them. Say in "reply" which beats were left as traces.
`, n, n)
	return b.String()
}

// filmArcFollow tells the story and shot stages which beats this episode films.
func filmArcFollow(in *filmPlanJob) string {
	a := filmOutlineArc(in.Outline)
	if a == nil {
		return ""
	}
	told, _ := json.Marshal(a.Beats[:a.To])
	if a.Single {
		return fmt.Sprintf("Story map: the user asked for the whole story in this one episode (beats %s). The approved outline already chose the one moment acted out on screen and which beats stay as traces in the frame: film only that, never rush through the other beats.\n", told)
	}
	later := a.upcoming()
	if len(later) == 0 {
		return ""
	}
	rest, _ := json.Marshal(later)
	return fmt.Sprintf("Story map: this episode tells only beats 1-%d of the story %s, fully and unhurried. The later beats %s belong to later episodes: never show or start them (beyond the outline's closing hook), even when the user request below tells the whole story.\n", a.To, told, rest)
}

// arcText is the story map as the outline's chat text shows it.
func (a *filmArc) arcText() string {
	if a == nil {
		return ""
	}
	var b strings.Builder
	if a.Single || a.To >= len(a.Beats) {
		fmt.Fprintf(&b, "\nแผนเรื่อง (ตอนนี้เล่าครบ %d จังหวะ)\n", len(a.Beats))
	} else {
		fmt.Fprintf(&b, "\nแผนเรื่อง (ตอนนี้เล่า %d จาก %d จังหวะ ที่เหลือยกไปตอนถัดไป)\n", a.To, len(a.Beats))
	}
	for i, beat := range a.Beats {
		mark := "✓"
		if i >= a.To {
			mark = "→"
		}
		fmt.Fprintf(&b, "%s %d. %s\n", mark, i+1, beat)
	}
	return b.String()
}
