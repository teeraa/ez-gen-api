BEGIN;

-- ภาพยนตร์: what a character is. '' = detect from the name and spec (rows made before this column),
-- 'human' gets a portrait plus the faceless costume reference; 'animal' and 'creature' are rendered
-- as themselves (never a person in a costume) and send their own image to the video provider.
ALTER TABLE film_elements ADD COLUMN subject text NOT NULL DEFAULT ''
  CHECK (subject IN ('', 'human', 'animal', 'creature'));

COMMIT;
