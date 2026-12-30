package repositories

import (
	"strings"
	"testing"
)

func TestUserEventQuerySkipsMissingTables(t *testing.T) {
	query, args, missing := userEventQuery(map[string]bool{"studio_pipelines": true})
	if args != 2 || strings.Count(query, "?") != 2 || !strings.Contains(query, "FROM studio_pipelines") || strings.Contains(query, "story_flow_projects") {
		t.Fatalf("%d %s", args, query)
	}
	if len(missing) == 0 || strings.Contains(strings.Join(missing, ","), "studio_pipelines") {
		t.Fatal(missing)
	}
	// No table at all: the balance is still followed.
	if query, args, _ := userEventQuery(nil); args != 1 || !strings.Contains(query, "director_point_accounts") {
		t.Fatal(query)
	}
}
