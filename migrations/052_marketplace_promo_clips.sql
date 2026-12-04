BEGIN;

-- Marketplace promo clips: a promo video generated straight from the product's own photos (and any
-- extra photos attached for it). The photos go to the video model as reference images so the
-- product keeps its real look; no synthetic image step. ref_type 'video_job' points at the
-- video_generation_jobs row of the clip (after finalize, the 1080p job; promo keeps the draft's id).
-- promo holds the request: style, scene, voice-over, image keys, ratio, length, draft.
ALTER TABLE marketplace_contents ADD COLUMN promo jsonb CHECK (promo IS NULL OR jsonb_typeof(promo) = 'object');
ALTER TABLE marketplace_contents DROP CONSTRAINT IF EXISTS marketplace_contents_ref_type_check;
ALTER TABLE marketplace_contents ADD CONSTRAINT marketplace_contents_ref_type_check
  CHECK (ref_type IN ('','director_series','film_series','video_job'));

COMMIT;
