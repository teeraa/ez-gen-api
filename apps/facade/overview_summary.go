package facade

import (
	"context"
	"strings"
	"sync"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/google/uuid"
)

const overviewFilmsMax = 100

var overviewShotStates = map[rune]string{'r': "ready", 'w': "working", 'f': "failed", 't': "todo"}

// Summary is everything the dashboard shows at first sight, from four queries run side by side. It
// signs no media: that is what makes Dashboard slow, so the page asks for pictures separately.
func (f *OverviewFacade) Summary(c context.Context, user string) (dto.OverviewSummaryDTO, error) {
	uid, e := uuid.Parse(user)
	if e != nil {
		return dto.OverviewSummaryDTO{}, ErrValidation
	}
	c, cancel := context.WithCancel(c)
	defer cancel()
	var (
		wg      sync.WaitGroup
		once    sync.Once
		failure error
		counts  []repo.OverviewMenuCount
		films   []repo.OverviewFilmState
		usage   []repo.PointUsageRow
		balance int64
	)
	run := func(query func() error) {
		wg.Go(func() {
			if e := query(); e != nil {
				once.Do(func() { failure = e; cancel() })
			}
		})
	}
	unit, buckets := overviewPointRange("day")
	run(func() (e error) { counts, e = f.repo.MenuCounts(c, uid); return e })
	run(func() (e error) { films, e = f.repo.FilmStates(c, uid, overviewFilmsMax); return e })
	run(func() (e error) {
		usage, e = f.repo.PointUsage(c, uid, unit, utils.Location().String(), buckets[0])
		return e
	})
	run(func() (e error) { balance, e = f.repo.PointBalance(c, uid); return e })
	wg.Wait()
	if failure != nil {
		return dto.OverviewSummaryDTO{}, failure
	}
	return dto.OverviewSummaryDTO{Menus: overviewMenus(counts), Films: overviewFilms(films), Balance: balance, Points: buildPointUsage(unit, buckets, usage)}, nil
}

func overviewMenus(rows []repo.OverviewMenuCount) []dto.OverviewMenuDTO {
	byMenu, last, shops := map[string][]repo.OverviewStatusCount{}, map[string]*time.Time{}, int64(0)
	for _, r := range rows {
		if r.Menu == "shops" {
			shops = r.N
			continue
		}
		byMenu[r.Menu] = append(byMenu[r.Menu], repo.OverviewStatusCount{Status: r.Status, N: r.N})
		if r.LastAt != nil && (last[r.Menu] == nil || r.LastAt.After(*last[r.Menu])) {
			at := r.LastAt.UTC()
			last[r.Menu] = &at
		}
	}
	out := []dto.OverviewMenuDTO{}
	for _, key := range []string{"film", "video", "image", "voice", "marketplace"} {
		m := overviewMenu(key, byMenu[key])
		if key == "marketplace" {
			m = overviewProducts(byMenu[key])
			m.Extra = shops
		}
		m.LastAt = last[key]
		out = append(out, m)
	}
	return out
}

func overviewFilms(rows []repo.OverviewFilmState) []dto.OverviewFilmDTO {
	out := make([]dto.OverviewFilmDTO, 0, len(rows))
	for _, r := range rows {
		film := dto.OverviewFilmDTO{ID: r.ProjectID, Name: r.SeriesName, EpisodeNumber: r.EpisodeNumber, Shots: make([]string, 0, len(r.Shots)), Planning: r.Planning, Outline: r.Outline, Exported: r.Exported, Href: "/studio/film/" + r.SeriesID + "/" + r.ProjectID, UpdatedAt: r.UpdatedAt.UTC()}
		if r.EpisodeTitle != nil {
			film.EpisodeTitle = strings.TrimSpace(*r.EpisodeTitle)
		}
		for _, s := range r.Shots {
			film.Shots = append(film.Shots, overviewShotStates[s])
		}
		out = append(out, film)
	}
	return out
}

// signedURLs keeps signed links for reuse. Signing is a request to storage per file, and a new link
// every time also makes the browser download the same picture again.
type signedURLs struct {
	mu   sync.Mutex
	urls map[string]signedURL
}

type signedURL struct {
	url string
	at  time.Time // expires
}

// A link is handed out again only while it has this long left.
const signedURLMinLeft = 30 * time.Minute

func (s *signedURLs) get(key string, now time.Time) (string, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.urls[key]
	if !ok || u.at.Sub(now) < signedURLMinLeft {
		return "", time.Time{}, false
	}
	return u.url, u.at, true
}

func (s *signedURLs) put(key, url string, at, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.urls == nil || len(s.urls) >= 5000 {
		kept := map[string]signedURL{}
		for k, u := range s.urls {
			if u.at.Sub(now) >= signedURLMinLeft && len(kept) < 2500 {
				kept[k] = u
			}
		}
		s.urls = kept
	}
	s.urls[key] = signedURL{url, at}
}
