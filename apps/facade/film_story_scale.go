package facade

// Story size and coherence for outlines and story stages. A short film given the structure of a
// long one reads as a confusing summary: a 20-second outline once held five scenes, three
// conflicts, orbital jargon, and plants, an ending and a closing image that no scene showed. The
// scale rule sizes the story to its seconds; the coherence rule ties every outline field to the
// scenes, so nothing is told that the camera does not show.

import "fmt"

// filmStoryScale is the story size a film of these seconds can hold.
func filmStoryScale(seconds int) string {
	scenes, cast, setups := "2-3 scenes", "the protagonist and at most one other character", "at most one plant and payoff"
	switch {
	case seconds > 90:
		scenes, cast, setups = "scenes of 10-30 seconds", "the protagonist and at most three other characters", "at most three plants and payoffs"
	case seconds > 45:
		scenes, cast, setups = "3-5 scenes", "the protagonist and at most two other characters", "at most two plants and payoffs"
	case seconds > 30:
		scenes, cast, setups = "2-4 scenes", "the protagonist and at most two other characters", "at most one plant and payoff"
	}
	return fmt.Sprintf(`Story size for %d seconds: %s, %s, ONE conflict and ONE turn, %s; no subplot, no backstory, no second mystery. A scene holds at most one story beat per 4-5 seconds (a beat is one thing that happens on screen); when the idea holds more than that, keep the strongest thread and drop the rest instead of cramming.
Clarity: a viewer who sees only the clips, with no synopsis, understands who wants what, what stops them and what changed. Every story point is a visible action or object; no technical jargon, abstract meaning or symbolism that the images cannot show; write in plain everyday Thai.
Coherence: every field tells the same film as the scenes. The opening image is the first image of scene 1 and the closing image the last image of the last scene; the turn and the ending happen inside named scenes, in that order; each plant is shown in an early scene's beat and its payoff in a later scene's beat; the ending describes only what the scenes show. Leave a field empty rather than invent something no scene shows.
`, seconds, scenes, cast, setups)
}
