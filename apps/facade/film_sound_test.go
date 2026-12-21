package facade

import "testing"

func TestFilmExportSoundsMatchClips(t *testing.T) {
	ok := &filmVideo{Status: "succeeded", ClipKey: "k"}
	d := filmDocument{Shots: []filmShot{
		{Video: ok, Sound: &filmShotSound{Key: "s1", Volume: 0.5}},
		{Sound: &filmShotSound{Key: "skipped", Volume: 1}},
		{Video: ok},
	}}
	got := filmExportSounds(&d)
	if len(got) != 2 || got[0] == nil || got[0].Key != "s1" || got[1] != nil {
		t.Fatalf("got %+v", got)
	}
	if !filmHasSounds(got) || filmHasSounds([]*filmExportSound{nil}) {
		t.Fatal("filmHasSounds")
	}
}

func TestFilmExportSourceChangesWithSound(t *testing.T) {
	ok := &filmVideo{Status: "succeeded", ClipKey: "k"}
	d := filmDocument{Shots: []filmShot{{Video: ok}}}
	before := filmExportSourceOf(&d)
	d.Shots[0].Sound = &filmShotSound{Key: "s", Volume: 0.8}
	if filmExportSourceOf(&d) == before {
		t.Fatal("a library sound must make the export stale")
	}
}
