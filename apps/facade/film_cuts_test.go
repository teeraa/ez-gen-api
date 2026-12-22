package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

func filmCutsShot(hero, camp string) filmShot {
	return filmShot{ID: "s", Seconds: 9, Transition: "cut", CharacterIDs: []string{hero}, LocationID: camp, Action: "A three-cut duel fragment.", Camera: "Fast trailer cutting.", Dialogue: []filmLine{},
		Cuts: []filmCut{
			{Camera: "Extreme wide, 24mm, static.", Action: "She lands on the bridge, knees bending under her weight. <boots thud on wet wood>"},
			{Camera: "Close-up, 85mm, handheld.", Action: "Her blade cuts across frame. <dry steel ring>"},
			{Camera: "Insert, 50mm, locked-off.", Action: "A drop of rain splits on the edge."},
		}}
}

func TestFilmMultiShotPromptsListEveryCut(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	for _, filmed := range []bool{true, false} {
		sh := filmCutsShot(hero, camp)
		style := "anime"
		if filmed {
			style = "realistic"
		}
		p := filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: style, Filmed: filmed})
		if !strings.Contains(p, "MULTI-SHOT SEQUENCE") || !strings.Contains(p, "Shot 1: Extreme wide") || !strings.Contains(p, "Shot 3 (hard cut): Insert") {
			t.Fatalf("filmed=%t: every cut in order: %.600s", filmed, p)
		}
		if strings.Contains(p, "SHOT (follow exactly)") || strings.Contains(p, filmLockedCamera) {
			t.Fatalf("filmed=%t: no single-camera lead or whole-clip lock in a sequence", filmed)
		}
		if strings.Count(p, "Camera locked off for this shot.") != 2 {
			t.Fatalf("filmed=%t: static cuts are locked one by one", filmed)
		}
		for name, q := range map[string]string{"reference": p, "continue": filmContinuePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: style, Filmed: filmed})} {
			if strings.Contains(q, "Single continuous shot") || strings.Contains(q, "no scene cuts") || !strings.Contains(q, "Edited as 3 separate shots") {
				t.Fatalf("filmed=%t %s: a multi-shot clip must not end on a single-take rule: %s", filmed, name, q)
			}
		}
		if filmed && !strings.HasPrefix(p, "MULTI-SHOT SEQUENCE") {
			t.Fatalf("live action leads with the sequence: %.120s", p)
		}
	}
}

func TestFilmCutsChangeTheHashOnlyWhenPresent(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmCutsShot(hero, camp)
	plain := sh
	plain.Cuts = nil
	if filmShotHash(&sh, els, "realistic") == filmShotHash(&plain, els, "realistic") {
		t.Fatal("cuts are part of the clip")
	}
	empty := plain
	empty.Cuts = []filmCut{}
	if filmShotHash(&plain, els, "realistic") != filmShotHash(&empty, els, "realistic") {
		t.Fatal("a shot without cuts keeps its old hash")
	}
}

func TestFilmCutsValidation(t *testing.T) {
	t.Parallel()
	two := []req.FilmCutRequest{{Camera: "Wide", Action: "a"}, {Action: "b"}}
	if c, ok := filmCutsFrom(two, 9); !ok || len(c) != 2 {
		t.Fatalf("two cuts are a sequence: %v %v", c, ok)
	}
	if c, ok := filmCutsFrom(nil, 9); !ok || c != nil {
		t.Fatal("no cuts is a plain shot")
	}
	nine := make([]req.FilmCutRequest, filmMaxCuts+1)
	for i := range nine {
		nine[i].Action = "x"
	}
	// Broken cuts are cleaned, never a reason to refuse the save.
	for _, one := range [][]req.FilmCutRequest{{{Action: "one"}}, {{Action: "a"}, {Action: "  "}}} {
		if c, ok := filmCutsFrom(one, 9); !ok || c != nil {
			t.Fatalf("a single usable segment is a plain shot: %v %v", c, ok)
		}
	}
	if c, ok := filmCutsFrom(nine, 9); !ok || len(c) != filmMaxCuts {
		t.Fatalf("segments past the limit are left out: %d %v", len(c), ok)
	}
	long := []req.FilmCutRequest{{Camera: strings.Repeat("c", filmCutCameraMax+50), Action: strings.Repeat("a", filmCutActionMax+50)}, {Action: "b"}}
	if c, ok := filmCutsFrom(long, 9); !ok || len([]rune(c[0].Camera)) != filmCutCameraMax || len([]rune(c[0].Action)) != filmCutActionMax {
		t.Fatal("over-long segment text is clipped")
	}
	if filmPlanCuts([]filmPlanCut{{Action: "only one"}, {Action: " "}}) != nil {
		t.Fatal("the planner's single cut is just a shot")
	}
	if got := filmPlanCuts([]filmPlanCut{{Camera: "a", Action: "x"}, {Camera: "b", Action: "y"}}); len(got) != 2 || got[1].Camera != "b" {
		t.Fatalf("planner cuts kept: %+v", got)
	}
}
