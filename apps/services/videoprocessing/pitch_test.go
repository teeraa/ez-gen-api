package videoprocessing

import (
	"math"
	"testing"
)

func TestMedianPitchOf(t *testing.T) {
	for _, want := range []float64{115, 210} {
		d := make([]float64, pitchRate*2)
		for i := range d {
			x := float64(i) / pitchRate
			// A voiced tone with two harmonics, half a second of silence in the middle.
			if x > 0.75 && x < 1.25 {
				continue
			}
			d[i] = 0.3*math.Sin(2*math.Pi*want*x) + 0.15*math.Sin(2*math.Pi*2*want*x)
		}
		got, err := medianPitchOf(d, pitchRate)
		if err != nil || math.Abs(got-want) > want*0.05 {
			t.Fatalf("pitch of %.0f Hz tone: got %.1f, %v", want, got, err)
		}
	}
	if _, err := medianPitchOf(make([]float64, pitchRate), pitchRate); err == nil {
		t.Fatal("silence has no pitch")
	}
	if PitchGender(115) != "male" || PitchGender(203) != "female" || PitchGender(165) != "" || PitchGender(0) != "" {
		t.Fatal("PitchGender thresholds")
	}
}
