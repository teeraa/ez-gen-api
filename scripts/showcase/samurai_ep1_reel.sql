-- Landing-page reel = the 3 shot clips of "ซามูไร" ตอน 1 (film menu), picked by shot order 1-3
--   (ฉาก 1 ช็อต 1, ฉาก 1 ช็อต 2, ฉาก 2 ช็อต 1 in the studio's numbering).
-- Needs migration 054_showcase_film_clips. Scene numbering matches the studio:
-- the first shot and every shot with transition "cut" start a new scene.
-- The old reel items are switched off (is_active = false), not deleted; to undo, see the bottom.

-- 1) Preview: run this first and check that the 3 rows are the clips you expect.
WITH ep AS (
  SELECT dp.id AS project_id, fe.user_id, fe.document, ds.name AS series_name, ds.aspect_ratio
  FROM director_series ds
  JOIN director_projects dp ON dp.series_id = ds.id AND dp.deleted_at IS NULL AND dp.episode_number = 1
  JOIN film_episodes fe ON fe.project_id = dp.id
  WHERE ds.deleted_at IS NULL AND ds.name ILIKE '%ซามูไร%'
), shots AS (
  SELECT ep.*, s.value AS shot, s.ord,
         SUM(CASE WHEN s.ord = 1 OR coalesce(s.value->>'transition', '') IN ('', 'cut') THEN 1 ELSE 0 END)
           OVER (PARTITION BY ep.project_id ORDER BY s.ord) AS scene_no
  FROM ep, jsonb_array_elements(ep.document->'shots') WITH ORDINALITY AS s(value, ord)
), numbered AS (
  SELECT *, ROW_NUMBER() OVER (PARTITION BY project_id, scene_no ORDER BY ord) AS shot_no FROM shots
)
SELECT series_name, project_id, scene_no, shot_no, shot->>'id' AS shot_id,
       shot->'video'->>'status' AS video_status, shot->'video'->>'clipKey' AS clip_key, aspect_ratio
FROM numbered
WHERE ord IN (1, 2, 3)
ORDER BY project_id, ord;

-- 2) Bind: replaces the reel with those 3 clips. Stops (and changes nothing) unless exactly one
--    "ซามูไร" series matches and all 3 shots exist with a finished clip.
BEGIN;
DO $$
DECLARE
  n_series int;
  n_ready  int;
BEGIN
  SELECT count(*) INTO n_series
  FROM director_series ds
  JOIN director_projects dp ON dp.series_id = ds.id AND dp.deleted_at IS NULL AND dp.episode_number = 1
  JOIN film_episodes fe ON fe.project_id = dp.id
  WHERE ds.deleted_at IS NULL AND ds.name ILIKE '%ซามูไร%';
  IF n_series <> 1 THEN
    RAISE EXCEPTION 'expected exactly 1 "ซามูไร" ตอน 1 episode, found %', n_series;
  END IF;

  CREATE TEMP TABLE picked ON COMMIT DROP AS
  WITH ep AS (
    SELECT dp.id AS project_id, fe.user_id, fe.document, ds.name AS series_name
    FROM director_series ds
    JOIN director_projects dp ON dp.series_id = ds.id AND dp.deleted_at IS NULL AND dp.episode_number = 1
    JOIN film_episodes fe ON fe.project_id = dp.id
    WHERE ds.deleted_at IS NULL AND ds.name ILIKE '%ซามูไร%'
  ), shots AS (
    SELECT ep.*, s.value AS shot, s.ord,
           SUM(CASE WHEN s.ord = 1 OR coalesce(s.value->>'transition', '') IN ('', 'cut') THEN 1 ELSE 0 END)
             OVER (PARTITION BY ep.project_id ORDER BY s.ord) AS scene_no
    FROM ep, jsonb_array_elements(ep.document->'shots') WITH ORDINALITY AS s(value, ord)
  ), numbered AS (
    SELECT *, ROW_NUMBER() OVER (PARTITION BY project_id, scene_no ORDER BY ord) AS shot_no FROM shots
  )
  SELECT project_id, user_id, series_name, ord, scene_no, shot_no, shot->>'id' AS shot_id,
         (shot->'video'->>'status' = 'succeeded' AND coalesce(shot->'video'->>'clipKey', '') <> '') AS ready
  FROM numbered
  WHERE ord IN (1, 2, 3);

  SELECT count(*) INTO n_ready FROM picked WHERE ready;
  IF n_ready <> 3 THEN
    RAISE EXCEPTION 'expected 3 finished clips (shots 1-3), found %', n_ready;
  END IF;

  UPDATE showcase_items SET is_active = false, updated_at = now()
  WHERE slot = 'reel' AND is_active;

  INSERT INTO showcase_items (film_project_id, film_shot_id, title, subtitle, slot, sort_order, is_active, created_by)
  SELECT project_id, shot_id, left(series_name, 80), format('ตอน 1 · ฉาก %s ช็อต %s', scene_no, shot_no),
         'reel', ord::int, true, user_id
  FROM picked
  ON CONFLICT (film_project_id, film_shot_id) WHERE film_project_id IS NOT NULL
  DO UPDATE SET is_active = true, slot = 'reel', sort_order = EXCLUDED.sort_order,
                title = EXCLUDED.title, subtitle = EXCLUDED.subtitle, updated_at = now();
END $$;
COMMIT;

-- Undo (bring the old reel back):
-- BEGIN;
-- UPDATE showcase_items SET is_active = false, updated_at = now() WHERE film_project_id IS NOT NULL AND slot = 'reel';
-- UPDATE showcase_items SET is_active = true,  updated_at = now() WHERE job_id IS NOT NULL AND slot = 'reel';
-- COMMIT;
