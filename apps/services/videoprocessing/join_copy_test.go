package videoprocessing

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packetHashes lists the hash of every coded picture, in order.
func packetHashes(t *testing.T, path string) []string {
	t.Helper()
	out, e := exec.Command("ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0", "-f", "framemd5", "-").Output()
	if e != nil {
		t.Fatal(e)
	}
	hashes := []string{}
	for _, l := range strings.Split(string(out), "\n") {
		if l != "" && l[0] != '#' {
			f := strings.Split(l, ",")
			hashes = append(hashes, strings.TrimSpace(f[len(f)-1]))
		}
	}
	return hashes
}

func TestRealJoinCopyKeepsEveryPicture(t *testing.T) {
	ffmpegAvailable(t)
	d := t.TempDir()
	red, blue := testClip(t, d, "red", "red", "160x90", "24", true), testClip(t, d, "blue", "blue", "160x90", "24", false)
	dst := filepath.Join(d, "it's joined.mp4")
	music := AudioTrack{Path: red, TrimEnd: 1, At: 0.5, Volume: 0.5}
	if e := JoinCopy(context.Background(), []Clip{{Path: red}, {Path: blue}, {Path: red}}, []AudioTrack{music}, dst); e != nil {
		t.Fatal(e)
	}
	want := append(append(packetHashes(t, red), packetHashes(t, blue)...), packetHashes(t, red)...)
	if got := packetHashes(t, dst); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("pictures changed: %d frames, want %d", len(got), len(want))
	}
	info, e := probe(context.Background(), dst)
	if e != nil || info.Width != 160 || !info.Audio || math.Abs(info.Duration-3) > 0.05 || math.Abs(info.FPS-24) > 0.1 {
		t.Fatalf("output %+v %v", info, e)
	}
}

func TestRealJoinCopyRefusesWhatNeedsEncoding(t *testing.T) {
	ffmpegAvailable(t)
	d := t.TempDir()
	a := testClip(t, d, "a", "red", "160x90", "24", true)
	size, rate := testClip(t, d, "b", "red", "320x180", "24", true), testClip(t, d, "c", "red", "160x90", "30", true)
	for name, clips := range map[string][]Clip{
		"other size": {{Path: a}, {Path: size}},
		"other rate": {{Path: a}, {Path: rate}},
		"trimmed":    {{Path: a, TrimStart: 0.2}},
		"blended":    {{Path: a}, {Path: a, Transition: "fade", TransitionDuration: 0.3}},
	} {
		if e := JoinCopy(context.Background(), clips, nil, filepath.Join(d, "out.mp4")); !errors.Is(e, ErrNotCopyable) {
			t.Errorf("%s: %v", name, e)
		}
	}
}
