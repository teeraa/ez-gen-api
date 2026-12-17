BEGIN;

-- Voice menu music (เพลงประกอบ) and sound effects (เอฟเฟกต์เสียง), made with BytePlus seed-audio-1.0.
-- Kept apart from voice_generations so they never show up as voice templates for characters.
-- The audio lives in storage under sound/<user>/<id>.mp3; only the key is stored here.
CREATE TABLE sound_generations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users(id),
  request_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('music', 'sfx')),
  model text NOT NULL,
  prompt text NOT NULL CHECK (char_length(prompt) BETWEEN 2 AND 500),
  genre text NOT NULL DEFAULT '' CHECK (char_length(genre) <= 40),
  mood text NOT NULL DEFAULT '' CHECK (char_length(mood) <= 40),
  target_seconds integer NOT NULL CHECK (target_seconds BETWEEN 1 AND 120),
  audio_key text NOT NULL,
  size_bytes bigint NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
  duration double precision NOT NULL DEFAULT 0 CHECK (duration >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);
-- A retried POST with the same requestId returns the first result instead of paying again.
CREATE UNIQUE INDEX sound_generations_request ON sound_generations(user_id, request_id);
CREATE INDEX sound_generations_owner ON sound_generations(user_id, kind, created_at DESC) WHERE deleted_at IS NULL;

COMMIT;
