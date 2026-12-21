package facade

import (
	"strings"
	"testing"
)

func TestFilmStoryScale(t *testing.T) {
	if tiny := filmStoryScale(15); !strings.Contains(tiny, "1 scene") || !strings.Contains(tiny, "later episodes") {
		t.Fatalf("a 15-second episode is one scene and defers the rest: %s", tiny)
	}
	short := filmStoryScale(25)
	if !strings.Contains(short, "2-3 scenes") || !strings.Contains(short, "at most one other character") || !strings.Contains(short, "Coherence") {
		t.Fatalf("a 25-second film is one small story: %s", short)
	}
	if long := filmStoryScale(180); !strings.Contains(long, "at most three other characters") {
		t.Fatalf("a 3-minute film holds more: %s", long)
	}
}
