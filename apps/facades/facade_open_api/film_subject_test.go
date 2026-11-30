package facade_open_api

import (
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

func TestFilmDetectSubject(t *testing.T) {
	cases := []struct{ spec, want string }{
		{"แมวพันธุ์ Exotic short hair สีขาวครีม ตัวกลมโต สีเหลืองเป็นประกาย ขนหนาฟู อ้วนกลม", filmSubjectAnimal},
		{"A fluffy orange tabby cat with green eyes and a red collar", filmSubjectAnimal},
		{"A 5-year-old golden retriever, cream fur, wagging tail", filmSubjectAnimal},
		{"Thai man, 30, short black hair, holding a cat", filmSubjectHuman},
		{"A fluffy cat that loves the old man next door", filmSubjectAnimal},
		{"นกเป็นผู้หญิงอายุ 25 ผมยาวสีดำ", filmSubjectHuman},
		{"ชายไทยอายุ 30 ปี อุ้มแมวสีส้ม", filmSubjectHuman},
		{"A small red dragon with golden horns", filmSubjectCreature},
		{"A rusty robot dog with one blue eye", filmSubjectCreature},
		{"มังกรเขียวตัวใหญ่ เกล็ดเป็นประกาย", filmSubjectCreature},
		{"เด็กหญิงอายุ 8 ขวบ ใส่ชุดนักเรียน", filmSubjectHuman},
		{"ผมยาวสีดำ ปลายผมม้วน ใส่เสื้อยืดสีขาว", filmSubjectHuman},
		{"", filmSubjectHuman},
	}
	for _, c := range cases {
		if got := filmDetectSubject(c.spec); got != c.want {
			t.Errorf("filmDetectSubject(%q) = %q, want %q", c.spec, got, c.want)
		}
	}
}

func TestFilmSubjectOfPrefersStoredSubject(t *testing.T) {
	el := &models.FilmElement{Kind: "character", Spec: "A tabby cat"}
	if filmSubjectOf(el) != filmSubjectAnimal || filmHumanCharacter(el) {
		t.Fatalf("detected subject: %q", filmSubjectOf(el))
	}
	el.Subject = filmSubjectHuman
	if !filmHumanCharacter(el) {
		t.Fatal("a stored subject overrides detection")
	}
	if filmSubjectOf(&models.FilmElement{Kind: "location", Spec: "A cat cafe"}) != "" {
		t.Fatal("locations have no subject")
	}
}

func TestFilmAnimalElementPromptIsNotAPerson(t *testing.T) {
	spec := "แมวพันธุ์ Exotic short hair สีขาวครีม ตัวกลมโต ขนหนาฟู"
	for _, style := range []string{"realistic", "cinematic", "anime", "3d"} {
		in := filmElementJob{Kind: "character", Name: "ขนมถ้วยฟู", Spec: spec, Style: style, Filmed: filmFilmed(style)}
		p := filmElementPrompt(in)
		for _, bad := range []string{"One real person", "costume reference", "One person only", "face clearly visible"} {
			if strings.Contains(p, bad) {
				t.Errorf("%s animal prompt contains %q:\n%s", style, bad, p)
			}
		}
		if !strings.Contains(p, "exactly four legs in total") || !strings.Contains(p, "No extra legs") {
			t.Errorf("%s animal prompt must fix the limb count:\n%s", style, p)
		}
		if !in.Filmed && !strings.Contains(p, "four limbs in total") {
			t.Errorf("%s upright animal prompt must keep one upright body:\n%s", style, p)
		}
		if !strings.Contains(p, "real animal") || !strings.Contains(p, "mascot suit") || !strings.Contains(p, "no people") {
			t.Errorf("%s animal prompt must say it is an animal, not a costume:\n%s", style, p)
		}
	}
	human := filmElementPrompt(filmElementJob{Kind: "character", Name: "ต้น", Spec: "Thai man, 30", Style: "realistic", Filmed: true})
	if !strings.Contains(human, "One real person") {
		t.Fatalf("human prompt changed:\n%s", human)
	}
	// Jobs queued before subjects existed detect the subject from their spec.
	legacy := filmElementJob{Kind: "character", Spec: "A tabby cat", Filmed: true}
	if legacy.subject() != filmSubjectAnimal {
		t.Fatalf("legacy job subject: %q", legacy.subject())
	}
}

func TestFilmAnimalUsesItsOwnImageWhenFilmed(t *testing.T) {
	img, syn := "cat.png", "cat-casting.png"
	cat := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ขนมถ้วยฟู", Spec: "A tabby cat", ImageKey: &img}
	if !filmPrepared(cat, true) || filmReferenceKey(cat, true) != img {
		t.Fatalf("an animal is ready with its own image: prepared=%v key=%q", filmPrepared(cat, true), filmReferenceKey(cat, true))
	}
	man := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ต้น", Spec: "Thai man, 30", ImageKey: &img}
	if filmPrepared(man, true) {
		t.Fatal("a person still needs the faceless reference")
	}
	man.SyntheticKey = &syn
	if !filmPrepared(man, true) || filmReferenceKey(man, true) != syn {
		t.Fatal("a person uses the faceless reference")
	}
}

func TestFilmAnimalInVideoPromptAndHash(t *testing.T) {
	cat := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ขนมถ้วยฟู", Spec: "A tabby cat"}
	man := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ต้น", Spec: "Thai man, 30"}
	sh := &filmShot{ID: "s1", Seconds: 5, Action: "@ขนมถ้วยฟู jumps onto the sofa", Camera: "medium shot", CharacterIDs: []string{cat.ID.String(), man.ID.String()}}
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{cat, man}, Style: "realistic", Filmed: true}
	for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
		if !strings.Contains(p, "never extra legs") {
			t.Errorf("%s prompt must fix the cat's legs:\n%s", name, p)
		}
		if !strings.Contains(p, "@ขนมถ้วยฟู is a real animal") || !strings.Contains(p, "mascot suit") {
			t.Errorf("%s prompt must keep the cat an animal:\n%s", name, p)
		}
	}
	byID := map[string]*models.FilmElement{cat.ID.String(): cat, man.ID.String(): man}
	before := filmShotHash(sh, byID, "realistic")
	cat.Subject = filmSubjectHuman
	if filmShotHash(sh, byID, "realistic") == before {
		t.Fatal("changing a character's subject makes its clips stale")
	}
}
