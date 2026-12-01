package facade_open_api

import (
	"strings"
	"testing"

	req "github.com/ez-gen/ez-gen-api/apps/requests/request_open_api"
	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

// A new angle is a hard cut inside a scene: its own clip from the references, same scene number.
func TestFilmAngleShotsStayInTheirScene(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	mk := func(t string) req.FilmShotRequest {
		return req.FilmShotRequest{Seconds: 5, Transition: t, CharacterIDs: []string{hero}, LocationID: camp, Action: "draws the sword"}
	}
	shots, err := filmValidateShots([]req.FilmShotRequest{mk("angle"), mk("angle"), mk("continue"), mk("cut"), mk("angle")}, nil, els, "cinematic")
	if err != nil {
		t.Fatalf("angle must validate: %v", err)
	}
	if shots[0].Transition != "cut" {
		t.Fatalf("the first shot always opens a scene: %q", shots[0].Transition)
	}
	scenes := filmScenes(shots)
	if len(scenes) != 2 || len(scenes[0]) != 3 || len(scenes[1]) != 2 {
		t.Fatalf("angle and continue stay in the scene, cut opens one: %v", scenes)
	}
	if filmPosLabel(1, 2) != "ฉาก 1 · ช็อต 2" {
		t.Fatal("positions are numbered inside the scene")
	}
	// Switching a reference-built shot between a new scene and a new angle keeps its clip.
	a, b := shots[3], shots[3]
	b.Transition = "angle"
	if filmShotHash(&a, els, "cinematic") != filmShotHash(&b, els, "cinematic") {
		t.Fatal("cut and angle clips are made the same way")
	}
	b.Transition = "continue"
	if filmShotHash(&a, els, "cinematic") == filmShotHash(&b, els, "cinematic") {
		t.Fatal("continue starts from another clip's frame")
	}
}

// The planner splits a scene into separate clips: later shots of a scene are new angles.
func TestFilmPlanScenesAreSeparateAngles(t *testing.T) {
	t.Parallel()
	els, _, _, _, _ := filmTestElements()
	names := map[string]string{}
	for id, el := range els {
		names[el.Kind+":"+el.Name] = id
	}
	resolve := func(kind, name string) string { return names[kind+":"+name] }
	shot := func(scene int, transition string) filmPlanShot {
		return filmPlanShot{Scene: scene, Transition: transition, Seconds: 5, Characters: []string{"ขุนอินทร์"}, Location: "แนวค่ายอยุธยา", Action: "beat"}
	}
	shots, _ := filmPlanShots([]filmPlanShot{shot(1, ""), shot(1, ""), shot(1, "continue"), shot(2, "angle")}, nil, &filmDocument{}, resolve)
	got := []string{}
	for _, s := range shots {
		got = append(got, s.Transition)
	}
	if len(got) != 4 || got[0] != "cut" || got[1] != "angle" || got[2] != "continue" || got[3] != "cut" {
		t.Fatalf("transitions: %v", got)
	}
	if p := filmPlanPrompt(&filmPlanJob{TargetSeconds: 60, Style: "cinematic", Filmed: true}); !strings.Contains(p, `"transition":"angle"`) || !strings.Contains(p, "One camera setup per shot") {
		t.Fatal("the planner is told to split scenes into separate shots")
	}
}

// A draft is finalized at 1080p even in a 720p series, unless the model tops out at 720p.
func TestFilmDraftFinalizesAt1080p(t *testing.T) {
	t.Parallel()
	if r := filmFinalResolution(modelark.ModelConfig{MaxResolution: "1080p"}); r != "1080p" {
		t.Fatalf("finalize resolution: %s", r)
	}
	if r := filmFinalResolution(modelark.ModelConfig{MaxResolution: "720p"}); r != "720p" {
		t.Fatalf("a 720p model stays 720p: %s", r)
	}
}

func TestFilmDraftOnlyIn1080pSeries(t *testing.T) {
	t.Parallel()
	if !filmDraftAllowed("1080p") || filmDraftAllowed("720p") {
		t.Fatal("draft is offered only where it can be finalized at the series resolution")
	}
}

// A short film keeps only the shots that fit: 10 s is two 5 s shots, 5 s is one shot.
func TestFilmShortTargets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ target, shots int }{{5, 1}, {10, 2}, {12, 3}} {
		in := []req.FilmShotRequest{{Seconds: 6}, {Seconds: 6}, {Seconds: 6}, {Seconds: 6}}
		out := filmBalanceSeconds(in, c.target)
		sum := 0
		for _, s := range out {
			sum += s.Seconds
		}
		if len(out) != c.shots || sum < c.target || sum > max(c.target, filmMinSeconds) {
			t.Fatalf("target %d: %d shots, %d s: %+v", c.target, len(out), sum, out)
		}
	}
	if filmPlanShotCount(10) != 2 || filmPlanShotCount(5) != 1 {
		t.Fatalf("shot counts: 10 s → %d, 5 s → %d", filmPlanShotCount(10), filmPlanShotCount(5))
	}
}
