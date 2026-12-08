-- Migration: 054_showcase_film_clips
-- A landing-page showcase item can now point at one shot clip of a film-menu (สร้างหนัง)
-- episode instead of a video_generation_jobs row. The shot is stored by its stable shot id,
-- and the clip key is read from the episode document at serve time, so a re-made clip shows
-- the newest version. Film clips have no share links; curating one requires created_by to be
-- the episode's owner (checked when the list is served).

ALTER TABLE showcase_items ALTER COLUMN job_id DROP NOT NULL;
ALTER TABLE showcase_items ADD COLUMN IF NOT EXISTS film_project_id UUID REFERENCES director_projects(id);
ALTER TABLE showcase_items ADD COLUMN IF NOT EXISTS film_shot_id TEXT;

ALTER TABLE showcase_items DROP CONSTRAINT IF EXISTS showcase_items_source_check;
ALTER TABLE showcase_items ADD CONSTRAINT showcase_items_source_check CHECK (
    (job_id IS NOT NULL AND film_project_id IS NULL AND film_shot_id IS NULL)
 OR (job_id IS NULL AND film_project_id IS NOT NULL AND film_shot_id IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS showcase_items_film_shot_unique
    ON showcase_items(film_project_id, film_shot_id) WHERE film_project_id IS NOT NULL;
