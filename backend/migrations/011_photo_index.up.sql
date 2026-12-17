-- The scanner only changes the photo count and presence flag. Neither can
-- change visibility or a directory. Only the flag belongs to the search index.
CREATE TABLE photo_index_queue (
    scene_id bigint PRIMARY KEY REFERENCES scenes ON DELETE CASCADE,
    revision bigserial UNIQUE NOT NULL
);

DROP TRIGGER catalog_change ON scenes;
CREATE TRIGGER catalog_change AFTER INSERT OR DELETE OR TRUNCATE ON scenes
    FOR EACH STATEMENT EXECUTE FUNCTION mark_catalog_changed();

CREATE FUNCTION mark_scene_update() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (to_jsonb(OLD) - 'picture_count' - 'has_pictures') IS DISTINCT FROM
       (to_jsonb(NEW) - 'picture_count' - 'has_pictures') THEN
        UPDATE catalog_revision SET version=version+1;
    ELSIF OLD.has_pictures IS DISTINCT FROM NEW.has_pictures THEN
        INSERT INTO photo_index_queue(scene_id) VALUES(NEW.id)
        ON CONFLICT(scene_id) DO UPDATE SET revision=excluded.revision;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER scene_update AFTER UPDATE ON scenes
    FOR EACH ROW WHEN (OLD.* IS DISTINCT FROM NEW.*)
    EXECUTE FUNCTION mark_scene_update();

-- Deleting an empty sidecar can cascade a DELETE affecting zero set tags.
-- Real tag changes must still invalidate the catalogue and its access checks.
DROP TRIGGER catalog_change ON set_tags;
CREATE TRIGGER catalog_change AFTER INSERT OR UPDATE OR DELETE ON set_tags
    FOR EACH ROW EXECUTE FUNCTION mark_catalog_changed();
CREATE TRIGGER catalog_truncate AFTER TRUNCATE ON set_tags
    FOR EACH STATEMENT EXECUTE FUNCTION mark_catalog_changed();
