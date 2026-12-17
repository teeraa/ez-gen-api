package seedaudio

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// FitLength cuts generated music or a sound effect down to target seconds with a short fade-out,
// because seed-audio has no duration setting. Audio already at or under the target is returned
// unchanged. It returns the audio and its duration; without ffmpeg it returns the input and the
// fallback duration, and fitted reports whether a cut was made.
func FitLength(ctx context.Context, audio []byte, target, fallback float64) (out []byte, seconds float64, fitted bool) {
	if !ReferenceToolsAvailable() || len(audio) == 0 || target <= 0 {
		return audio, fallback, false
	}
	dir, e := os.MkdirTemp("", "sound-fit-")
	if e != nil {
		return audio, fallback, false
	}
	defer os.RemoveAll(dir)
	in, cut := filepath.Join(dir, "in.mp3"), filepath.Join(dir, "out.mp3")
	if os.WriteFile(in, audio, 0o600) != nil {
		return audio, fallback, false
	}
	have, ok := probeSeconds(ctx, in)
	if !ok {
		return audio, fallback, false
	}
	if have <= target+0.5 {
		return audio, have, false
	}
	fade := math.Min(2, target/4)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-protocol_whitelist", "file,pipe", "-i", in, "-t", f(target),
		"-af", "afade=t=out:st="+f(target-fade)+":d="+f(fade), "-c:a", "libmp3lame", "-b:a", "192k", "-threads", "1", "-y", cut)
	if cmd.Run() != nil {
		return audio, have, false
	}
	data, e := os.ReadFile(cut)
	if e != nil || len(data) == 0 {
		return audio, have, false
	}
	if s, ok := probeSeconds(ctx, cut); ok {
		return data, s, true
	}
	return data, target, true
}

func probeSeconds(ctx context.Context, path string) (float64, bool) {
	raw, e := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", path).Output()
	if e != nil {
		return 0, false
	}
	s, e := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if e != nil || math.IsNaN(s) || math.IsInf(s, 0) || s <= 0 {
		return 0, false
	}
	return s, true
}
