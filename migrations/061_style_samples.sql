BEGIN;

-- Migration: 061_style_samples
-- The picture shown for each art style (ซีเนมาติก, อนิเมะ, ...) when a film series is created.
-- Admins set it from the studio, by AI generation or by upload; the file lives in storage under
-- style-samples/<style>/<id>.jpg. A style without a row falls back to DIRECTOR_SAMPLE_BASE_URL
-- or the web app's bundled picture.
CREATE TABLE IF NOT EXISTS public.style_samples (
  style text PRIMARY KEY CHECK (char_length(style) BETWEEN 1 AND 40),
  image_key text NOT NULL,
  -- The scene the AI drew (empty for an upload), so the next generation can start from it.
  prompt text NOT NULL DEFAULT '' CHECK (char_length(prompt) <= 1500),
  updated_by uuid REFERENCES public.users(id),
  updated_at timestamptz NOT NULL DEFAULT now()
);

COMMIT;
