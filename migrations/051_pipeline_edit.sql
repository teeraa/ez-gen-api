BEGIN;

-- สร้างวิดีโอ edit mode: a finished video is edited with Seedance's video edit (the clip goes back
-- as reference video 1 with the user's instruction) and the result replaces the video in place
-- (same Library asset, new file). Stage 'edit' runs the edit job, 'save_edit' swaps the asset.
-- edit holds the current request (idempotency key, instruction, job, status) and the history of
-- applied edits with the files they replaced.
ALTER TABLE studio_pipelines ADD COLUMN edit jsonb CHECK (edit IS NULL OR jsonb_typeof(edit) = 'object');
ALTER TABLE studio_pipelines DROP CONSTRAINT studio_pipelines_stage_check;
ALTER TABLE studio_pipelines ADD CONSTRAINT studio_pipelines_stage_check
  CHECK (stage IN ('image','save_character','voice','video','dub','save_video','edit','save_edit','done'));

COMMIT;
