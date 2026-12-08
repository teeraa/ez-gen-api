BEGIN;

-- Direct Post (scope video.publish): the clip is posted to the profile instead of the inbox.
ALTER TABLE tiktok_posts DROP CONSTRAINT IF EXISTS tiktok_posts_mode_check;
ALTER TABLE tiktok_posts ADD CONSTRAINT tiktok_posts_mode_check CHECK (mode IN ('inbox','direct'));
-- What the creator chose on the Post to TikTok screen (title, privacy, interactions, disclosure).
ALTER TABLE tiktok_posts ADD COLUMN post_info jsonb;

COMMIT;
