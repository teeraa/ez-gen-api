package videoprocessing

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

// Rain at about -42 dB, "speech" at 2-4 s and a hole left by an earlier ducking at 5-6 s.
func TestDuckClipBedLeavesNoHoles(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4")
	if b, e := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=s=64x64:d=8:r=24", "-f", "lavfi", "-i", "anoisesrc=d=8:c=pink:a=0.03:r=48000:seed=3",
		"-f", "lavfi", "-i", "sine=f=300:d=8:r=48000", "-filter_complex", "[2]volume='between(t,2,4)*1.5':eval=frame[s];[1]volume='1-between(t,5,6)':eval=frame[n];[n][s]amix=2:normalize=0[a]",
		"-map", "0:v", "-map", "[a]", "-c:v", "libx264", "-c:a", "aac", src).CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, b)
	}
	ctx := context.Background()
	if e := DuckClipBed(ctx, src, dst, []DuckSpan{{From: 1.9, To: 4.2}}, 0.01); e != nil {
		t.Fatal(e)
	}
	before, _ := AudioEnvelope(ctx, src, 0.1)
	after, e := AudioEnvelope(ctx, dst, 0.1)
	if e != nil || len(after) < 75 {
		t.Fatal(len(after), e)
	}
	bed := 0.0
	for _, v := range before[3:18] {
		bed += v / 15
	}
	for i := 2; i < 78 && i < len(after); i++ {
		if d := after[i] - bed; d < -8 || d > 8 {
			t.Errorf("at %.1fs the level is %.0f dB, the ambience is %.0f dB", float64(i)/10, after[i], bed)
		}
	}
	d1, _ := MediaDuration(ctx, src)
	if d2, _ := MediaDuration(ctx, dst); d2 < d1-0.05 || d2 > d1+0.1 {
		t.Errorf("duration %v became %v", d1, d2)
	}
}
