package facade

// Shot timeline: a shot's cuts can carry times ("from"/"to" seconds) so the agent says what
// happens from which second to which, either as timed beats of one camera ("same") or as hard
// cuts to new angles inside one generated clip. Times are fitted to the shot, never rejected:
// the planner may lengthen a shot after writing its timeline.

import (
	"math"
	"strconv"
)

// filmCutTimeMin is the shortest segment a timeline keeps; shorter ones void the times.
const filmCutTimeMin = 0.5

// filmFitCutTimes makes cut times a gapless timeline of the shot: untimed cuts stay untimed,
// broken times (a gap, an overlap or a segment under filmCutTimeMin) are dropped, and a timeline
// that does not end at the shot's seconds is scaled to it, in half seconds.
func filmFitCutTimes(cuts []filmCut, seconds int) []filmCut {
	clear := func() []filmCut {
		for i := range cuts {
			cuts[i].From, cuts[i].To = 0, 0
		}
		return cuts
	}
	timed := false
	for _, c := range cuts {
		if c.From != 0 || c.To != 0 {
			timed = true
		}
	}
	if !timed || seconds <= 0 || len(cuts) == 0 {
		return clear()
	}
	at := 0.0
	for _, c := range cuts {
		if math.Abs(c.From-at) > 0.25 || c.To-c.From < filmCutTimeMin {
			return clear()
		}
		at = c.To
	}
	scale := float64(seconds) / at
	prev := 0.0
	for i := range cuts {
		cuts[i].From = prev
		cuts[i].To = math.Round(cuts[i].To*scale*2) / 2
		if i == len(cuts)-1 {
			cuts[i].To = float64(seconds)
		}
		if cuts[i].To-cuts[i].From < filmCutTimeMin {
			return clear()
		}
		prev = cuts[i].To
	}
	return cuts
}

// filmCutsTimed reports whether the cuts form a timed, gapless timeline from 0.
func filmCutsTimed(cuts []filmCut) bool {
	if len(cuts) == 0 {
		return false
	}
	at := 0.0
	for _, c := range cuts {
		if math.Abs(c.From-at) > 0.01 || c.To-c.From < filmCutTimeMin {
			return false
		}
		at = c.To
	}
	return true
}

// filmHardCuts counts the camera setups of a timeline: the first segment and every hard cut.
func filmHardCuts(cuts []filmCut) int {
	n := 0
	for i, c := range cuts {
		if i == 0 || !c.Same {
			n++
		}
	}
	return n
}

// filmSecs writes seconds without trailing zeros (3, 4.5).
func filmSecs(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
