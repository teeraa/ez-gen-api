BEGIN;

-- A user's connected TikTok account (TikTok for Developers, Login Kit). One per user.
-- Tokens are stored encrypted (AES-GCM) by the API; the database never sees them in clear text.
CREATE TABLE tiktok_accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL,
  open_id text NOT NULL,
  display_name text NOT NULL DEFAULT '',
  avatar_url text NOT NULL DEFAULT '',
  scopes text NOT NULL DEFAULT '',
  access_token_enc text NOT NULL,
  access_expires_at timestamptz NOT NULL,
  refresh_token_enc text NOT NULL,
  refresh_expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tiktok_accounts_user_idx ON tiktok_accounts (user_id);

-- A promo clip sent to a TikTok account. 'uploading' while the API sends the file; then TikTok's
-- own status (PROCESSING_UPLOAD, SEND_TO_USER_INBOX, PUBLISH_COMPLETE, FAILED) is kept as-is.
CREATE TABLE tiktok_posts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL,
  content_id uuid NOT NULL REFERENCES marketplace_contents(id) ON DELETE CASCADE,
  open_id text NOT NULL,
  mode text NOT NULL DEFAULT 'inbox' CHECK (mode IN ('inbox')),
  publish_id text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'uploading',
  fail_reason text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tiktok_posts_content_idx ON tiktok_posts (content_id, user_id, created_at DESC);

COMMIT;
