package facade

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	"github.com/ez-gen/ez-gen-api/apps/utils"
	"github.com/google/uuid"
)

const (
	overviewSignTTL     = time.Hour
	overviewSamples     = 4
	overviewSignWorkers = 20
	// overviewQueryWorkers bounds the dashboard queries running at once.
	overviewQueryWorkers = 6
	overviewMaxLimit     = 50
)

// Library kinds served here; the library's own assets (character, video, prop) keep /assets.
var overviewLibraryKinds = map[string]bool{"film_character": true, "film_video": true, "voice": true, "product": true}

type overviewSigner interface {
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
}

// OverviewFacade gathers the work of every creation menu for the dashboard and the work library.
type OverviewFacade struct {
	repo    *repo.OverviewRepository
	storage overviewSigner
	signed  signedURLs
}

func NewOverviewFacade(r *repo.OverviewRepository, s overviewSigner) *OverviewFacade {
	return &OverviewFacade{repo: r, storage: s}
}

// overviewMenu sorts status counts into done / failed / still working.
func overviewMenu(key string, rows []repo.OverviewStatusCount) dto.OverviewMenuDTO {
	m := dto.OverviewMenuDTO{Key: key, Samples: []dto.OverviewItemDTO{}}
	for _, r := range rows {
		m.Total += r.N
		switch r.Status {
		case "succeeded":
			m.Succeeded += r.N
		case "failed", "cancelled", "needs_attention":
			m.Failed += r.N
		default:
			m.Active += r.N
		}
	}
	return m
}

// overviewProducts: products are not generated, so the buckets are on sale / draft / archived.
func overviewProducts(rows []repo.OverviewStatusCount) dto.OverviewMenuDTO {
	m := dto.OverviewMenuDTO{Key: "marketplace", Samples: []dto.OverviewItemDTO{}}
	for _, r := range rows {
		m.Total += r.N
		switch r.Status {
		case "active":
			m.Succeeded += r.N
		case "archived":
			m.Failed += r.N
		default:
			m.Active += r.N
		}
	}
	return m
}

// sign fills URL and ExpiresAt of items[i] from keys[i]; an item whose key is empty or cannot be
// signed keeps a nil URL, so one missing object never fails the whole page.
func (f *OverviewFacade) sign(c context.Context, items []dto.OverviewItemDTO, keys []string) {
	if f.storage == nil {
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, overviewSignWorkers)
	for i, key := range keys {
		if key == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, key string) {
			defer wg.Done()
			defer func() { <-sem }()
			now := time.Now()
			u, t, ok := f.signed.get(key, now)
			if !ok {
				var e error
				if u, t, e = f.storage.SignedURL(c, key, overviewSignTTL); e != nil {
					return
				}
				f.signed.put(key, u, t, now)
			}
			items[i].URL, items[i].ExpiresAt = &u, &t
		}(i, key)
	}
	wg.Wait()
}

func overviewItems(rows []repo.OverviewMedia, kind, mediaType string, href func(repo.OverviewMedia) string) ([]dto.OverviewItemDTO, []string) {
	items := make([]dto.OverviewItemDTO, 0, len(rows))
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		mt := mediaType
		if r.Key == "" {
			mt = ""
		}
		items = append(items, dto.OverviewItemDTO{ID: r.ID, Kind: kind, Title: overviewTitle(r.Title), Subtitle: r.Subtitle, MediaType: mt, Seconds: r.Seconds, Href: href(r), CreatedAt: r.CreatedAt.UTC()})
		keys = append(keys, r.Key)
	}
	return items, keys
}

// overviewTitle keeps long prompts and voice texts to one readable line.
func overviewTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 120 {
		return s
	}
	return string([]rune(s)[:119]) + "…"
}

func overviewHrefFilm(r repo.OverviewMedia) string { return "/studio/film/" + r.ParentID }
func overviewHrefProduct(r repo.OverviewMedia) string {
	return "/studio/marketplace/" + r.ParentID + "/products/" + r.ID
}

// overviewFilmVideos lists exported films and finished shot clips of the episodes, in their order.
func overviewFilmVideos(eps []repo.OverviewFilmEpisode, search string) ([]dto.OverviewItemDTO, []string) {
	items, keys := []dto.OverviewItemDTO{}, []string{}
	needle := strings.ToLower(search)
	for _, ep := range eps {
		d, e := filmDecode(&models.FilmEpisode{Document: ep.Document})
		if e != nil {
			continue
		}
		name := ep.SeriesName
		if ep.EpisodeTitle != nil && strings.TrimSpace(*ep.EpisodeTitle) != "" {
			name += " · " + strings.TrimSpace(*ep.EpisodeTitle)
		} else if ep.EpisodeNumber != nil {
			name += fmt.Sprintf(" · ตอน %d", *ep.EpisodeNumber)
		}
		if needle != "" && !strings.Contains(strings.ToLower(name), needle) {
			continue
		}
		href := "/studio/film/" + ep.SeriesID + "/" + ep.ProjectID
		at := ep.UpdatedAt.UTC()
		if x := d.Export; x != nil && x.Status == "succeeded" && x.Key != "" {
			items = append(items, dto.OverviewItemDTO{ID: ep.ProjectID + ":export", Kind: "film_video", Title: name, Subtitle: fmt.Sprintf("ภาพยนตร์รวม %d คลิป", x.ClipCount), MediaType: "video", Href: href, CreatedAt: at})
			keys = append(keys, x.Key)
		}
		// Scenes are runs of shots; a cut starts the next scene (same rule as the studio).
		scene, shot := 0, 0
		for i, sh := range d.Shots {
			if i == 0 || sh.Transition == "cut" {
				scene, shot = scene+1, 0
			}
			shot++
			v := sh.Video
			if v == nil || v.Status != "succeeded" || v.ClipKey == "" {
				continue
			}
			items = append(items, dto.OverviewItemDTO{ID: ep.ProjectID + ":" + sh.ID, Kind: "film_clip", Title: name, Subtitle: fmt.Sprintf("ฉาก %d · ช็อต %d · %d วิ", scene, shot, sh.Seconds), MediaType: "video", Seconds: float64(sh.Seconds), Href: href, CreatedAt: at})
			keys = append(keys, v.ClipKey)
		}
	}
	return items, keys
}

// Dashboard counts what each creation menu made and shows a few recent results of each.
func (f *OverviewFacade) Dashboard(c context.Context, user string) (dto.OverviewDTO, error) {
	uid, e := uuid.Parse(user)
	if e != nil {
		return dto.OverviewDTO{}, ErrValidation
	}
	// The database is a network hop away, so the queries run side by side (a few at a time, to leave
	// connections for other requests) instead of one after another.
	c, cancel := context.WithCancel(c)
	defer cancel()
	var (
		wg      sync.WaitGroup
		once    sync.Once
		failure error
		sem     = make(chan struct{}, overviewQueryWorkers)
	)
	run := func(query func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if e := query(); e != nil {
				once.Do(func() { failure = e; cancel() })
			}
		}()
	}

	menus := []struct {
		key    string
		counts func(context.Context, uuid.UUID) ([]repo.OverviewStatusCount, error)
	}{{"image", f.repo.ImageCounts}, {"video", f.repo.VideoCounts}, {"film", f.repo.FilmCounts}, {"voice", f.repo.VoiceCounts}, {"marketplace", f.repo.ProductCounts}}
	counts := make([][]repo.OverviewStatusCount, len(menus))
	for i := range menus {
		run(func() (e error) { counts[i], e = menus[i].counts(c, uid); return e })
	}
	var shops int64
	var images, videos, chars, voices, products []repo.OverviewMedia
	var eps []repo.OverviewFilmEpisode
	run(func() (e error) { shops, e = f.repo.ShopCount(c, uid); return e })
	run(func() (e error) { images, e = f.repo.RecentImages(c, uid, overviewSamples); return e })
	run(func() (e error) { videos, e = f.repo.RecentVideos(c, uid, overviewSamples); return e })
	run(func() (e error) { eps, e = f.repo.RecentFilmEpisodes(c, uid, overviewSamples); return e })
	run(func() (e error) { chars, _, e = f.repo.FilmCharacters(c, uid, "", overviewSamples, 0); return e })
	run(func() (e error) { voices, _, e = f.repo.Voices(c, uid, "", overviewSamples, 0); return e })
	run(func() (e error) { products, _, e = f.repo.Products(c, uid, "", overviewSamples, 0); return e })
	wg.Wait()
	out := dto.OverviewDTO{Menus: []dto.OverviewMenuDTO{}}
	if failure != nil {
		return out, failure
	}
	for i, m := range menus {
		if m.key == "marketplace" {
			market := overviewProducts(counts[i])
			market.Extra = shops
			out.Menus = append(out.Menus, market)
			continue
		}
		out.Menus = append(out.Menus, overviewMenu(m.key, counts[i]))
	}

	// Samples of every menu are signed together, so the page waits for one batch of URLs.
	var all []dto.OverviewItemDTO
	var keys []string
	var spans [][2]int
	add := func(items []dto.OverviewItemDTO, k []string) {
		spans = append(spans, [2]int{len(all), len(all) + len(items)})
		all, keys = append(all, items...), append(keys, k...)
	}
	add(overviewItems(images, "image", "image", func(repo.OverviewMedia) string { return "/studio/images" }))
	add(overviewItems(videos, "video", "video", func(repo.OverviewMedia) string { return "/studio" }))
	films, filmKeys := overviewFilmVideos(eps, "")
	if len(films) > overviewSamples {
		films, filmKeys = films[:overviewSamples], filmKeys[:overviewSamples]
	}
	if missing := min(overviewSamples-len(films), len(chars)); missing > 0 {
		ci, ck := overviewItems(chars[:missing], "film_character", "image", overviewHrefFilm)
		films, filmKeys = append(films, ci...), append(filmKeys, ck...)
	}
	add(films, filmKeys)
	add(overviewItems(voices, "voice", "audio", func(repo.OverviewMedia) string { return "/studio/voice" }))
	add(overviewItems(products, "product", "image", overviewHrefProduct))

	f.sign(c, all, keys)
	for i, sp := range spans {
		out.Menus[i].Samples = append(out.Menus[i].Samples, all[sp[0]:sp[1]]...)
	}
	return out, nil
}

const (
	overviewPointDays   = 14
	overviewPointMonths = 12
	overviewPointYears  = 5
)

var thaiShortMonths = [...]string{"ม.ค.", "ก.พ.", "มี.ค.", "เม.ย.", "พ.ค.", "มิ.ย.", "ก.ค.", "ส.ค.", "ก.ย.", "ต.ค.", "พ.ย.", "ธ.ค."}

// overviewPointRange turns the requested range into its date_trunc unit and the ordered list
// of local period starts to plot (oldest first, ending in the current period).
func overviewPointRange(rangeStr string) (unit string, buckets []time.Time) {
	loc := utils.Location()
	now := time.Now().In(loc)
	switch rangeStr {
	case "month":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		for i := overviewPointMonths - 1; i >= 0; i-- {
			buckets = append(buckets, start.AddDate(0, -i, 0))
		}
		return "month", buckets
	case "year":
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		for i := overviewPointYears - 1; i >= 0; i-- {
			buckets = append(buckets, start.AddDate(-i, 0, 0))
		}
		return "year", buckets
	default:
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		for i := overviewPointDays - 1; i >= 0; i-- {
			buckets = append(buckets, start.AddDate(0, 0, -i))
		}
		return "day", buckets
	}
}

func overviewPointLayout(unit string) string {
	switch unit {
	case "month":
		return "2006-01"
	case "year":
		return "2006"
	default:
		return "2006-01-02"
	}
}

func overviewPointLabel(unit string, t time.Time) string {
	month := thaiShortMonths[int(t.Month())-1]
	switch unit {
	case "month":
		return fmt.Sprintf("%s %02d", month, (t.Year()+543)%100)
	case "year":
		return strconv.Itoa(t.Year() + 543)
	default:
		return fmt.Sprintf("%d %s", t.Day(), month)
	}
}

// buildPointUsage places each ledger row in its period, zero-fills the rest and totals the
// spend per menu. Net-negative periods (a refund outweighing charges) are dropped, so bars and
// totals never go below zero. It takes no clock, so it is unit-testable on its own.
func buildPointUsage(unit string, buckets []time.Time, rows []repo.PointUsageRow) dto.OverviewPointsDTO {
	layout := overviewPointLayout(unit)
	out := dto.OverviewPointsDTO{Range: unit, Buckets: make([]dto.OverviewPointBucketDTO, len(buckets)), ByMenu: []dto.OverviewPointMenuDTO{}}
	idx := make(map[string]int, len(buckets))
	for i, b := range buckets {
		out.Buckets[i] = dto.OverviewPointBucketDTO{Start: b, Label: overviewPointLabel(unit, b)}
		idx[b.Format(layout)] = i
	}
	total := map[string]int64{}
	for _, r := range rows {
		i, ok := idx[r.Bucket.Format(layout)]
		if !ok || r.Amount <= 0 {
			continue
		}
		switch r.Menu {
		case "image":
			out.Buckets[i].Image += r.Amount
		case "video":
			out.Buckets[i].Video += r.Amount
		case "film":
			out.Buckets[i].Film += r.Amount
		case "voice":
			out.Buckets[i].Voice += r.Amount
		default:
			continue
		}
		total[r.Menu] += r.Amount
		out.Total += r.Amount
	}
	for _, k := range []string{"image", "video", "film", "voice"} {
		out.ByMenu = append(out.ByMenu, dto.OverviewPointMenuDTO{Key: k, Points: total[k]})
	}
	sort.SliceStable(out.ByMenu, func(i, j int) bool { return out.ByMenu[i].Points > out.ByMenu[j].Points })
	return out
}

// PointUsage builds the point-usage chart: net points each menu spent per period over the range.
func (f *OverviewFacade) PointUsage(c context.Context, user, rangeStr string) (dto.OverviewPointsDTO, error) {
	uid, e := uuid.Parse(user)
	if e != nil {
		return dto.OverviewPointsDTO{}, ErrValidation
	}
	unit, buckets := overviewPointRange(rangeStr)
	rows, e := f.repo.PointUsage(c, uid, unit, utils.Location().String(), buckets[0])
	if e != nil {
		return dto.OverviewPointsDTO{}, e
	}
	return buildPointUsage(unit, buckets, rows), nil
}

const overviewFailedLimit = 50

var overviewFailedFallback = map[string]string{"image": "ภาพ", "video": "วิดีโอ", "film": "ภาพยนตร์"}

// overviewReason keeps a failure message to one short readable line.
func overviewReason(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 160 {
		return s
	}
	return string([]rune(s)[:159]) + "…"
}

// Friendly Thai text for the failure codes stored on image/video jobs; unknown codes fall through
// to the status-based wording so the modal never shows a bare machine code.
var overviewFailureCodeTH = map[string]string{
	"SUBMISSION_INTERRUPTED": "ยืนยันการส่งงานไม่ได้ อาจถูกคิดค่าบริการแล้ว อย่าส่งซ้ำ",
	"SUBMISSION_UNCERTAIN":   "ยืนยันผลการส่งงานไม่ได้",
	"WORKER_INTERRUPTED":     "ระบบประมวลผลหยุดกลางคัน",
	"PROVIDER_TIMEOUT":       "ผู้ให้บริการตอบกลับช้าเกินกำหนด",
	"PROVIDER_ERROR":         "ผู้ให้บริการเกิดข้อผิดพลาด",
	"GENERATION_FAILED":      "สร้างไม่สำเร็จ กรุณาตรวจคำอธิบายแล้วลองใหม่",
	"GENERATION_UNCERTAIN":   "ยังยืนยันผลการสร้างไม่ได้",
	"INSUFFICIENT_POINTS":    "พอยต์ไม่เพียงพอ",
}

// What each film job makes, so a failed film job reads as the step that failed even though the
// descriptive message lives in the episode document, not the job row.
var overviewFilmKindTH = map[string]string{
	"element_image": "การสร้างภาพองค์ประกอบ",
	"shot_video":    "การสร้างวิดีโอช็อต",
	"export":        "การรวมไฟล์ภาพยนตร์",
	"plan":          "การเขียนบทด้วย AI",
	"shot_redub":    "การพากย์เสียง",
	"series_export": "การรวมทุกตอนเป็นวิดีโอเดียว",
}

// overviewFailedReason always returns a human Thai reason: the stored message when there is one,
// otherwise the failure code or the job's step and status. It never surfaces internal error text.
func overviewFailedReason(menu, kind, status, message, code string) string {
	if m := strings.TrimSpace(message); m != "" {
		return overviewReason(m)
	}
	if menu == "film" {
		noun := overviewFilmKindTH[kind]
		if noun == "" {
			noun = "งานภาพยนตร์"
		}
		if status == "cancelled" {
			return "ยกเลิก" + noun
		}
		return noun + "ไม่สำเร็จ"
	}
	if th, ok := overviewFailureCodeTH[code]; ok {
		return th
	}
	switch status {
	case "cancelled":
		return "ยกเลิกงานนี้แล้ว"
	case "needs_attention":
		return "ค้างระหว่างดำเนินการ ต้องตรวจสอบ"
	default:
		return "สร้างไม่สำเร็จ กรุณาลองใหม่"
	}
}

// Failed lists the user's most recent unfinished work across menus, so the dashboard can show
// exactly which jobs did not finish and link each back to the menu that made it.
func (f *OverviewFacade) Failed(c context.Context, user string, limit int) (dto.OverviewFailedDTO, error) {
	uid, e := uuid.Parse(user)
	if e != nil {
		return dto.OverviewFailedDTO{}, ErrValidation
	}
	if limit < 1 || limit > overviewFailedLimit {
		limit = overviewFailedLimit
	}
	rows, e := f.repo.FailedJobs(c, uid, limit)
	if e != nil {
		return dto.OverviewFailedDTO{}, e
	}
	out := dto.OverviewFailedDTO{Items: make([]dto.OverviewFailedItemDTO, 0, len(rows))}
	for _, r := range rows {
		title := overviewTitle(strings.TrimSpace(r.Title))
		if title == "" {
			title = overviewFailedFallback[r.Menu]
		}
		reason := overviewFailedReason(r.Menu, r.Kind, r.Status, r.Message, r.Code)
		out.Items = append(out.Items, dto.OverviewFailedItemDTO{ID: r.ID, Menu: r.Menu, Title: title, Reason: reason, Href: r.Href, CreatedAt: r.CreatedAt.UTC()})
	}
	return out, nil
}

// Library lists one kind of work from the menus that keep it outside the asset library.
func (f *OverviewFacade) Library(c context.Context, user, kind, search string, page, limit int) (dto.OverviewLibraryDTO, error) {
	uid, e := uuid.Parse(user)
	search = strings.TrimSpace(search)
	if e != nil || !overviewLibraryKinds[kind] || utf8.RuneCountInString(search) > 200 {
		return dto.OverviewLibraryDTO{}, ErrValidation
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > overviewMaxLimit {
		limit = 20
	}
	offset := (page - 1) * limit
	out := dto.OverviewLibraryDTO{Items: []dto.OverviewItemDTO{}, Page: page, Limit: limit}
	var keys []string
	switch kind {
	case "film_character":
		rows, n, e := f.repo.FilmCharacters(c, uid, search, limit, offset)
		if e != nil {
			return out, e
		}
		out.Items, keys = overviewItems(rows, kind, "image", overviewHrefFilm)
		out.Total = n
	case "film_video":
		eps, e := f.repo.FilmEpisodes(c, uid)
		if e != nil {
			return out, e
		}
		items, all := overviewFilmVideos(eps, search)
		out.Total = int64(len(items))
		if offset < len(items) {
			end := min(offset+limit, len(items))
			out.Items, keys = items[offset:end], all[offset:end]
		}
	case "voice":
		rows, n, e := f.repo.Voices(c, uid, search, limit, offset)
		if e != nil {
			return out, e
		}
		out.Items, keys = overviewItems(rows, kind, "audio", func(repo.OverviewMedia) string { return "/studio/voice" })
		out.Total = n
	case "product":
		rows, n, e := f.repo.Products(c, uid, search, limit, offset)
		if e != nil {
			return out, e
		}
		out.Items, keys = overviewItems(rows, kind, "image", overviewHrefProduct)
		out.Total = n
	}
	f.sign(c, out.Items, keys)
	return out, nil
}
