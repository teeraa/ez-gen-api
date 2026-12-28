package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// OverviewJob is one background job of the user, for the navbar's work list. State is active, queued,
// succeeded or failed whatever the menu calls it.
type OverviewJob struct {
	Menu, Kind, ID, Title, State, Message, Code, Href string
	// Target is what the job makes; a retry of the same target replaces the older row.
	Target string
	// Element is the film element an image is made for.
	Element       string
	EpisodeNumber *int
	// Shots is "<shot id>:<transition>,…" of the episode, to say which scene and shot a clip is.
	Shots     string
	Progress  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RecentJobs lists the user's running jobs started after activeSince and the ones that finished
// after doneSince / failedSince, newest first. Cancelled jobs are left out: they were replaced by
// another one, not lost.
func (r *OverviewRepository) RecentJobs(ctx context.Context, user uuid.UUID, activeSince, doneSince, failedSince time.Time, limit int) ([]OverviewJob, error) {
	const query = `WITH film AS (
    SELECT f.*, CASE WHEN f.status = 'queued' THEN 'queued' WHEN f.status IN ('succeeded','failed') THEN f.status ELSE 'active' END AS state
    FROM film_jobs f WHERE f.user_id = @user AND (
      (f.status IN ('queued','submitting','waiting') AND f.created_at > @active)
      OR (f.status = 'succeeded' AND f.updated_at > @done) OR (f.status = 'failed' AND f.updated_at > @failed))
    ORDER BY f.updated_at DESC LIMIT @limit
  )
  SELECT * FROM (
    SELECT 'film' AS menu, f.kind AS kind, f.id::text AS id, s.name AS title, f.state AS state,
           COALESCE(CASE f.kind WHEN 'shot_video' THEN sh.video->>'failureMessage' WHEN 'shot_redub' THEN sh.video#>>'{redub,failureMessage}'
             WHEN 'element_image' THEN el.failure_message WHEN 'plan' THEN e.document#>>'{plan,failureMessage}'
             WHEN 'export' THEN e.document#>>'{export,failureMessage}' END, '') AS message, '' AS code,
           '/studio/film/' || s.id::text || COALESCE('/' || f.project_id::text, '') AS href,
           f.target_id AS target, COALESCE(el.name, '') AS element, p.episode_number AS episode_number, COALESCE(sh.shots, '') AS shots,
           CASE WHEN f.state <> 'active' THEN 0
             WHEN f.kind = 'shot_video' AND jsonb_typeof(sh.video->'progress') = 'number' THEN (sh.video->>'progress')::numeric::int
             WHEN f.kind = 'export' AND jsonb_typeof(e.document#>'{export,progress}') = 'number' THEN (e.document#>>'{export,progress}')::numeric::int
             ELSE 0 END AS progress,
           f.created_at AS created_at, f.updated_at AS updated_at
    FROM film f
    JOIN director_series s ON s.id = f.series_id AND s.deleted_at IS NULL
    LEFT JOIN director_projects p ON p.id = f.project_id
    LEFT JOIN film_episodes e ON e.project_id = f.project_id
    LEFT JOIN film_elements el ON f.kind = 'element_image' AND f.target_id = 'element:' || el.id::text
    LEFT JOIN LATERAL (
      SELECT string_agg(x->>'id' || ':' || COALESCE(x->>'transition', ''), ',' ORDER BY o) AS shots,
             (array_agg(x->'video') FILTER (WHERE x->>'id' = split_part(f.target_id, ':', 2)))[1] AS video
      FROM jsonb_array_elements(e.document->'shots') WITH ORDINALITY t(x, o)
    ) sh ON f.kind IN ('shot_video','shot_redub')
    UNION ALL
    SELECT 'image', 'image', j.id::text, j.prompt,
           CASE WHEN j.status = 'queued' THEN 'queued' WHEN j.status IN ('succeeded','failed') THEN j.status ELSE 'active' END,
           COALESCE(j.failure_message, ''), COALESCE(j.failure_code, ''), '/studio/images', j.id::text, '', NULL, '', j.progress, j.created_at, COALESCE(j.completed_at, j.updated_at)
    FROM video_generation_jobs j
    WHERE j.user_id = @user AND j.mode = 'text_image' AND j.deleted_at IS NULL
      AND NOT EXISTS (SELECT 1 FROM studio_pipelines p WHERE p.character_job_id = j.id)
      AND ((j.status IN ('queued','submitted','processing') AND j.created_at > @active)
        OR (j.status = 'succeeded' AND COALESCE(j.completed_at, j.updated_at) > @done) OR (j.status = 'failed' AND COALESCE(j.completed_at, j.updated_at) > @failed))
    UNION ALL
    SELECT 'video', 'video', p.id::text,
           COALESCE(NULLIF(p.inputs->'request'->>'scenePrompt',''), NULLIF(p.inputs->'request'->>'characterPrompt',''), ''),
           CASE p.status WHEN 'queued' THEN 'queued' WHEN 'processing' THEN 'active' WHEN 'needs_attention' THEN 'failed' ELSE p.status END,
           COALESCE(p.failure_message, ''), COALESCE(p.failure_code, ''), '/studio', p.id::text, '', NULL, '', 0, p.created_at, p.updated_at
    FROM studio_pipelines p
    WHERE p.user_id = @user AND p.deleted_at IS NULL
      AND ((p.status IN ('queued','processing') AND p.created_at > @active)
        OR (p.status = 'succeeded' AND p.updated_at > @done) OR (p.status IN ('failed','needs_attention') AND p.updated_at > @failed))
    UNION ALL
    SELECT 'editor', 'editor_export', x.id::text, v.title,
           CASE x.status WHEN 'queued' THEN 'queued' WHEN 'processing' THEN 'active' WHEN 'completed' THEN 'succeeded' ELSE 'failed' END,
           x.failure_message, x.failure_code, '/studio/ai-editor', x.id::text, '', NULL, '', 0, x.created_at, x.updated_at
    FROM video_editor_exports x JOIN video_editor_projects v ON v.id = x.project_id AND v.deleted_at IS NULL
    WHERE x.user_id = @user AND x.deleted_at IS NULL
      AND ((x.status IN ('queued','processing') AND x.created_at > @active)
        OR (x.status = 'completed' AND x.updated_at > @done) OR (x.status = 'failed' AND x.updated_at > @failed))
  ) u ORDER BY created_at DESC LIMIT @limit`
	var rows []OverviewJob
	e := r.db.WithContext(ctx).Raw(query, map[string]any{"user": user, "active": activeSince, "done": doneSince, "failed": failedSince, "limit": limit}).Scan(&rows).Error
	if e != nil {
		return nil, wrapErr("overview recent jobs", e)
	}
	// Whole-series exports keep their progress in a table of their own, read only when one runs.
	for i := range rows {
		if rows[i].Kind == "series_export" && rows[i].State == "active" {
			_ = r.db.WithContext(ctx).Raw(`SELECT COALESCE((x.document->>'progress')::numeric::int, 0) FROM film_series_exports x
JOIN film_jobs f ON f.series_id = x.series_id WHERE f.id = ?`, rows[i].ID).Scan(&rows[i].Progress).Error
		}
	}
	return rows, nil
}
