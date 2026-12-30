package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// OverviewMenuCount is how many rows of one menu are in one status, and when the newest was made.
// Marketplace shops are counted under the menu "shops".
type OverviewMenuCount struct {
	Menu   string
	Status string
	N      int64
	LastAt *time.Time
}

// MenuCounts is ImageCounts … ShopCount in one round trip; the rules for what counts are the same.
func (r *OverviewRepository) MenuCounts(ctx context.Context, user uuid.UUID) ([]OverviewMenuCount, error) {
	const query = `SELECT 'image' AS menu, j.status AS status, COUNT(*) AS n, MAX(j.created_at) AS last_at ` + overviewImageJobs + ` GROUP BY j.status
UNION ALL SELECT 'video', status, COUNT(*), MAX(created_at) FROM studio_pipelines WHERE user_id = ? AND deleted_at IS NULL GROUP BY status
UNION ALL SELECT 'film', status, COUNT(*), MAX(created_at) FROM film_jobs WHERE user_id = ? AND kind IN ('element_image', 'shot_video', 'export', 'series_export') GROUP BY status
UNION ALL SELECT 'voice', 'succeeded', COUNT(*), MAX(created_at) FROM voice_generations WHERE user_id = ? AND deleted_at IS NULL
UNION ALL SELECT 'marketplace', p.status, COUNT(*), MAX(p.created_at) FROM marketplace_products p
  JOIN marketplace_shops s ON s.id = p.shop_id AND s.deleted_at IS NULL WHERE p.user_id = ? AND p.deleted_at IS NULL GROUP BY p.status
UNION ALL SELECT 'shops', '', COUNT(*), NULL FROM marketplace_shops WHERE user_id = ? AND deleted_at IS NULL`
	var rows []OverviewMenuCount
	e := r.db.WithContext(ctx).Raw(query, user, user, user, user, user, user).Scan(&rows).Error
	return rows, wrapErr("overview menu counts", e)
}

// OverviewFilmState is how far one film episode is. Shots has one letter per shot, in order:
// r(eady), w(orking), f(ailed) or t(o do). The document itself never leaves the database.
type OverviewFilmState struct {
	ProjectID     string
	SeriesID      string
	SeriesName    string
	EpisodeNumber *int
	EpisodeTitle  *string
	Shots         string
	Planning      bool
	Outline       bool
	Exported      bool
	UpdatedAt     time.Time
}

// FilmStates lists the user's film episodes, most recently changed first.
func (r *OverviewRepository) FilmStates(ctx context.Context, user uuid.UUID, limit int) ([]OverviewFilmState, error) {
	const query = `SELECT f.project_id::text AS project_id, s.id::text AS series_id, s.name AS series_name,
  p.episode_number AS episode_number, p.episode_title AS episode_title, f.updated_at AS updated_at,
  COALESCE(f.document#>>'{plan,status}', '') IN ('queued', 'processing') AS planning,
  COALESCE(f.document->>'outline', '') <> '' AS outline,
  COALESCE(f.document#>>'{export,status}', '') = 'succeeded' AS exported,
  COALESCE((SELECT string_agg(CASE
      WHEN x.v#>>'{video,status}' = 'succeeded' THEN 'r'
      WHEN x.v#>>'{video,status}' IN ('queued', 'processing') THEN 'w'
      WHEN x.v#>>'{video,status}' IN ('failed', 'needs_attention') THEN 'f'
      ELSE 't' END, '' ORDER BY x.i)
    FROM jsonb_array_elements(CASE WHEN jsonb_typeof(f.document->'shots') = 'array' THEN f.document->'shots' ELSE '[]'::jsonb END) WITH ORDINALITY AS x(v, i)), '') AS shots
FROM film_episodes f
JOIN director_projects p ON p.id = f.project_id AND p.deleted_at IS NULL
JOIN director_series s ON s.id = p.series_id AND s.deleted_at IS NULL
WHERE f.user_id = ? ORDER BY f.updated_at DESC LIMIT ?`
	var rows []OverviewFilmState
	e := r.db.WithContext(ctx).Raw(query, user, limit).Scan(&rows).Error
	return rows, wrapErr("overview film states", e)
}

// PointBalance reads the shared point wallet; an account that was never funded is zero.
func (r *OverviewRepository) PointBalance(ctx context.Context, user uuid.UUID) (int64, error) {
	return r.total(ctx, `SELECT COALESCE((SELECT balance FROM director_point_accounts WHERE user_id = ?), 0)`, user)
}

// OverviewVideo is one finished video made by the studio, with a still to show before it plays
// ("" when there is none).
type OverviewVideo struct {
	OverviewMedia
	Kind   string
	Poster string
}

func (r *OverviewRepository) videos(ctx context.Context, query string, args ...any) ([]OverviewVideo, error) {
	var rows []OverviewVideo
	e := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	return rows, wrapErr("overview videos", e)
}

// LatestFilmVideos has one video per episode, so a long film does not fill the list: the joined film
// when there is one, else the first finished shot.
func (r *OverviewRepository) LatestFilmVideos(ctx context.Context, user uuid.UUID, limit int) ([]OverviewVideo, error) {
	return r.videos(ctx, `WITH shots AS (
  SELECT f.project_id, x.i, x.v#>>'{video,clipKey}' AS clip, COALESCE(x.v#>>'{video,frameKey}', '') AS frame
  FROM film_episodes f
  CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(f.document->'shots') = 'array' THEN f.document->'shots' ELSE '[]'::jsonb END) WITH ORDINALITY AS x(v, i)
  WHERE f.user_id = ? AND x.v#>>'{video,status}' = 'succeeded' AND COALESCE(x.v#>>'{video,clipKey}', '') <> ''
), first AS (SELECT DISTINCT ON (project_id) project_id, i, clip, frame FROM shots ORDER BY project_id, i),
films AS (
  SELECT f.project_id, f.updated_at, CASE WHEN f.document#>>'{export,status}' = 'succeeded' THEN COALESCE(f.document#>>'{export,key}', '') ELSE '' END AS film
  FROM film_episodes f WHERE f.user_id = ?
)
SELECT f.project_id::text AS id, CASE WHEN f.film <> '' THEN 'film_video' ELSE 'film_clip' END AS kind,
  CASE WHEN f.film <> '' THEN f.film ELSE t.clip END AS key, COALESCE(t.frame, '') AS poster,
  s.name || CASE WHEN COALESCE(btrim(p.episode_title), '') <> '' THEN ' · ' || btrim(p.episode_title) WHEN p.episode_number IS NOT NULL THEN ' · ตอน ' || p.episode_number ELSE '' END AS title,
  CASE WHEN f.film <> '' THEN 'ภาพยนตร์' ELSE 'ช็อต ' || t.i END AS subtitle,
  s.id::text || '/' || p.id::text AS parent_id, 0::float8 AS seconds, f.updated_at AS created_at
FROM films f LEFT JOIN first t ON t.project_id = f.project_id
JOIN director_projects p ON p.id = f.project_id AND p.deleted_at IS NULL
JOIN director_series s ON s.id = p.series_id AND s.deleted_at IS NULL
WHERE f.film <> '' OR t.clip IS NOT NULL
ORDER BY f.updated_at DESC LIMIT ?`, user, user, limit)
}

// LatestStudioVideos lists the finished clips of the สร้างวิดีโอ menu.
func (r *OverviewRepository) LatestStudioVideos(ctx context.Context, user uuid.UUID, limit int) ([]OverviewVideo, error) {
	return r.videos(ctx, `SELECT p.id::text AS id, 'video' AS kind, a.storage_key AS key, COALESCE(j.output_thumb_key, '') AS poster, a.name AS title, '' AS subtitle, '' AS parent_id, 0::float8 AS seconds, p.created_at AS created_at
FROM studio_pipelines p JOIN library_assets a ON a.id = p.video_asset_id AND a.deleted_at IS NULL
LEFT JOIN video_generation_jobs j ON j.id = p.video_job_id
WHERE p.user_id = ? AND p.deleted_at IS NULL AND p.status = 'succeeded' AND a.storage_key IS NOT NULL
ORDER BY p.created_at DESC LIMIT ?`, user, limit)
}

// LatestPromoVideos lists the promo clips made in Marketplace, never the uploaded product photos.
func (r *OverviewRepository) LatestPromoVideos(ctx context.Context, user uuid.UUID, limit int) ([]OverviewVideo, error) {
	return r.videos(ctx, `SELECT c.id::text AS id, 'promo_video' AS kind, j.output_media_key AS key, COALESCE(j.output_thumb_key, '') AS poster, p.name AS title, c.title AS subtitle, s.id::text || '/products/' || p.id::text AS parent_id, 0::float8 AS seconds, c.created_at AS created_at
FROM marketplace_contents c
JOIN video_generation_jobs j ON j.id = c.ref_id AND j.user_id = c.user_id AND j.deleted_at IS NULL
JOIN marketplace_products p ON p.id = c.product_id AND p.deleted_at IS NULL
JOIN marketplace_shops s ON s.id = p.shop_id AND s.deleted_at IS NULL
WHERE c.user_id = ? AND c.deleted_at IS NULL AND c.ref_type = 'video_job' AND j.status = 'succeeded' AND COALESCE(j.output_media_key, '') <> ''
ORDER BY c.created_at DESC LIMIT ?`, user, limit)
}
