package facade

import (
	"testing"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

func TestFilmFixMentions(t *testing.T) {
	els := map[string]*models.FilmElement{}
	for _, n := range []string{"ปั้น", "ชินอู", "ยุนฮา", "ร้านไม้ฮันอก"} {
		id := uuid.New()
		els[id.String()] = &models.FilmElement{Base: models.Base{ID: id}, Name: n, Kind: "character"}
	}
	cases := map[string]string{
		"focus on @ปั้ as he falls": "focus on @ปั้น as he falls",
		"ระบุตัวละครว่า \"@ปั้?\" ในบล็อกกิ้ง": "ระบุตัวละครว่า \"@ปั้น\" ในบล็อกกิ้ง",
		"@ปั้น jumps":          "@ปั้น jumps",
		"@ปั้นกระโดด":          "@ปั้นกระโดด",
		"@ชินอ, @ยุนฮา":        "@ชินอู, @ยุนฮา",
		"#ร้านไม้ฮัน at night": "#ร้านไม้ฮันอก at night",
		"@someone else":        "@someone else",
		"no mentions":          "no mentions",
	}
	for in, want := range cases {
		if got := filmFixMentions(in, els); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
