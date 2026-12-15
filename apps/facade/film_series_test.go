package facade

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFilmSeriesText(t *testing.T) {
	in := &filmPlanJob{Series: &filmSeriesContext{Series: "กรงเหล็กเดือด", Episode: 2, Previous: []filmSeriesEpisode{{Episode: 1, Logline: "ต้นเข้าสู่สนามใต้ดิน"}}}}
	open := filmSeriesText(in)
	if !strings.Contains(open, "episode 2") || !strings.Contains(open, "hook") || strings.Contains(open, "LAST episode") {
		t.Fatalf("an episode stays open: %s", open)
	}
	in.Story = &filmStory{Finale: true}
	if closing := filmSeriesText(in); !strings.Contains(closing, "LAST episode") {
		t.Fatalf("a finale closes the series: %s", closing)
	}
	if filmSeriesText(&filmPlanJob{}) != "" {
		t.Fatal("no series, no series text")
	}
}

func TestFilmSeriesFinaleSticks(t *testing.T) {
	yes, no := true, false
	if !filmSeriesFinale(nil, &yes) || filmSeriesFinale(nil, &no) || filmSeriesFinale(nil, nil) {
		t.Fatal("the planner turns the finale on")
	}
	if !filmSeriesFinale(&filmStory{Finale: true}, &no) {
		t.Fatal("a later edit never turns the finale off")
	}
}

func TestFilmSeriesOf(t *testing.T) {
	doc, _ := json.Marshal(filmDocument{Story: &filmStory{Title: "ตอนแรก", Logline: "L", Synopsis: "S", Finale: true}, Scenes: []filmScene{{Ends: "Ton walks away"}}, Shots: []filmShot{}})
	ep, ok := filmSeriesOf(1, "", doc)
	if !ok || ep.Title != "ตอนแรก" || ep.Ending != "Ton walks away" || !ep.Finale {
		t.Fatalf("got %+v", ep)
	}
	if _, ok := filmSeriesOf(2, "", nil); ok {
		t.Fatal("an episode never opened tells nothing")
	}
}
