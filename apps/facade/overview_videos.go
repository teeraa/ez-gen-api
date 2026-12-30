package facade

import (
	"context"
	"sort"
	"sync"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/google/uuid"
)

const overviewVideosMax = 24

// Videos lists the newest videos the studio made, from every menu that makes them. Only the rows
// that are returned get signed.
func (f *OverviewFacade) Videos(c context.Context, user string, limit int) (dto.OverviewVideosDTO, error) {
	out := dto.OverviewVideosDTO{Items: []dto.OverviewItemDTO{}}
	uid, e := uuid.Parse(user)
	if e != nil {
		return out, ErrValidation
	}
	if limit < 1 || limit > overviewVideosMax {
		limit = 9
	}
	sources := []func(context.Context, uuid.UUID, int) ([]repo.OverviewVideo, error){f.repo.LatestFilmVideos, f.repo.LatestStudioVideos, f.repo.LatestPromoVideos}
	rows, errs := make([][]repo.OverviewVideo, len(sources)), make([]error, len(sources))
	var wg sync.WaitGroup
	for i, list := range sources {
		wg.Go(func() { rows[i], errs[i] = list(c, uid, limit) })
	}
	wg.Wait()
	var all []repo.OverviewVideo
	for i := range sources {
		if errs[i] != nil {
			return out, errs[i]
		}
		all = append(all, rows[i]...)
	}
	items, media, posters := overviewVideoItems(all, limit)
	stills := make([]dto.OverviewItemDTO, len(items))
	wg.Go(func() { f.sign(c, items, media) })
	wg.Go(func() { f.sign(c, stills, posters) })
	wg.Wait()
	for i := range items {
		items[i].PosterURL = stills[i].URL
	}
	out.Items = items
	return out, nil
}

func overviewVideoItems(rows []repo.OverviewVideo, limit int) (items []dto.OverviewItemDTO, media, posters []string) {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
	items = []dto.OverviewItemDTO{}
	for _, r := range rows[:min(limit, len(rows))] {
		href := "/studio"
		switch r.Kind {
		case "film_video", "film_clip":
			href = "/studio/film/" + r.ParentID
		case "promo_video":
			href = "/studio/marketplace/" + r.ParentID
		}
		items = append(items, dto.OverviewItemDTO{ID: r.ID, Kind: r.Kind, Title: overviewTitle(r.Title), Subtitle: r.Subtitle, MediaType: "video", Href: href, CreatedAt: r.CreatedAt.UTC()})
		media, posters = append(media, r.Key), append(posters, r.Poster)
	}
	return items, media, posters
}
