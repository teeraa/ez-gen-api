package facade

import "testing"

func TestFilmShotBlend(t *testing.T) {
	d := filmDocument{Blend: &filmBlend{Name: "fade", Seconds: 0.5}, Shots: []filmShot{
		{Transition: "cut"},
		{Transition: "angle"},
		{Transition: "continue"},
		{Transition: "cut", Blend: "none"},
		{Transition: "cut", Blend: "wipeleft"},
		{Transition: "continue", Blend: "fadeblack", BlendSeconds: 1},
	}}
	want := []filmBlend{{}, {"fade", 0.5}, {}, {}, {"wipeleft", filmBlendDefaultSeconds}, {"fadeblack", 1}}
	for i, w := range want {
		if got := filmShotBlend(&d, i); got != w {
			t.Errorf("shot %d: got %+v, want %+v", i, got, w)
		}
	}
	d.Blend = nil
	if got := filmShotBlend(&d, 1); got != (filmBlend{}) {
		t.Errorf("no default: got %+v", got)
	}
}

func TestFilmExportBlendsSkipsMissingClips(t *testing.T) {
	ok := &filmVideo{Status: "succeeded", ClipKey: "k"}
	d := filmDocument{Blend: &filmBlend{Name: "fade", Seconds: 0.5}, Shots: []filmShot{
		{Transition: "cut", Video: ok}, {Transition: "cut"}, {Transition: "cut", Video: ok},
	}}
	got := filmExportBlends(&d)
	if len(got) != 2 || got[0] != (filmBlend{}) || got[1] != (filmBlend{"fade", 0.5}) {
		t.Fatalf("got %+v", got)
	}
}

func TestFilmCleanBlend(t *testing.T) {
	cases := []struct {
		name    string
		seconds float64
		shot    bool
		ok      bool
		want    float64
	}{
		{"", 0, false, true, 0},
		{"none", 0, true, true, 0},
		{"none", 0, false, false, 0},
		{"fade", 0, false, true, filmBlendDefaultSeconds},
		{"fade", 1.26, true, true, 1.3},
		{"fade", 3, true, false, 0},
		{"explode", 1, true, false, 0},
	}
	for _, c := range cases {
		_, s, ok := filmCleanBlend(c.name, c.seconds, c.shot)
		if ok != c.ok || (ok && s != c.want) {
			t.Errorf("%q %.2f shot=%v: got %.2f %v", c.name, c.seconds, c.shot, s, ok)
		}
	}
}

func TestFilmBlendSeconds(t *testing.T) {
	if s := filmBlendSeconds(1, 5, 1); s != 0.5 {
		t.Errorf("half of the shorter clip: got %v", s)
	}
	if s := filmBlendSeconds(1, 0.1, 5); s != 0 {
		t.Errorf("too short: got %v", s)
	}
}
