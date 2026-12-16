package facade

import (
	"strings"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

func filmFaceFixture() (*models.FilmElement, *filmShot) {
	img, syn := "film/u/s/elements/ton/job.png", "film/u/s/elements/ton/job-casting.png"
	man := &models.FilmElement{Base: models.Base{ID: uuid.New(), UpdatedAt: time.Now()}, Kind: "character", Name: "ต้น", Spec: "Thai man, 30, short black hair", ImageKey: &img, SyntheticKey: &syn}
	sh := &filmShot{ID: "s1", Seconds: 5, Action: "@ต้น walks to the window", Camera: "medium shot", CharacterIDs: []string{man.ID.String()}}
	return man, sh
}

func TestFilmFaceRecipeNormalizes(t *testing.T) {
	for in, want := range map[string]string{"": "", "faceless": "", "Stylized": filmFaceStylized, " portrait ": filmFacePortrait, "other": ""} {
		if got := filmFaceRecipe(in); got != want {
			t.Errorf("filmFaceRecipe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFilmFaceLockInPrompts(t *testing.T) {
	man, sh := filmFaceFixture()
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man}, Style: "realistic", Filmed: true}
	if p := filmReferencePrompt(b); strings.Contains(p, "identical in every shot") {
		t.Fatalf("no face lock yet, no face sentence:\n%s", p)
	}
	man.FaceLock = "early 30s Thai man, oval face, narrow dark brown eyes, thick straight brows, small mole under the left eye"
	for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
		if !strings.Contains(p, "Face (identical in every shot): "+man.FaceLock+".") {
			t.Errorf("%s prompt must carry the face lock:\n%s", name, p)
		}
	}
	// Every style locks faces, and the filmed reading of the reference stays filmed-only.
	anime := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man}, Style: "anime", FaceRecipe: filmFacePortrait}
	p := filmReferencePrompt(anime)
	if !strings.Contains(p, "Face (identical in every shot): "+man.FaceLock+".") || strings.Contains(p, "exactly the face in Image") {
		t.Fatalf("anime prompt carries only the face lock:\n%s", p)
	}
	// Animals never get a face lock line.
	cat := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ขนม", Spec: "A tabby cat", FaceLock: "should not appear"}
	if filmFaceLine(b, cat, 1) != "" || filmFaceLockLine(b, cat) != "" {
		t.Fatal("no face lock for animals")
	}
}

func TestFilmFaceLockHash(t *testing.T) {
	man, sh := filmFaceFixture()
	byID := map[string]*models.FilmElement{man.ID.String(): man}
	before := filmShotHash(sh, byID, "realistic")
	man.FaceLock = "oval face"
	if filmShotHash(sh, byID, "realistic") != before {
		t.Fatal("a face lock read from the same portrait keeps existing clips current")
	}
}

func TestFilmFaceRecipeReferences(t *testing.T) {
	man, sh := filmFaceFixture()
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man}, Style: "cinematic", Filmed: true}
	if refs := filmReferences(b); refs[0].Key != *man.SyntheticKey {
		t.Fatalf("faceless default sends the costume reference: %q", refs[0].Key)
	}
	if lead := filmStyleLine(b); lead != filmFilmedLead {
		t.Fatal("faceless lead is unchanged")
	}
	b.FaceRecipe = filmFacePortrait
	if refs := filmReferences(b); refs[0].Key != *man.ImageKey {
		t.Fatalf("portrait recipe sends the portrait: %q", refs[0].Key)
	}
	p := filmReferencePrompt(b)
	if !strings.Contains(p, "exactly the face in Image 1") || strings.Contains(p, "faces are hidden on purpose") {
		t.Fatalf("portrait prompt must use the face:\n%s", p)
	}
	b.FaceRecipe = filmFaceStylized
	if refs := filmReferences(b); refs[0].Key != *man.SyntheticKey {
		t.Fatal("stylized recipe sends the stored reference")
	}
	// A reference prepared as faceless stays described as faceless even with the stylized recipe.
	if p := filmReferencePrompt(b); strings.Contains(p, "painted on purpose") || !strings.Contains(p, "faces are hidden on purpose") {
		t.Fatalf("a faceless reference is not called painted:\n%s", p)
	}
	stylized := "film/ton" + filmStylizedCastingSuffix + ".png"
	man.SyntheticKey = &stylized
	if p := filmReferencePrompt(b); !strings.Contains(p, "painted on purpose; keep its exact facial structure") {
		t.Fatalf("stylized prompt must keep the facial structure:\n%s", p)
	}
}

func TestFilmCastingPromptRecipe(t *testing.T) {
	in := filmElementJob{Kind: "character", Name: "ต้น", Spec: "Thai man, 30", Style: "realistic", Filmed: true, Subject: filmSubjectHuman}
	if !strings.Contains(filmCastingPrompt(in), "Hide every face completely") {
		t.Fatal("default casting is faceless")
	}
	in.Recipe = filmFaceStylized
	p := filmCastingPrompt(in)
	if strings.Contains(p, "Hide every face") || !strings.Contains(p, "exact facial structure") {
		t.Fatalf("stylized casting keeps a painted face:\n%s", p)
	}
}

func TestFilmSpecBudget(t *testing.T) {
	if filmSpecBudget("") != 600 || filmSpecBudget(strings.Repeat("x", 500)) != 300 {
		t.Fatal("spec budget")
	}
}

func TestFilmParseCasting(t *testing.T) {
	face, outfit := filmParseCasting("**FACE:** looks 24-27, oval face.\nOUTFIT: navy linen shirt, beige chinos.")
	if face != "looks 24-27, oval face" || outfit != "navy linen shirt, beige chinos" {
		t.Fatalf("parsed %q / %q", face, outfit)
	}
	if face, outfit = filmParseCasting("A young woman with long black hair."); face != "A young woman with long black hair" || outfit != "" {
		t.Fatalf("unlabelled text is the face: %q / %q", face, outfit)
	}
}

func TestFilmOutfitLockAndWardrobe(t *testing.T) {
	man, sh := filmFaceFixture()
	img := "film/may.png"
	may := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "เมย์", Spec: "Thai woman, 25", ImageKey: &img, SyntheticKey: &img}
	man.FaceLock, man.OutfitLock = "looks 28-31, oval face", "navy linen shirt, beige chinos"
	may.FaceLock, may.OutfitLock = "looks 22-25, round face", "red silk dress"
	sh.CharacterIDs = []string{man.ID.String(), may.ID.String()}
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man, may}, Style: "realistic", Filmed: true}
	for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
		for _, want := range []string{"Outfit (only @ต้น wears it", "Outfit (only @เมย์ wears it", "[Wardrobe]", "@ต้น wears navy linen shirt", "never older"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s prompt misses %q:\n%s", name, want, p)
			}
		}
	}
	if filmWardrobeLine([]*models.FilmElement{man}) != "" {
		t.Fatal("one person needs no wardrobe line")
	}
}

func TestFilmAttachMentioned(t *testing.T) {
	ton := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ต้น"}
	tonkhao := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ต้นข้าว"}
	camp := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "location", Name: "ค่าย"}
	byID := map[string]*models.FilmElement{ton.ID.String(): ton, tonkhao.ID.String(): tonkhao, camp.ID.String(): camp}
	sh := &filmShot{Action: "@ต้นข้าว ยื่นแก้วให้ แล้ว #ค่าย มืดลง", Cuts: []filmCut{{Action: "@ต้น หันมา"}}}
	added := filmAttachMentioned(sh, byID)
	if len(added) != 2 || sh.CharacterIDs[0] != tonkhao.ID.String() || sh.CharacterIDs[1] != ton.ID.String() {
		t.Fatalf("both named characters attach, longest name first: %v", sh.CharacterIDs)
	}
	if again := filmAttachMentioned(sh, byID); len(again) != 0 {
		t.Fatal("attached characters are not added twice")
	}
	only := &filmShot{Action: "@ต้นข้าว เดินเข้ามา"}
	if filmAttachMentioned(only, byID); len(only.CharacterIDs) != 1 || only.CharacterIDs[0] != tonkhao.ID.String() {
		t.Fatalf("@ต้นข้าว is not also @ต้น: %v", only.CharacterIDs)
	}
}

func TestFilmStaleStylizedNeedsPrepare(t *testing.T) {
	man, _ := filmFaceFixture()
	stylized := "film/ton" + filmStylizedCastingSuffix + ".png"
	man.SyntheticKey = &stylized
	off := &FilmFacade{}
	on := &FilmFacade{options: FilmOptions{FaceRecipe: "stylized"}}
	if off.prepared(man, true) || !on.prepared(man, true) || !off.prepared(man, false) {
		t.Fatal("a stylized reference is ready only while the stylized recipe is on")
	}
}

func TestFilmRoomPositionsAndPhysics(t *testing.T) {
	d := filmDocument{Shots: []filmShot{
		{ID: "a", Transition: "cut", Blocking: "@ต้น: by the left bookshelf, screen-left, seated"},
		{ID: "b", Transition: "angle"},
		{ID: "c", Transition: "angle"},
		{ID: "d", Transition: "cut"},
		{ID: "e", Transition: "angle"},
	}}
	if got := filmScenePositions(&d, 2); got != d.Shots[0].Blocking {
		t.Fatalf("angle shots inherit the scene's latest blocking: %q", got)
	}
	if got := filmScenePositions(&d, 4); got != "" {
		t.Fatalf("a new scene does not inherit the old one: %q", got)
	}
	man, sh := filmFaceFixture()
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man}, Style: "anime", Positions: d.Shots[0].Blocking}
	for name, p := range map[string]string{"reference": filmReferencePrompt(b), "continue": filmContinuePrompt(b)} {
		if !strings.Contains(p, "[Room positions]") || !strings.Contains(p, "[Physics & Motion Consistency]") {
			t.Errorf("%s prompt misses room positions or physics:\n%s", name, p)
		}
	}
}

// Only portraits this menu generated recently go with their face; library pictures and old
// portraits are sent faceless, so the provider does not refuse the shot.
func TestFilmTrustedPortrait(t *testing.T) {
	man, sh := filmFaceFixture()
	b := &filmBrief{Shot: sh, Cast: []*models.FilmElement{man}, Style: "cinematic", Filmed: true, FaceRecipe: filmFacePortrait}
	if filmFaceSource(b, man) != filmFacePortrait {
		t.Fatal("a fresh generated portrait goes with its face")
	}
	lib := "assets/user/character/abc.png"
	man.ImageKey = &lib
	if filmFaceSource(b, man) != filmFaceFaceless {
		t.Fatal("a library picture goes faceless")
	}
	gen := "film/u/s/elements/ton/job.png"
	man.ImageKey, man.UpdatedAt = &gen, time.Now().Add(-40*24*time.Hour)
	if filmFaceSource(b, man) != filmFaceFaceless {
		t.Fatal("an old portrait goes faceless")
	}
}
