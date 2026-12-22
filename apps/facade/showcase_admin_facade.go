package facade

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
	"github.com/google/uuid"
)

const (
	// ShowcaseUploadMaxBytes fits the API body limit (55 MiB) with multipart overhead.
	ShowcaseUploadMaxBytes = 50 << 20
	showcaseTitleMax       = 80
	showcaseSubtitleMax    = 60
	showcaseVideoMaxSecs   = 120
	showcaseSourcesMax     = 48
)

// showcaseSlotMedia is what each landing-page section shows: clips in the reel and the AI-editor
// demo, a still for the character and the product sections.
var showcaseSlotMedia = map[string]string{"reel": "video", "editor": "video", "character": "image", "product": "image"}

var showcaseRatios = map[string]bool{"16:9": true, "9:16": true, "1:1": true, "4:3": true, "3:4": true, "21:9": true}

// ShowcaseAdminError is a refusal shown to the admin as is.
type ShowcaseAdminError struct {
	Status  int
	Code    string
	Message string
}

func (e *ShowcaseAdminError) Error() string { return e.Code + ": " + e.Message }

func showcaseInvalid(message string) error {
	return &ShowcaseAdminError{Status: 422, Code: "VALIDATION_ERROR", Message: message}
}

var (
	errShowcaseNotFound = &ShowcaseAdminError{Status: 404, Code: "NOT_FOUND", Message: "ไม่พบรายการนี้"}
	errShowcaseForbid   = &ShowcaseAdminError{Status: 403, Code: "FORBIDDEN", Message: "เมนูนี้สำหรับผู้ดูแลระบบเท่านั้น"}
)

type showcaseAdminStorage interface {
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
	Upload(ctx context.Context, key string, data []byte, kind string) error
}

type showcaseUsers interface {
	UserByID(ctx context.Context, id string) (*models.User, error)
}

// ShowcaseAdminFacade lets admins curate the public landing page (หน้า Home).
type ShowcaseAdminFacade struct {
	repo         repo.ShowcaseAdminRepository
	users        showcaseUsers
	storage      showcaseAdminStorage
	public       ShowcaseFacade
	filmEpisodes func(context.Context, uuid.UUID) ([]repo.OverviewFilmEpisode, error)
}

func NewShowcaseAdminFacade(r repo.ShowcaseAdminRepository, users showcaseUsers, storage showcaseAdminStorage, public ShowcaseFacade, filmEpisodes func(context.Context, uuid.UUID) ([]repo.OverviewFilmEpisode, error)) *ShowcaseAdminFacade {
	return &ShowcaseAdminFacade{repo: r, users: users, storage: storage, public: public, filmEpisodes: filmEpisodes}
}

// RequireAdmin reads the role from the database on every call, so a demoted admin loses the menu
// at once (the session token carries no role).
func (f *ShowcaseAdminFacade) RequireAdmin(ctx context.Context, user string) error {
	u, err := f.users.UserByID(ctx, user)
	if err != nil || u == nil || u.Role != "admin" {
		return errShowcaseForbid
	}
	return nil
}

func (f *ShowcaseAdminFacade) changed() {
	if f.public != nil {
		f.public.Invalidate()
	}
}

func (f *ShowcaseAdminFacade) sign(ctx context.Context, key string) *string {
	if key == "" || isProviderURL(key) {
		return nil
	}
	u, _, err := f.storage.SignedURL(ctx, key, signedURLTTL)
	if err != nil {
		log.Printf("[showcase-admin] sign %s: %v", key, err)
		return nil
	}
	return &u
}

func showcaseMediaType(mediaType *string) string {
	if mediaType != nil && strings.HasPrefix(*mediaType, "image") {
		return "image"
	}
	return "video"
}

func (f *ShowcaseAdminFacade) List(ctx context.Context) (dto.ShowcaseAdminListDTO, error) {
	rows, err := f.repo.ListAll(ctx)
	if err != nil {
		return dto.ShowcaseAdminListDTO{}, err
	}
	out := dto.ShowcaseAdminListDTO{Items: make([]dto.ShowcaseAdminItemDTO, 0, len(rows))}
	for _, row := range rows {
		item := dto.ShowcaseAdminItemDTO{ID: row.ID.String(), Title: row.Title, Subtitle: row.Subtitle, Slot: row.Slot,
			SortOrder: row.SortOrder, IsActive: row.IsActive, Servable: row.Servable, MediaType: showcaseMediaType(row.OutputMediaType),
			AspectRatio: row.AspectRatio, Duration: row.DurationSeconds, CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339)}
		key := row.OutputMediaKey
		switch {
		case row.FilmShotID != nil:
			item.Source, item.MediaType = "film_clip", "video"
			clip, seconds, ok := showcaseFilmClip(row.FilmDocument, *row.FilmShotID)
			key, item.Duration = clip, seconds
			if !ok {
				item.Servable = false
			}
		case row.MediaKey != nil:
			item.Source = "upload"
		default:
			item.Source = "job"
			if row.OutputThumbKey != nil {
				item.ThumbnailURL = f.sign(ctx, *row.OutputThumbKey)
			}
		}
		item.MediaURL = f.sign(ctx, key)
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// Sources lists the admin's own finished works of one kind: video, image or film_clip.
func (f *ShowcaseAdminFacade) Sources(ctx context.Context, user, kind, search string, page, limit int) (dto.ShowcaseSourcesDTO, error) {
	uid, err := uuid.Parse(user)
	search = strings.TrimSpace(search)
	if err != nil || utf8.RuneCountInString(search) > 100 {
		return dto.ShowcaseSourcesDTO{}, showcaseInvalid("คำค้นยาวเกินไป")
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > showcaseSourcesMax {
		limit = 24
	}
	offset := (page - 1) * limit
	out := dto.ShowcaseSourcesDTO{Items: []dto.ShowcaseSourceDTO{}, Page: page, Limit: limit}
	switch kind {
	case "video", "image":
		rows, total, err := f.repo.OwnJobs(ctx, uid, kind == "image", search, limit, offset)
		if err != nil {
			return out, err
		}
		out.Total = total
		for _, row := range rows {
			item := dto.ShowcaseSourceDTO{ID: row.ID.String(), Kind: "job", Title: overviewTitle(row.Prompt), MediaType: kind,
				AspectRatio: row.AspectRatio, Duration: row.DurationSeconds, Showcased: row.Showcased, CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339)}
			item.MediaURL = f.sign(ctx, row.OutputMediaKey)
			if row.OutputThumbKey != nil {
				item.ThumbnailURL = f.sign(ctx, *row.OutputThumbKey)
			}
			out.Items = append(out.Items, item)
		}
	case "film_clip":
		if f.filmEpisodes == nil {
			return out, nil
		}
		eps, err := f.filmEpisodes(ctx, uid)
		if err != nil {
			return out, err
		}
		showcased, err := f.repo.ShowcasedFilmShots(ctx)
		if err != nil {
			return out, err
		}
		items, keys := overviewFilmVideos(eps, search)
		var clips []dto.ShowcaseSourceDTO
		var clipKeys []string
		for i, it := range items {
			if it.Kind != "film_clip" {
				continue
			}
			clips = append(clips, dto.ShowcaseSourceDTO{ID: it.ID, Kind: "film_clip", Title: it.Title, Subtitle: it.Subtitle, MediaType: "video",
				Duration: int(it.Seconds), Showcased: showcased[it.ID], CreatedAt: it.CreatedAt.Format(time.RFC3339)})
			clipKeys = append(clipKeys, keys[i])
		}
		out.Total = int64(len(clips))
		if offset < len(clips) {
			end := min(offset+limit, len(clips))
			for i := offset; i < end; i++ {
				clips[i].MediaURL = f.sign(ctx, clipKeys[i])
				out.Items = append(out.Items, clips[i])
			}
		}
	default:
		return out, showcaseInvalid("ประเภทผลงานไม่ถูกต้อง")
	}
	return out, nil
}

// showcaseText checks a title and an optional subtitle; an empty subtitle is stored as none.
func showcaseText(title string, subtitle *string) (string, *string, error) {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || utf8.RuneCountInString(title) > showcaseTitleMax {
		return "", nil, showcaseInvalid(fmt.Sprintf("กรุณาใส่ชื่อ ไม่เกิน %d ตัวอักษร", showcaseTitleMax))
	}
	if subtitle == nil {
		return title, nil, nil
	}
	sub := strings.Join(strings.Fields(*subtitle), " ")
	if utf8.RuneCountInString(sub) > showcaseSubtitleMax {
		return "", nil, showcaseInvalid(fmt.Sprintf("คำอธิบายสั้นยาวได้ไม่เกิน %d ตัวอักษร", showcaseSubtitleMax))
	}
	if sub == "" {
		return title, nil, nil
	}
	return title, &sub, nil
}

func showcaseSlotFor(slot, mediaType string) error {
	want, ok := showcaseSlotMedia[slot]
	if !ok {
		return showcaseInvalid("ส่วนของหน้า Home ไม่ถูกต้อง")
	}
	if want != mediaType {
		if want == "image" {
			return showcaseInvalid("ส่วนนี้ใช้ภาพนิ่งเท่านั้น")
		}
		return showcaseInvalid("ส่วนนี้ใช้วิดีโอเท่านั้น")
	}
	return nil
}

func (f *ShowcaseAdminFacade) create(ctx context.Context, item *models.ShowcaseItem) (dto.ShowcaseAdminItemDTO, error) {
	order, err := f.repo.NextSortOrder(ctx, item.Slot)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	item.SortOrder, item.IsActive = order, true
	if item.ID == uuid.Nil {
		item.ID = uuid.New()
	}
	if err := f.repo.Create(ctx, item); err != nil {
		if errors.Is(err, repo.ErrConflict) {
			return dto.ShowcaseAdminItemDTO{}, &ShowcaseAdminError{Status: 409, Code: "ALREADY_SHOWCASED", Message: "ผลงานนี้อยู่บนหน้า Home แล้ว"}
		}
		return dto.ShowcaseAdminItemDTO{}, err
	}
	f.changed()
	return f.item(ctx, item.ID)
}

func (f *ShowcaseAdminFacade) item(ctx context.Context, id uuid.UUID) (dto.ShowcaseAdminItemDTO, error) {
	list, err := f.List(ctx)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	for _, it := range list.Items {
		if it.ID == id.String() {
			return it, nil
		}
	}
	return dto.ShowcaseAdminItemDTO{}, errShowcaseNotFound
}

// Add puts one of the admin's own finished jobs or film shot clips on the landing page.
func (f *ShowcaseAdminFacade) Add(ctx context.Context, user string, in req.ShowcaseAddRequest) (dto.ShowcaseAdminItemDTO, error) {
	uid, err := uuid.Parse(user)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, errShowcaseForbid
	}
	title, subtitle, err := showcaseText(in.Title, in.Subtitle)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	item := &models.ShowcaseItem{Title: title, Subtitle: subtitle, Slot: in.Slot, CreatedBy: &uid}
	switch in.SourceKind {
	case "job":
		jobID, err := uuid.Parse(in.SourceID)
		if err != nil {
			return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ไม่พบผลงานนี้")
		}
		job, err := f.repo.OwnJob(ctx, uid, jobID)
		if errors.Is(err, repo.ErrNotFound) {
			return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ไม่พบผลงานนี้ หรือยังสร้างไม่เสร็จ")
		} else if err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		if err := showcaseSlotFor(in.Slot, showcaseMediaType(job.OutputMediaType)); err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		item.JobID = &jobID
	case "film_clip":
		project, shot, ok := strings.Cut(in.SourceID, ":")
		projectID, err := uuid.Parse(project)
		if !ok || err != nil || shot == "" || len(shot) > 100 {
			return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ไม่พบช็อตนี้")
		}
		if err := showcaseSlotFor(in.Slot, "video"); err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		doc, _, err := f.repo.OwnFilmEpisode(ctx, uid, projectID)
		if errors.Is(err, repo.ErrNotFound) {
			return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ไม่พบตอนนี้ในเมนูภาพยนตร์ของคุณ")
		} else if err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		if _, _, ok := showcaseFilmClip(doc, shot); !ok {
			return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ช็อตนี้ยังไม่มีคลิปที่สร้างเสร็จ")
		}
		item.FilmProjectID, item.FilmShotID = &projectID, &shot
	default:
		return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ประเภทผลงานไม่ถูกต้อง")
	}
	return f.create(ctx, item)
}

// showcaseUploadKind accepts MP4/WebM clips and PNG/JPEG/WebP stills, judged by the bytes.
func showcaseUploadKind(data []byte) (mediaType, mime, ext string) {
	switch mime = http.DetectContentType(data); mime {
	case "video/mp4":
		return "video", mime, ".mp4"
	case "video/webm":
		return "video", mime, ".webm"
	case "image/png":
		return "image", mime, ".png"
	case "image/jpeg":
		return "image", mime, ".jpg"
	case "image/webp":
		return "image", mime, ".webp"
	}
	return "", "", ""
}

// Upload stores a new file and puts it on the landing page. The browser reads the ratio and
// length from the file it shows the admin; both are only used for layout, so they are checked
// against the known ratios and a sane length rather than probed.
func (f *ShowcaseAdminFacade) Upload(ctx context.Context, user, slot, title string, subtitle *string, ratio string, seconds int, data []byte) (dto.ShowcaseAdminItemDTO, error) {
	uid, err := uuid.Parse(user)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, errShowcaseForbid
	}
	title, subtitle, err = showcaseText(title, subtitle)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	if len(data) == 0 || len(data) > ShowcaseUploadMaxBytes {
		return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("ไฟล์ต้องไม่ว่างและไม่เกิน 50 MB")
	}
	mediaType, mime, ext := showcaseUploadKind(data)
	if mediaType == "" {
		return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("รองรับวิดีโอ MP4/WebM หรือภาพ PNG/JPEG/WebP เท่านั้น")
	}
	if err := showcaseSlotFor(slot, mediaType); err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	if !showcaseRatios[ratio] {
		return dto.ShowcaseAdminItemDTO{}, showcaseInvalid("สัดส่วนภาพไม่ถูกต้อง")
	}
	if mediaType == "image" {
		seconds = 0
	} else if seconds < 1 || seconds > showcaseVideoMaxSecs {
		return dto.ShowcaseAdminItemDTO{}, showcaseInvalid(fmt.Sprintf("วิดีโอต้องยาว 1–%d วินาที", showcaseVideoMaxSecs))
	}
	id := uuid.New()
	key := "showcase/" + id.String() + ext
	if err := f.storage.Upload(ctx, key, data, mime); err != nil {
		return dto.ShowcaseAdminItemDTO{}, fmt.Errorf("upload showcase: %w", err)
	}
	item := &models.ShowcaseItem{ID: id, Title: title, Subtitle: subtitle, Slot: slot, CreatedBy: &uid,
		MediaKey: &key, MediaType: &mediaType, AspectRatio: &ratio, DurationSeconds: &seconds}
	return f.create(ctx, item)
}

func (f *ShowcaseAdminFacade) Update(ctx context.Context, id string, in req.ShowcaseUpdateRequest) (dto.ShowcaseAdminItemDTO, error) {
	itemID, err := uuid.Parse(id)
	if err != nil {
		return dto.ShowcaseAdminItemDTO{}, errShowcaseNotFound
	}
	current, err := f.repo.Find(ctx, itemID)
	if errors.Is(err, repo.ErrNotFound) {
		return dto.ShowcaseAdminItemDTO{}, errShowcaseNotFound
	} else if err != nil {
		return dto.ShowcaseAdminItemDTO{}, err
	}
	fields := map[string]any{}
	if in.Title != nil || in.Subtitle != nil {
		title, subtitle := current.Title, current.Subtitle
		if in.Title != nil {
			title = *in.Title
		}
		if in.Subtitle != nil {
			subtitle = in.Subtitle
		}
		title, subtitle, err = showcaseText(title, subtitle)
		if err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		fields["title"], fields["subtitle"] = title, subtitle
	}
	if in.Slot != nil && *in.Slot != current.Slot {
		if err := showcaseSlotFor(*in.Slot, showcaseSlotMedia[current.Slot]); err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		order, err := f.repo.NextSortOrder(ctx, *in.Slot)
		if err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		fields["slot"], fields["sort_order"] = *in.Slot, order
	}
	if in.IsActive != nil {
		fields["is_active"] = *in.IsActive
	}
	if len(fields) > 0 {
		if err := f.repo.Update(ctx, itemID, fields); err != nil {
			return dto.ShowcaseAdminItemDTO{}, err
		}
		f.changed()
	}
	return f.item(ctx, itemID)
}

// Delete takes the item off the landing page. The source work is untouched; an uploaded file
// stays in storage (it is small and the removal cannot be undone otherwise).
func (f *ShowcaseAdminFacade) Delete(ctx context.Context, id string) error {
	itemID, err := uuid.Parse(id)
	if err != nil {
		return errShowcaseNotFound
	}
	if err := f.repo.Delete(ctx, itemID); errors.Is(err, repo.ErrNotFound) {
		return errShowcaseNotFound
	} else if err != nil {
		return err
	}
	f.changed()
	return nil
}

func (f *ShowcaseAdminFacade) Reorder(ctx context.Context, in req.ShowcaseReorderRequest) (dto.ShowcaseAdminListDTO, error) {
	if _, ok := showcaseSlotMedia[in.Slot]; !ok {
		return dto.ShowcaseAdminListDTO{}, showcaseInvalid("ส่วนของหน้า Home ไม่ถูกต้อง")
	}
	if len(in.IDs) == 0 || len(in.IDs) > 100 {
		return dto.ShowcaseAdminListDTO{}, showcaseInvalid("ลำดับไม่ถูกต้อง")
	}
	ids := make([]uuid.UUID, 0, len(in.IDs))
	for _, raw := range in.IDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			return dto.ShowcaseAdminListDTO{}, showcaseInvalid("ลำดับไม่ถูกต้อง")
		}
		ids = append(ids, id)
	}
	if err := f.repo.Reorder(ctx, in.Slot, ids); err != nil {
		return dto.ShowcaseAdminListDTO{}, err
	}
	f.changed()
	return f.List(ctx)
}
