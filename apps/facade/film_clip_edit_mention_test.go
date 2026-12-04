package facade

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

func filmTestElement(kind, name string, ready bool) models.FilmElement {
	el := models.FilmElement{Kind: kind, Name: name}
	el.ID = uuid.New()
	if ready {
		key := "k/" + name
		el.ImageKey = &key
	}
	return el
}

func TestFilmAddMentioned(t *testing.T) {
	all := []models.FilmElement{
		filmTestElement("character", "เหมยฮวา", true),
		filmTestElement("character", "หลิน", true),
		filmTestElement("location", "ปราสาท", true),
		filmTestElement("prop", "ดาบ", true),
		filmTestElement("character", "ไม่มีภาพ", false),
	}
	b := filmBrief{Cast: []*models.FilmElement{&all[0]}}
	instruction := "ให้ @หลิน ยืนข้าง @เหมยฮวา หน้า @ปราสาท กับ @ไม่มีภาพ"
	filmAddMentioned(&b, instruction, all, false)
	if len(b.Cast) != 2 || b.Cast[1].ID != all[1].ID {
		t.Fatalf("cast: want เหมยฮวา + หลิน, got %d", len(b.Cast))
	}
	if b.Location == nil || b.Location.ID != all[2].ID || len(b.Props) != 0 {
		t.Fatalf("location/props wrong: %v %v", b.Location, b.Props)
	}
	refs := filmMentionLabels([]filmRef{{Label: "#ปราสาท"}, {Label: "ดาบ"}, {Label: "@หลิน"}}, instruction)
	if refs[0].Label != "@ปราสาท" || refs[1].Label != "ดาบ" || refs[2].Label != "@หลิน" {
		t.Fatalf("labels = %v", refs)
	}
}
