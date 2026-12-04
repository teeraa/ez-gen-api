package facade

import (
	"strings"
	"testing"
)

func TestFilmEditPromptKeepsTheRest(t *testing.T) {
	t.Parallel()
	p := filmEditPrompt("  ให้ฝนตกหนักขึ้น ", []filmRef{{Key: "a.png", Label: "@เหมยฮวา"}, {Key: "b.png", Label: "#สะพาน"}})
	for _, want := range []string{"Edit the video Video 1", "modify", `"ให้ฝนตกหนักขึ้น"`, "Apply only this change", "same dialogue, voices and sound", "Image 1 is the appearance reference of @เหมยฮวา", "Image 2 is the appearance reference of #สะพาน", "same length"} {
		if !strings.Contains(p, want) {
			t.Fatalf("film edit prompt lacks %q:\n%s", want, p)
		}
	}
	if filmValidatePrompt(p) != nil {
		t.Fatal("the edit prompt must fit the video prompt limit")
	}
}

func TestFilmEditCostIsAQuarterMore(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ per5, seconds, want int }{{20, 5, 25}, {8, 5, 10}, {20, 8, 40}, {8, 6, 13}} {
		if got := filmEditCost(c.per5, c.seconds); got != c.want {
			t.Errorf("filmEditCost(%d, %d) = %d, want %d", c.per5, c.seconds, got, c.want)
		}
	}
}

func TestFilmEditAvailabilityAndRestore(t *testing.T) {
	t.Parallel()
	f := &FilmFacade{}
	done := &filmVideo{Status: "succeeded", ClipKey: "clip.mp4", Seconds: 5, ModelID: filmDefaultModel, Hash: "h"}
	if r := f.filmEditUnavailable(done); r != "" {
		t.Fatalf("a finished Seedance 2.x clip can be edited: %q", r)
	}
	for name, v := range map[string]*filmVideo{
		"none":    nil,
		"running": {Status: "processing", ClipKey: "clip.mp4", Seconds: 5, ModelID: filmDefaultModel},
		"no clip": {Status: "succeeded", Seconds: 5, ModelID: filmDefaultModel},
		"short":   {Status: "succeeded", ClipKey: "clip.mp4", Seconds: 3, ModelID: filmDefaultModel},
		"model":   {Status: "succeeded", ClipKey: "clip.mp4", Seconds: 5, ModelID: "unknown-model"},
	} {
		if f.filmEditUnavailable(v) == "" {
			t.Errorf("%s: must not be editable", name)
		}
	}
	prev := *done
	editing := &filmVideo{Status: "processing", Mode: "edit", Edit: "ฝนตก", Prev: &prev}
	if !filmEditRestore(editing, "ไม่สำเร็จ") || editing.ClipKey != "clip.mp4" || editing.Status != "succeeded" || editing.EditFailed != "ไม่สำเร็จ" || editing.Prev != nil {
		t.Fatalf("a failed edit must put the clip back: %+v", editing)
	}
	plain := &filmVideo{Status: "processing", Mode: "reference"}
	if filmEditRestore(plain, "x") {
		t.Fatal("only edits restore a clip")
	}
}
