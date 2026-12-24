package videoprocessing

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExtractPoster(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg not installed")
	}
	for _, seconds := range []string{"3", "0.5"} {
		file := filepath.Join(t.TempDir(), "v.mp4")
		if out, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:s=1080x1920:r=24:d="+seconds, "-pix_fmt", "yuv420p", file).CombinedOutput(); e != nil {
			t.Fatalf("%v: %s", e, out)
		}
		video, _ := os.ReadFile(file)
		picture, e := (&FFmpegProcessor{}).ExtractPoster(context.Background(), video)
		if e != nil {
			t.Fatalf("%s s: %v", seconds, e)
		}
		cfg, kind, e := image.DecodeConfig(bytes.NewReader(picture))
		if e != nil || kind != "jpeg" || cfg.Width != 540 || cfg.Height != 960 {
			t.Fatalf("%s s: %s %dx%d %v", seconds, kind, cfg.Width, cfg.Height, e)
		}
	}
	if _, e := (&FFmpegProcessor{}).ExtractPoster(context.Background(), []byte("not a video")); e == nil {
		t.Fatal("garbage must fail")
	}
}
