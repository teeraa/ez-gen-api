package promptcompiler

import (
	"strings"
	"testing"
)

// A realistic creature keeps its fantastical features instead of becoming the nearest real species.
func TestRealisticCreatureReferenceStaysFantastical(t *testing.T) {
	asset := AssetRef{Role: "reference", MimeType: "image/png", StorageKey: "k"}
	got := strings.Join(referenceControls([]AssetRef{asset}, PipelineCinematicVideoVersion, "creature"), "\n")
	for _, want := range []string{"fantasy creature", "komodo dragon", "adding none"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "species-correct") || strings.Contains(got, "no CG") {
		t.Errorf("creature got the real-animal wording: %q", got)
	}
	animal := strings.Join(referenceControls([]AssetRef{asset}, PipelineCinematicVideoVersion, "animal"), "\n")
	if !strings.Contains(animal, "species-correct") {
		t.Errorf("animal wording changed: %q", animal)
	}
}
