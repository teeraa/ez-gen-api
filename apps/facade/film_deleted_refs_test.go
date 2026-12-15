package facade

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/google/uuid"
)

// A deleted character, prop or location left in a shot is dropped on save instead of blocking it,
// and a line of the deleted speaker goes to the character made again under the @name the text uses.
func TestFilmValidateShotsDropsDeletedElements(t *testing.T) {
	newTara := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "ทารา"}
	ken := &models.FilmElement{Base: models.Base{ID: uuid.New()}, Kind: "character", Name: "เคน"}
	elements := map[string]*models.FilmElement{newTara.ID.String(): newTara, ken.ID.String(): ken}
	oldTara, oldProp, oldPlace := uuid.NewString(), uuid.NewString(), uuid.NewString()
	in := []req.FilmShotRequest{{Seconds: 5, Transition: "cut", CharacterIDs: []string{oldTara, ken.ID.String()}, PropIDs: []string{oldProp}, LocationID: oldPlace,
		Action: "@ทารา hands the tablet to @เคน", Dialogue: []req.FilmLineRequest{{SpeakerID: oldTara, Line: "ดูนี่"}}}}
	out, e := filmValidateShots(in, nil, elements, "cinematic")
	if e != nil {
		t.Fatalf("a deleted element never blocks a save: %v", e)
	}
	sh := out[0]
	if len(sh.PropIDs) != 0 || sh.LocationID != "" {
		t.Fatalf("deleted prop and place are dropped: %+v", sh)
	}
	has := map[string]bool{}
	for _, id := range sh.CharacterIDs {
		has[id] = true
	}
	if has[oldTara] || !has[ken.ID.String()] || !has[newTara.ID.String()] || len(sh.CharacterIDs) != 2 {
		t.Fatalf("got characters %v", sh.CharacterIDs)
	}
	if sh.Dialogue[0].SpeakerID != newTara.ID.String() {
		t.Fatalf("the line goes to the character made again: %s", sh.Dialogue[0].SpeakerID)
	}
}
