-- Retain a known version while the cache is offline. Only rows with
-- unknown keys need another stat of the source file.
ALTER TABLE preview_inventory ADD COLUMN cache_key text;
INSERT INTO preview_inventory(scene_id)
 SELECT s.id FROM scenes s WHERE NOT s.photo_only
 AND NOT EXISTS(SELECT FROM preview_ready r WHERE r.scene_id=s.id)
 AND NOT EXISTS(SELECT FROM preview_jobs j WHERE j.scene_id=s.id AND NOT j.failed)
 ON CONFLICT DO NOTHING;

CREATE OR REPLACE FUNCTION invalidate_preview() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 DELETE FROM preview_ready WHERE scene_id=NEW.scene_id;
 DELETE FROM preview_inventory WHERE scene_id=NEW.scene_id;
 RETURN NULL;
END $$;
