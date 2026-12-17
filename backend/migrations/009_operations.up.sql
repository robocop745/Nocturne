-- Combine scene and album rules once per catalogue query. Deny always wins.
CREATE FUNCTION visible_ids(uid bigint) RETURNS TABLE(scene_id bigint)
LANGUAGE sql STABLE AS $$
 WITH rules AS MATERIALIZED (
   SELECT tag_id,policy FROM user_tag_rules WHERE user_id=uid
 ), matches AS MATERIALIZED (
   SELECT st.scene_id,r.policy FROM rules r JOIN scene_tags st USING(tag_id)
   UNION ALL
   SELECT ps.scene_id,r.policy FROM rules r JOIN set_tags t USING(tag_id)
   JOIN picture_sets ps ON ps.id=t.set_id
 )
 SELECT s.id FROM scenes s CROSS JOIN users u
 WHERE u.id=uid AND u.enabled
 AND s.id NOT IN (SELECT m.scene_id FROM matches m WHERE m.policy='deny' AND m.scene_id IS NOT NULL)
 AND (NOT u.whitelist_enabled OR s.id IN (SELECT m.scene_id FROM matches m WHERE m.policy='allow'))
$$;

-- Single-object checks use indexed point lookups including signed image requests.
CREATE OR REPLACE FUNCTION visible_scene(uid bigint,sid bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM users u WHERE u.id=uid AND u.enabled AND
 CASE WHEN NOT u.whitelist_enabled AND NOT EXISTS (SELECT FROM user_tag_rules WHERE user_id=uid)
 THEN true ELSE (
   SELECT NOT coalesce(bool_or(r.policy='deny'),false)
     AND (NOT u.whitelist_enabled OR coalesce(bool_or(r.policy='allow'),false))
   FROM user_tag_rules r WHERE r.user_id=uid AND
    (EXISTS (SELECT FROM scene_tags st WHERE st.scene_id=sid AND st.tag_id=r.tag_id)
     OR EXISTS (SELECT FROM picture_sets ps JOIN set_tags t ON ps.id=t.set_id
                WHERE ps.scene_id=sid AND t.tag_id=r.tag_id))
 ) END)
$$;

CREATE TABLE video_probes (
 scene_id bigint PRIMARY KEY REFERENCES scenes ON DELETE CASCADE,
 fingerprint text NOT NULL
);
CREATE TABLE preview_jobs (
 scene_id bigint PRIMARY KEY REFERENCES scenes ON DELETE CASCADE,
 priority int NOT NULL DEFAULT 0,
 queued_at timestamptz NOT NULL DEFAULT now(),
 running boolean NOT NULL DEFAULT false,
 failed boolean NOT NULL DEFAULT false,
 revision bigint NOT NULL DEFAULT 1
);
CREATE INDEX preview_order ON preview_jobs(priority DESC,queued_at,scene_id) WHERE NOT running AND NOT failed;
INSERT INTO preview_jobs(scene_id) SELECT id FROM scenes WHERE NOT photo_only;
CREATE TABLE preview_control(singleton boolean PRIMARY KEY CHECK(singleton), paused boolean NOT NULL);
INSERT INTO preview_control VALUES(true,false);
