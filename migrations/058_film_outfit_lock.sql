BEGIN;

-- ภาพยนตร์: a fixed description of a person character's outfit, read from its portrait together
-- with face_lock, so two people never swap clothes between shots. '' = not described yet.
ALTER TABLE film_elements ADD COLUMN outfit_lock text NOT NULL DEFAULT '';

COMMIT;
