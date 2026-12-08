package facade

import (
	"strings"
	"testing"
)

func TestFilmNextScenesCoversEveryScene(t *testing.T) {
	t.Parallel()
	cur := []filmScene{{Title: "old"}}
	answer := []filmScene{{Title: "a", Time: "dusk"}, {}, {Title: "b"}, {Title: "c"}}
	got := filmNextScenes(cur, answer, 2)
	if len(got) != 2 || got[0].Title != "a" || got[1].Title != "b" {
		t.Fatalf("empty entries dropped, extra scenes cut: %+v", got)
	}
	if got := filmNextScenes(cur, answer[:1], 2); len(got) != 1 || got[0].Title != "old" {
		t.Fatalf("a short answer keeps the current bible: %+v", got)
	}
	if got := filmNextScenes(cur, nil, 1); len(got) != 1 || got[0].Title != "old" {
		t.Fatalf("no answer keeps the current bible: %+v", got)
	}
}

func TestFilmSceneAtNeedsAnAlignedBible(t *testing.T) {
	t.Parallel()
	d := &filmDocument{Shots: []filmShot{{Transition: "cut"}, {Transition: "angle"}, {Transition: "cut"}}}
	d.Scenes = []filmScene{{Title: "one"}, {Title: "two"}}
	if s := filmSceneAt(d, 1); s == nil || s.Title != "one" {
		t.Fatalf("shot 2 is in scene 1: %+v", s)
	}
	if s := filmSceneAt(d, 2); s == nil || s.Title != "two" {
		t.Fatalf("shot 3 opens scene 2: %+v", s)
	}
	d.Scenes = d.Scenes[:1]
	if filmSceneAt(d, 0) != nil || filmAlignedScenes(d) != nil {
		t.Fatal("a bible that no longer matches the scenes is not used")
	}
}

func TestFilmShotTailStartsAtASentence(t *testing.T) {
	t.Parallel()
	if got := filmShotTail("  short action.  "); got != "short action." {
		t.Fatalf("short actions are kept whole: %q", got)
	}
	long := strings.Repeat("First beat goes here. ", 30) + "@มิว puts the cup down and looks at the door."
	got := filmShotTail(long)
	if !strings.HasSuffix(got, "looks at the door.") || strings.HasPrefix(got, "irst") || len([]rune(got)) > filmCutTailMax {
		t.Fatalf("tail keeps the ending from a sentence start: %q", got)
	}
}

func TestFilmScenePromptLines(t *testing.T) {
	t.Parallel()
	sh := &filmShot{ID: "s", Seconds: 5, Transition: "angle", Action: "@มิว turns", Camera: "close-up"}
	b := &filmBrief{Shot: sh, Style: "anime"}
	if p := filmReferencePrompt(b); strings.Contains(p, "[Scene light]") || strings.Contains(p, "[Previous shot]") {
		t.Fatalf("no scene lines without a bible or a previous shot:\n%s", p)
	}
	b.Scene = &filmScene{Time: "late afternoon, low sun from screen-left, warm orange"}
	b.After = "@มิว sets the letter on the table."
	p := filmReferencePrompt(b)
	if !strings.Contains(p, "[Scene light]") || !strings.Contains(p, "low sun from screen-left") || !strings.Contains(p, "sets the letter on the table") || !strings.Contains(p, "match on action") {
		t.Fatalf("reference prompt carries scene light and the previous shot's ending:\n%s", p)
	}
	if strings.Index(p, "[Previous shot]") > strings.Index(p, "Action:") {
		t.Fatalf("scene lines come before the action:\n%s", p)
	}
	if c := filmContinuePrompt(b); !strings.Contains(c, "[Scene light]") {
		t.Fatalf("continue prompt keeps the scene light:\n%s", c)
	}
}

func TestFilmPlanPromptsAskForScenes(t *testing.T) {
	t.Parallel()
	in := &filmPlanJob{Prompt: "เรื่องสั้น", TargetSeconds: 30, Style: "anime", Ratio: "16:9", Elements: []filmPlanElement{}, Shots: []filmPlanShot{}}
	if p := filmPlanPrompt(in); !strings.Contains(p, `"scenes":[{"title"`) || !strings.Contains(p, "Scene bible") || !strings.Contains(p, "Cause and effect") {
		t.Fatal("whole-episode plans write the scene bible before the shots")
	}
	in.Mode, in.Scenes, in.Outline = filmPlanModeOps, []filmScene{{Title: "เปิดเรื่อง", Time: "dawn"}}, `{"title":"x"}`
	in.Shots = []filmPlanShot{{Scene: 1, InScene: 1, Seconds: 5, Action: "a"}}
	p := filmOpsPrompt(in)
	if !strings.Contains(p, `"approvedOutline":{"title":"x"}`) || !strings.Contains(p, `"time":"dawn"`) || !strings.Contains(p, `return "scenes": []`) {
		t.Fatalf("edits read the outline and the scene bible:\n%s", p)
	}
}
