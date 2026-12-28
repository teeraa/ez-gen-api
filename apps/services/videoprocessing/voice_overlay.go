package videoprocessing

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"strings"
)

// voiceOverlayDuck lowers the clip's own sound (music bed and effects) under the voice-over:
// keyed by the voice itself, about 10 dB down while it speaks, 15 ms attack and 450 ms release
// so the bed swells back between phrases without pumping.
const voiceOverlayDuck = "sidechaincompress=threshold=0.03:ratio=8:attack=15:release=450:knee=3"

// voiceOverlayBed is how loud the clip's own sound plays before ducking: the video model mixes
// its sound effects and music hot, and the voice must stay on top.
const voiceOverlayBed = 0.6

// voiceOverlayRoomTone is the air under a voice that replaces the clip's sound, so the pauses do not
// drop to digital silence.
const voiceOverlayRoomTone = "anoisesrc=color=pink:amplitude=0.006:sample_rate=48000:seed=7"

// OverlayVoice writes dst: the clip at src with its video stream copied and the voice at voice
// (any format ffmpeg reads) placed at `at` seconds over the clip's own sound, which is ducked under
// it. A clip without an audio stream gets the voice over silence. The mix is normalized to
// MasterLoudness in two passes like a finished film, and trimmed to the clip's length.
//
// With replace, the clip's own sound is left out and a quiet room tone plays under the voice: for a
// clip whose people lip-sync to this voice, where the video model also speaks its own version.
func OverlayVoice(ctx context.Context, src, voice, dst string, at float64, replace bool) error {
	if !finite(at) || at < 0 || at > 30 {
		return fmt.Errorf("videoprocessing: overlay voice: invalid start %v", at)
	}
	info, e := probe(ctx, src)
	if e != nil {
		return fmt.Errorf("videoprocessing: overlay voice: %w", e)
	}
	if info.Width <= 0 || info.Duration <= 0 {
		return fmt.Errorf("videoprocessing: overlay voice: clip has no video")
	}
	if _, e := probe(ctx, voice); e != nil {
		return fmt.Errorf("videoprocessing: overlay voice: voice: %w", e)
	}
	graph, inputs := voiceOverlayGraph(src, voice, at, replace, info)

	measure := append(append([]string{"-hide_banner", "-nostats"}, inputs...), "-filter_complex",
		graph+fmt.Sprintf(";[mix]loudnorm=I=%.1f:TP=%.1f:LRA=%.1f:print_format=json[out]", MasterLoudness, MasterTruePeak, MasterRange),
		"-map", "[out]", "-f", "null", "-")
	out, e := exec.CommandContext(ctx, "ffmpeg", measure...).CombinedOutput()
	if e != nil {
		return fmt.Errorf("videoprocessing: overlay voice measure: %w: %s", e, lastLines(string(out), 6))
	}
	final := "[mix]" + audioLimiter + "[out]"
	if m, ok := parseLoudnorm(string(out)); ok {
		final = fmt.Sprintf("[mix]loudnorm=I=%.1f:TP=%.1f:LRA=%.1f:measured_I=%.2f:measured_TP=%.2f:measured_LRA=%.2f:measured_thresh=%.2f:offset=%.2f:linear=true,%s[out]",
			MasterLoudness, MasterTruePeak, MasterRange, m.I, m.TP, m.LRA, m.Thresh, m.Offset, masterFormat)
	}
	render := append(append([]string{"-y", "-v", "error"}, inputs...), "-filter_complex", graph+";"+final,
		"-map", "0:v:0", "-map", "[out]", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ar", "48000",
		"-t", fmt.Sprintf("%.6f", info.Duration), "-movflags", "+faststart", dst)
	if out, e = exec.CommandContext(ctx, "ffmpeg", render...).CombinedOutput(); e != nil {
		return fmt.Errorf("videoprocessing: overlay voice: %w: %s", e, lastLines(string(out), 6))
	}
	done, e := probe(ctx, dst)
	if e != nil || !done.Audio || done.Width != info.Width || math.Abs(done.Duration-info.Duration) > 0.15 {
		return fmt.Errorf("videoprocessing: overlay voice: invalid output")
	}
	return nil
}

// voiceOverlayGraph builds the mix up to the [mix] label and the inputs it reads.
func voiceOverlayGraph(src, voice string, at float64, replace bool, info mediaInfo) (string, []string) {
	inputs := []string{"-i", src, "-i", voice}
	bed := "[0:a:0]"
	if replace {
		inputs = append(inputs, "-f", "lavfi", "-t", fmt.Sprintf("%.6f", info.Duration), "-i", voiceOverlayRoomTone)
		bed = "[2:a:0]"
	} else if !info.Audio {
		inputs = append(inputs, "-f", "lavfi", "-t", fmt.Sprintf("%.6f", info.Duration), "-i", "anullsrc=r=48000:cl=stereo")
		bed = "[2:a:0]"
	}
	delay := int64(math.Round(at * 48000))
	parts := []string{
		fmt.Sprintf("%s%s,volume=%.3f,apad,atrim=duration=%.6f[bed0]", bed, masterFormat, voiceOverlayBed, info.Duration),
		fmt.Sprintf("[1:a:0]%s,adelay=delays=%dS:all=1,apad,atrim=duration=%.6f,asplit=2[voice][key]", masterFormat, delay, info.Duration),
		"[bed0][key]" + voiceOverlayDuck + "[bed]",
		"[bed][voice]amix=inputs=2:duration=first:normalize=0[mix]",
	}
	return strings.Join(parts, ";"), inputs
}
