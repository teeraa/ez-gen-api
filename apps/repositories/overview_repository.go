package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// OverviewRepository reads across the creation menus for the dashboard and the work library.
// It only reads, and every query is scoped to the owner.
type OverviewRepository struct{ db *gorm.DB }

func NewOverviewRepository(db *gorm.DB) *OverviewRepository { return &OverviewRepository{db: db} }

// OverviewStatusCount is how many rows of one menu are in one status.
type OverviewStatusCount struct {
	Status string
	N      int64
}

// OverviewMedia is one finished piece of work with its stored media key.
type OverviewMedia struct {
	ID        string
	Key       string
	Title     string
	Subtitle  string
	ParentID  string
	Seconds   float64
	CreatedAt time.Time
}

// PointUsageRow is the net points (charges minus refunds) one creation menu spent in one
// local-time bucket. Bucket is the truncated local wall-clock start of the period.
type PointUsageRow struct {
	Bucket time.Time
	Menu   string
	Amount int64
}

// pointUsageMenu maps each point-ledger feature to the dashboard menu it belongs to.
// director_point_entries (the video studio) and film_point_entries carry no feature, so
// they are tagged in the query itself.
const pointUsageMenu = `CASE
    WHEN feature IN ('image_job','story_image','marketplace_ai') THEN 'image'
    WHEN feature IN ('voice','editor_voice') THEN 'voice'
    WHEN feature IN ('story_analysis') THEN 'film'
    ELSE 'video'
  END`

// PointUsage sums every point ledger (AI features, the video studio and film production)
// into net spend per menu per local-time bucket since the given instant. unit is the
// date_trunc field and must be one of day/month/year; the caller whitelists it.
func (r *OverviewRepository) PointUsage(ctx context.Context, user uuid.UUID, unit, tz string, since time.Time) ([]PointUsageRow, error) {
	query := `WITH e AS (
    SELECT created_at, CASE WHEN kind = 'refund' THEN -amount ELSE amount END AS amt, ` + pointUsageMenu + ` AS menu
      FROM ai_point_entries WHERE user_id = ?
    UNION ALL
    SELECT created_at, CASE WHEN kind = 'refund' THEN -amount ELSE amount END, 'video'
      FROM director_point_entries WHERE user_id = ?
    UNION ALL
    SELECT created_at, CASE WHEN kind = 'refund' THEN -amount ELSE amount END, 'film'
      FROM film_point_entries WHERE user_id = ?
  )
  SELECT date_trunc(?, created_at AT TIME ZONE ?) AS bucket, menu, SUM(amt) AS amount
  FROM e WHERE created_at >= ?
  GROUP BY bucket, menu`
	var rows []PointUsageRow
	if e := r.db.WithContext(ctx).Raw(query, user, user, user, unit, tz, since).Scan(&rows).Error; e != nil {
		return nil, wrapErr("overview point usage", e)
	}
	return rows, nil
}

// OverviewFailed is one unfinished job across the creation menus, with the raw signals the
// facade turns into a human reason. Film keeps its failure in the episode document, not the job
// row (and last_error is internal crash text), so film carries only its kind and status.
type OverviewFailed struct {
	Menu      string
	ID        string
	Title     string
	Message   string
	Code      string
	Status    string
	Kind      string
	Href      string
	CreatedAt time.Time
}

// FailedJobs lists the user's most recent failed work across image, video and film (voice is
// stored only when it succeeds, so it has none), newest first. The buckets mirror the dashboard
// counts: image/film = failed+cancelled, video = failed+needs_attention.
func (r *OverviewRepository) FailedJobs(ctx context.Context, user uuid.UUID, limit int) ([]OverviewFailed, error) {
	const query = `SELECT menu, id, title, message, code, status, kind, href, created_at FROM (
    SELECT 'image' AS menu, j.id::text AS id, j.prompt AS title,
           COALESCE(j.failure_message, '') AS message, COALESCE(j.failure_code, '') AS code,
           j.status AS status, '' AS kind, '/studio/images' AS href, j.created_at AS created_at
    FROM video_generation_jobs j
    WHERE j.user_id = ? AND j.mode = 'text_image' AND j.deleted_at IS NULL AND j.status IN ('failed','cancelled')
      AND NOT EXISTS (SELECT 1 FROM studio_pipelines p WHERE p.character_job_id = j.id)
    UNION ALL
    SELECT 'video', p.id::text,
           COALESCE(NULLIF(p.inputs->'request'->>'scenePrompt',''), NULLIF(p.inputs->'request'->>'characterPrompt',''), '') AS title,
           COALESCE(p.failure_message, ''), COALESCE(p.failure_code, ''), p.status, '', '/studio', p.created_at
    FROM studio_pipelines p
    WHERE p.user_id = ? AND p.deleted_at IS NULL AND p.status IN ('failed','needs_attention')
    UNION ALL
    SELECT 'film', f.id::text, s.name,
           '', '', f.status, f.kind,
           '/studio/film/' || s.id::text || COALESCE('/' || f.project_id::text, ''), f.created_at
    FROM film_jobs f
    JOIN director_series s ON s.id = f.series_id AND s.deleted_at IS NULL
    WHERE f.user_id = ? AND f.kind IN ('element_image','shot_video','export','series_export') AND f.status IN ('failed','cancelled')
  ) u ORDER BY created_at DESC LIMIT ?`
	var rows []OverviewFailed
	if e := r.db.WithContext(ctx).Raw(query, user, user, user, limit).Scan(&rows).Error; e != nil {
		return nil, wrapErr("overview failed jobs", e)
	}
	return rows, nil
}

// OverviewFilmEpisode is a film-menu episode document with its series, for exports and clips.
type OverviewFilmEpisode struct {
	ProjectID     string
	SeriesID      string
	SeriesName    string
	EpisodeNumber *int
	EpisodeTitle  *string
	Document      []byte
	UpdatedAt     time.Time
}

// Character image jobs started by a สร้างวิดีโอ pipeline belong to that menu, not to สร้างภาพ.
const overviewImageJobs = `FROM video_generation_jobs j
WHERE j.user_id = ? AND j.mode = 'text_image' AND j.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM studio_pipelines p WHERE p.character_job_id = j.id)`

func (r *OverviewRepository) counts(ctx context.Context, query string, args ...any) ([]OverviewStatusCount, error) {
	var rows []OverviewStatusCount
	if e := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; e != nil {
		return nil, wrapErr("overview counts", e)
	}
	return rows, nil
}

func (r *OverviewRepository) media(ctx context.Context, query string, args ...any) ([]OverviewMedia, error) {
	var rows []OverviewMedia
	if e := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; e != nil {
		return nil, wrapErr("overview media", e)
	}
	return rows, nil
}

func (r *OverviewRepository) total(ctx context.Context, query string, args ...any) (int64, error) {
	var n int64
	if e := r.db.WithContext(ctx).Raw(query, args...).Scan(&n).Error; e != nil {
		return 0, wrapErr("overview total", e)
	}
	return n, nil
}

func (r *OverviewRepository) ImageCounts(ctx context.Context, user uuid.UUID) ([]OverviewStatusCount, error) {
	return r.counts(ctx, `SELECT j.status AS status, COUNT(*) AS n `+overviewImageJobs+` GROUP BY j.status`, user)
}

func (r *OverviewRepository) VideoCounts(ctx context.Context, user uuid.UUID) ([]OverviewStatusCount, error) {
	return r.counts(ctx, `SELECT status, COUNT(*) AS n FROM studio_pipelines WHERE user_id = ? AND deleted_at IS NULL GROUP BY status`, user)
}

// FilmCounts counts the paid film work the user asked for: element images, shot videos and exports.
func (r *OverviewRepository) FilmCounts(ctx context.Context, user uuid.UUID) ([]OverviewStatusCount, error) {
	return r.counts(ctx, `SELECT status, COUNT(*) AS n FROM film_jobs WHERE user_id = ? AND kind IN ('element_image', 'shot_video', 'export', 'series_export') GROUP BY status`, user)
}

// VoiceCounts: a voice is stored only after it was made, so every row is a success.
func (r *OverviewRepository) VoiceCounts(ctx context.Context, user uuid.UUID) ([]OverviewStatusCount, error) {
	return r.counts(ctx, `SELECT 'succeeded' AS status, COUNT(*) AS n FROM voice_generations WHERE user_id = ? AND deleted_at IS NULL`, user)
}

func (r *OverviewRepository) ProductCounts(ctx context.Context, user uuid.UUID) ([]OverviewStatusCount, error) {
	return r.counts(ctx, `SELECT p.status AS status, COUNT(*) AS n FROM marketplace_products p
JOIN marketplace_shops s ON s.id = p.shop_id AND s.deleted_at IS NULL
WHERE p.user_id = ? AND p.deleted_at IS NULL GROUP BY p.status`, user)
}

func (r *OverviewRepository) ShopCount(ctx context.Context, user uuid.UUID) (int64, error) {
	return r.total(ctx, `SELECT COUNT(*) FROM marketplace_shops WHERE user_id = ? AND deleted_at IS NULL`, user)
}

func (r *OverviewRepository) RecentImages(ctx context.Context, user uuid.UUID, limit int) ([]OverviewMedia, error) {
	return r.media(ctx, `SELECT j.id::text AS id, j.output_media_key AS key, j.prompt AS title, '' AS subtitle, '' AS parent_id, 0::float8 AS seconds, j.created_at AS created_at `+overviewImageJobs+`
  AND j.status = 'succeeded' AND j.output_media_key IS NOT NULL AND j.output_media_type = 'image'
ORDER BY j.created_at DESC LIMIT ?`, user, limit)
}

func (r *OverviewRepository) RecentVideos(ctx context.Context, user uuid.UUID, limit int) ([]OverviewMedia, error) {
	return r.media(ctx, `SELECT p.id::text AS id, a.storage_key AS key, a.name AS title, '' AS subtitle, a.id::text AS parent_id, 0::float8 AS seconds, p.created_at AS created_at
FROM studio_pipelines p JOIN library_assets a ON a.id = p.video_asset_id AND a.deleted_at IS NULL
WHERE p.user_id = ? AND p.deleted_at IS NULL AND p.status = 'succeeded' AND a.storage_key IS NOT NULL
ORDER BY p.created_at DESC LIMIT ?`, user, limit)
}

// FilmCharacters lists film characters that have an image, newest first.
func (r *OverviewRepository) FilmCharacters(ctx context.Context, user uuid.UUID, search string, limit, offset int) ([]OverviewMedia, int64, error) {
	where := `FROM film_elements e JOIN director_series s ON s.id = e.series_id AND s.deleted_at IS NULL
WHERE e.user_id = ? AND e.deleted_at IS NULL AND e.kind = 'character' AND e.image_key IS NOT NULL AND (? = '' OR e.name ILIKE ?)`
	like := "%" + search + "%"
	n, e := r.total(ctx, `SELECT COUNT(*) `+where, user, search, like)
	if e != nil {
		return nil, 0, e
	}
	rows, e := r.media(ctx, `SELECT e.id::text AS id, e.image_key AS key, e.name AS title, s.name AS subtitle, s.id::text AS parent_id, 0::float8 AS seconds, e.created_at AS created_at `+where+`
ORDER BY e.created_at DESC LIMIT ? OFFSET ?`, user, search, like, limit, offset)
	return rows, n, e
}

// FilmEpisodes returns every film-menu episode document of the user, most recently changed first.
func (r *OverviewRepository) FilmEpisodes(ctx context.Context, user uuid.UUID) ([]OverviewFilmEpisode, error) {
	var rows []OverviewFilmEpisode
	e := r.db.WithContext(ctx).Raw(`SELECT f.project_id::text AS project_id, s.id::text AS series_id, s.name AS series_name,
  p.episode_number AS episode_number, p.episode_title AS episode_title, f.document AS document, f.updated_at AS updated_at
FROM film_episodes f
JOIN director_projects p ON p.id = f.project_id AND p.deleted_at IS NULL
JOIN director_series s ON s.id = p.series_id AND s.deleted_at IS NULL
WHERE f.user_id = ? ORDER BY f.updated_at DESC`, user).Scan(&rows).Error
	return rows, wrapErr("overview film episodes", e)
}

// RecentFilmEpisodes returns the most recently changed episodes that have a finished clip or film.
func (r *OverviewRepository) RecentFilmEpisodes(ctx context.Context, user uuid.UUID, limit int) ([]OverviewFilmEpisode, error) {
	var rows []OverviewFilmEpisode
	e := r.db.WithContext(ctx).Raw(`SELECT f.project_id::text AS project_id, s.id::text AS series_id, s.name AS series_name,
  p.episode_number AS episode_number, p.episode_title AS episode_title, f.document AS document, f.updated_at AS updated_at
FROM film_episodes f
JOIN director_projects p ON p.id = f.project_id AND p.deleted_at IS NULL
JOIN director_series s ON s.id = p.series_id AND s.deleted_at IS NULL
WHERE f.user_id = ? AND (f.document @> '{"shots":[{"video":{"status":"succeeded"}}]}' OR f.document @> '{"export":{"status":"succeeded"}}')
ORDER BY f.updated_at DESC LIMIT ?`, user, limit).Scan(&rows).Error
	return rows, wrapErr("overview recent film episodes", e)
}

func (r *OverviewRepository) Voices(ctx context.Context, user uuid.UUID, search string, limit, offset int) ([]OverviewMedia, int64, error) {
	where := `FROM voice_generations WHERE user_id = ? AND deleted_at IS NULL AND (? = '' OR text ILIKE ?)`
	like := "%" + search + "%"
	n, e := r.total(ctx, `SELECT COUNT(*) `+where, user, search, like)
	if e != nil {
		return nil, 0, e
	}
	rows, e := r.media(ctx, `SELECT id::text AS id, audio_key AS key, text AS title, voice_name AS subtitle, '' AS parent_id, duration::float8 AS seconds, created_at `+where+`
ORDER BY created_at DESC LIMIT ? OFFSET ?`, user, search, like, limit, offset)
	return rows, n, e
}

// Products lists marketplace products with their first image key ("" when none).
func (r *OverviewRepository) Products(ctx context.Context, user uuid.UUID, search string, limit, offset int) ([]OverviewMedia, int64, error) {
	where := `FROM marketplace_products p JOIN marketplace_shops s ON s.id = p.shop_id AND s.deleted_at IS NULL
WHERE p.user_id = ? AND p.deleted_at IS NULL AND (? = '' OR p.name ILIKE ?)`
	like := "%" + search + "%"
	n, e := r.total(ctx, `SELECT COUNT(*) `+where, user, search, like)
	if e != nil {
		return nil, 0, e
	}
	rows, e := r.media(ctx, `SELECT p.id::text AS id, COALESCE(p.images->0->>'key', '') AS key, p.name AS title, s.name AS subtitle, s.id::text AS parent_id, 0::float8 AS seconds, p.created_at AS created_at `+where+`
ORDER BY p.created_at DESC LIMIT ? OFFSET ?`, user, search, like, limit, offset)
	return rows, n, e
}
