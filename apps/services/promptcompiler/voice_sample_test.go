package promptcompiler

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

// A pipeline voice is sent only as a voice sample (native speech, as films do): the model speaks the
// line itself in that timbre, never lip-syncs to a pasted track, and the budget counts the same text.
func TestVoiceSampleAsksForNativeSpeechInThatVoice(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"dreamina-seedance-2-0-fast-260128", "dreamina-seedance-2-5-260628"} {
		model, _ := modelark.ProviderModel(id)
		in := Inputs{Dialogue: "สวัสดีค่ะ วันนี้มีของดีมาฝาก", VoiceSample: true, DialogueAudio: true, Scene: &SceneInputs{Description: "ยิ้มทักทายกล้อง"}, Assets: []AssetRef{{Role: "reference", MimeType: "image/png"}}}
		out, e := Compile(in, model)
		if e != nil {
			t.Fatal(e)
		}
		p := out.CompiledPrompt
		if !strings.Contains(p, "Audio 1 is only a voice sample") || !strings.Contains(p, "do not play audio 1 itself") || !strings.Contains(p, "สวัสดีค่ะ วันนี้มีของดีมาฝาก") {
			t.Fatalf("%s: native voice-sample prompt missing: %q", id, p)
		}
		if strings.Contains(p, "finished dialogue track") || strings.Contains(p, "lip-syncs to audio 1") {
			t.Fatalf("%s: voice sample must not ask for lip-sync to a dub track: %q", id, p)
		}
		if !out.Snapshot.VoiceSample || out.Snapshot.DialogueAudio || !out.GenerateAudio {
			t.Fatalf("%s: snapshot/audio flags %+v generate=%v", id, out.Snapshot, out.GenerateAudio)
		}
		if used, _ := PromptUsage(in, model); used != len([]rune(p)) {
			t.Fatalf("%s: budget %d does not match compiled prompt %d", id, used, len([]rune(p)))
		}
	}
}
