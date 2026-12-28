package facade

import (
	"strings"
	"testing"
)

func cutsOf(pairs ...string) []filmPlanCut {
	out := []filmPlanCut{}
	for i := 0; i < len(pairs); i += 2 {
		n := float64(i)
		out = append(out, filmPlanCut{Camera: pairs[i], Action: pairs[i+1], From: n, To: n + 2})
	}
	return out
}

// The sword film as the planner first wrote it, and as it was rewritten by hand.
var weakFight = []filmPlanShot{
	{Seconds: 5, Action: "Four black-masked assassins walk in a loose line.", Cuts: cutsOf(
		"Static locked-off wide, 35mm", "Four black-masked assassins walk through the mist toward the gatepost while Liu Chen keeps chopping the split log.",
		"Static locked-off insert, 50mm", "A black cloth-wrapped sleeve and forearm enter from frame-left, the short black blade slices the hemp string.",
		"Static locked-off close-up, 85mm", "Liu Chen's axe stops mid-air, his eyes lift toward the gate.")},
	{Seconds: 5, Action: "Liu Chen stands screen-right beside the woodpile.", Cuts: cutsOf(
		"Static locked-off medium-wide, 35mm", "Liu Chen stands by the woodpile with the axe in his right hand while two assassins wait beyond it, out of focus.",
		"Static locked-off 50mm insert", "The old iron sword sways slightly as cold air moves under the eave.",
		"Static locked-off medium, 35mm", "Liu Chen steps back one pace off the woodpile onto the dirt.")},
	{Seconds: 6, Action: "Liu Chen is pinned against the plank wall beside the door.", Cuts: cutsOf(
		"Static locked-off medium close-up, 50mm", "Liu gasps and lets the axe slip from his right hand.",
		"Static locked-off medium-wide, 35mm", "Liu's empty right hand in its hemp sleeve reaches up and grips the iron sword's hilt.",
		"Static locked-off medium, 50mm", "Liu sweeps the iron sword out away from the wall and its blade flares pale white.")},
}

var strongFight = []filmPlanShot{
	{Seconds: 6, Action: "@หลี่เฉิน is overwhelmed.", Cuts: cutsOf(
		"Handheld tracking medium two-shot, 35mm, side-on, camera jolts on the hit", "A @นักฆ่าชุดดำ swings a full-force cut from the side; the axe handle snaps in two in @หลี่เฉิน's hands and the axe head spins away.",
		"Handheld tracking medium-wide, 28mm, moving sideways with the falling body", "The @นักฆ่าชุดดำ drives a boot into @หลี่เฉิน's chest; he flies backward, slams into the plank wall, boards cracking.",
		"Static locked-off medium close-up, 50mm, along the wall", "A sword thrusts straight at @หลี่เฉิน's face; he drops at the last instant and the blade stabs deep into the plank.",
		"Static locked-off low wide, 24mm", "@หลี่เฉิน scrambles on hands and knees toward the plank door while two @นักฆ่าชุดดำ stride after him.")},
	{Seconds: 8, Action: "@หลี่เฉิน fights four men.", Cuts: cutsOf(
		"Handheld tracking medium, 35mm", "@หลี่เฉิน steps into the first @นักฆ่าชุดดำ, slashes upward and knocks the black sword spinning out of his hand.",
		"Handheld tracking low medium-wide, 28mm", "A second @นักฆ่าชุดดำ cuts at his neck from behind; @หลี่เฉิน ducks under it and sweeps his leg; the man flips and slams flat.",
		"Handheld tracking wide, 24mm", "The last @นักฆ่าชุดดำ charges screaming; @หลี่เฉิน kicks him in the chest; he flies into the gatepost and it snaps.",
		"Static locked-off low wide, 24mm", "@หลี่เฉิน stands breathing hard among groaning men and scattered logs.")},
}

func TestFilmCraftTellsWeakFightFromStrong(t *testing.T) {
	x := filmCraftContext{fight: true}
	weak := strings.Join(filmCraftIssues(weakFight, x), "\n")
	t.Log("\n" + weak)
	for _, want := range []string{"already pinned", "have anyone attacking"} {
		if !strings.Contains(weak, want) {
			t.Errorf("weak fight not told: %s", want)
		}
	}
	if got := filmCraftIssues(strongFight, x); len(got) > 0 {
		t.Errorf("good fight refused: %v", got)
	}
	if !filmPickRepaired("t", weakFight, strongFight, x) || filmPickRepaired("t", strongFight, weakFight, x) || filmPickRepaired("t", weakFight, nil, x) {
		t.Error("the better plan must be kept")
	}
}

func TestFilmCraftQuietFilm(t *testing.T) {
	room := []filmPlanElement{{Kind: "location", Name: "ร้านกาแฟ", Spec: "Small cafe interior with a wooden counter and shelves"}}
	shots := []filmPlanShot{{Seconds: 6, Location: "#ร้านกาแฟ", Action: "They talk.", Dialogue: []filmPlanLine{{Line: "x", At: 2.5}}, Cuts: cutsOf(
		"Static locked-off medium, 50mm", "@A stands at the counter wiping a cup.",
		"Static locked-off close-up, 85mm", "@B looks at her and speaks.",
		"Static locked-off insert, 50mm", "Her right hand in a beige sleeve slides the cup across the wood.")}}
	if got := filmCraftIssues(shots, filmCraftContext{elements: room}); len(got) > 0 {
		t.Errorf("quiet film refused: %v", got)
	}
	bad := []filmPlanShot{{Seconds: 6, Location: "ร้านกาแฟ", Cuts: cutsOf(
		"Static locked-off medium, 50mm, from the wet street", "@B stands still under the umbrella.",
		"Static locked-off medium, 50mm", "@B waits, eyes on the door.",
		"Static locked-off insert, 85mm", "Her fingers close around the brass keychain.")}}
	got := strings.Join(filmCraftIssues(bad, filmCraftContext{elements: room}), "\n")
	for _, want := range []string{"from the street", "standing or looking", "jump cut", "sleeved forearm"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if len(filmCraftIssues([]filmPlanShot{{Keep: 1}, {Seconds: 9, Action: "x"}}, filmCraftContext{longTake: true})) > 0 {
		t.Error("kept shots and asked long takes are left alone")
	}
}

func TestFilmActionRulesOnlyForFights(t *testing.T) {
	fight := &filmPlanJob{Prompt: "หนังกำลังภายใน นักฆ่าบุกหมู่บ้าน", TargetSeconds: 60}
	love := &filmPlanJob{Prompt: "คนรักเก่าเจอกันที่ร้านกาแฟ", TargetSeconds: 60}
	for name, p := range map[string]func(*filmPlanJob) string{"outline": filmOutlinePrompt, "story": filmDirectorStoryPrompt, "plan": filmPlanPrompt, "ops": filmOpsPrompt} {
		if strings.Count(p(fight), filmActionRules) != 1 {
			t.Errorf("%s: a fight needs the action rules once", name)
		}
		if strings.Contains(p(love), filmActionRules) {
			t.Errorf("%s: a love story got the action rules", name)
		}
	}
	story := &filmDirectorStory{}
	scenes := filmDirectorSeconds([]filmDirectorScene{{filmScene: filmScene{Title: "a", Goal: "a", State: "a"}, Beat: "Assassins attack.", Fight: true}, {filmScene: filmScene{Title: "b", Goal: "b", State: "b"}, Beat: "They drink tea."}}, 20)
	if len(scenes) != 2 || !strings.Contains(filmDirectorShotsPrompt(love, story, scenes, nil, 0), filmActionRules) {
		t.Error("a scene the director marked as a fight gets the action rules")
	}
	if strings.Contains(filmDirectorShotsPrompt(fight, story, scenes, nil, 1), filmActionRules) {
		t.Error("a quiet scene of an action film keeps the general rules")
	}
}

func TestFilmFightCameraSurvives(t *testing.T) {
	cam := "Handheld tracking medium two-shot, 35mm, side-on, camera jolts on the hit"
	if got := filmStillText(cam, "The assassin hacks down; he catches the blade.", true); got != cam {
		t.Errorf("fight camera rewritten: %q", got)
	}
	if got := filmStillText(cam, "She waits at the well.", true); !strings.HasPrefix(got, "Static") {
		t.Errorf("quiet setup kept a moving camera: %q", got)
	}
	if got := filmStillText(cam+", slow push in", "The assassin hacks down.", true); !strings.HasPrefix(got, "Static") {
		t.Errorf("a push in is never allowed: %q", got)
	}
}

func TestFilmActionLeavesOtherGenresAlone(t *testing.T) {
	for _, s := range []string{"คนรักเก่าเจอกันที่ร้านกาแฟ", "แม่ค้าสู้ชีวิตขายข้าวแกง", "ลูกต่อสู้กับโรคมะเร็ง", "พ่อหัวใจวาย heart attack", "She has a panic attack in the lift.", "นักธุรกิจดวลไอเดีย", "ครีมกันแดด ปกป้องผิวเมื่อแสงแดดโจมตี", "dance battle ของวัยรุ่น", "cooking battle เชฟสองคน", "ทนาย fighting for justice", "หนังตลก พ่อบ้านกลัวแมลงสาบ", "สารคดีช่างตีดาบญี่ปุ่น", "ผีในบ้านร้าง"} {
		if filmActionStory(&filmPlanJob{Prompt: s}) {
			t.Errorf("not a fight: %s", s)
		}
	}
	for _, s := range []string{"หนังกำลังภายใน", "ตำรวจไล่ล่าคนร้าย", "มวยไทยชิงแชมป์", "สงครามอวกาศ", "ซามูไรประดาบ", "ลูกสู้ชีวิตจนโดนนักฆ่าจู่โจม"} {
		if !filmActionStory(&filmPlanJob{Prompt: s}) {
			t.Errorf("a fight: %s", s)
		}
	}
	cam := "Handheld tracking medium shot, 35mm"
	d := filmPlanDefaultsOf(&filmPlanJob{Prompt: "เด็กเล่นในสวน"})
	quiet, fight := filmPlanShot{Camera: cam, Action: "She kicks a ball."}, filmPlanShot{Camera: cam, Action: "He kicks him in the chest.", fight: true}
	d.apply(&quiet)
	d.apply(&fight)
	if !strings.HasPrefix(quiet.Camera, "Static") || fight.Camera != cam {
		t.Errorf("cameras: quiet %q fight %q", quiet.Camera, fight.Camera)
	}
	looks := []filmPlanShot{{Seconds: 5, Cuts: cutsOf("Static locked-off medium, 50mm", "@A looks at him.", "Static locked-off close-up, 85mm", "@B looks back at her.")}}
	if got := filmCraftIssues(looks, filmCraftContext{}); len(got) > 0 {
		t.Errorf("an exchange of looks is a beat: %v", got)
	}
}
