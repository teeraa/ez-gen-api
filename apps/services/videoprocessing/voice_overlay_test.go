package videoprocessing

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOverlayVoice(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	ctx, dir := context.Background(), t.TempDir()
	clip, silent, voice := filepath.Join(dir, "clip.mp4"), filepath.Join(dir, "silent.mp4"), filepath.Join(dir, "voice.mp3")
	run := func(args ...string) {
		if b, e := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); e != nil {
			t.Fatalf("ffmpeg: %v: %s", e, b)
		}
	}
	run("-f", "lavfi", "-i", "color=c=blue:s=320x240:d=4", "-f", "lavfi", "-i", "sine=f=220:d=4", "-c:v", "libx264", "-c:a", "aac", "-shortest", clip)
	run("-f", "lavfi", "-i", "color=c=red:s=320x240:d=4", "-c:v", "libx264", silent)
	run("-f", "lavfi", "-i", "sine=f=660:d=2", "-c:a", "libmp3lame", voice)
	for _, src := range []string{clip, silent} {
		dst := src + ".voiced.mp4"
		if e := OverlayVoice(ctx, src, voice, dst, 0.5); e != nil {
			t.Fatalf("%s: %v", filepath.Base(src), e)
		}
		info, e := probe(ctx, dst)
		if e != nil || !info.Audio || info.Width != 320 || info.Duration < 3.85 || info.Duration > 4.15 {
			t.Fatalf("%s: bad output %+v %v", filepath.Base(src), info, e)
		}
	}
	if e := OverlayVoice(ctx, clip, voice, filepath.Join(dir, "x.mp4"), -1); e == nil {
		t.Fatal("negative start accepted")
	}
}
