CREATE TABLE catalog_revision(version bigint NOT NULL);
INSERT INTO catalog_revision VALUES(1);
CREATE FUNCTION mark_catalog_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 UPDATE catalog_revision SET version=version+1;
 RETURN NULL;
END $$;
DO $$
DECLARE rel text;
BEGIN
 FOREACH rel IN ARRAY ARRAY['scenes','scene_performers','performers','studios','tags','scene_tags','user_tag_rules','users']
 LOOP
 EXECUTE format('CREATE TRIGGER catalog_change AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION mark_catalog_changed()',rel);
 END LOOP;
END $$;
CREATE VIEW search_scenes AS
SELECT s.id,s.title,s.description,s.video_codec,s.has_pictures,s.duration_seconds,
 s.studio_id,st.name AS studio_name,st.parent_id AS parent_studio_id,parent.name AS parent_studio_name,
 extract(year FROM s.release_date)::int AS release_year,
 extract(epoch FROM s.release_date)::bigint AS release_date_unix,
 extract(epoch FROM s.added_at)::bigint AS added_at_unix,
 s.duration_seconds/60 AS duration_minutes,
 CASE WHEN s.height>=2160 THEN '4K' WHEN s.height>=1080 THEN '1080p' WHEN s.height>=720 THEN '720p' ELSE 'SD' END AS resolution_tier,
 ARRAY(SELECT sp.performer_id FROM scene_performers sp WHERE sp.scene_id=s.id ORDER BY 1) performer_ids,
 ARRAY(SELECT p.name FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE sp.scene_id=s.id ORDER BY 1) performer_names,
 ARRAY(SELECT jsonb_array_elements_text(p.aliases) FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE sp.scene_id=s.id ORDER BY 1) performer_aliases,
 ARRAY(SELECT t.name FROM tags t JOIN scene_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source<>'custom' ORDER BY 1) tags,
 ARRAY(SELECT t.id FROM tags t JOIN scene_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source='stashdb' ORDER BY 1) tag_ids,
 ARRAY(SELECT t.id FROM tags t JOIN scene_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source='whisparr' ORDER BY 1) whisparr_tag_ids,
 ARRAY(SELECT t.id FROM tags t JOIN scene_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source='custom' ORDER BY 1) custom_ids
FROM scenes s LEFT JOIN studios st ON st.id=s.studio_id LEFT JOIN studios parent ON parent.id=st.parent_id;
