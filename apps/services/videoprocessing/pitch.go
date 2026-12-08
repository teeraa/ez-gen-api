package videoprocessing

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"sort"
	"time"
)

const pitchRate = 16000

// MedianPitch returns the median fundamental frequency (Hz) of the voiced parts of a speech file,
// for telling a low (male) voice from a high (female) one. ffmpeg decodes the file to 16 kHz mono.
func MedianPitch(ctx context.Context, path string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", path, "-t", "30", "-ac", "1", "-ar", fmt.Sprint(pitchRate), "-f", "s16le", "pipe:1").Output()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg decode: %w", err)
	}
	samples := make([]float64, len(raw)/2)
	for i := range samples {
		samples[i] = float64(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768
	}
	return medianPitchOf(samples, pitchRate)
}

// medianPitchOf runs a normalised autocorrelation over 40 ms frames (70-400 Hz) and keeps only
// clearly voiced frames.
func medianPitchOf(d []float64, rate int) (float64, error) {
	n := rate * 40 / 1000
	minLag, maxLag := rate/400, rate/70
	var found []float64
	for i := 0; i+n+maxLag < len(d); i += n / 2 {
		energy := 0.0
		for j := 0; j < n; j++ {
			energy += d[i+j] * d[i+j]
		}
		if energy/float64(n) < 1e-4 {
			continue
		}
		best, bestLag := 0.0, 0
		for lag := minLag; lag <= maxLag; lag++ {
			s, a, b := 0.0, 0.0, 0.0
			for j := 0; j < n; j++ {
				x, y := d[i+j], d[i+j+lag]
				s += x * y
				a += x * x
				b += y * y
			}
			if c := s / math.Sqrt(a*b+1e-12); c > best {
				best, bestLag = c, lag
			}
		}
		if best > 0.6 && bestLag > 0 {
			found = append(found, float64(rate)/float64(bestLag))
		}
	}
	if len(found) < 10 {
		return 0, fmt.Errorf("too little voiced speech (%d frames)", len(found))
	}
	sort.Float64s(found)
	return found[len(found)/2], nil
}

// PitchGender reads a median pitch: below 155 Hz is a male voice, above 175 Hz a female one;
// between them (or unknown) gives "".
func PitchGender(hz float64) string {
	switch {
	case hz <= 0:
		return ""
	case hz < 155:
		return "male"
	case hz > 175:
		return "female"
	}
	return ""
}
