package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestFilmAsksPushIn(t *testing.T) {
	t.Parallel()
	for camera, want := range map[string]bool{
		"Medium shot, 50mm, slow push in.":            true,
		"Close-up, slow push-in on her face":          true,
		"Wide shot, slow zoom in":                     true,
		"Medium shot, dolly in to a close-up":         true,
		"the camera keeps pushing to her frozen hand": true,
		"โคลสอัพ ค่อย ๆ ซูมเข้า":                      true,
		"Static medium shot, 50mm":                    false,
		"Tracking shot following her down the stairs": false,
		"Wide shot, slow pull out":                    false,
		"Wide shot, slow zoom out":                    false,
		"Close-up, handheld, no push in or zoom":      false,
		"Close-up, 85mm, sharp focus on her eyes":     false,
		"": false,
	} {
		if filmAsksPushIn(camera) != want {
			t.Errorf("filmAsksPushIn(%q) != %t", camera, want)
		}
	}
}

// A clip only gets slowly closer when its camera line says so, in every style and prompt.
func TestFilmPromptsRefuseAnUnaskedPushIn(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	for _, filmed := range []bool{true, false} {
		style := "anime"
		if filmed {
			style = "realistic"
		}
		for camera, want := range map[string]int{
			"": 0, "Close-up, 85mm, side light.": 0, "Tracking medium shot, 35mm, following her.": 1, "Medium shot, 50mm, slow push in.": 0,
			"Static locked-off medium shot, 50mm.": 0, // filmLockedCamera already covers it
		} {
			sh := filmShot{ID: "s", Seconds: 5, Transition: "cut", CharacterIDs: []string{hero}, LocationID: camp, Action: "She walks.", Camera: camera, Dialogue: []filmLine{}}
			b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: style, Filmed: filmed}
			for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
				if got := strings.Count(p, filmNoPushIn); got != want {
					t.Errorf("filmed=%t %s %q: %d no-push-in lines, want %d", filmed, name, camera, got, want)
				}
			}
		}
		sh := filmCutsShot(hero, camp)
		sh.Camera = "Medium shot, 50mm."
		sh.Cuts = []filmCut{{Camera: "Wide, 35mm.", Action: "She stirs."}, {Camera: "Close-up, 85mm.", Action: "He looks up."}}
		b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: style, Filmed: filmed}
		if p := filmReferencePrompt(b); strings.Count(p, filmLockedSetups) != 1 || strings.Contains(p, filmNoPushIn) {
			t.Errorf("filmed=%t: a multi-shot clip of static setups is locked once", filmed)
		}
		sh.Cuts[1].Camera = "Close-up, 85mm, slow push in."
		if p := filmReferencePrompt(b); strings.Contains(p, filmNoPushIn) {
			t.Errorf("filmed=%t: an asked push in is kept", filmed)
		}
	}
}

func TestFilmPlannerDoesNotOfferAPushIn(t *testing.T) {
	t.Parallel()
	if strings.Contains(filmCameraRules, "chosen from: static, slow push in") || !strings.Contains(filmCameraRules, "never write a push in, pull out, zoom in or out") {
		t.Fatal("the planner's default camera never pushes in")
	}
	if strings.Contains(filmAnimeRules, "(push in,") {
		t.Fatal("anime plans do not list a push in as a normal move")
	}
}

func TestFilmCameraWithoutAMoveIsLocked(t *testing.T) {
	t.Parallel()
	for camera, want := range map[string]bool{
		"":                                   true,
		"Medium two-shot, 35mm, eye level":   true,
		"Static locked-off close-up":         true,
		"Close-up, no pan, no zoom":          true,
		"Slow pan left across the room":      false,
		"Handheld medium shot":               false,
		"Slow arc around them":               false,
		"Tracking shot following her":        false,
		"the camera eases back to a wide":    false,
		"Slow pull out":                      false,
		"โคลสอัพ แพนซ้าย":                    false,
		"Medium shot from beside the car":    true,
		"Over-the-shoulder, 50mm, panelling": true,
	} {
		if filmStillCamera(camera) != want {
			t.Errorf("filmStillCamera(%q) != %t", camera, want)
		}
	}
	els, hero, _, camp, _ := filmTestElements()
	for camera, want := range map[string]int{"": 1, "Medium two-shot, 35mm.": 1, "Slow pan left.": 0} {
		sh := filmShot{ID: "s", Seconds: 5, Transition: "cut", CharacterIDs: []string{hero}, LocationID: camp, Action: "She waits.", Camera: camera, Dialogue: []filmLine{}}
		b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "cinematic", Filmed: true}
		if got := strings.Count(filmReferencePrompt(b), filmLockedCamera); got != want {
			t.Errorf("%q: locked %d times, want %d", camera, got, want)
		}
	}
}
