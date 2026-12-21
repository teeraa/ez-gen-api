package facade

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/characterdesign"
)

// A creature is often described through its base animal, so the creature word must win.
func TestCreatureWordBeatsBaseAnimal(t *testing.T) {
	for _, spec := range []string{"ม้าเพกาซัสสีขาว ปีกใหญ่", "ม้ามีปีกสีทอง", "a white horse, a pegasus with feathered wings", "มังกรสีแดงพ่นไฟ", "งูยักษ์ที่เป็นพญานาค"} {
		if got := filmDetectSubject(spec); got != filmSubjectCreature {
			t.Errorf("%q: got %q, want creature", spec, got)
		}
	}
	for spec, want := range map[string]string{"ม้าสีน้ำตาลวิ่งในทุ่ง": filmSubjectAnimal, "งูเห่า": filmSubjectAnimal, "ผู้หญิงขี่มังกร": filmSubjectHuman} {
		if got := filmDetectSubject(spec); got != want {
			t.Errorf("%q: got %q, want %q", spec, got, want)
		}
	}
}

// A realistic dragon must not be asked for as a "real, living" wildlife photo (it became a snake
// or a komodo dragon), in the reference image or in the video controls.
func TestRealisticCreatureStaysFantastical(t *testing.T) {
	img, err := characterdesign.CompilePipelineNonHuman("มังกรสีเขียว มีปีก", "creature", characterdesign.Options{VisualStyle: "cinematic_realistic"}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"wildlife", "real, living"} {
		if strings.Contains(img, bad) {
			t.Errorf("creature image prompt contains %q", bad)
		}
	}
	for _, want := range []string{"komodo dragon", "Do not add wings", "never turn it into a different creature"} {
		if !strings.Contains(img, want) {
			t.Errorf("creature image prompt missing %q", want)
		}
	}
	// A cyclops is a one-eyed giant: no dragon example may lead the model to wings and a tail.
	cyclops, _ := characterdesign.CompilePipelineNonHuman("ไซครอป", "creature", characterdesign.Options{VisualStyle: "auto"}, false, false)
	for _, bad := range []string{"western dragon", "no human body"} {
		if strings.Contains(cyclops, bad) {
			t.Errorf("cyclops prompt contains %q: %s", bad, cyclops)
		}
	}
	el := filmElementJob{Kind: "character", Name: "มังกร", Subject: filmSubjectCreature, Filmed: true}
	if p := filmNonHumanCharacterPrompt(el, "photoreal", "a green dragon"); strings.Contains(p, "real living") || !strings.Contains(p, "fantasy creature") {
		t.Errorf("film creature prompt: %s", p)
	}
}
