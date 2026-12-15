ALTER TABLE scenes ALTER COLUMN instance_id DROP NOT NULL,
 ALTER COLUMN whisparr_id DROP NOT NULL,
 ADD manual boolean NOT NULL DEFAULT false,
 ADD photo_only boolean NOT NULL DEFAULT false,
 ADD CHECK ((instance_id IS NOT NULL AND whisparr_id IS NOT NULL)
   OR (manual AND instance_id IS NULL AND whisparr_id IS NULL)),
 ADD CHECK (NOT photo_only OR (manual AND instance_id IS NULL));
CREATE UNIQUE INDEX manual_path ON scenes(path) WHERE manual;
CREATE INDEX scenes_by_path ON scenes(path);
CREATE INDEX pictures_by_path ON pictures(path);
ALTER TABLE picture_sets ADD manual boolean NOT NULL DEFAULT false;

ALTER TABLE tags DROP CONSTRAINT tags_source_check,
 ADD CHECK (source IN ('stashdb','whisparr','custom','local'));
CREATE UNIQUE INDEX tags_local ON tags(lower(name)) WHERE source='local';

CREATE TABLE set_tags (
 set_id bigint REFERENCES picture_sets ON DELETE CASCADE,
 tag_id bigint REFERENCES tags ON DELETE CASCADE,
 PRIMARY KEY(set_id,tag_id)
);
CREATE INDEX sets_by_tag ON set_tags(tag_id);
CREATE TRIGGER catalog_change AFTER INSERT OR UPDATE OR DELETE OR TRUNCATE ON set_tags
 FOR EACH STATEMENT EXECUTE FUNCTION mark_catalog_changed();

-- Search and authorization operate on the whole scene including all its albums.
CREATE VIEW effective_tags AS
 SELECT scene_id,tag_id FROM scene_tags
 UNION
 SELECT ps.scene_id,st.tag_id FROM set_tags st JOIN picture_sets ps ON ps.id=st.set_id;

CREATE OR REPLACE FUNCTION visible_scene(uid bigint,sid bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM users u WHERE u.id=uid
 AND NOT EXISTS(SELECT FROM user_tag_rules r JOIN effective_tags t USING(tag_id)
 WHERE r.user_id=uid AND t.scene_id=sid AND r.policy='deny')
 AND (NOT u.whitelist_enabled OR EXISTS(SELECT FROM user_tag_rules r JOIN effective_tags t USING(tag_id)
 WHERE r.user_id=uid AND t.scene_id=sid AND r.policy='allow')))
$$;
CREATE OR REPLACE VIEW search_scenes AS
SELECT s.id,s.title,s.description,s.video_codec,s.has_pictures,s.duration_seconds,
 s.studio_id,st.name AS studio_name,st.parent_id AS parent_studio_id,parent.name AS parent_studio_name,
 extract(year FROM s.release_date)::int AS release_year,
 extract(epoch FROM s.release_date)::bigint AS release_date_unix,
 extract(epoch FROM s.added_at)::bigint AS added_at_unix,
 s.duration_seconds/60 AS duration_minutes,
 CASE WHEN s.photo_only THEN NULL WHEN s.height>=2160 THEN '4K' WHEN s.height>=1080 THEN '1080p' WHEN s.height>=720 THEN '720p' ELSE 'SD' END AS resolution_tier,
 ARRAY(SELECT sp.performer_id FROM scene_performers sp WHERE sp.scene_id=s.id ORDER BY 1) performer_ids,
 ARRAY(SELECT p.name FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE sp.scene_id=s.id ORDER BY 1) performer_names,
 ARRAY(SELECT jsonb_array_elements_text(p.aliases) FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE sp.scene_id=s.id ORDER BY 1) performer_aliases,
 ARRAY(SELECT t.name FROM tags t JOIN effective_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source<>'custom' ORDER BY 1) tags,
 ARRAY(SELECT t.id FROM tags t JOIN effective_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source IN ('stashdb','local') ORDER BY 1) tag_ids,
 ARRAY(SELECT t.id FROM tags t JOIN effective_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source='whisparr' ORDER BY 1) whisparr_tag_ids,
 ARRAY(SELECT t.id FROM tags t JOIN effective_tags x ON t.id=x.tag_id WHERE x.scene_id=s.id AND t.source='custom' ORDER BY 1) custom_ids
FROM scenes s LEFT JOIN studios st ON st.id=s.studio_id LEFT JOIN studios parent ON parent.id=st.parent_id;
