ALTER TABLE whisparr_instances ADD COLUMN mappings jsonb NOT NULL DEFAULT '[]',
 ADD COLUMN webhook_digest bytea UNIQUE;
ALTER TABLE performers ADD COLUMN gender text, ADD COLUMN aliases jsonb NOT NULL DEFAULT '[]',
 ADD COLUMN image text, ADD COLUMN external_ref text UNIQUE;
ALTER TABLE studios ADD COLUMN external_ref text UNIQUE, ADD COLUMN image text,
 ADD COLUMN parent_id bigint REFERENCES studios ON DELETE SET NULL;
ALTER TABLE scenes ADD COLUMN bitrate bigint, ADD COLUMN fps double precision,
 ADD COLUMN description text, ADD COLUMN poster text, ADD COLUMN fanart text,
 ADD COLUMN file_id bigint, ADD COLUMN added_at timestamptz NOT NULL DEFAULT now(),
 ADD COLUMN picture_count int NOT NULL DEFAULT 0;
ALTER TABLE pictures ADD COLUMN ordinal int NOT NULL DEFAULT 0;
ALTER TABLE picture_sets ADD COLUMN added_at timestamptz NOT NULL DEFAULT now();
UPDATE scenes s SET picture_count=(SELECT count(*) FROM picture_sets ps JOIN pictures p ON p.set_id=ps.id WHERE ps.scene_id=s.id);
CREATE INDEX scenes_added ON scenes(added_at DESC,id);
CREATE INDEX pictures_order ON pictures(set_id,ordinal);
CREATE FUNCTION visible_scene(uid bigint,sid bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM users u WHERE u.id=uid
 AND NOT EXISTS(SELECT FROM user_tag_rules r JOIN scene_tags t USING(tag_id)
 WHERE r.user_id=uid AND t.scene_id=sid AND r.policy='deny')
 AND (NOT u.whitelist_enabled OR EXISTS(SELECT FROM user_tag_rules r JOIN scene_tags t USING(tag_id)
 WHERE r.user_id=uid AND t.scene_id=sid AND r.policy='allow')))
$$;
