package facade

import (
	"strings"
	"testing"
)

func TestFilmStoryScale(t *testing.T) {
	short := filmStoryScale(20)
	if !strings.Contains(short, "2-3 scenes") || !strings.Contains(short, "at most one other character") || !strings.Contains(short, "Coherence") {
		t.Fatalf("a 20-second film is one small story: %s", short)
	}
	if long := filmStoryScale(180); !strings.Contains(long, "at most three other characters") {
		t.Fatalf("a 3-minute film holds more: %s", long)
	}
}
