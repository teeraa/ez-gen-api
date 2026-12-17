package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

func TestFilmFitCutTimes(t *testing.T) {
	t.Parallel()
	timed := func(times ...float64) []filmCut {
		out := []filmCut{}
		for i := 0; i+1 < len(times); i += 2 {
			out = append(out, filmCut{Action: "x", From: times[i], To: times[i+1]})
		}
		return out
	}
	if got := filmFitCutTimes(timed(0, 3, 3, 10), 10); got[0].To != 3 || got[1].From != 3 || got[1].To != 10 {
		t.Fatalf("a gapless timeline stays: %+v", got)
	}
	if got := filmFitCutTimes(timed(0, 4, 4, 8), 12); got[0].To != 6 || got[1].From != 6 || got[1].To != 12 {
		t.Fatalf("a lengthened shot scales its timeline: %+v", got)
	}
	for _, broken := range [][]filmCut{timed(0, 3, 5, 10), timed(1, 3, 3, 10), timed(0, 3, 3, 3.2)} {
		if got := filmFitCutTimes(broken, 10); filmCutsTimed(got) || got[0].To != 0 {
			t.Fatalf("broken times are dropped: %+v", got)
		}
	}
	if got, ok := filmCutsFrom([]req.FilmCutRequest{{Action: "a", To: 3, Same: true}, {Action: "b", From: 3, To: 8, Same: true}}, 8); !ok || got[0].Same || !got[1].Same || !filmCutsTimed(got) {
		t.Fatalf("the first segment never continues a previous one: %+v", got)
	}
}

func TestFilmTimedPrompts(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmCutsShot(hero, camp)
	sh.Seconds = 10
	sh.Cuts = []filmCut{
		{Camera: "Wide, 35mm, slow push in.", Action: "She stirs the wok as flames rise.", To: 3},
		{Camera: "Close-up, 85mm.", Action: "He speaks his line.", From: 3, To: 6},
		{Action: "The camera keeps pushing to her frozen hand.", From: 6, To: 10, Same: true},
	}
	p := filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "realistic", Filmed: true})
	for _, want := range []string{"exactly at the seconds given", "Shot 1 [0-3 s]: Wide", "Shot 2 (hard cut) [3-6 s]: Close-up", "Shot 2 continues (same camera, no cut) [6-10 s]:", "Edited as 2 separate shots"} {
		if !strings.Contains(p, want) {
			t.Fatalf("missing %q in %.900s", want, p)
		}
	}
	for i := range sh.Cuts {
		sh.Cuts[i].Same = i > 0
	}
	p = filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "realistic", Filmed: true})
	if !strings.Contains(p, "TIMELINE") || !strings.Contains(p, "Beat 3 [6-10 s]") || !strings.Contains(p, "Single continuous shot") || strings.Contains(p, "MULTI-SHOT") {
		t.Fatalf("same-camera beats are one continuous take: %.900s", p)
	}
}
