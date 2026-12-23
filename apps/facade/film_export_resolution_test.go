package facade

import "testing"

func TestFilmExportResolution(t *testing.T) {
	draft := &filmVideo{Status: "succeeded", ClipKey: "k", Draft: true}
	full := &filmVideo{Status: "succeeded", ClipKey: "k"}
	d := filmDocument{Shots: []filmShot{{Video: draft}, {Video: draft}, {}}}
	if got := filmExportResolution(&d, "1080p"); got != "720p" {
		t.Fatalf("an all-draft film: %s", got)
	}
	d.Shots[2].Video = full
	if got := filmExportResolution(&d, "1080p"); got != "1080p" {
		t.Fatalf("a film with a full clip keeps the series size: %s", got)
	}
}
