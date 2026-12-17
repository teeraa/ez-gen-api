package facade

import (
	"math"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

func TestFilmAlignLine(t *testing.T) {
	t.Parallel()
	// A line with a syllable rhythm, spoken 1.6 s into a quiet 4 s clip.
	line := make([]float64, 60)
	for i := range line {
		line[i] = 0.2 + 0.6*math.Abs(math.Sin(float64(i)/3))
	}
	clip := make([]float64, 200)
	for i := range clip {
		clip[i] = 0.1
	}
	copy(clip[80:], line)
	at, score := filmAlignLine(clip, line, 0, 2.8)
	if math.Abs(at-1.6) > 0.03 || score < 0.9 {
		t.Fatalf("found at %v score %v", at, score)
	}
}

func TestFilmLeaks(t *testing.T) {
	t.Parallel()
	clip := make([]float64, 200)
	for i := range clip {
		clip[i] = -50
	}
	for i := 130; i < 190; i++ {
		clip[i] = -22
	}
	for i := 20; i < 60; i++ {
		clip[i] = -20
	}
	got := filmLeaks(clip, []videoprocessing.DuckSpan{{From: 0.3, To: 1.3}})
	if len(got) != 1 || math.Abs(got[0].From-2.5) > 0.01 || math.Abs(got[0].To-3.95) > 0.01 {
		t.Fatalf("leaks %+v", got)
	}
}

func TestFilmAlignWindowKeepsOrder(t *testing.T) {
	t.Parallel()
	// Two lines in a 10 s clip: the first can never move past where the second must still fit.
	lines := []filmDubLine{{At: 0.4, Seconds: 1.6}, {At: 2.27, Seconds: 2.4}}
	lo, hi := filmAlignWindow(lines, 0, 0.4, 0, 10)
	if lo != 0 || math.Abs(hi-2.9) > 0.001 {
		t.Fatalf("first line window %v..%v", lo, hi)
	}
	if lo, hi := filmAlignWindow(lines, 1, 2.27, 2.0, 10); lo != 2.0 || math.Abs(hi-4.77) > 0.001 {
		t.Fatalf("second line window %v..%v", lo, hi)
	}
}

func TestFilmFitStartNeverOverlaps(t *testing.T) {
	t.Parallel()
	// The line before moved to 2.72-4.95: a line placed at 2.88 goes after it.
	if got := filmFitStart(2.88, 4.954, 2.6, 10); math.Abs(got-5.054) > 0.001 {
		t.Fatalf("start %v", got)
	}
	if got := filmFitStart(9, 0, 2.6, 10); got != 7.4 {
		t.Fatalf("inside the clip: %v", got)
	}
}

func TestFilmLeaksBridgeSyllables(t *testing.T) {
	t.Parallel()
	clip := make([]float64, 200)
	for i := range clip {
		clip[i] = -50
	}
	// Speech at 2.0-3.4 s in syllables of 0.2 s with 0.1 s dips.
	for i := 100; i < 170; i++ {
		if (i-100)%15 < 10 {
			clip[i] = -24
		}
	}
	got := filmLeaks(clip, nil)
	if len(got) != 1 || got[0].From > 1.95 || got[0].To < 3.3 {
		t.Fatalf("one stretch of speech: %+v", got)
	}
}
