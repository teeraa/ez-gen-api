package videoprocessing

import (
	"context"
	"math"
	"testing"
)

func TestFrameRate(t *testing.T) {
	for in, want := range map[string]float64{"24/1": 24, "24000/1001": 23.976, "30/1": 30, "0/0": 0, "": 0, "x/1": 0} {
		if got := frameRate(in); math.Abs(got-want) > 0.001 {
			t.Errorf("frameRate(%q) = %v, want %v", in, got, want)
		}
	}
}

// A quick merge keeps 24 fps clips at 24 fps, transitions and finish included; a clip at another
// rate, or a merge that is not Fast (the editor), is rendered at 30.
func TestRealMergeFrameRate(t *testing.T) {
	ffmpegAvailable(t)
	d := t.TempDir()
	a, b := testClip(t, d, "a", "red", "160x90", "24", true), testClip(t, d, "b", "blue", "160x90", "24", true)
	other := testClip(t, d, "c", "green", "160x90", "30", true)
	joined := []Clip{{Path: a}, {Path: b, Transition: "fade", TransitionDuration: 0.4}}
	for name, c := range map[string]struct {
		clips []Clip
		fast  bool
		want  float64
	}{
		"fast 24":    {joined, true, 24},
		"fast mixed": {[]Clip{{Path: a}, {Path: other}}, true, 30},
		"not fast":   {joined, false, 30},
	} {
		p := render(t, MergeRequest{Clips: c.clips, OutputResolution: "720p", OutputAspectRatio: "16:9", AudioVolume: 1, Finish: FinishFilm, Fast: c.fast})
		info, e := probe(context.Background(), p)
		if e != nil || math.Abs(info.FPS-c.want) > 0.1 {
			t.Errorf("%s: fps %v, want %v (%v)", name, info.FPS, c.want, e)
		}
	}
}
