package facade

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/videoprocessing"
)

// A line recorded longer than its file must not fail the mix, and clips mixed side by side in one
// folder each get their own room tone.
func TestFilmLineTracksFollowTheFiles(t *testing.T) {
	for _, b := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(b); e != nil {
			t.Skip(b + " unavailable")
		}
	}
	d := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, e := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); e != nil {
			t.Fatalf("%v: %s", e, out)
		}
	}
	line, a, b := filepath.Join(d, "line.mp3"), filepath.Join(d, "a.mp4"), filepath.Join(d, "b.mp4")
	run("-f", "lavfi", "-i", "sine=f=440:d=1", line)
	run("-f", "lavfi", "-i", "color=red:s=160x90:r=24:d=2", "-pix_fmt", "yuv420p", a)
	run("-f", "lavfi", "-i", "color=red:s=160x90:r=24:d=3", "-pix_fmt", "yuv420p", b)
	lines := []filmDubbed{{filmDubLine: filmDubLine{Seconds: 1.4, At: 0.2}, Path: line}}
	ta, tb := filmLineTracks(context.Background(), a, lines), filmLineTracks(context.Background(), b, lines)
	if len(ta) != 2 || len(tb) != 2 || ta[1].Path == tb[1].Path {
		t.Fatalf("tracks %+v %+v", ta, tb)
	}
	if length, e := videoprocessing.AudioDuration(context.Background(), line); e != nil || ta[0].TrimEnd > length {
		t.Fatalf("line ends at %v, file lasts %v (%v)", ta[0].TrimEnd, length, e)
	}
	volume, dst := 0.0, filepath.Join(d, "out.mp4")
	if e := videoprocessing.JoinCopy(context.Background(), []videoprocessing.Clip{{Path: a, Volume: &volume}}, ta, dst); e != nil {
		t.Fatal(e)
	}
	if length, e := videoprocessing.MediaDuration(context.Background(), dst); e != nil || math.Abs(length-2) > 0.1 {
		t.Fatalf("mixed clip lasts %v (%v)", length, e)
	}
	if st, e := os.Stat(dst); e != nil || st.Size() == 0 {
		t.Fatal("no mixed clip")
	}
}
