-- Only the single background writer consumes these entries. A new revision
-- prevents the writer from acknowledging an edit made during publication.
CREATE TABLE search_changes (
 kind text NOT NULL,
 doc_id bigint NOT NULL,
 revision bigserial UNIQUE NOT NULL,
 PRIMARY KEY(kind,doc_id)
);
CREATE FUNCTION queue_search_change(k text, d bigint) RETURNS void LANGUAGE sql AS $$
 INSERT INTO search_changes(kind,doc_id) SELECT k,d WHERE d IS NOT NULL
 ON CONFLICT(kind,doc_id) DO UPDATE SET revision=excluded.revision
$$;

CREATE FUNCTION enqueue_search_document() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE item bigint;
BEGIN
 IF TG_OP='TRUNCATE' THEN
   PERFORM queue_search_change('all',0);
 ELSIF TG_TABLE_NAME='scenes' THEN
   IF TG_OP='UPDATE' AND (to_jsonb(OLD)-'picture_count'-'has_pictures') IS NOT DISTINCT FROM
                          (to_jsonb(NEW)-'picture_count'-'has_pictures') THEN
     RETURN NULL;
   END IF;
   PERFORM queue_search_change('scenes',coalesce(NEW.id,OLD.id));
 ELSIF TG_TABLE_NAME IN ('scene_performers','scene_tags') THEN
   PERFORM queue_search_change('scenes',coalesce(NEW.scene_id,OLD.scene_id));
   IF TG_OP='UPDATE' AND OLD.scene_id<>NEW.scene_id THEN
     PERFORM queue_search_change('scenes',OLD.scene_id);
   END IF;
 ELSIF TG_TABLE_NAME='set_tags' THEN
   PERFORM queue_search_change('scenes',scene_id) FROM picture_sets WHERE id IN (OLD.set_id,NEW.set_id);
 ELSIF TG_TABLE_NAME='picture_sets' THEN
   -- Capture the parent before cascading deletes remove set tags.
   IF EXISTS(SELECT FROM set_tags WHERE set_id=OLD.id) THEN
     PERFORM queue_search_change('scenes',OLD.scene_id);
     IF TG_OP='UPDATE' THEN PERFORM queue_search_change('scenes',NEW.scene_id); END IF;
     UPDATE catalog_revision SET version=version+1;
   END IF;
   IF TG_OP='DELETE' THEN RETURN OLD; END IF;
   RETURN NEW;
 ELSIF TG_TABLE_NAME='performers' THEN
   item:=coalesce(NEW.id,OLD.id);
   IF TG_OP<>'UPDATE' OR (OLD.name,OLD.aliases) IS DISTINCT FROM (NEW.name,NEW.aliases) THEN
     PERFORM queue_search_change('performers',item);
     PERFORM queue_search_change('scenes',scene_id) FROM scene_performers WHERE performer_id=item;
   END IF;
 ELSIF TG_TABLE_NAME='tags' THEN
   IF (OLD.name,OLD.source) IS NOT DISTINCT FROM (NEW.name,NEW.source) THEN RETURN NULL; END IF;
   PERFORM queue_search_change('scenes',scene_id) FROM effective_tags WHERE tag_id=NEW.id;
 ELSIF TG_TABLE_NAME='studios' THEN
   IF (OLD.name,OLD.parent_id) IS DISTINCT FROM (NEW.name,NEW.parent_id) THEN
     PERFORM queue_search_change('scenes',s.id) FROM scenes s JOIN studios st ON s.studio_id=st.id
       WHERE st.id=NEW.id OR st.parent_id=NEW.id;
   END IF;
 END IF;
 RETURN NULL;
END $$;
DO $$
DECLARE rel text;
BEGIN
 FOREACH rel IN ARRAY ARRAY['scenes','scene_performers','performers','studios','tags','scene_tags','set_tags']
 LOOP
   EXECUTE format('CREATE TRIGGER index_truncate AFTER TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION enqueue_search_document()',rel);
   EXECUTE format('CREATE TRIGGER index_change AFTER %s ON %I FOR EACH ROW EXECUTE FUNCTION enqueue_search_document()',
      CASE WHEN rel IN ('tags','studios') THEN 'UPDATE' ELSE 'INSERT OR UPDATE OR DELETE' END,rel);
 END LOOP;
END $$;
CREATE TRIGGER index_set BEFORE DELETE OR UPDATE OF scene_id ON picture_sets
 FOR EACH ROW EXECUTE FUNCTION enqueue_search_document();
