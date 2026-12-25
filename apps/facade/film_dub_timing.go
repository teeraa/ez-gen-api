package facade

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

// filmLineStart cleans a line's planned start: millisecond steps, inside the shot, 0 = automatic.
func filmLineStart(at float64, seconds int) float64 {
	if at <= 0 || seconds <= 0 || math.IsNaN(at) {
		return 0
	}
	return math.Round(math.Min(at, math.Max(0.1, float64(seconds)-0.5))*1000) / 1000
}

// filmPlacePlanned is where a generated line of d seconds starts when its planned start is
// planned: never before the previous line ended (prevEnd) plus a breath, and moved earlier when it
// would run past the clip, as long as that does not overlap the previous line.
func filmPlacePlanned(planned, prevEnd, d, seconds float64) float64 {
	at := math.Max(planned, prevEnd+0.1)
	if seconds > 0 && at+d > seconds-0.2 {
		at = math.Max(prevEnd+0.1, seconds-0.2-d)
	}
	return math.Round(math.Max(0, at)*1000) / 1000
}

// filmDubTiming tells the video model when each line of audio 1 plays (seconds in the clip), so
// every mouth moves inside its own line's window and rests closed outside it. Lines past the clip
// end are left out: they are cut from the mix too.
func filmDubTiming(lines []filmDubLine, seconds int) string {
	var b strings.Builder
	b.WriteString("Speech timing of audio 1 (seconds in the clip):")
	n := 0
	for _, l := range lines {
		if l.At >= float64(seconds) {
			continue
		}
		end := l.At + l.Seconds
		if end > float64(seconds) {
			end = float64(seconds)
		}
		n++
		fmt.Fprintf(&b, " line %d from %.1f to %.1f s;", n, l.At, end)
	}
	if n == 0 {
		return ""
	}
	b.WriteString(" Each speaker's mouth starts moving with the first syllable of their own line and stops with its last; before, between and after the lines every mouth is closed and still, with no extra words or mouthing.")
	return b.String()
}

// filmSegmentStart is where a line of the named speaker starts when the shot's timeline says
// nothing else: a moment after the start of the first timed segment (from index from) whose action
// names "@name". k is that segment's index, or -1 when no segment names the speaker.
func filmSegmentStart(sh *filmShot, name string, from int) (at float64, k int) {
	if name == "" || !filmCutsTimed(sh.Cuts) {
		return 0, -1
	}
	for k := from; k < len(sh.Cuts); k++ {
		if strings.Contains(sh.Cuts[k].Action, "@"+name) {
			return math.Round((sh.Cuts[k].From+0.4)*10) / 10, k
		}
	}
	return 0, -1
}

// filmThaiCharsPerSecond estimates how long a planned Thai line takes to say.
const filmThaiCharsPerSecond = 8.0

// filmPlanLineStarts gives every planned line without a start one, so every plan shows (and the
// dub and the picture use) when each line is spoken: in the timeline segment whose action names
// its speaker ("@name"), otherwise right after the previous line, about 8 Thai characters a second.
func filmPlanLineStarts(lines []req.FilmLineRequest, speakers []string, cuts []req.FilmCutRequest, seconds int) {
	timed := len(cuts) > 0
	at := 0.0
	for _, c := range cuts {
		if math.Abs(c.From-at) > 0.01 || c.To-c.From < 0.5 {
			timed = false
			break
		}
		at = c.To
	}
	end, seg := 0.0, 0
	for i := range lines {
		d := math.Max(0.8, float64(utf8.RuneCountInString(lines[i].Line))/filmThaiCharsPerSecond)
		if lines[i].At <= 0 {
			start := math.Max(0.4, end+0.25)
			if timed && i < len(speakers) && speakers[i] != "" {
				for k := seg; k < len(cuts); k++ {
					if strings.Contains(cuts[k].Action, "@"+speakers[i]) {
						start, seg = math.Max(cuts[k].From+0.4, end+0.2), k+1
						break
					}
				}
			}
			lines[i].At = filmLineStart(start, seconds)
		}
		end = lines[i].At + d
	}
}

// filmGuideTiming is filmDubTiming for a clip whose lines the provider says itself (filmVideoJob.Guide):
// the same windows, without an audio track the model never gets.
func filmGuideTiming(lines []filmDubLine, seconds int) string {
	return strings.Replace(filmDubTiming(lines, seconds), "Speech timing of audio 1", "Speech timing", 1)
}
