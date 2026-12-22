BEGIN;

-- Migration: 060_showcase_admin
-- Admins now curate the landing page (หน้า Home) from the studio instead of SQL edits.
-- A showcase item can also be a file the admin uploaded: media_key points at the stored
-- object (showcase/<id>.<ext>) and carries its own type, ratio and length. Exactly one
-- source is set: a job, a film shot, or an uploaded file.

ALTER TABLE public.showcase_items ADD COLUMN IF NOT EXISTS media_key TEXT;
ALTER TABLE public.showcase_items ADD COLUMN IF NOT EXISTS media_type TEXT;
ALTER TABLE public.showcase_items ADD COLUMN IF NOT EXISTS aspect_ratio TEXT;
ALTER TABLE public.showcase_items ADD COLUMN IF NOT EXISTS duration_seconds INT;

ALTER TABLE public.showcase_items DROP CONSTRAINT IF EXISTS showcase_items_source_check;
ALTER TABLE public.showcase_items ADD CONSTRAINT showcase_items_source_check CHECK (
    (job_id IS NOT NULL AND film_project_id IS NULL AND film_shot_id IS NULL AND media_key IS NULL)
 OR (job_id IS NULL AND film_project_id IS NOT NULL AND film_shot_id IS NOT NULL AND media_key IS NULL)
 OR (job_id IS NULL AND film_project_id IS NULL AND film_shot_id IS NULL AND media_key IS NOT NULL
     AND media_type IN ('video', 'image'))
);

COMMIT;
