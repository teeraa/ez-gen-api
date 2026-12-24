BEGIN;

-- Migration: 062_google_signin
-- Sign in with Google, and sign-ins that can be ended.
-- google_sub is Google's permanent id of the account (an email can change hands, it cannot).
ALTER TABLE users ADD COLUMN IF NOT EXISTS google_sub text;
CREATE UNIQUE INDEX IF NOT EXISTS users_google_sub_unique ON users (google_sub) WHERE google_sub IS NOT NULL;
-- When the user proved they own the email. NULL for accounts made with a password: nobody checked.
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at timestamptz;
-- Every access token carries the version it was issued at; raising it ends all earlier sign-ins.
-- Tokens issued before this migration count as version 0, so nobody is signed out by it.
ALTER TABLE users ADD COLUMN IF NOT EXISTS session_version integer NOT NULL DEFAULT 0;

COMMIT;
