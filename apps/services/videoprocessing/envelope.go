package videoprocessing

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
)

// envelopeRate is the sample rate audio is decoded at for level envelopes.
const envelopeRate = 8000

// AudioEnvelope decodes a file's audio to mono and returns its level in dB (RMS, floor -90) for
// every frame of the given length in seconds.
func AudioEnvelope(ctx context.Context, path string, frame float64) ([]float64, error) {
	if !finite(frame) || frame <= 0 {
		return nil, fmt.Errorf("envelope frame %v", frame)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", path, "-vn", "-ac", "1", "-ar", fmt.Sprint(envelopeRate), "-f", "s16le", "pipe:1")
	raw, e := cmd.Output()
	if e != nil {
		return nil, fmt.Errorf("ffmpeg envelope: %v", e)
	}
	if len(raw) < 2 {
		return nil, fmt.Errorf("no audio")
	}
	return pcmEnvelope(raw, int(math.Round(frame*envelopeRate))), nil
}

// pcmEnvelope is the dB level of 16-bit little-endian mono PCM per frame of n samples.
func pcmEnvelope(raw []byte, n int) []float64 {
	if n < 1 {
		n = 1
	}
	samples := len(raw) / 2
	out := make([]float64, 0, samples/n+1)
	for i := 0; i < samples; i += n {
		sum, count := 0.0, 0
		for k := i; k < samples && k < i+n; k++ {
			v := float64(int16(binary.LittleEndian.Uint16(raw[2*k:]))) / 32768
			sum += v * v
			count++
		}
		db := -90.0
		if count > 0 && sum > 0 {
			db = math.Max(-90, 10*math.Log10(sum/float64(count)))
		}
		out = append(out, db)
	}
	return out
}

// TrimToSpeech cuts a dialogue file to its spoken part, dropping breath, room sound or noise a
// voice model put before or after the words (a line rendered with rain behind it ran 2.5 s past
// its last word): it keeps from the first frame within 30 dB of the loudest one to the last frame
// within 20 dB of it, plus a short margin. Files that are already tight are left as they are.
func TrimToSpeech(ctx context.Context, path string) error {
	const frame = 0.02
	env, e := AudioEnvelope(ctx, path, frame)
	if e != nil {
		return e
	}
	from, to, ok := speechBounds(env, frame)
	if !ok {
		return nil
	}
	tmp := path + ".trim.mp3"
	args := []string{"-v", "error", "-y", "-i", path, "-af", fmt.Sprintf("atrim=start=%.3f:end=%.3f,asetpts=PTS-STARTPTS", from, to), "-c:a", "libmp3lame", "-q:a", "3", tmp}
	if b, e := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); e != nil {
		os.Remove(tmp)
		return fmt.Errorf("ffmpeg trim to speech: %v: %s", e, lastLines(string(b), 6))
	}
	return os.Rename(tmp, path)
}

// speechBounds is the spoken part of an envelope (seconds) and whether trimming it is worthwhile.
func speechBounds(env []float64, frame float64) (float64, float64, bool) {
	peak := -90.0
	for _, v := range env {
		peak = math.Max(peak, v)
	}
	if peak <= -60 {
		return 0, 0, false
	}
	first, last := -1, -1
	for i, v := range env {
		if v > peak-30 && first < 0 {
			first = i
		}
		if v > peak-20 {
			last = i
		}
	}
	if first < 0 || last < first {
		return 0, 0, false
	}
	total := float64(len(env)) * frame
	from := math.Max(0, float64(first)*frame-0.06)
	to := math.Min(total, float64(last+1)*frame+0.12)
	if from+(total-to) < 0.15 {
		return 0, 0, false
	}
	return from, to, true
}
