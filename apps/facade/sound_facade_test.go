package facade

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNormalizeSoundInput(t *testing.T) {
	rid := uuid.NewString()
	in, _, ok := normalizeSoundInput(SoundInput{RequestID: rid, Kind: "music", Prompt: "  เปียโน   เบา ๆ ", Genre: "ซีเนมาติก", Mood: "ลึกลับ", Seconds: 30})
	if !ok || in.Prompt != "เปียโน เบา ๆ" {
		t.Fatalf("valid music rejected: %+v %v", in, ok)
	}
	in, _, ok = normalizeSoundInput(SoundInput{RequestID: rid, Kind: "sfx", Prompt: "ฝนตก", Genre: "ป๊อป", Seconds: 8})
	if !ok || in.Genre != "" || in.Mood != "" {
		t.Fatalf("sfx should drop genre/mood: %+v %v", in, ok)
	}
	bad := []SoundInput{
		{RequestID: rid, Kind: "speech", Prompt: "ฝนตก", Seconds: 8},
		{RequestID: rid, Kind: "music", Prompt: "ฝนตก", Genre: "แจ๊สปลอม", Seconds: 30},
		{RequestID: rid, Kind: "music", Prompt: "ฝนตก", Seconds: 121},
		{RequestID: rid, Kind: "sfx", Prompt: "ฝ", Seconds: 8},
		{RequestID: "x", Kind: "sfx", Prompt: "ฝนตก", Seconds: 8},
	}
	for _, b := range bad {
		if _, _, ok := normalizeSoundInput(b); ok {
			t.Fatalf("should reject %+v", b)
		}
	}
}

func TestSoundPromptKeepsMusicInstrumental(t *testing.T) {
	p := soundPrompt(SoundInput{Kind: "music", Prompt: "เปียโนเบา ๆ", Genre: "โลไฟ", Mood: "ผ่อนคลาย", Seconds: 45})
	for _, want := range []string{"instrumental", "No vocals", "lo-fi", "calm", "45 seconds", "เปียโนเบา ๆ"} {
		if !strings.Contains(p, want) {
			t.Fatalf("music prompt missing %q:\n%s", want, p)
		}
	}
	if p := soundPrompt(SoundInput{Kind: "sfx", Prompt: "ประตูเปิด", Seconds: 5}); !strings.Contains(p, "sound effect") || !strings.Contains(p, "No speech") {
		t.Fatalf("sfx prompt: %s", p)
	}
}
