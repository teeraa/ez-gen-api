package facade

import "testing"

// Adds numbered one after another past the end (shot 3 of a one-shot scene, new scenes 2 and 3
// of a one-scene episode) are appended in order instead of failing.
func TestFilmResolveOpsAppendsPastTheEnd(t *testing.T) {
	d := &filmDocument{Shots: []filmShot{{ID: "a", Seconds: 5, Transition: "cut", Action: "start"}}}
	shot := func(action string) *filmPlanShot { return &filmPlanShot{Seconds: 5, Action: action} }
	ops := []filmPlanOp{
		{Op: "add", Scene: 1, Shot: 2, Data: shot("b")},
		{Op: "add", Scene: 1, Shot: 3, Data: shot("c")},
		{Op: "add", Scene: 2, NewScene: true, Data: shot("d")},
		{Op: "add", Scene: 3, NewScene: true, Data: shot("e")},
	}
	resolved, e := filmResolveOps(ops, d, func(string, string) string { return "" }, nil)
	if e != nil {
		t.Fatalf("adds past the end are appended: %v", e)
	}
	shots, e := filmApplyOps(d.Shots, resolved)
	if e != nil || len(shots) != 5 {
		t.Fatalf("got %d shots, err %v", len(shots), e)
	}
	for i, want := range []string{"start", "b", "c", "d", "e"} {
		if shots[i].Action != want {
			t.Fatalf("shot %d is %q, want %q", i+1, shots[i].Action, want)
		}
	}
	if shots[3].Transition != "cut" || shots[4].Transition != "cut" {
		t.Fatalf("each new scene opens on a cut: %q %q", shots[3].Transition, shots[4].Transition)
	}
}
