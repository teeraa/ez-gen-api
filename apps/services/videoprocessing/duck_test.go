package videoprocessing

import (
	"strings"
	"testing"
)

func TestDuckExpr(t *testing.T) {
	got, e := duckExpr([]DuckSpan{{From: 0.5, To: 2.7}, {From: 3, To: 4}}, 0.08)
	if e != nil || strings.Count(got, "clip(") != 2 || !strings.Contains(got, "max(0.500-t,t-2.700)") {
		t.Fatalf("expr %q %v", got, e)
	}
	if got, e := duckExpr(nil, 0.08); e != nil || got != "" {
		t.Fatal("no spans leave the audio as it is")
	}
	if _, e := duckExpr([]DuckSpan{{From: 2, To: 1}}, 0.08); e == nil {
		t.Fatal("backwards span rejected")
	}
}
