package facade_open_api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests/request_open_api"
	"github.com/google/uuid"
)

// "แก้ตัวละคร…" or an element's name needs no scene or shot.
func TestFilmElementEditNeedsNoPosition(t *testing.T) {
	t.Parallel()
	_, hero, _, camp, _ := filmTestElements()
	scenes := filmScenes(filmEditShots(hero, camp))
	for _, p := range []string{"แก้ตัวละครนักรบเป็น ราวณะ ตอนยังไม่ครองลังกา", "ขุนอินทร์ใส่ชุดเกราะสีทอง", "change the location to a night market"} {
		if q := filmPromptCheck(p, scenes, nil, "ขุนอินทร์", "แนวค่ายอยุธยา"); q != "" {
			t.Fatalf("%q is an element edit, asked %q", p, q)
		}
	}
	if q := filmPromptCheck("ทำให้เศร้าขึ้น", scenes, nil, "ขุนอินทร์"); q == "" {
		t.Fatal("a message without a position or an element still asks back")
	}
}

// An element operation renames or re-describes the element and outdates the paid clips that show it.
func TestFilmElementOp(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	d := filmDocument{Shots: filmEditShots(hero, camp)}
	ops, err := filmResolveOps([]filmPlanOp{{Op: "element", Kind: "character", Name: "@ขุนอินทร์", NewName: "ราวณะ", Spec: "Young demon king, 25, ten-crowned golden headdress"}}, &d, filmEditResolver(els), els)
	if err != nil || len(ops) != 1 || ops[0].Element == nil || ops[0].Element.Name != "ราวณะ" || ops[0].Element.ID != hero {
		t.Fatalf("ops: %+v %v", ops, err)
	}
	if !strings.Contains(filmOpsSummary(ops), "แก้ @ขุนอินทร์ เป็น ราวณะ") {
		t.Fatalf("summary: %s", filmOpsSummary(ops))
	}
	after := filmElementsAfter(els, ops)
	if after[hero].Name != "ราวณะ" || els[hero].Name != "ขุนอินทร์" {
		t.Fatal("the change is applied to a copy")
	}
	// A clip made from the old character is out of date after the change.
	d.Shots[0].Video = &filmVideo{Status: "succeeded", Hash: filmShotHash(&d.Shots[0], els, "anime")}
	if lost := filmElementLosses(d.Shots, els, after, "anime"); len(lost) != 1 || lost[0] != "ฉาก 1 · ช็อต 1" {
		t.Fatalf("losses: %v", lost)
	}
	if _, err = filmResolveOps([]filmPlanOp{{Op: "element", Kind: "character", Name: "ไม่มีตัวนี้", Spec: "x"}}, &d, filmEditResolver(els), els); err == nil {
		t.Fatal("an unknown element asks back")
	}
}

// An empty episode starts with an outline (a quarter of the plan price); approving it plans the
// shots from the outline at the full price.
func TestFilmOutlineFirst(t *testing.T) {
	answer := `{"reply":"ขยายให้แล้ว","title":"ศรแห่งพระศิวะ","logline":"ทศกัณฐ์หนุ่มขออาวุธ","world":"ไกรลาส","look":"แสงทอง หมอก","characters":[{"name":"ทศกัณฐ์","look":"หนุ่ม มงกุฎทอง"}],"scenes":[{"title":"ถ้ำ","seconds":10,"beat":"ร่ายมนตร์"}],"keyImages":["รูปปั้นลืมตา"]}`
	f, store, project := filmEditFixture(t, answer)
	store.episode.Document, _ = json.Marshal(filmDocument{})
	runPlanJob(t, f, store, project, "ฉากขออาวุธจากพระศิวะ 10วิ")
	if j := store.jobs[len(store.jobs)-1]; j.Cost != 2 {
		t.Fatalf("outline cost: %d", j.Cost)
	}
	d := store.doc(t)
	last := d.Messages[len(d.Messages)-1]
	if d.Outline == "" || !last.Outline || last.Text != "ขยายให้แล้ว" || !strings.Contains(last.Card, "ศรแห่งพระศิวะ") || len(d.Shots) != 0 {
		t.Fatalf("outline: %q %+v", d.Outline, last)
	}
	// The assistant reads the outline card as text, and a revision sees the current outline.
	if h := filmHistoryText(d.Messages); !strings.Contains(h[len(h)-1].Text, "1. ถ้ำ (10 วิ) — ร่ายมนตร์") {
		t.Fatalf("history: %q", h[len(h)-1].Text)
	}
	if !strings.Contains(filmOutlinePrompt(&filmPlanJob{Outline: d.Outline, TargetSeconds: 10}), `"currentOutline":{`) {
		t.Fatal("a revision gets the current outline")
	}
	if _, e := f.RequestPlan(context.Background(), project, uuid.NewString(), req.FilmPlanRequest{IdempotencyKey: uuid.NewString(), Prompt: "ใช้โครงนี้", UseOutline: true}); e != nil {
		t.Fatal(e)
	}
	j := store.jobs[len(store.jobs)-1]
	var snap filmPlanJob
	if e := json.Unmarshal(j.Snapshot, &snap); e != nil || j.Cost != 8 || snap.Mode != "" || snap.Outline == "" || !strings.Contains(filmPlanPrompt(&snap), "The user approved this outline") {
		t.Fatalf("plan from outline: cost=%d mode=%q outline=%q", j.Cost, snap.Mode, snap.Outline)
	}
}

// Anime clips are told to move like a theatrical anime film; other styles are not.
func TestFilmAnimeMotion(t *testing.T) {
	t.Parallel()
	if !strings.Contains(filmStyleLine(&filmBrief{Style: "anime"}), "fluid theatrical anime motion") || strings.Contains(filmStyleLine(&filmBrief{Style: "watercolor"}), "anime motion") {
		t.Fatal("anime motion line")
	}
	if !strings.Contains(filmPlanPrompt(&filmPlanJob{Style: "anime", TargetSeconds: 30}), "Anime cinematography") || strings.Contains(filmPlanPrompt(&filmPlanJob{Style: "realistic", Filmed: true, TargetSeconds: 30}), "Anime cinematography") {
		t.Fatal("anime plan rules")
	}
}

// Every style leads with the camera, re-stages the location for it and puts the cast inside it.
func TestFilmPromptStagesCastInsideTheLocation(t *testing.T) {
	t.Parallel()
	els, hero, _, camp, _ := filmTestElements()
	sh := filmShot{ID: "s", Seconds: 5, Transition: "angle", CharacterIDs: []string{hero}, LocationID: camp, Action: "draws", Camera: "Low-angle medium shot, slow orbit.", Dialogue: []filmLine{}}
	for _, style := range []string{"anime", "realistic"} {
		p := filmReferencePrompt(&filmBrief{Shot: &sh, Cast: []*models.FilmElement{els[hero]}, Location: els[camp], Style: style, Filmed: style == "realistic"})
		if !strings.HasPrefix(p, "SHOT (follow exactly): Low-angle medium shot, slow orbit.") || strings.Count(p, "slow orbit") != 1 {
			t.Fatalf("%s: camera leads once: %.200s", style, p)
		}
		if !strings.Contains(p, "[Staging]") || !strings.Contains(p, "Use only the spatial layout, architecture, materials and lighting; do not use the people in the image") || strings.Contains(p, "keep its architecture, layout and lighting") {
			t.Fatalf("%s: staging and location wording: %s", style, p)
		}
	}
}
