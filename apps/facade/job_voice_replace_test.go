package facade

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
)

func TestJobVoiceReplaceIsNotAPlainOverlay(t *testing.T) {
	v := jobVoiceOverlay(&models.VideoGenerationJob{EffectiveInputs: []byte(`{"voiceReplace":{"key":"take.mp3","at":0.5}}`)})
	if v == nil || !v.Replace || v.Key != "take.mp3" || v.At != 0.5 {
		t.Fatalf("replace not read: %+v", v)
	}
	v = jobVoiceOverlay(&models.VideoGenerationJob{EffectiveInputs: []byte(`{"voiceOverlay":{"key":"take.mp3","at":0.5}}`)})
	if v == nil || v.Replace {
		t.Fatalf("a narrator keeps the clip's own sound: %+v", v)
	}
	if jobVoiceOverlay(&models.VideoGenerationJob{EffectiveInputs: []byte(`{}`)}) != nil {
		t.Fatal("no voice expected")
	}
}
