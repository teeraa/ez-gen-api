package facade

// Episodes of a series. A film in the ภาพยนตร์ menu is one episode of a series, not a whole film:
// the planner reads what earlier episodes told, and every episode moves the series forward and
// ends open (a hook) instead of resolving everything. Users often do not know how many episodes
// there will be, so an episode closes the series only when the user says it is the last one; the
// planner then marks the story "finale" and later edits of that episode keep it.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// filmSeriesPrevFull is how many earlier episodes are told in full (synopsis and ending); older
// ones get their logline only, so a long series still fits the prompt.
const filmSeriesPrevFull = 3

// filmSeriesLastShots is how many closing shots tell the next episode where everyone was left.
const filmSeriesLastShots = 4

// filmSeriesEpisode is another episode as the planner reads it.
type filmSeriesEpisode struct {
	Episode  int    `json:"episode"`
	Title    string `json:"title,omitempty"`
	Logline  string `json:"logline,omitempty"`
	Synopsis string `json:"synopsis,omitempty"`
	// Ending is where the episode left its characters: its last scene's "ends", else its last shot.
	Ending string `json:"ending,omitempty"`
	Finale bool   `json:"finale,omitempty"`
	// LastShots are the last shots of the latest earlier episode: where each character was left.
	LastShots []string `json:"lastShots,omitempty"`
	// arc is the episode's story map (film_arc.go), read for upcomingBeats and never sent as is.
	arc *filmArc
}

// filmSeriesContext places the episode being planned in its series.
type filmSeriesContext struct {
	Series   string              `json:"series"`
	Episode  int                 `json:"episode"`
	Previous []filmSeriesEpisode `json:"previousEpisodes,omitempty"`
	// Next is the following episode when it already has a story: this one must lead into it.
	Next *filmSeriesEpisode `json:"nextEpisode,omitempty"`
	// Upcoming is the story the user already gave for the episodes still to come: the beats the
	// latest earlier episode with a story map left untold (film_arc.go).
	Upcoming []string `json:"upcomingBeats,omitempty"`
}

// filmSeriesOf reads an episode's story and ending from its document.
func filmSeriesOf(no int, title string, doc []byte) (filmSeriesEpisode, bool) {
	out := filmSeriesEpisode{Episode: no, Title: title}
	if len(doc) == 0 {
		return out, false
	}
	var d filmDocument
	if json.Unmarshal(doc, &d) != nil || d.Story == nil {
		return out, false
	}
	if out.Title == "" {
		out.Title = d.Story.Title
	}
	out.Logline, out.Synopsis, out.Finale = d.Story.Logline, d.Story.Synopsis, d.Story.Finale
	out.arc = d.Arc
	if out.arc == nil {
		out.arc = filmOutlineArc(d.Outline)
	}
	if n := len(d.Scenes); n > 0 {
		out.Ending = d.Scenes[n-1].Ends
	}
	if out.Ending == "" && len(d.Shots) > 0 {
		out.Ending = d.Shots[len(d.Shots)-1].Action
	}
	for _, sh := range d.Shots[max(0, len(d.Shots)-filmSeriesLastShots):] {
		out.LastShots = append(out.LastShots, directorClipRunes(strings.TrimSpace(sh.Action), 260))
	}
	out.Synopsis, out.Ending = directorClipRunes(out.Synopsis, 900), directorClipRunes(out.Ending, 500)
	return out, true
}

// seriesContext builds the series context of an episode. A failure only loses the context: the
// plan still runs as before.
func (f *FilmFacade) seriesContext(c context.Context, projectID, user string) *filmSeriesContext {
	p, s, _, e := f.store.Episode(c, projectID, user)
	if e != nil || p == nil || s == nil || p.SeriesID == nil {
		return nil
	}
	eps, e := f.store.SeriesEpisodes(c, p.SeriesID.String(), user)
	if e != nil {
		log.Printf("film: series context project=%s: %v", projectID, e)
		return nil
	}
	ctx := &filmSeriesContext{Series: s.Name, Episode: 1}
	if p.EpisodeNumber != nil {
		ctx.Episode = *p.EpisodeNumber
	}
	var prev []filmSeriesEpisode
	for i, ep := range eps {
		if ep.Project.ID == p.ID {
			if p.EpisodeNumber == nil {
				ctx.Episode = i + 1
			}
			continue
		}
		no := i + 1
		if ep.Project.EpisodeNumber != nil {
			no = *ep.Project.EpisodeNumber
		}
		title := ""
		if ep.Project.EpisodeTitle != nil {
			title = *ep.Project.EpisodeTitle
		}
		one, ok := filmSeriesOf(no, title, ep.Document)
		switch {
		case !ok:
		case no < ctx.Episode:
			prev = append(prev, one)
		case ctx.Next == nil || no < ctx.Next.Episode:
			next := one
			next.Synopsis, next.Ending, next.LastShots = directorClipRunes(next.Synopsis, 400), "", nil
			ctx.Next = &next
		}
	}
	for i := range prev {
		if i < len(prev)-1 {
			prev[i].LastShots = nil
		}
		if i < len(prev)-filmSeriesPrevFull {
			prev[i].Synopsis, prev[i].Ending = "", ""
		}
	}
	ctx.Previous = prev
	// The latest earlier episode with a story map says what is still to tell; a finale leaves nothing.
	for i := len(prev) - 1; i >= 0; i-- {
		if prev[i].arc != nil {
			if !prev[i].Finale {
				ctx.Upcoming = prev[i].arc.upcoming()
			}
			break
		}
	}
	return ctx
}

// filmSeriesText is the series part of every plan prompt.
func filmSeriesText(in *filmPlanJob) string {
	sc := in.Series
	if sc == nil {
		return ""
	}
	finale := in.Story != nil && in.Story.Finale
	var b strings.Builder
	fmt.Fprintf(&b, "Series: this is episode %d of the ongoing series \"%s\", not a complete film. ", sc.Episode, sc.Series)
	if len(sc.Previous) == 0 {
		b.WriteString("It is the first episode told so far: introduce the world, the main characters and the series' central conflict, and leave that conflict open. ")
	} else {
		b.WriteString("Continue from the earlier episodes (previousEpisodes below, in order): open from where the last one left the characters (its lastShots say where each of them is; anyone who was elsewhere is shown arriving), or make a time jump obvious on screen; a viewer starting with this episode still follows it. Never contradict what earlier episodes showed (who knows what, who is hurt, dead or gone, what was lost or won); pay off their open threads when it fits. ")
	}
	if len(sc.Upcoming) > 0 {
		b.WriteString("upcomingBeats (below) are the story the user already gave for the episodes still to come, in order: this episode continues from the first of them that earlier episodes have not shown, tells only as many as it holds, and never skips ahead or invents a different path. ")
	}
	if sc.Next != nil {
		b.WriteString("The next episode (nextEpisode below) is already planned: end this one so it leads into it. ")
	}
	if finale {
		b.WriteString("The user said this is the LAST episode: resolve the series' central conflict, pay off the main threads planted in earlier episodes and close the story; no cliffhanger. Keep \"finale\": true.\n")
	} else {
		b.WriteString("Episode shape: this episode has its own conflict, settled inside it, while the series' central conflict moves forward without being resolved. In the story craft, \"the ending\" is this episode's ending: it settles the episode's pressure, then opens a hook into the next episode (an unanswered question, a new threat, a reveal, a choice still to make). Plants may pay off in a later episode.\n")
		b.WriteString("Only when the user clearly says this is the series' last episode (ตอนสุดท้าย, ตอนจบของเรื่อง, อวสาน, ปิดเรื่อง, final episode, series finale) close the series instead, and answer \"finale\": true. A request about how this episode ends (\"แก้ตอนจบให้เศร้าขึ้น\") is not the series finale.\n")
	}
	if raw, e := json.Marshal(sc); e == nil {
		fmt.Fprintf(&b, "Series context: %s\n", raw)
	}
	return b.String()
}

// filmSeriesFinale reads the planner's finale answer: it turns the finale on when the user says
// so, and keeps the current value otherwise (a later edit never ends the series by itself).
func filmSeriesFinale(cur *filmStory, answer *bool) bool {
	if answer != nil && *answer {
		return true
	}
	return cur != nil && cur.Finale
}
