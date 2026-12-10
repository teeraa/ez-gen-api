package facade

import (
	"strings"
	"testing"
)

func filmDirectorTestScenes(secs ...int) []filmDirectorScene {
	out := []filmDirectorScene{}
	for i, s := range secs {
		out = append(out, filmDirectorScene{filmScene: filmScene{Title: string(rune('A' + i)), Goal: "g", Ends: "ends " + string(rune('A'+i)), State: "state " + string(rune('A'+i))}, Seconds: s})
	}
	return out
}

func TestFilmDirectorSecondsAddUpToTarget(t *testing.T) {
	cases := []struct {
		secs   []int
		target int
		scenes int
	}{
		{[]int{10, 20, 30}, 60, 3},
		{[]int{10, 10, 10}, 60, 3},
		{[]int{30, 30, 30}, 45, 3},
		{[]int{0, 0}, 20, 2},
		{[]int{8, 8, 8, 8}, 10, 2}, // a 10 s film holds two 4-second scenes at most
		{[]int{5}, 5, 1},
	}
	for _, c := range cases {
		got := filmDirectorSeconds(filmDirectorTestScenes(c.secs...), c.target)
		if len(got) != c.scenes {
			t.Fatalf("%v → %d: %d scenes, want %d", c.secs, c.target, len(got), c.scenes)
		}
		total := 0
		for _, s := range got {
			if s.Seconds < filmMinSeconds {
				t.Fatalf("%v → %d: scene of %d s", c.secs, c.target, s.Seconds)
			}
			total += s.Seconds
		}
		if total != c.target {
			t.Fatalf("%v → %d: total %d", c.secs, c.target, total)
		}
	}
}

func TestFilmDirectorSecondsDropsEmptyScenes(t *testing.T) {
	in := filmDirectorTestScenes(10, 10)
	in = append(in, filmDirectorScene{Seconds: 10})
	if got := filmDirectorSeconds(in, 30); len(got) != 2 {
		t.Fatalf("empty scene kept: %d scenes", len(got))
	}
}

func TestFilmApplyAuditKeepsSceneAndSeconds(t *testing.T) {
	plan := filmPlanOutput{
		Shots:  []filmPlanShot{{Scene: 1, Seconds: 6, Location: "ตลาด", Action: "old 1"}, {Scene: 2, Seconds: 5, Location: "บ้าน", Transition: "cut", Action: "old 2"}},
		Scenes: []filmScene{{Title: "A", Goal: "g1"}, {Title: "B", Goal: "g2"}},
	}
	var audit filmDirectorAudit
	audit.Shots = []filmPlanShot{
		{No: 2, Scene: 1, Seconds: 15, Action: "new 2"}, // scene and seconds must not move
		{No: 9, Action: "out of range"},
		{No: 1, Action: ""}, // empty rewrite ignored
	}
	audit.Scenes = append(audit.Scenes, struct {
		No int `json:"no"`
		filmScene
	}{No: 2, filmScene: filmScene{Turn: "เสียของสำคัญ"}})
	if n := filmApplyAudit(&plan, &audit, 3); n != 1 {
		t.Fatalf("fixed %d shots, want 1", n)
	}
	sh := plan.Shots[1]
	if sh.Action != "new 2" || sh.Scene != 2 || sh.Seconds != 5 || sh.Location != "บ้าน" || sh.Transition != "cut" || sh.No != 0 {
		t.Fatalf("rewritten shot = %+v", sh)
	}
	if plan.Shots[0].Action != "old 1" {
		t.Fatalf("untouched shot changed: %+v", plan.Shots[0])
	}
	if plan.Scenes[1].Turn != "เสียของสำคัญ" || plan.Scenes[1].Goal != "g2" {
		t.Fatalf("scene merge = %+v", plan.Scenes[1])
	}
}

func TestFilmApplyAuditLimit(t *testing.T) {
	plan := filmPlanOutput{Shots: []filmPlanShot{{Scene: 1, Seconds: 5}, {Scene: 1, Seconds: 5}, {Scene: 1, Seconds: 5}}}
	audit := filmDirectorAudit{Shots: []filmPlanShot{{No: 1, Action: "a"}, {No: 2, Action: "b"}, {No: 3, Action: "c"}}}
	if n := filmApplyAudit(&plan, &audit, 2); n != 2 || plan.Shots[2].Action != "" {
		t.Fatalf("limit not kept: %d, %+v", n, plan.Shots[2])
	}
}

func TestFilmDirectorShotsPromptLinksNeighborScenes(t *testing.T) {
	in := &filmPlanJob{Prompt: "หนังสั้น", Style: "cinematic", Filmed: true, Ratio: "16:9", TargetSeconds: 30}
	story := &filmDirectorStory{Title: "t", Want: "อยากได้"}
	scenes := filmDirectorSeconds(filmDirectorTestScenes(10, 10, 10), 30)
	middle := filmDirectorShotsPrompt(in, story, scenes, nil, 1)
	for _, want := range []string{"scene 2", "ends A", "state C", "Story craft", "\"scene\": 2"} {
		if !strings.Contains(middle, want) {
			t.Fatalf("middle scene prompt lacks %q", want)
		}
	}
	last := filmDirectorShotsPrompt(in, story, scenes, nil, 2)
	if !strings.Contains(last, "closing image") {
		t.Fatal("last scene prompt does not close the film")
	}
}

func TestFilmDirectorOnlyPlansEmptyEpisodes(t *testing.T) {
	f := &FilmFacade{options: FilmOptions{DirectorAgent: true}}
	if !f.directorPlanEnabled(&filmPlanJob{}) {
		t.Fatal("whole-episode plan should use the director")
	}
	for _, in := range []filmPlanJob{{ShotID: "x"}, {ShotIDs: []string{"a"}}, {Mode: filmPlanModeOps}, {Mode: filmPlanModeOutline}} {
		if f.directorPlanEnabled(&in) {
			t.Fatalf("director used for %+v", in)
		}
	}
	if (&FilmFacade{}).directorPlanEnabled(&filmPlanJob{}) {
		t.Fatal("director used while switched off")
	}
}
