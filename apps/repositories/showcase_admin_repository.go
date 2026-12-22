package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// ShowcaseAdminRow is one landing-page item as the admin menu lists it: every item, shown on
// the page or not, with what its source currently resolves to.
type ShowcaseAdminRow struct {
	ShowcaseRow
	SortOrder     int
	IsActive      bool
	JobID         *uuid.UUID
	FilmProjectID *uuid.UUID
	MediaKey      *string
	// Servable is false when the source can no longer be shown (deleted, unshared, not finished).
	Servable  bool
	CreatedAt time.Time
}

// ShowcaseJobSource is a finished job of the admin that can be put on the landing page.
type ShowcaseJobSource struct {
	ID              uuid.UUID
	Prompt          string
	AspectRatio     string
	DurationSeconds int
	OutputMediaKey  string
	OutputThumbKey  *string
	OutputMediaType *string
	CreatedAt       time.Time
	Showcased       bool
}

// ShowcaseAdminRepository backs the admin menu that curates the landing page.
type ShowcaseAdminRepository interface {
	ListAll(ctx context.Context) ([]ShowcaseAdminRow, error)
	Find(ctx context.Context, id uuid.UUID) (*models.ShowcaseItem, error)
	Create(ctx context.Context, item *models.ShowcaseItem) error
	Update(ctx context.Context, id uuid.UUID, fields map[string]any) error
	Delete(ctx context.Context, id uuid.UUID) error
	// Reorder sets sort_order to each id's position; ids outside the slot are ignored.
	Reorder(ctx context.Context, slot string, ids []uuid.UUID) error
	NextSortOrder(ctx context.Context, slot string) (int, error)
	// OwnJobs lists the user's finished jobs of one media type (image, or anything else = video).
	OwnJobs(ctx context.Context, user uuid.UUID, image bool, search string, limit, offset int) ([]ShowcaseJobSource, int64, error)
	OwnJob(ctx context.Context, user, job uuid.UUID) (*ShowcaseJobSource, error)
	// OwnFilmEpisode returns the episode document when the user owns the (not deleted) episode.
	OwnFilmEpisode(ctx context.Context, user, project uuid.UUID) ([]byte, string, error)
	ShowcasedFilmShots(ctx context.Context) (map[string]bool, error)
}

func NewShowcaseAdminRepository(db *gorm.DB) ShowcaseAdminRepository {
	return &showcaseRepository{db: db}
}

func (r *showcaseRepository) ListAll(ctx context.Context) ([]ShowcaseAdminRow, error) {
	var rows []ShowcaseAdminRow
	err := r.db.WithContext(ctx).
		Table("showcase_items AS si").
		Select(`si.id, si.title, si.slot, si.subtitle, si.sort_order, si.is_active, si.created_at,
			si.job_id, si.film_project_id, si.media_key,
			COALESCE(j.aspect_ratio, ds.aspect_ratio, si.aspect_ratio, '') AS aspect_ratio,
			COALESCE(j.duration_seconds, si.duration_seconds, 0) AS duration_seconds,
			COALESCE(j.output_media_key, si.media_key, '') AS output_media_key, j.output_thumb_key,
			COALESCE(j.output_media_type, si.media_type) AS output_media_type,
			si.film_shot_id, fe.document AS film_document,
			(`+showcaseServable+`) AS servable`, models.JobStatusSucceeded).
		Joins("LEFT JOIN video_generation_jobs j ON j.id = si.job_id").
		Joins("LEFT JOIN director_projects dp ON dp.id = si.film_project_id").
		Joins("LEFT JOIN director_series ds ON ds.id = dp.series_id").
		Joins("LEFT JOIN film_episodes fe ON fe.project_id = si.film_project_id").
		Order("si.slot ASC, si.sort_order ASC, si.created_at DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, wrapErr("list showcase admin", err)
	}
	return rows, nil
}

func (r *showcaseRepository) Find(ctx context.Context, id uuid.UUID) (*models.ShowcaseItem, error) {
	var item models.ShowcaseItem
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&item).Error; err != nil {
		return nil, wrapErr("find showcase", err)
	}
	return &item, nil
}

func (r *showcaseRepository) Create(ctx context.Context, item *models.ShowcaseItem) error {
	return showcaseWriteErr("create showcase", r.db.WithContext(ctx).Create(item).Error)
}

func (r *showcaseRepository) Update(ctx context.Context, id uuid.UUID, fields map[string]any) error {
	fields["updated_at"] = time.Now()
	res := r.db.WithContext(ctx).Model(&models.ShowcaseItem{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return showcaseWriteErr("update showcase", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *showcaseRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Where("id = ?", id).Delete(&models.ShowcaseItem{})
	if res.Error != nil {
		return wrapErr("delete showcase", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *showcaseRepository) Reorder(ctx context.Context, slot string, ids []uuid.UUID) error {
	return wrapErr("reorder showcase", r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for i, id := range ids {
			if err := tx.Model(&models.ShowcaseItem{}).Where("id = ? AND slot = ?", id, slot).
				Updates(map[string]any{"sort_order": i, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *showcaseRepository) NextSortOrder(ctx context.Context, slot string) (int, error) {
	var next int
	err := r.db.WithContext(ctx).Raw(`SELECT COALESCE(MAX(sort_order) + 1, 0) FROM showcase_items WHERE slot = ?`, slot).Scan(&next).Error
	return next, wrapErr("showcase next order", err)
}

const showcaseOwnJobs = `FROM video_generation_jobs j
WHERE j.user_id = ? AND j.deleted_at IS NULL AND j.status = ? AND j.output_media_key IS NOT NULL
  AND j.output_media_key NOT LIKE 'http%'`

func (r *showcaseRepository) OwnJobs(ctx context.Context, user uuid.UUID, image bool, search string, limit, offset int) ([]ShowcaseJobSource, int64, error) {
	where := showcaseOwnJobs + ` AND (COALESCE(j.output_media_type, '') = 'image') = ? AND (? = '' OR j.prompt ILIKE ?)`
	like := "%" + search + "%"
	args := []any{user, models.JobStatusSucceeded, image, search, like}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) `+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, wrapErr("count showcase jobs", err)
	}
	var rows []ShowcaseJobSource
	err := r.db.WithContext(ctx).Raw(`SELECT j.id, j.prompt, j.aspect_ratio, j.duration_seconds, j.output_media_key,
  j.output_thumb_key, j.output_media_type, j.created_at,
  EXISTS (SELECT 1 FROM showcase_items si WHERE si.job_id = j.id) AS showcased `+where+`
ORDER BY j.created_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...).Scan(&rows).Error
	return rows, total, wrapErr("list showcase jobs", err)
}

func (r *showcaseRepository) OwnJob(ctx context.Context, user, job uuid.UUID) (*ShowcaseJobSource, error) {
	var rows []ShowcaseJobSource
	err := r.db.WithContext(ctx).Raw(`SELECT j.id, j.prompt, j.aspect_ratio, j.duration_seconds, j.output_media_key,
  j.output_thumb_key, j.output_media_type, j.created_at, false AS showcased `+showcaseOwnJobs+` AND j.id = ?`,
		user, models.JobStatusSucceeded, job).Scan(&rows).Error
	if err != nil {
		return nil, wrapErr("find showcase job", err)
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (r *showcaseRepository) OwnFilmEpisode(ctx context.Context, user, project uuid.UUID) ([]byte, string, error) {
	var rows []struct {
		Document    []byte
		AspectRatio string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT f.document, s.aspect_ratio FROM film_episodes f
JOIN director_projects p ON p.id = f.project_id AND p.deleted_at IS NULL
JOIN director_series s ON s.id = p.series_id AND s.deleted_at IS NULL
WHERE f.project_id = ? AND f.user_id = ?`, project, user).Scan(&rows).Error
	if err != nil {
		return nil, "", wrapErr("find showcase film", err)
	}
	if len(rows) == 0 {
		return nil, "", ErrNotFound
	}
	return rows[0].Document, rows[0].AspectRatio, nil
}

func (r *showcaseRepository) ShowcasedFilmShots(ctx context.Context) (map[string]bool, error) {
	var rows []struct {
		FilmProjectID uuid.UUID
		FilmShotID    string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT film_project_id, film_shot_id FROM showcase_items WHERE film_project_id IS NOT NULL`).Scan(&rows).Error
	if err != nil {
		return nil, wrapErr("showcased film shots", err)
	}
	out := make(map[string]bool, len(rows))
	for _, row := range rows {
		out[row.FilmProjectID.String()+":"+row.FilmShotID] = true
	}
	return out, nil
}

// showcaseWriteErr turns a unique-index hit (the same job or shot twice) into ErrConflict.
func showcaseWriteErr(op string, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" || errors.Is(err, gorm.ErrDuplicatedKey) {
		return ErrConflict
	}
	return wrapErr(op, err)
}
