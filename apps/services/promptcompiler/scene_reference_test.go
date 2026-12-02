package promptcompiler

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/services/characterdesign"
)

func TestReferenceControlsNonHumanKeepsTheAnimal(t *testing.T) {
	t.Parallel()
	asset := AssetRef{Role: "reference", MimeType: "image/png"}
	// Realistic version + animal: a real photographic animal, never cast as a human.
	real := strings.Join(referenceControls([]AssetRef{asset}, PipelineFilmedHumanVideoVersion, "animal"), "\n")
	for _, want := range []string{"photographic animal", "four legs", "never a human actor", "no CG, cartoon", "performs as itself"} {
		if !strings.Contains(real, want) {
			t.Errorf("realistic animal missing %q in %q", want, real)
		}
	}
	if strings.Contains(real, filmedHumanControl) || strings.Contains(real, "real person") {
		t.Errorf("realistic animal still forces a human: %q", real)
	}
	// Stylized version + creature: keep the stylized subject, not a human, not forced photoreal.
	styl := strings.Join(referenceControls([]AssetRef{asset}, characterdesign.PipelineCompilerVersion, "creature"), "\n")
	for _, want := range []string{"selected art style", "never a human", "own creature face"} {
		if !strings.Contains(styl, want) {
			t.Errorf("stylized creature missing %q in %q", want, styl)
		}
	}
	// A human subject is unchanged (the existing pipeline control).
	human := referenceControls([]AssetRef{asset}, PipelineFilmedHumanVideoVersion, "human")
	if len(human) != 2 || !strings.Contains(human[1], "Filmed live-action human actor look") {
		t.Fatalf("human path changed: %+v", human)
	}
}

func TestFilmedHumanSceneReferenceOptInPreservesPipelineControls(t *testing.T) {
	t.Parallel()
	asset := AssetRef{Role: "reference", MimeType: "image/png"}
	original := referenceControls([]AssetRef{asset}, PipelineFilmedHumanVideoVersion, "")
	expected := "Image 1: casting/design guide for face/body geometry, haircut and outfit only; no beautification or identity drift. Exclude its shading, CG materials, drawn skin, pose and background. Not a texture/style/start frame; follow scene setting, action and camera."
	if len(original) != 2 || original[0] != expected {
		t.Fatalf("default pipeline changed: %+v", original)
	}
	asset.PreserveScene = true
	scene := referenceControls([]AssetRef{asset}, PipelineFilmedHumanVideoVersion, "")
	if len(scene) != 2 || scene[1] != original[1] {
		t.Fatalf("shared appearance diverged: %+v", scene)
	}
	for _, want := range []string{"complete scene design and composition guide", "Preserve subject placement, pose, camera framing", "scene background/environment", "does not guarantee a pixel-exact start frame"} {
		if !strings.Contains(scene[0], want) {
			t.Fatal(scene)
		}
	}
	for _, bad := range []string{"pose and background", "outfit only", "Not a texture/style/start frame"} {
		if strings.Contains(scene[0], bad) {
			t.Fatal(scene)
		}
	}
}
