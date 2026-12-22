package repositories

import (
	"context"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ShowcaseRow is the minimum the landing page needs; it never carries prompts,
// user identifiers or share tokens.
type ShowcaseRow struct {
	ID              uuid.UUID
	Title           string
	Slot            string
	Subtitle        *string
	AspectRatio     string
	DurationSeconds int
	OutputMediaKey  string
	OutputThumbKey  *string
	OutputMediaType *string
	// Film-menu shot items: the episode document and shot id. The facade reads the shot's
	// clip key and length from the document; the Output* fields above are empty for them.
	FilmShotID   *string
	FilmDocument []byte
}

// showcaseServable is when an item may be shown publicly. A job needs its owner's consent:
// the owner curated it (an admin picking their own work) or keeps an active share link. A film
// shot must be curated by its episode's owner. An uploaded file is the admin's own.
const showcaseServable = `(si.job_id IS NOT NULL
			AND j.deleted_at IS NULL AND j.status = ? AND j.output_media_key IS NOT NULL
			AND (j.user_id = si.created_by OR EXISTS (SELECT 1 FROM video_shares vs
				WHERE vs.job_id = j.id AND vs.user_id = j.user_id AND vs.revoked_at IS NULL)))
		OR (si.film_project_id IS NOT NULL
			AND dp.deleted_at IS NULL AND fe.project_id IS NOT NULL AND fe.user_id = si.created_by)
		OR (si.media_key IS NOT NULL)`

type ShowcaseRepository interface {
	// ListPublic returns active items whose job succeeded, is not deleted, has a
	// stored output and still has an active share link chosen by its owner, plus
	// film-menu shot items whose episode is not deleted and was curated by its owner.
	ListPublic(ctx context.Context, limit int) ([]ShowcaseRow, error)
}

type showcaseRepository struct{ db *gorm.DB }

func NewShowcaseRepository(db *gorm.DB) ShowcaseRepository {
	return &showcaseRepository{db: db}
}

func (r *showcaseRepository) ListPublic(ctx context.Context, limit int) ([]ShowcaseRow, error) {
	var rows []ShowcaseRow
	err := r.db.WithContext(ctx).
		Table("showcase_items AS si").
		Select(`si.id, si.title, si.slot, si.subtitle,
			COALESCE(j.aspect_ratio, ds.aspect_ratio, si.aspect_ratio, '') AS aspect_ratio,
			COALESCE(j.duration_seconds, si.duration_seconds, 0) AS duration_seconds,
			COALESCE(j.output_media_key, si.media_key, '') AS output_media_key, j.output_thumb_key,
			COALESCE(j.output_media_type, si.media_type) AS output_media_type,
			si.film_shot_id, fe.document AS film_document`).
		Joins("LEFT JOIN video_generation_jobs j ON j.id = si.job_id").
		Joins("LEFT JOIN director_projects dp ON dp.id = si.film_project_id").
		Joins("LEFT JOIN director_series ds ON ds.id = dp.series_id").
		Joins("LEFT JOIN film_episodes fe ON fe.project_id = si.film_project_id").
		Where("si.is_active").
		Where(showcaseServable, models.JobStatusSucceeded).
		Order("si.slot ASC, si.sort_order ASC, si.created_at DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, wrapErr("list showcase", err)
	}
	return rows, nil
}
