package facade

import (
	"strings"
	"testing"
)

func TestFilmDialogueCharsSkipsSpacesAndPunctuation(t *testing.T) {
	if n := filmDialogueChars([]string{"กูว่า... กูชอบมึงว่ะ", " ไนท์! "}); n != filmDialogueChars([]string{"กูว่ากูชอบมึงว่ะ", "ไนท์"}) {
		t.Fatalf("spaces or punctuation counted: %d", n)
	}
}

func TestFilmDialogueBudget(t *testing.T) {
	for sec, want := range map[int]int{4: 24, 5: 32, 8: 56, 15: 112} {
		if got := filmDialogueBudget(sec); got != want {
			t.Fatalf("%d s: %d, want %d", sec, got, want)
		}
	}
}

func TestFilmPlanDialogueIssues(t *testing.T) {
	long := strings.Repeat("ก", 60)
	shots := []filmPlanShot{
		{Scene: 1, Seconds: 8, Dialogue: []filmPlanLine{{Line: "สั้นๆ"}}},
		{Scene: 1, Seconds: 5, Dialogue: []filmPlanLine{{Line: long}}},
		{Scene: 1, Seconds: 8, Transition: "continue", Dialogue: []filmPlanLine{{Line: "สั้นๆ"}}},
		{Keep: 2, Seconds: 4, Dialogue: []filmPlanLine{{Line: long}}},
	}
	issues := filmPlanDialogueIssues(shots)
	// A continued shot may carry dialogue (it is sent in reference mode with the previous frame).
	if len(issues) != 1 || !strings.Contains(issues[0], "shot 2") {
		t.Fatalf("issues = %v", issues)
	}
}

func TestFilmDialogueCheck(t *testing.T) {
	ok := &filmShot{Seconds: 8, Transition: "angle", Dialogue: []filmLine{{Line: "ขอโทษนะ เราไม่ชอบไม้ป่าเดียวกัน"}}}
	if e := filmDialogueCheck(ok); e != nil {
		t.Fatalf("fitting line refused: %v", e)
	}
	long := &filmShot{Seconds: 5, Transition: "angle", Dialogue: []filmLine{{Line: strings.Repeat("ก", 40)}}}
	if e, ok := filmDialogueCheck(long).(*DirectorError); !ok || e.Code != "DIALOGUE_TOO_LONG" {
		t.Fatalf("long line: %v", e)
	}
	cont := &filmShot{Seconds: 8, Transition: "continue", Dialogue: []filmLine{{Line: "สั้นๆ"}}}
	if e := filmDialogueCheck(cont); e != nil {
		t.Fatalf("continue with fitting dialogue refused: %v", e)
	}
}

func TestFilmPlanRulesCarryDialogueBudget(t *testing.T) {
	for _, filmed := range []bool{false, true} {
		if r := filmPlanRulesText(filmed); !strings.Contains(r, "(seconds - 1) x 8") || strings.Count(r, "Dialogue fits its shot") != 1 {
			t.Fatalf("filmed=%t: dialogue rule missing or duplicated", filmed)
		}
	}
}
