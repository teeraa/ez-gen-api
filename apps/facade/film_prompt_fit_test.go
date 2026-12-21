package facade

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFilmTextSqueeze(t *testing.T) {
	long := strings.Repeat("walks slowly ", 200)
	b := &filmBrief{}
	if got := filmText(b, long); got != strings.TrimSpace(long) {
		t.Fatal("level 0 keeps the text as written")
	}
	prev := utf8.RuneCountInString(long)
	for level := 1; level <= filmSqueezeMax; level++ {
		b.Squeeze = level
		n := utf8.RuneCountInString(filmText(b, long))
		if n > filmSqueezeBudget(level)+1 || n >= prev {
			t.Fatalf("level %d: %d runes (budget %d, previous %d)", level, n, filmSqueezeBudget(level), prev)
		}
		prev = n
	}
}

func TestFilmBuildPromptsShrinks(t *testing.T) {
	sh := &filmShot{Action: strings.Repeat("The guard drags the young man along the wet alley. ", 300), Camera: "Low wide angle", Transition: "cut"}
	b := filmBrief{Shot: sh, Style: "cinematic"}
	var j filmVideoJob
	filmBuildPrompts(&j, b, false)
	full := filmPromptRunes(&j)
	b.Squeeze = filmSqueezeMax
	filmBuildPrompts(&j, b, false)
	if filmPromptRunes(&j) >= full || !filmPromptsFit(&j, filmPromptRoom) {
		t.Fatalf("not shortened: %d -> %d", full, filmPromptRunes(&j))
	}
	if !strings.Contains(j.ReferencePrompt, "Low wide angle") {
		t.Fatal("short texts are kept")
	}
}
