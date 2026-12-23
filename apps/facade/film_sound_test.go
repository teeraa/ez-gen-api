package facade

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

func TestFilmShotSoundsMoveToTheFilm(t *testing.T) {
	doc := []byte(`{"shots":[{"id":"a","seconds":10,"trimIn":1},{"id":"b","seconds":8,"blend":"fade","blendSeconds":1,"sound":{"id":"s1","key":"k1","name":"ฝน","kind":"sfx","seconds":20,"volume":0.6}},{"id":"c","seconds":5,"sound":{"id":"s2","key":"k2","name":"ฟ้า","kind":"sfx","seconds":3,"volume":1}}]}`)
	d, e := filmDecode(&models.FilmEpisode{Document: doc})
	if e != nil || len(d.Sounds) != 2 || d.Shots[1].Sound != nil || d.Shots[2].Sound != nil {
		t.Fatalf("sounds %+v %v", d.Sounds, e)
	}
	// Shot b starts at 9 - 1 (transition) and plays 8 s; shot c starts at 16.
	a, b := d.Sounds[0], d.Sounds[1]
	if a.SoundID != "s1" || a.Start != 8 || a.Length != 8 || a.Volume != 0.6 || b.Start != 16 || b.Length != 0 {
		t.Fatalf("placed %+v %+v", a, b)
	}
	again, _ := filmDecode(&models.FilmEpisode{Document: doc})
	if again.Sounds[0].ID != a.ID || a.ID == b.ID {
		t.Fatal("ids must be stable until the document is saved")
	}
	// Saved once, they stay on the film's list.
	raw, _ := json.Marshal(d)
	saved, e := filmDecode(&models.FilmEpisode{Document: raw})
	if e != nil || len(saved.Sounds) != 2 || saved.Sounds[0].Key != "k1" || saved.Sounds[0].Start != 8 {
		t.Fatalf("saved %+v %v", saved.Sounds, e)
	}
}

func TestFilmExportSourceChangesWithSounds(t *testing.T) {
	d := filmDocument{Shots: []filmShot{{Video: &filmVideo{Status: "succeeded", ClipKey: "k"}}}}
	none := filmExportSourceOf(&d)
	d.Sounds = []filmSound{{ID: "x", filmMusic: filmMusic{Key: "s", Volume: 0.8}}}
	one := filmExportSourceOf(&d)
	d.Sounds[0].Start = 3
	if one == none || filmExportSourceOf(&d) == one {
		t.Fatal("adding or moving a sound must make the export stale")
	}
}

func TestFilmReplaceSoundKeepsItsPlace(t *testing.T) {
	cur := filmSound{ID: "x", SoundID: "a", filmMusic: filmMusic{Key: "ka", Seconds: 20, Start: 4, TrimIn: 2, Length: 6, Volume: 0.5}}
	got := filmReplaceSound(cur, filmSound{ID: "new", SoundID: "b", filmMusic: filmMusic{Key: "kb", Seconds: 3, Volume: 0.8}})
	if got.ID != "x" || got.SoundID != "b" || got.Key != "kb" || got.Start != 4 || got.TrimIn != 0 || got.Length != 0 || got.Volume != 0.5 {
		t.Fatalf("replaced %+v", got)
	}
}

func TestFilmPatchMusic(t *testing.T) {
	v := func(f float64) *float64 { return &f }
	m := filmMusic{Seconds: 0.4, Volume: 1}
	// A sound shorter than half a second can still be placed.
	if e := filmPatchMusic(&m, req.FilmMusicRequest{Start: v(2.34), FadeOut: v(0.1)}); e != nil || m.Start != 2.3 || m.FadeOut == nil || *m.FadeOut != 0.1 {
		t.Fatalf("patched %+v %v", m, e)
	}
	for _, in := range []req.FilmMusicRequest{{Start: v(-1)}, {Volume: v(1.5)}, {FadeIn: v(11)}, {FadeOut: v(math.NaN())}, {Length: v(-1)}} {
		if filmCheckMusicPatch(in) == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}
