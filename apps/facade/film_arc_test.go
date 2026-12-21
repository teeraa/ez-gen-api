package facade

import (
	"encoding/json"
	"strings"
	"testing"
)

var filmArcTale = []string{"แม่ผูกริบบิ้นแดงที่ตะกร้าและสั่งห้ามออกนอกทาง", "หมาป่าทักฝนหนูในป่า", "ฝนหนูออกนอกทางไปเก็บดอกไม้", "หมาป่าปลอมเป็นยายบนเตียง", "ฝนหนูเห็นมือขนเทา", "คนตัดไม้พังประตูเข้ามา"}

func TestFilmArcCapacity(t *testing.T) {
	if filmArcCapacity(15) != 3 || filmArcCapacity(5) != 2 || filmArcCapacity(60) != 12 {
		t.Fatalf("15 s holds 3 beats, never fewer than 2: %d %d %d", filmArcCapacity(15), filmArcCapacity(5), filmArcCapacity(60))
	}
}

func TestFilmArcOf(t *testing.T) {
	a := filmArcOf(&filmOutline{Beats: append([]string{"  "}, filmArcTale...), To: 3})
	if a == nil || len(a.Beats) != 6 || a.To != 3 {
		t.Fatalf("blank beats dropped, to kept: %+v", a)
	}
	if up := a.upcoming(); len(up) != 3 || up[0] != filmArcTale[3] {
		t.Fatalf("the untold beats wait: %v", up)
	}
	if a := filmArcOf(&filmOutline{Beats: filmArcTale, To: 99}); a.To != 6 || a.upcoming() != nil {
		t.Fatalf("to is clamped to the beats: %+v", a)
	}
	if a := filmArcOf(&filmOutline{Beats: filmArcTale, To: 2, Single: true}); a.To != 6 || a.upcoming() != nil {
		t.Fatalf("one episode tells it all: %+v", a)
	}
	if filmArcOf(&filmOutline{}) != nil || filmOutlineArc("") != nil || filmOutlineArc("{bad") != nil {
		t.Fatal("no beats, no map")
	}
}

func TestFilmArcPrompts(t *testing.T) {
	in := &filmPlanJob{TargetSeconds: 15, Ratio: "16:9", Style: "cinematic"}
	if p := filmOutlinePrompt(in); !strings.Contains(p, "at most 3 story beats") || !strings.Contains(p, `"beats"`) || !strings.Contains(p, "never crammed in, never dropped") {
		t.Fatalf("the outline sizes the episode and keeps the rest: %s", p)
	}
	raw, _ := json.Marshal(filmOutline{Title: "ริบบิ้น", Beats: filmArcTale, To: 3})
	in.Outline = string(raw)
	follow := filmArcFollow(in)
	if !strings.Contains(follow, "beats 1-3") || !strings.Contains(follow, filmArcTale[5]) {
		t.Fatalf("the shots film only this episode's beats: %s", follow)
	}
	if !strings.Contains(filmDirectorStoryPrompt(in), "beats 1-3") {
		t.Fatal("the director's story stage follows the map")
	}
	whole, _ := json.Marshal(filmOutline{Beats: filmArcTale[:2], To: 2})
	if filmArcFollow(&filmPlanJob{Outline: string(whole)}) != "" {
		t.Fatal("a story that fits needs no map line")
	}
	var o filmOutline
	_ = json.Unmarshal(raw, &o)
	if txt := o.text(); !strings.Contains(txt, "ตอนนี้เล่า 3 จาก 6") || !strings.Contains(txt, "→ 4.") {
		t.Fatalf("the outline card shows what waits: %s", txt)
	}
}

func TestFilmSeriesUpcoming(t *testing.T) {
	doc, _ := json.Marshal(filmDocument{Story: &filmStory{Title: "ตอนที่ 1"}, Arc: &filmArc{Beats: filmArcTale, To: 3}, Shots: []filmShot{}})
	ep, ok := filmSeriesOf(1, "", doc)
	if !ok || ep.arc == nil || len(ep.arc.upcoming()) != 3 {
		t.Fatalf("an episode's map is read: %+v", ep)
	}
	in := &filmPlanJob{TargetSeconds: 15, Series: &filmSeriesContext{Series: "หนูน้อยหมวกแดง", Episode: 2, Previous: []filmSeriesEpisode{ep}, Upcoming: ep.arc.upcoming()}}
	if s := filmSeriesText(in); !strings.Contains(s, "upcomingBeats") || !strings.Contains(s, filmArcTale[3]) {
		t.Fatalf("the next episode continues the map: %s", s)
	}
	if !strings.Contains(filmOutlinePrompt(in), "starts from them") {
		t.Fatal("the next outline starts from the upcoming beats")
	}
	if raw, _ := json.Marshal(ep); strings.Contains(string(raw), "beats") {
		t.Fatalf("the map itself is not sent with the earlier episode: %s", raw)
	}
}
