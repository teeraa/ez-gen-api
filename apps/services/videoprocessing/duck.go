package videoprocessing

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// DuckSpan is a stretch of a clip (seconds) whose audio is turned down.
type DuckSpan struct{ From, To float64 }

// duckRamp is how long (seconds) the level takes to go down and back up at a span's edges.
const duckRamp = 0.08

// DuckClipAudio copies src to dst with its audio turned down to level (0..1) inside spans and
// left as it is elsewhere, with short ramps at the edges; the picture is copied unchanged. It
// keeps a clip's ambience while hiding speech the provider made under dubbed lines.
func DuckClipAudio(ctx context.Context, src, dst string, spans []DuckSpan, level float64) error {
	expr, e := duckExpr(spans, level)
	if e != nil {
		return e
	}
	args := []string{"-v", "error", "-y", "-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "copy"}
	if expr != "" {
		args = append(args, "-af", fmt.Sprintf("volume='%s':eval=frame", expr))
	}
	args = append(args, "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", dst)
	if b, e := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); e != nil {
		os.Remove(dst)
		return fmt.Errorf("ffmpeg duck audio: %v: %s", e, lastLines(string(b), 6))
	}
	return nil
}

// duckExpr is the volume expression: one factor per span, level inside it and 1 away from it.
func duckExpr(spans []DuckSpan, level float64) (string, error) {
	if !finite(level) || level < 0 || level > 1 {
		return "", fmt.Errorf("duck level %v", level)
	}
	parts := []string{}
	for _, s := range spans {
		if !finite(s.From) || !finite(s.To) || s.From < 0 || s.To <= s.From {
			return "", fmt.Errorf("duck span %v", s)
		}
		parts = append(parts, fmt.Sprintf("(%.4f+%.4f*clip(max(%.3f-t,t-%.3f)/%.3f,0,1))", level, 1-level, s.From, s.To, duckRamp))
	}
	return strings.Join(parts, "*"), nil
}
