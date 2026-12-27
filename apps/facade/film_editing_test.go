package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestFilmStillText(t *testing.T) {
	t.Parallel()
	for camera, want := range map[string]string{
		"": "",
		"Static locked-off medium shot, 35mm, @เมย์ left":                "Static locked-off medium shot, 35mm, @เมย์ left",
		"Medium two-shot, 35mm, wet road behind":                         "Medium two-shot, 35mm, wet road behind",
		"Medium shot of @เมย์, 50mm, slow push in":                       "Static locked-off Medium shot of @เมย์, 50mm",
		"Medium shot, 50mm, the camera slowly pushes in on her face":     "Static locked-off Medium shot, 50mm",
		"Static close-up, 85mm, then slowly zooms in":                    "Static close-up, 85mm",
		"Slow tracking medium shot, 35mm":                                "Static locked-off medium shot, 35mm",
		"Slow pan left across the room, wide, f/1.8":                     "Static locked-off wide, f/1.8",
		"Wide shot, crane up. Eye level":                                 "Static locked-off Wide shot, Eye level",
		"Handheld close-up, 85mm, no zoom":                               "Static locked-off close-up, 85mm",
		"โคลสอัพ แพนซ้าย":                                                "โคลสอัพ แพนซ้าย",
		"Close-up over his shoulder, 50mm, panelled wall behind, arches": "Close-up over his shoulder, 50mm, panelled wall behind, arches",
	} {
		if got := filmStillText(camera, "She waits at the well."); got != want {
			t.Errorf("filmStillText(%q)\n got %q\nwant %q", camera, got, want)
		}
	}
	follow := "Tracking medium shot, 35mm, following her in profile"
	if got := filmStillText(follow, "@เมย์ runs across the snow."); got != follow {
		t.Errorf("a camera may follow someone who travels: %q", got)
	}
	if got := filmStillText(follow+", slow push in", "@เมย์ runs across the snow."); !strings.HasPrefix(got, "Static") {
		t.Errorf("a follow that also pushes in is locked: %q", got)
	}
}

func TestFilmStillActionAndRealTime(t *testing.T) {
	t.Parallel()
	if got := filmStillAction("She drops to her knees. The camera slowly pushes in on her hands. The dog barks."); got != "She drops to her knees. The dog barks." {
		t.Errorf("camera sentence: %q", got)
	}
	if got := filmStillAction("He lifts the camera and pans the gold in the river."); got == "" {
		t.Error("an action is never emptied")
	}
	if got := filmRealTimeText("She falls into the snow in dramatic slow motion, hair flying."); got != "She falls into the snow, hair flying." {
		t.Errorf("slow motion: %q", got)
	}
	if got := filmRealTimeText("She falls, no slow motion."); got != "She falls, no slow motion." {
		t.Errorf("a refusal stays: %q", got)
	}
}

func TestFilmPlanDefaultsFollowTheUser(t *testing.T) {
	t.Parallel()
	msg := func(role, text string) filmMessage { return filmMessage{Role: role, Text: text} }
	for name, c := range map[string]struct {
		in    filmPlanJob
		still bool
	}{
		"nothing said":         {filmPlanJob{Prompt: "หนังสงครามในหิมะ"}, true},
		"asked now":            {filmPlanJob{Prompt: "ช็อตนี้ค่อยๆ ซูมเข้าที่หน้า"}, false},
		"refused now":          {filmPlanJob{Prompt: "ไม่อยากให้กล้องแพนไปมา ซูมเข้าซูมออก"}, true},
		"refused, then asked":  {filmPlanJob{Prompt: "ไม่เอาซูม แต่ให้กล้องหมุนรอบตัวเขา"}, false},
		"asked earlier":        {filmPlanJob{Prompt: "สร้างเลย", History: []filmMessage{msg("user", "อยากได้แบบ drone shot")}}, false},
		"the assistant's idea": {filmPlanJob{Prompt: "สร้างเลย", History: []filmMessage{msg("assistant", "กล้องซูมเข้า")}}, true},
		"newest decides":       {filmPlanJob{Prompt: "สร้างเลย", History: []filmMessage{msg("user", "ซูมเข้า"), msg("user", "เลิกซูม")}}, true},
		"a skill asks":         {filmPlanJob{Prompt: "x", Skills: []filmPlanSkill{{Directive: "Orbit around the hero in every shot."}}}, false},
		"a skill refuses":      {filmPlanJob{Prompt: "x", Skills: []filmPlanSkill{{Directive: "The camera is locked: no pan, no zoom."}}}, true},
	} {
		if got := filmPlanDefaultsOf(&c.in).still; got != c.still {
			t.Errorf("%s: still=%t, want %t", name, got, c.still)
		}
	}
	if filmPlanDefaultsOf(&filmPlanJob{Prompt: "ฉากล้มให้เป็นสโลว์"}).realTime || !filmPlanDefaultsOf(&filmPlanJob{Prompt: "ไม่สโลว์"}).realTime {
		t.Error("slow motion only when asked")
	}
}

func TestFilmPlanDefaultsApply(t *testing.T) {
	t.Parallel()
	own := "Medium shot, slow push in"
	d := filmPlanDefaultsOf(&filmPlanJob{Prompt: "เพิ่มความตื่นเต้น", Shots: []filmPlanShot{{Camera: own}}})
	kept := filmPlanShot{Keep: 1, Camera: "Wide, slow zoom in"}
	if d.apply(&kept) || d.apply(nil) {
		t.Error("kept shots are not rewritten")
	}
	raw := []filmPlanCut{{Camera: "Wide, slow zoom in", Action: "She kneels."}, {Camera: own, Action: "He falls in slow motion."}}
	sh := filmPlanShot{Camera: own, Action: "x", Cuts: raw}
	if !d.apply(&sh) || sh.Camera != own || sh.Cuts[1].Camera != own {
		t.Errorf("a camera the episode already has stays: %+v", sh)
	}
	if sh.Cuts[0].Camera != "Static locked-off Wide" || sh.Cuts[1].Action != "He falls." || raw[0].Camera != "Wide, slow zoom in" {
		t.Errorf("cuts: %+v raw %+v", sh.Cuts, raw)
	}
}

// Every planning prompt carries the editing style, and nothing in it argues for the old one.
func TestFilmPlanPromptsCarryTheEditingStyle(t *testing.T) {
	t.Parallel()
	scenes := []filmDirectorScene{{Seconds: 16}}
	for _, style := range []string{"realistic", "anime"} {
		in := &filmPlanJob{Prompt: "x", TargetSeconds: 16, Style: style, Filmed: style != "anime", Ratio: "9:16"}
		edit := *in
		edit.Shots = []filmPlanShot{{Seconds: 6, Action: "a"}}
		for name, p := range map[string]string{
			"plan": filmPlanPrompt(in), "ops": filmOpsPrompt(&edit),
			"shots": filmDirectorShotsPrompt(in, &filmDirectorStory{}, scenes, nil, 0),
			"audit": filmDirectorAuditPrompt(in, &filmDirectorStory{}, scenes, nil, nil, 3),
		} {
			if strings.Count(p, filmEditingRules) != 1 {
				t.Errorf("%s %s: editing rules missing", style, name)
			}
			for _, old := range []string{"4-8 seconds", "at least 3 seconds", "long static shots", "Prefer same-camera", "ONE clear move", "for one decisive peak moment"} {
				if strings.Contains(p, old) {
					t.Errorf("%s %s still says %q", style, name, old)
				}
			}
		}
	}
}

func TestFilmSequenceIsOneMomentOnATripod(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmCutsShot(hero, camp)
	sh.Cuts = []filmCut{
		{Camera: "Static locked-off wide, 35mm, @เมย์ left.", Action: "She drops to her knees.", From: 0, To: 2},
		{Camera: "Close-up of @เมย์, 85mm.", Action: "Her glove covers her mouth.", From: 2, To: 3.5},
	}
	b := &filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: "realistic", Filmed: true}
	p := filmReferencePrompt(b)
	if !strings.Contains(p, filmOneMoment) || strings.Count(p, filmLockedSetups) != 1 || strings.Contains(p, filmNoPushIn) {
		t.Error("static setups are locked and tied to one moment")
	}
	if strings.Count(p, "Camera locked off for this shot.") != 2 {
		t.Error("a Thai name in an English camera line does not unlock it")
	}
	if !strings.Contains(p, "No jump cuts") || !strings.Contains(filmEditingRules, "No jump cuts") {
		t.Error("a cut never flips a person")
	}
	sh.Cuts[1].Camera = "Tracking close-up, following her."
	if p = filmReferencePrompt(b); strings.Contains(p, filmLockedSetups) || !strings.Contains(p, filmNoPushIn) {
		t.Error("a sequence with a move keeps the move")
	}
}
