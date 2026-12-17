package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestFilmHeldObjectsRule(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmShot{ID: "s", Seconds: 6, Transition: "cut", CharacterIDs: []string{hero}, LocationID: camp, Dialogue: []filmLine{},
		Action: "She knocks on the gate with her left hand, the yellow umbrella in her right hand.", Camera: "Medium, 35mm."}
	p := filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "realistic", Filmed: true})
	if !strings.Contains(p, "[Held objects]") || !strings.Contains(p, directorObjectIntegrity) {
		t.Fatalf("a held umbrella gets the grip and shape rules: %.400s", p)
	}
	sh.Action = "She walks down the wet alley and stops at the gate."
	if p = filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "realistic", Filmed: true}); strings.Contains(p, "[Held objects]") {
		t.Fatal("no grip rule when nobody holds anything")
	}
}
