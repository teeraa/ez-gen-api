package facade

import (
	"strings"
	"testing"
)

func TestFilmSpeedLine(t *testing.T) {
	if !strings.Contains(filmSpeedLine(&filmShot{Action: "@ต้น walks to the door and opens it"}), "Real time") {
		t.Fatal("an ordinary shot plays in real time")
	}
	for _, a := range []string{"The glass shatters in slow motion", "slow-mo impact", "ภาพสโลว์ตอนหมัดกระทบ", "time-lapse of clouds"} {
		if filmSpeedLine(&filmShot{Action: a}) != "" {
			t.Fatalf("a shot written as %q keeps its own speed", a)
		}
	}
	if filmSpeedLine(&filmShot{Action: "fight", Cuts: []filmCut{{Action: "speed ramp into the kick"}}}) != "" {
		t.Fatal("a cut's speed counts too")
	}
	for _, a := range []string{"Real-time speed, no slow motion.", "@ออม turns her head, not slow-mo", "ไม่ slow motion", "ไม่เอาสโลว์"} {
		if !strings.Contains(filmSpeedLine(&filmShot{Action: a}), "Real time") {
			t.Fatalf("ruling slow motion out keeps real time: %q", a)
		}
	}
	if !strings.Contains(filmSpeedLine(&filmShot{Camera: "slow push in", Action: "she reads the letter"}), "Real time") {
		t.Fatal("a slow camera move is not slow motion")
	}
}
