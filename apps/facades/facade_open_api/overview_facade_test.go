package facade_open_api

import (
	"context"
	"testing"
	"time"

	repo "github.com/ez-gen/ez-gen-api/apps/repositories/repository_open_api"
)

type overviewTestSigner struct{}

func (overviewTestSigner) SignedURL(_ context.Context, k string, _ time.Duration) (string, time.Time, error) {
	return "signed/" + k, time.Now(), nil
}

func TestOverviewFilmVideosListsExportThenFinishedClips(t *testing.T) {
	n, title := 2, ""
	eps := []repo.OverviewFilmEpisode{{ProjectID: "p", SeriesID: "s", SeriesName: "เรื่อง", EpisodeNumber: &n, EpisodeTitle: &title, Document: []byte(`{"shots":[
		{"id":"a","seconds":5,"transition":"cut","video":{"status":"succeeded","clipKey":"k1"}},
		{"id":"b","seconds":4,"transition":"angle","video":{"status":"failed"}},
		{"id":"c","seconds":6,"transition":"cut","video":{"status":"succeeded","clipKey":"k3"}}],
		"export":{"status":"succeeded","key":"x","clipCount":2}}`)}}
	items, keys := overviewFilmVideos(eps, "")
	if len(items) != 3 || keys[0] != "x" || items[0].Kind != "film_video" || items[0].Title != "เรื่อง · ตอน 2" {
		t.Fatalf("items %+v keys %v", items, keys)
	}
	if items[2].Subtitle != "ฉาก 2 · ช็อต 1 · 6 วิ" || items[2].Href != "/studio/film/s/p" {
		t.Fatalf("clip %+v", items[2])
	}
	(&OverviewFacade{storage: overviewTestSigner{}}).sign(context.Background(), items, keys)
	if items[1].URL == nil || *items[1].URL != "signed/k1" {
		t.Fatalf("signed %v", items[1].URL)
	}
	if got, _ := overviewFilmVideos(eps, "ไม่มี"); len(got) != 0 {
		t.Fatalf("search kept %d items", len(got))
	}
}

func TestOverviewMenuBuckets(t *testing.T) {
	m := overviewMenu("video", []repo.OverviewStatusCount{{Status: "succeeded", N: 3}, {Status: "needs_attention", N: 1}, {Status: "queued", N: 2}})
	if m.Total != 6 || m.Succeeded != 3 || m.Failed != 1 || m.Active != 2 {
		t.Fatalf("%+v", m)
	}
	p := overviewProducts([]repo.OverviewStatusCount{{Status: "active", N: 2}, {Status: "draft", N: 1}, {Status: "archived", N: 4}})
	if p.Succeeded != 2 || p.Active != 1 || p.Failed != 4 || p.Total != 7 {
		t.Fatalf("%+v", p)
	}
}
