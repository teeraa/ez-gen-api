BEGIN;
-- ภาพยนตร์ skill picker groups: film_category is the section a film skill is listed under
-- (camera = กล้องและการถ่าย, genre = แนวหนัง, animation = อนิเมะและการ์ตูน; '' = the user's own),
-- film_styles the series art styles it suits ('[]' = every style). The picker shows the skills
-- that suit the episode's style first and the rest under "สไตล์อื่น".
ALTER TABLE skills ADD COLUMN IF NOT EXISTS film_category text NOT NULL DEFAULT '' CHECK (film_category IN ('', 'camera', 'genre', 'animation'));
ALTER TABLE skills ADD COLUMN IF NOT EXISTS film_styles jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(film_styles) = 'array');

UPDATE skills SET film_category = 'camera' WHERE user_id IS NULL AND id IN (
  'c0000000-0000-4000-8000-000000000001', 'c0000000-0000-4000-8000-000000000004', 'c0000000-0000-4000-8000-000000000005',
  'c0000000-0000-4000-8000-000000000007', 'c0000000-0000-4000-8000-000000000008', 'c0000000-0000-4000-8000-000000000009',
  'c0000000-0000-4000-8000-000000000010');
UPDATE skills SET film_category = 'genre' WHERE user_id IS NULL AND id IN (
  'c0000000-0000-4000-8000-000000000002', 'c0000000-0000-4000-8000-000000000003', 'c0000000-0000-4000-8000-000000000006',
  'c0000000-0000-4000-8000-000000000011');
UPDATE skills SET film_category = 'animation' WHERE user_id IS NULL AND id IN (
  'c0000000-0000-4000-8000-000000000012', 'c0000000-0000-4000-8000-000000000013', 'c0000000-0000-4000-8000-000000000014',
  'c0000000-0000-4000-8000-000000000015', 'c0000000-0000-4000-8000-000000000016');

-- Live-action only: handheld documentary and the naturalistic tech drama.
UPDATE skills SET film_styles = '["cinematic","realistic"]' WHERE user_id IS NULL AND id IN (
  'c0000000-0000-4000-8000-000000000005', 'c0000000-0000-4000-8000-000000000009');
UPDATE skills SET film_styles = '["anime"]' WHERE user_id IS NULL AND id IN (
  'c0000000-0000-4000-8000-000000000012', 'c0000000-0000-4000-8000-000000000013', 'c0000000-0000-4000-8000-000000000014');
UPDATE skills SET film_styles = '["anime","watercolor"]' WHERE user_id IS NULL AND id = 'c0000000-0000-4000-8000-000000000015';
UPDATE skills SET film_styles = '["3d","clay"]' WHERE user_id IS NULL AND id = 'c0000000-0000-4000-8000-000000000016';

-- A fork keeps the section and styles of the skill it came from.
UPDATE skills AS f SET film_category = s.film_category, film_styles = s.film_styles
FROM skills AS s WHERE f.forked_from_id = s.id AND f.user_id IS NOT NULL AND f.film_category = '';
COMMIT;
