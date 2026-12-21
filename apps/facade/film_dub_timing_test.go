package facade

import (
	"strings"
	"testing"

	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

func TestFilmDubTiming(t *testing.T) {
	t.Parallel()
	got := filmDubTiming([]filmDubLine{{At: 0.5, Seconds: 2.2}, {At: 3.1, Seconds: 9}, {At: 9, Seconds: 1}}, 8)
	if !strings.Contains(got, "line 1 from 0.5 to 2.7 s;") || !strings.Contains(got, "line 2 from 3.1 to 8.0 s;") || strings.Contains(got, "line 3") {
		t.Fatalf("timing: %s", got)
	}
	if filmDubTiming(nil, 8) != "" {
		t.Fatal("no lines, no timing")
	}
}

func TestFilmPlannedLineStarts(t *testing.T) {
	t.Parallel()
	if got := filmLineStart(3.1416, 8); got != 3.142 {
		t.Fatalf("millisecond steps: %v", got)
	}
	if got := filmLineStart(20, 8); got != 7.5 {
		t.Fatalf("inside the shot: %v", got)
	}
	if filmLineStart(-1, 8) != 0 {
		t.Fatal("negative is automatic")
	}
	if got := filmPlacePlanned(2, 0.5, 1.5, 8); got != 2 {
		t.Fatalf("planned start kept: %v", got)
	}
	if got := filmPlacePlanned(1, 2.4, 1.5, 8); got != 2.5 {
		t.Fatalf("never over the previous line: %v", got)
	}
	if got := filmPlacePlanned(7, 3, 2, 8); got != 5.8 {
		t.Fatalf("pulled back inside the clip: %v", got)
	}
}

func TestFilmSegmentStart(t *testing.T) {
	t.Parallel()
	sh := &filmShot{Seconds: 10, Cuts: []filmCut{
		{Action: "@ยุนฮา knocks on the door.", To: 3},
		{Action: "@ชินอู opens the door and says his line.", From: 3, To: 6},
		{Action: "@ยุนฮา answers him.", From: 6, To: 10},
	}}
	if at, k := filmSegmentStart(sh, "ชินอู", 0); at != 3.4 || k != 1 {
		t.Fatalf("speaker's segment: %v %d", at, k)
	}
	if at, k := filmSegmentStart(sh, "ยุนฮา", 1); at != 6.4 || k != 2 {
		t.Fatalf("searched from the previous line's segment on: %v %d", at, k)
	}
	if _, k := filmSegmentStart(&filmShot{Seconds: 10}, "ยุนฮา", 0); k != -1 {
		t.Fatal("no timeline, no guess")
	}
}

func TestFilmPlanLineStarts(t *testing.T) {
	t.Parallel()
	cuts := []req.FilmCutRequest{{Action: "@ยุนฮา knocks.", To: 3}, {Action: "@ชินอู opens the door.", From: 3, To: 6}, {Action: "@ยุนฮา answers.", From: 6, To: 10}}
	lines := []req.FilmLineRequest{{Line: "ใครน่ะ"}, {Line: "ฉันเองค่ะ ขอกุญแจหน่อย"}, {Line: "รอเดี๋ยว", At: 9}}
	filmPlanLineStarts(lines, []string{"ชินอู", "ยุนฮา", "ชินอู"}, cuts, 10)
	if lines[0].At != 3.4 || lines[1].At != 6.4 || lines[2].At != 9 {
		t.Fatalf("lines start in their speaker's segment: %+v", lines)
	}
	plain := []req.FilmLineRequest{{Line: "สวัสดีครับ"}, {Line: "สวัสดีค่ะ"}}
	filmPlanLineStarts(plain, []string{"a", "b"}, nil, 8)
	if plain[0].At != 0.4 || plain[1].At <= plain[0].At+1 {
		t.Fatalf("one after another without a timeline: %+v", plain)
	}
}
