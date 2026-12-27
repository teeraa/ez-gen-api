BEGIN;
-- ภาพยนตร์: one video of a whole series. "series_export" jobs render every episode and join them;
-- film_series_exports keeps the latest result of each series (one row per series).
ALTER TABLE film_jobs DROP CONSTRAINT IF EXISTS film_jobs_kind_check;
ALTER TABLE film_jobs ADD CONSTRAINT film_jobs_kind_check CHECK (kind IN ('element_image','shot_video','plan','export','shot_redub','series_export'));
CREATE TABLE IF NOT EXISTS film_series_exports (
 series_id uuid PRIMARY KEY REFERENCES director_series(id),
 user_id uuid NOT NULL REFERENCES users(id),
 document jsonb NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
COMMIT;
