package facade

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFilmTagNames(t *testing.T) {
	names := []string{"หลี่เฉิน", "@ชายชราเงา", "Bo"}
	for in, want := range map[string]string{
		"หลี่เฉิน listens while @ชายชราเงา waits":   "@หลี่เฉิน listens while @ชายชราเงา waits",
		"หลี่เฉิน's palm, over ชายชราเงา's hat":     "@หลี่เฉิน's palm, over @ชายชราเงา's hat",
		"in #หน้าบ้านหลี่เฉิน and หน้าบ้านหลี่เฉิน": "in #หน้าบ้านหลี่เฉิน and หน้าบ้านหลี่เฉิน",
		"Bo opens the Box": "@Bo opens the Box",
		"หลี่เฉิน เดินไปหา ชายชราเงา ที่ประตูรั้ว": "หลี่เฉิน เดินไปหา ชายชราเงา ที่ประตูรั้ว",
	} {
		if got := filmTagNames(in, names); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
	src := filmPlanShot{Characters: names, Action: "Bo runs", Cuts: []filmPlanCut{{Action: "Bo runs"}, {Action: "Bo stops"}}}
	p := src
	filmTagShot(&p)
	if p.Cuts[0].Action != "@Bo runs" || src.Cuts[0].Action != "Bo runs" {
		t.Error("tagging must fill the cuts and leave the caller's slice alone")
	}
}

func TestFilmPlaceIssues(t *testing.T) {
	yard := []filmPlanElement{{Kind: "location", Name: "หน้าบ้าน", Spec: "Yard of a wooden house with a plank door; a bamboo gatepost at the road edge."}}
	// Episode 2, shot 2, as the planner wrote it.
	bad := filmPlanShot{Location: "หน้าบ้าน", Characters: []string{"ชายชราเงา", "หลี่เฉิน"}, Cuts: cutsOf(
		"Static locked-off wide, 35mm, Li Chen screen-left, old man in the gate", "Li Chen lowers his left hand as the old man at the gate lifts his amber lantern and speaks.",
		"Static locked-off medium close-up, 85mm", "Li Chen shakes his head and says he is only a woodcutter.")}
	got := strings.Join(filmCraftIssues([]filmPlanShot{bad}, filmCraftContext{elements: yard}), "\n")
	for _, want := range []string{"@ชายชราเงา is in", "@หลี่เฉิน is in", `"at the gate"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	good := filmPlanShot{Location: "หน้าบ้าน", Characters: bad.Characters, Cuts: cutsOf(
		"Static locked-off wide, 35mm, from the house side, dark road behind @ชายชราเงา", "@ชายชราเงา walks up the misty road and stops in the yard gate, 6 steps from @หลี่เฉิน by the stump.",
		"Static locked-off medium close-up, 85mm", "@หลี่เฉิน shakes his head and speaks.")}
	if got := filmCraftIssues([]filmPlanShot{good}, filmCraftContext{elements: yard}); len(got) > 0 {
		t.Errorf("good shot refused: %v", got)
	}
}

func TestFilmLayoutAndLastShotsReachPrompts(t *testing.T) {
	sc := filmCleanScenes([]filmScene{{Title: "a", Layout: "Yard gate 8 steps from the house door."}})
	if p := filmSceneLines(&filmBrief{Scene: &sc[0], Shot: &filmShot{}}); !strings.Contains(p, "[Place map]") || !strings.Contains(p, "8 steps") {
		t.Errorf("layout missing: %s", p)
	}
	doc, _ := json.Marshal(filmDocument{Story: &filmStory{Title: "x"}, Shots: []filmShot{{Action: "old"}, {Action: "1"}, {Action: "2"}, {Action: "3"}, {Action: "@ชายชราเงา on the cliff"}}})
	ep, ok := filmSeriesOf(1, "", doc)
	if !ok || len(ep.LastShots) != filmSeriesLastShots || ep.LastShots[3] != "@ชายชราเงา on the cliff" {
		t.Errorf("last shots: %+v", ep.LastShots)
	}
	if strings.Count(filmPlanRulesText(true), filmPlaceRules) != 1 {
		t.Error("place rules once in every plan")
	}
}
