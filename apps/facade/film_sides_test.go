package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestFilmClipKnowsInsideFromOutside(t *testing.T) {
	t.Parallel()
	els, hero, _, _, _ := filmTestElements()
	cafe := &models.FilmElement{Kind: "location", Name: "ร้านกาแฟ", Spec: "Old wooden cafe, long wooden counter with espresso machine, glass storefront streaked with rain, cool street light outside and warm interior light."}
	street := &models.FilmElement{Kind: "location", Name: "หน้าร้านกาแฟ", Spec: "Wet pavement in front of the wooden cafe facade, lit window with the counter behind it."}
	brief := func(loc *models.FilmElement, action string, cuts ...filmCut) *filmBrief {
		sh := filmShot{ID: "s", Seconds: 5, Transition: "cut", CharacterIDs: []string{hero}, Action: action, Cuts: cuts, Dialogue: []filmLine{}}
		return &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: loc, Style: "realistic", Filmed: true}
	}
	out := filmCut{Camera: "Static medium two-shot, 35mm, eye level from the wet street, Soyeon in the doorway.", Action: "She steps out; Minjun stands still on the pavement."}
	in := filmCut{Camera: "Static insert, 50mm, her hand sharp.", Action: "Her hand presses on the glass."}
	b := brief(cafe, "Minjun has stopped on the pavement past the window.", in, out)
	p := filmReferencePrompt(b)
	if strings.Count(p, filmSidesLine) != 1 || strings.Contains(p, "The characters are inside the location") || strings.Count(p, "Camera OUTDOORS") != 1 {
		t.Errorf("a clip on both sides of the wall says who is outdoors:\n%s", p)
	}
	if !strings.Contains(filmContinuePrompt(b), filmSidesLine) {
		t.Error("a continued clip too")
	}
	for name, plain := range map[string]*filmBrief{
		"room only":        brief(cafe, "She wipes the counter in the cool street light."),
		"outside element":  brief(street, "He walks along the pavement in the rain."),
		"without location": brief(nil, "He walks along the pavement."),
	} {
		if q := filmReferencePrompt(plain); strings.Contains(q, "[Inside and outside]") || strings.Contains(q, "Camera OUTDOORS") {
			t.Errorf("%s: no wall to explain", name)
		}
	}
	if q := filmReferencePrompt(brief(cafe, "She wipes the counter.")); !strings.Contains(q, filmStaging) {
		t.Error("staging is unchanged inside one room")
	}
	if !strings.Contains(filmPlanRulesText(true), filmSidesRule) {
		t.Error("the planner gives each side its own location")
	}
}
