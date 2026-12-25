package facade

// Separate dub, after the video: Seedance does not always speak where audio 1 told it. Its own
// copy of a line (same words, same rhythm) is found in the clip's audio by matching level
// envelopes, the dub line is moved there (so the voice sits on the lips that say it), and loud
// speech-like stretches left outside every line are turned down too.

import (
	"context"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

const (
	// filmEnvFrame is the envelope resolution (seconds).
	filmEnvFrame = 0.02
	// filmAlignMin is the correlation a match needs before a line is moved.
	filmAlignMin = 0.6
	// filmAlignReach is how far (seconds) a line may move from where it was placed.
	filmAlignReach = 2.5
	// filmLeakAbove / filmLeakFloor / filmLeakMin find leaked speech: frames this many dB over the
	// clip's quiet (20th percentile) level (and above the floor), for at least filmLeakMin seconds.
	filmLeakAbove = 12.0
	filmLeakFloor = -38.0
	filmLeakMin   = 0.4
	filmLeakGap   = 0.3
)

// filmActivity maps dB levels to 0..1 activity (below -60 dB counts as silence).
func filmActivity(db []float64) []float64 {
	out := make([]float64, len(db))
	for i, v := range db {
		out[i] = math.Max(0, v+60) / 60
	}
	return out
}

// filmAlignLine finds the start (seconds) in [lo, hi] where the line's activity best matches the
// clip's, and the normalized correlation of that match (-1..1).
func filmAlignLine(clip, line []float64, lo, hi float64) (float64, float64) {
	n := len(line)
	if n < 10 || len(clip) < n {
		return 0, -1
	}
	mean := func(x []float64) float64 {
		s := 0.0
		for _, v := range x {
			s += v
		}
		return s / float64(len(x))
	}
	lm := mean(line)
	ld := 0.0
	for _, v := range line {
		ld += (v - lm) * (v - lm)
	}
	if ld == 0 {
		return 0, -1
	}
	first := int(math.Max(0, math.Floor(lo/filmEnvFrame)))
	last := int(math.Min(float64(len(clip)-n), math.Ceil(hi/filmEnvFrame)))
	best, at := -1.0, 0
	for k := first; k <= last; k++ {
		w := clip[k : k+n]
		wm := mean(w)
		num, wd := 0.0, 0.0
		for i := range w {
			num += (w[i] - wm) * (line[i] - lm)
			wd += (w[i] - wm) * (w[i] - wm)
		}
		if wd == 0 {
			continue
		}
		if c := num / math.Sqrt(wd*ld); c > best {
			best, at = c, k
		}
	}
	return float64(at) * filmEnvFrame, best
}

// filmLeaks are stretches of the clip louder than speech-free ambience, outside the given spans.
func filmLeaks(clip []float64, keep []videoprocessing.DuckSpan) []videoprocessing.DuckSpan {
	if len(clip) == 0 {
		return nil
	}
	sorted := append([]float64{}, clip...)
	sort.Float64s(sorted)
	// The quiet fifth of the clip is its ambience; speech can fill most of a short clip.
	limit := math.Max(sorted[len(sorted)/5]+filmLeakAbove, filmLeakFloor)
	inside := func(t float64) bool {
		for _, s := range keep {
			if t >= s.From && t <= s.To {
				return true
			}
		}
		return false
	}
	out := []videoprocessing.DuckSpan{}
	// Speech dips between syllables: loud frames closer than filmLeakGap belong to one stretch.
	gap := int(math.Round(filmLeakGap / filmEnvFrame))
	start, last := -1, -1
	flush := func() {
		if start >= 0 && float64(last+1-start)*filmEnvFrame >= filmLeakMin {
			out = append(out, videoprocessing.DuckSpan{From: math.Max(0, float64(start)*filmEnvFrame-0.1), To: float64(last+1)*filmEnvFrame + 0.15})
		}
		start, last = -1, -1
	}
	for i, v := range clip {
		if v <= limit || inside(float64(i)*filmEnvFrame) {
			if start >= 0 && i-last > gap {
				flush()
			}
			continue
		}
		if start < 0 {
			start = i
		}
		last = i
	}
	flush()
	return out
}

// alignLines moves each line to where the clip speaks it (when the match is clear) and returns
// the lines and any leaked speech outside them. Failures keep the lines as they are. With guide the
// provider spoke the words in its own rhythm, which often does not match the dub's: a line without a
// clear match then starts where the speech nearest to its place starts.
func (f *FilmFacade) alignLines(c context.Context, clip []byte, lines []filmDubLine, seconds int, guide bool) ([]filmDubLine, []videoprocessing.DuckSpan) {
	if f.storage == nil || f.options.MusicFetch == nil || len(lines) == 0 {
		return lines, nil
	}
	dir, e := os.MkdirTemp("", "film-align-*")
	if e != nil {
		return lines, nil
	}
	defer os.RemoveAll(dir)
	clipPath := filepath.Join(dir, "clip.mp4")
	if e = os.WriteFile(clipPath, clip, 0o600); e != nil {
		return lines, nil
	}
	clipDB, e := videoprocessing.AudioEnvelope(c, clipPath, filmEnvFrame)
	if e != nil {
		return lines, nil
	}
	placed, e := f.fetchLines(c, lines, dir)
	if e != nil {
		return lines, nil
	}
	clipAct := filmActivity(clipDB)
	speech := []videoprocessing.DuckSpan{}
	if guide {
		speech = filmLeaks(clipDB, nil)
	}
	out := append([]filmDubLine{}, lines...)
	end, shift := 0.0, 0.0
	for i, l := range placed {
		// Where the line belongs now: moved as far as the line before it was (the model ran early or
		// late), and never before that line has ended.
		base := filmFitStart(out[i].At+shift, end, out[i].Seconds, float64(seconds))
		lineDB, e := videoprocessing.AudioEnvelope(c, l.Path, filmEnvFrame)
		if e == nil {
			lo, hi := filmAlignWindow(out, i, base, end, float64(seconds))
			if hi >= lo {
				if at, score := filmAlignLine(clipAct, filmActivity(lineDB), lo, hi); score >= filmAlignMin {
					log.Printf("film: line %d placed at %.2fs, found at %.2fs where the clip speaks it (match %.2f)", i, out[i].At, at, score)
					base = at
				} else if at, ok := filmSpeechStart(speech, base, lo, hi); ok {
					log.Printf("film: line %d placed at %.2fs, moved to %.2fs where speech starts in the clip (match %.2f)", i, out[i].At, at, score)
					base = at
				}
			}
		}
		base = math.Round(base*100) / 100
		shift = base - out[i].At
		out[i].At = base
		end = out[i].At + out[i].Seconds
	}
	spans := make([]videoprocessing.DuckSpan, 0, len(out))
	for _, l := range out {
		spans = append(spans, videoprocessing.DuckSpan{From: math.Max(0, l.At-0.1), To: l.At + l.Seconds + 0.2})
	}
	return out, filmLeaks(clipDB, spans)
}

// filmSpeechStart is the start of the speech stretch nearest to base inside [lo, hi].
func filmSpeechStart(speech []videoprocessing.DuckSpan, base, lo, hi float64) (float64, bool) {
	best, found := 0.0, false
	for _, s := range speech {
		at := s.From + 0.1 // filmLeaks pads the start.
		if at < lo-0.05 || at > hi+0.05 {
			continue
		}
		at = math.Min(hi, math.Max(lo, at))
		if !found || math.Abs(at-base) < math.Abs(best-base) {
			best, found = at, true
		}
	}
	return best, found
}

// filmAlignWindow is where line i may start: after the previous line ended, within filmAlignReach
// of where it now belongs (base), and early enough that it and every later line still fit in the
// clip, so a match never puts lines out of their order (a line found where a later one is spoken).
func filmAlignWindow(lines []filmDubLine, i int, base, prevEnd, seconds float64) (float64, float64) {
	rest := 0.0
	for _, l := range lines[i+1:] {
		rest += l.Seconds + 0.1
	}
	lo := math.Max(prevEnd, base-filmAlignReach)
	hi := math.Min(seconds-lines[i].Seconds-rest, base+filmAlignReach)
	return math.Max(0, lo), hi
}

// filmFitStart keeps a line's start after the previous line (plus a breath) and inside the clip.
func filmFitStart(at, prevEnd, d, seconds float64) float64 {
	if prevEnd > 0 {
		at = math.Max(at, prevEnd+0.1)
	}
	return math.Max(0, math.Min(at, seconds-math.Min(d, seconds)))
}
