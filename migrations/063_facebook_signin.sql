BEGIN;

-- Migration: 063_facebook_signin
-- Log in with Facebook. facebook_id is the account's permanent id for our Meta app: another app id
-- gives the same person another facebook_id, so changing the Meta app cuts these users off.
ALTER TABLE users ADD COLUMN IF NOT EXISTS facebook_id text;
CREATE UNIQUE INDEX IF NOT EXISTS users_facebook_id_unique ON users (facebook_id) WHERE facebook_id IS NOT NULL;

COMMIT;
