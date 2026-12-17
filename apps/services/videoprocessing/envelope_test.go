package videoprocessing

import (
	"encoding/binary"
	"testing"
)

func TestPCMEnvelope(t *testing.T) {
	raw := make([]byte, 2*20)
	for i := 10; i < 20; i++ {
		binary.LittleEndian.PutUint16(raw[2*i:], uint16(int16(16384)))
	}
	got := pcmEnvelope(raw, 10)
	if len(got) != 2 || got[0] != -90 || got[1] < -7 || got[1] > -5 {
		t.Fatalf("envelope %v", got)
	}
}

func TestSpeechBounds(t *testing.T) {
	// 1 s of speech at -14 dB, then 2.5 s of rain at -37 dB.
	env := []float64{}
	for i := 0; i < 50; i++ {
		env = append(env, -14)
	}
	for i := 0; i < 125; i++ {
		env = append(env, -37)
	}
	from, to, ok := speechBounds(env, 0.02)
	if !ok || from != 0 || to < 1.1 || to > 1.15 {
		t.Fatalf("bounds %v %v %v", from, to, ok)
	}
	if _, _, ok := speechBounds(env[:50], 0.02); ok {
		t.Fatal("a tight line is left as it is")
	}
}
