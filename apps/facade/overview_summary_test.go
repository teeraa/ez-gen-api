package facade

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
)

func TestOverviewMenusFromOneQuery(t *testing.T) {
	early, late := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	menus := overviewMenus([]repo.OverviewMenuCount{
		{Menu: "film", Status: "succeeded", N: 5, LastAt: &early}, {Menu: "film", Status: "failed", N: 2, LastAt: &late},
		{Menu: "voice", Status: "succeeded", N: 0}, {Menu: "marketplace", Status: "active", N: 3}, {Menu: "shops", N: 2},
	})
	if len(menus) != 5 || menus[0].Key != "film" || menus[0].Total != 7 || menus[0].Failed != 2 || !menus[0].LastAt.Equal(late) {
		t.Fatalf("film %+v", menus[0])
	}
	if m := menus[4]; m.Key != "marketplace" || m.Succeeded != 3 || m.Extra != 2 || m.LastAt != nil {
		t.Fatalf("marketplace %+v", m)
	}
}

func TestOverviewFilmsKeepShotOrder(t *testing.T) {
	title := " ปลายทาง "
	got := overviewFilms([]repo.OverviewFilmState{{ProjectID: "p", SeriesID: "s", SeriesName: "เรื่อง", EpisodeTitle: &title, Shots: "rfwt"}, {ProjectID: "q", SeriesID: "s"}})
	if got[0].Href != "/studio/film/s/p" || got[0].EpisodeTitle != "ปลายทาง" || len(got[0].Shots) != 4 || got[0].Shots[1] != "failed" || got[0].Shots[3] != "todo" {
		t.Fatalf("%+v", got[0])
	}
	if got[1].Shots == nil {
		t.Fatal("an episode without shots must be [] in JSON, not null")
	}
}

type countingSigner struct {
	calls int
	ttl   time.Duration
	err   error
}

func (s *countingSigner) SignedURL(_ context.Context, k string, _ time.Duration) (string, time.Time, error) {
	s.calls++
	return k + "#" + strconv.Itoa(s.calls), time.Now().Add(s.ttl), s.err
}

func TestOverviewReusesSignedLinks(t *testing.T) {
	sign := func(f *OverviewFacade) *string {
		items := make([]dto.OverviewItemDTO, 1)
		f.sign(context.Background(), items, []string{"k"})
		return items[0].URL
	}
	s := &countingSigner{ttl: time.Hour}
	f := &OverviewFacade{storage: s}
	if a, b := sign(f), sign(f); s.calls != 1 || *a != *b {
		t.Fatalf("calls=%d", s.calls)
	}
	s = &countingSigner{ttl: signedURLMinLeft - time.Minute}
	f = &OverviewFacade{storage: s}
	if sign(f); *sign(f) != "k#2" {
		t.Fatal("a link about to expire was handed out again")
	}
	s = &countingSigner{ttl: time.Hour, err: errors.New("storage down")}
	f = &OverviewFacade{storage: s}
	if sign(f) != nil || sign(f) != nil || s.calls != 2 {
		t.Fatal("a failure must not be remembered")
	}
}

func TestOverviewVideoItemsMixMenusNewestFirst(t *testing.T) {
	at := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	row := func(kind, parent string, day int) repo.OverviewVideo {
		return repo.OverviewVideo{Kind: kind, Poster: "p" + kind, OverviewMedia: repo.OverviewMedia{ID: kind, Key: "k" + kind, ParentID: parent, CreatedAt: at(day)}}
	}
	items, media, posters := overviewVideoItems([]repo.OverviewVideo{row("film_clip", "s/p", 3), row("video", "", 9), row("promo_video", "shop/products/x", 5), row("film_video", "s/q", 1)}, 3)
	if len(items) != 3 || items[0].Href != "/studio" || items[1].Href != "/studio/marketplace/shop/products/x" || items[2].Href != "/studio/film/s/p" {
		t.Fatalf("%+v", items)
	}
	if media[1] != "kpromo_video" || posters[2] != "pfilm_clip" {
		t.Fatalf("%v %v", media, posters)
	}
}
