-- One revision represents the final document in this transaction. Use
-- full XIDs so a later transaction can never reuse an old writer identity.
ALTER TABLE search_changes ADD COLUMN writer xid8;
CREATE OR REPLACE FUNCTION queue_search_change(k text, d bigint) RETURNS void LANGUAGE sql AS $$
 INSERT INTO search_changes(kind,doc_id,writer)
 SELECT k,d,pg_current_xact_id() WHERE d IS NOT NULL AND NOT EXISTS (
   SELECT FROM search_changes WHERE kind=k AND doc_id=d AND writer=pg_current_xact_id()
 )
 ON CONFLICT(kind,doc_id) DO UPDATE SET revision=excluded.revision,writer=excluded.writer
$$;

-- Bulk link operations may affect many tags or performers on one scene.
-- Transition tables exclude rows skipped by ON CONFLICT DO NOTHING.
CREATE FUNCTION enqueue_link_changes() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP <> 'INSERT' THEN
   PERFORM queue_search_change('scenes',scene_id)
   FROM (SELECT DISTINCT scene_id FROM old_links ORDER BY scene_id) changed;
 END IF;
 IF TG_OP <> 'DELETE' THEN
   PERFORM queue_search_change('scenes',scene_id)
   FROM (SELECT DISTINCT scene_id FROM new_links ORDER BY scene_id) changed;
 END IF;
 RETURN NULL;
END $$;

DO $$
DECLARE rel text;
BEGIN
 FOREACH rel IN ARRAY ARRAY['scene_tags','scene_performers'] LOOP
   EXECUTE format('DROP TRIGGER index_change ON %I',rel);
   EXECUTE format('CREATE TRIGGER index_insert AFTER INSERT ON %I REFERENCING NEW TABLE AS new_links
     FOR EACH STATEMENT EXECUTE FUNCTION enqueue_link_changes()',rel);
   EXECUTE format('CREATE TRIGGER index_delete AFTER DELETE ON %I REFERENCING OLD TABLE AS old_links
     FOR EACH STATEMENT EXECUTE FUNCTION enqueue_link_changes()',rel);
   EXECUTE format('CREATE TRIGGER index_update AFTER UPDATE ON %I REFERENCING OLD TABLE AS old_links NEW TABLE AS new_links
     FOR EACH STATEMENT EXECUTE FUNCTION enqueue_link_changes()',rel);
 END LOOP;
END $$;
