BEGIN;

-- ภาพยนตร์: a fixed face description of a person character, read from its portrait when the
-- realistic/cinematic reference is prepared. Faceless references carry no face, so this text is
-- what keeps the face the same in every shot. '' = not described yet (prepare again to make it).
ALTER TABLE film_elements ADD COLUMN face_lock text NOT NULL DEFAULT '';

COMMIT;
