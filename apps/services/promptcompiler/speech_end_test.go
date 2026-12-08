package promptcompiler

import (
	"strings"
	"testing"
)

func TestSpeechEndAndVoiceGender(t *testing.T) {
	got := SpeechEnd(4.2, 10, "the character stops talking")
	for _, want := range []string{"nobody speaks again", "over by about 4.7 s at the latest", "until the end of the 10-second clip the character stops talking"} {
		if !strings.Contains(got, want) {
			t.Fatalf("SpeechEnd lacks %q: %s", want, got)
		}
	}
	if got := SpeechEnd(9.6, 10, "x"); !strings.Contains(got, "just before the clip ends") {
		t.Fatalf("a line filling the clip: %s", got)
	}
	if got := SpeechEnd(0, 10, "x"); strings.Contains(got, " s at the latest") || !strings.Contains(got, "nobody speaks again") {
		t.Fatalf("unknown length: %s", got)
	}
	if !strings.Contains(VoiceGenderLine("male", "The character"), "low adult male voice") || VoiceGenderLine("", "x") != "" {
		t.Fatal("VoiceGenderLine")
	}
	in := Inputs{Dialogue: "สวัสดีครับ วันนี้มาลองของใหม่", VoiceSample: true, SpeechSeconds: 3, ClipSeconds: 8, VoiceGender: "male"}
	if d := dialogueInstruction(in, "dreamina-seedance-2-5-260628"); !strings.Contains(d, "low adult male voice") || !strings.Contains(d, "over by about 3.5 s") {
		t.Fatalf("native dialogue must carry gender and timing: %s", d)
	}
}
