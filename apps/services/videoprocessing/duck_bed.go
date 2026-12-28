package videoprocessing

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
)

// Ducking with a bed. Turning a clip's sound down to nothing under each dubbed line left a hole:
// the rain and the room vanished in 80 ms when the voice came in and jumped back after it, which is
// heard as the dub stuttering. The hole is now filled with the clip's own quiet ambience, looped,
// and the level goes down and up more slowly.

const (
	bedRate = 48000
	// bedFrame is the level resolution (seconds).
	bedFrame = 0.02
	// bedDown / bedUp are how long the sound takes to go down before a span and back up after it.
	bedDown = 0.15
	bedUp   = 0.35
	// bedFade is the crossfade between two passes of the looped ambience.
	bedFade = 0.15
	// bedSilent is the level under which a stretch is a hole, not ambience (dBFS).
	bedSilent = -62.0
)

// DuckClipBed is DuckClipAudio with the clip's own ambience kept under the spans. Holes an earlier
// ducking left in the clip are filled as well. A clip without audio, or without a quiet stretch to
// take the ambience from, is ducked the plain way.
func DuckClipBed(ctx context.Context, src, dst string, spans []DuckSpan, level float64) error {
	if _, e := duckExpr(spans, level); e != nil {
		return e
	}
	raw, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", src, "-map", "0:a:0", "-ac", "2", "-ar", fmt.Sprint(bedRate), "-f", "s16le", "-").Output()
	if e != nil || len(raw) < 4*bedRate/2 {
		return DuckClipAudio(ctx, src, dst, spans, level)
	}
	n := len(raw) / 4
	left, right := make([]float64, n), make([]float64, n)
	for i := range left {
		left[i] = float64(int16(binary.LittleEndian.Uint16(raw[4*i:]))) / 32768
		right[i] = float64(int16(binary.LittleEndian.Uint16(raw[4*i+2:]))) / 32768
	}
	db := bedLevels(left, right)
	from, to, ok := bedStretch(db, spans)
	if !ok {
		return DuckClipAudio(ctx, src, dst, spans, level)
	}
	loop := bedLoop(from, to, n)
	gain := bedGain(n, append(append([]DuckSpan{}, spans...), bedHoles(db)...), level)
	out := make([]byte, 44+4*n)
	bedHeader(out, 4*n)
	put := func(at int, v float64) {
		binary.LittleEndian.PutUint16(out[at:], uint16(int16(math.Round(math.Max(-1, math.Min(1, v))*32767))))
	}
	for i := 0; i < n; i++ {
		// Two unrelated sounds of the same power: the sum stays level while one replaces the other.
		g, b := gain[i], math.Sqrt(math.Max(0, 1-gain[i]*gain[i]))
		l, r := left[i]*g, right[i]*g
		if b > 0 {
			for _, p := range loop(i) {
				l += left[p.at] * p.gain * b
				r += right[p.at] * p.gain * b
			}
		}
		put(44+4*i, l)
		put(46+4*i, r)
	}
	wav := dst + ".bed.wav"
	defer os.Remove(wav)
	if e = os.WriteFile(wav, out, 0o600); e != nil {
		return e
	}
	if b, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y", "-i", src, "-i", wav, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", dst).CombinedOutput(); e != nil {
		os.Remove(dst)
		return fmt.Errorf("ffmpeg duck bed: %v: %s", e, lastLines(string(b), 6))
	}
	return nil
}

// bedLevels is the RMS level (dBFS) of each bedFrame.
func bedLevels(left, right []float64) []float64 {
	size := int(bedFrame * bedRate)
	db := make([]float64, 0, len(left)/size)
	for i := 0; i+size <= len(left); i += size {
		sum := 0.0
		for k := i; k < i+size; k++ {
			sum += left[k]*left[k] + right[k]*right[k]
		}
		db = append(db, 10*math.Log10(sum/float64(2*size)+1e-12))
	}
	return db
}

// bedStretch finds the clip's ambience (samples): the quietest even stretch outside the spans.
func bedStretch(db []float64, spans []DuckSpan) (int, int, bool) {
	free := make([]bool, len(db))
	for i := range db {
		t := float64(i) * bedFrame
		free[i] = db[i] > bedSilent
		for _, s := range spans {
			if t+bedFrame > s.From-bedFade && t < s.To+bedFade {
				free[i] = false
			}
		}
	}
	for _, seconds := range []float64{1.5, 1, 0.6} {
		size, best, at := int(seconds/bedFrame), math.Inf(1), -1
		for i := 0; i+size <= len(db); i++ {
			top, low, ok := math.Inf(-1), math.Inf(1), true
			for k := i; k < i+size && ok; k++ {
				ok = free[k]
				top, low = math.Max(top, db[k]), math.Min(low, db[k])
			}
			// An even, quiet stretch: a word, a door or music in it would be heard again and again.
			if ok && top <= -30 && top-low <= 14 && top < best {
				best, at = top, i
			}
		}
		if at >= 0 {
			frame := int(bedFrame * bedRate)
			return at * frame, (at + size) * frame, true
		}
	}
	return 0, 0, false
}

// bedHoles are the stretches where an earlier ducking left the clip silent.
func bedHoles(db []float64) []DuckSpan {
	out, start := []DuckSpan{}, -1
	for i := 0; i <= len(db); i++ {
		if i < len(db) && db[i] <= bedSilent {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && float64(i-start)*bedFrame >= 0.1 {
			out = append(out, DuckSpan{From: float64(start) * bedFrame, To: float64(i) * bedFrame})
		}
		start = -1
	}
	return out
}

// bedGain is the clip's own level at every sample.
func bedGain(n int, spans []DuckSpan, level float64) []float64 {
	gain := make([]float64, n)
	for i := range gain {
		t, g := float64(i)/bedRate, 1.0
		for _, s := range spans {
			away := math.Max((s.From-t)/bedDown, (t-s.To)/bedUp)
			g = math.Min(g, level+(1-level)*math.Max(0, math.Min(1, away)))
		}
		gain[i] = g
	}
	return gain
}

type bedPoint struct {
	at   int
	gain float64
}

// bedLoop repeats samples [from, to) over the whole clip, every other pass backwards so the repeat
// is not heard as a rhythm, with an equal-power crossfade between passes.
func bedLoop(from, to, n int) func(int) []bedPoint {
	size, fade := to-from, int(bedFade*bedRate)
	step := size - fade
	place := func(pass, in int) int {
		if pass%2 == 1 {
			in = size - 1 - in
		}
		return min(from+in, n-1)
	}
	return func(i int) []bedPoint {
		pass, in := i/step, i%step
		if in >= fade || pass == 0 {
			return []bedPoint{{place(pass, in), 1}}
		}
		x := float64(in) / float64(fade) * math.Pi / 2
		return []bedPoint{{place(pass, in), math.Sin(x)}, {place(pass-1, step+in), math.Cos(x)}}
	}
}

func bedHeader(b []byte, size int) {
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+size))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 2)
	binary.LittleEndian.PutUint32(b[24:], bedRate)
	binary.LittleEndian.PutUint32(b[28:], bedRate*4)
	binary.LittleEndian.PutUint16(b[32:], 4)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(size))
}
