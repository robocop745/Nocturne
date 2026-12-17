CREATE TABLE webhook_inbox (
 id bigserial PRIMARY KEY,
 instance_id bigint NOT NULL REFERENCES whisparr_instances ON DELETE CASCADE,
 movie_id bigint NOT NULL,
 file_id bigint NOT NULL,
 event text NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(),
 attempts int NOT NULL DEFAULT 0,
 failed boolean NOT NULL DEFAULT false
);

ALTER TABLE preview_jobs ADD COLUMN claim uuid, ADD COLUMN lease_until timestamptz;
CREATE TABLE preview_ready (
 scene_id bigint PRIMARY KEY REFERENCES scenes ON DELETE CASCADE,
 cache_key text NOT NULL,
 path text NOT NULL
);
-- Existing caches are inventoried in the background without starting FFmpeg.
CREATE FUNCTION invalidate_preview() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM preview_ready WHERE scene_id=NEW.scene_id;
 RETURN NULL;
END $$;
CREATE TRIGGER invalidate_preview AFTER UPDATE ON video_probes
 FOR EACH ROW WHEN (OLD.fingerprint IS DISTINCT FROM NEW.fingerprint)
 EXECUTE FUNCTION invalidate_preview();

CREATE TABLE playback_completions (
 user_id bigint REFERENCES users ON DELETE CASCADE,
 scene_id bigint REFERENCES scenes ON DELETE CASCADE,
 playback_id uuid NOT NULL,
 completed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,scene_id,playback_id)
);
CREATE INDEX sets_recent ON picture_sets(added_at DESC,id);

CREATE TABLE preview_inventory(scene_id bigint PRIMARY KEY REFERENCES scenes ON DELETE CASCADE);
INSERT INTO preview_inventory SELECT id FROM scenes WHERE NOT photo_only
 AND NOT EXISTS (SELECT FROM preview_jobs WHERE scene_id=scenes.id AND NOT failed);
