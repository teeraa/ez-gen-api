package facade_open_api

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/ez-gen/ez-gen-api/apps/services/promptcompiler"
)

// Anime shots with a moving camera ask for real parallax and close on the cut-out failures, so a
// generated fight does not come out as a frozen pose sliding over a fixed backdrop.
func TestFilmAnimePromptsFightTheCutOutLook(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmShot{ID: "s", Seconds: 5, Transition: "angle", CharacterIDs: []string{hero}, LocationID: camp,
		Action: "She crouches, dashes toward screen-right and slashes.", Camera: "Low-angle wide shot, fast tracking move with her dash.", Dialogue: []filmLine{}}
	b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "anime"}
	for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
		if !strings.Contains(p, filmAnimeParallax) || !strings.Contains(p, filmAnimeAvoid) {
			t.Fatalf("%s: moving anime camera needs parallax and the cut-out avoid list:\n%s", name, p)
		}
		if strings.Index(p, filmAnimeAvoid) > strings.Index(p, filmClipEnd(&sh)) {
			t.Fatalf("%s: the avoid list comes before the clip end", name)
		}
		if err := promptcompiler.ValidateVideoPrompt(p); err != nil {
			t.Fatalf("%s: prompt over budget (%d runes)", name, utf8.RuneCountInString(p))
		}
	}

	sh.Camera = "Extreme close-up, static shot with a subtle zoom in."
	if p := filmReferencePrompt(b); strings.Contains(p, filmAnimeParallax) || !strings.Contains(p, filmLockedCamera) {
		t.Fatal("a static anime shot stays locked, without the travelling-camera line")
	}

	b.Style, b.Filmed = "realistic", true
	sh.Camera = "Medium shot, 35mm, slow push in."
	if p := filmReferencePrompt(b); strings.Contains(p, filmAnimeParallax) || strings.Contains(p, filmAnimeAvoid) {
		t.Fatal("live-action prompts keep their own rules")
	}
}

// The anime planner rules ask for timed moves, layered depth and blocking that matches the action.
func TestFilmAnimePlanRulesCoverMotionDepthAndBlocking(t *testing.T) {
	t.Parallel()
	r := filmStyleRules("anime")
	for _, want := range []string{"anticipation, action, follow-through", "really covers ground", "lists its layers", "Blocking agrees with the action"} {
		if !strings.Contains(r, want) {
			t.Fatalf("anime plan rules lack %q", want)
		}
	}
	if filmStyleRules("realistic") != "" {
		t.Fatal("anime rules only for anime plans")
	}
}
